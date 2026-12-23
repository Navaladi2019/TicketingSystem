package ratelimit_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
)

const hostX = "host-x"

// withClient stands in for the client gate (TICK-813): it places the
// embedding client named by the test header in the context, as contract C1
// says. A request without the header is first-party.
func withClient(share float64, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if id := r.Header.Get("X-Test-Embedding-Client"); id != "" {
			r = r.WithContext(embedding.WithClient(r.Context(), embedding.Client{ClientID: id, Share: share}))
		}
		next.ServeHTTP(w, r)
	})
}

func newClientHandler(t *testing.T, l ratelimit.Limiter, share float64) http.Handler {
	t.Helper()
	mw, err := ratelimit.New(l, registry(t), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return withTenant(withClient(share, mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))))
}

func doAs(t *testing.T, h http.Handler, tenant uuid.UUID, client string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/x", nil)
	req.Header.Set("X-Test-Resolved-Tenant", tenant.String())
	if client != "" {
		req.Header.Set("X-Test-Embedding-Client", client)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func clientCtx(t *testing.T, share float64) context.Context {
	return embedding.WithClient(t.Context(), embedding.Client{ClientID: hostX, Share: share})
}

// countAllowed sends n requests for key and counts the allowed ones.
func countAllowed(ctx context.Context, t *testing.T, m *ratelimit.Memory, key ratelimit.Key, n int) int {
	t.Helper()
	got := 0
	for range n {
		d, err := m.Allow(ctx, key)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed {
			got++
		}
	}
	return got
}

// CI-E7 (ADR-007 D6): host X exhausts its sub-bucket and is refused with
// Retry-After; X's refusals spend no tenant token, so the first-party client
// keeps every token X did not take; tenant B is unaffected. The clock is
// fixed, so the counts are exact.
func TestCIE7HostExhaustsSubBucketOnly(t *testing.T) {
	t.Parallel()
	const burst = 10
	m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: burst}, newClock().now)
	h := newClientHandler(t, m, 0.5)

	grantedX := 0
	for range 5 {
		if rec := doAs(t, h, tenantA, hostX); rec.Code == http.StatusNoContent {
			grantedX++
		}
	}
	if grantedX != burst/2 {
		t.Fatalf("host X granted %d, want its sub-bucket burst %d", grantedX, burst/2)
	}
	for i := range 100 { // X keeps hammering while refused
		rec := doAs(t, h, tenantA, hostX)
		if rec.Code != http.StatusTooManyRequests {
			t.Fatalf("host X request %d over its share = %d, want 429", i, rec.Code)
		}
		if ra, err := strconv.Atoi(rec.Header().Get("Retry-After")); err != nil || ra < 1 {
			t.Fatalf("Retry-After = %q, want a positive integer", rec.Header().Get("Retry-After"))
		}
	}
	firstParty := 0
	for range 2 * burst {
		if doAs(t, h, tenantA, "").Code == http.StatusNoContent {
			firstParty++
		}
	}
	if want := burst - grantedX; firstParty != want {
		t.Errorf("first-party granted %d after X's refusals, want the full remaining burst %d", firstParty, want)
	}
	for i := range burst {
		if rec := doAs(t, h, tenantB, hostX); i < burst/2 && rec.Code != http.StatusNoContent {
			t.Fatalf("tenant B via host X request %d = %d, want 204 (own buckets)", i, rec.Code)
		}
	}
	for i := range burst {
		if rec := doAs(t, h, tenantB, ""); i < burst/2 && rec.Code != http.StatusNoContent {
			t.Fatalf("tenant B first-party request %d = %d, want 204", i, rec.Code)
		}
	}
}

// The other half of the atomic reserve: a request refused by the tenant
// bucket spends no sub-bucket token. If it did, X's sub-bucket would be in
// debt after the refusals and still refuse once the tenant bucket refilled.
func TestTenantRefusalSpendsNoSubBucketToken(t *testing.T) {
	t.Parallel()
	c := newClock()
	m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: 4}, c.now)
	tenantOnly, viaX := ratelimit.Key{Tenant: tenantA}, ratelimit.Key{Tenant: tenantA, ClientID: hostX}
	ctx := clientCtx(t, 0.5)
	if got := countAllowed(t.Context(), t, m, tenantOnly, 4); got != 4 {
		t.Fatalf("first-party granted %d, want 4", got)
	}
	for range 20 {
		d, _ := m.Allow(ctx, viaX)
		if d.Allowed || d.RetryAfter <= 0 {
			t.Fatalf("X with the tenant bucket empty = %+v, want refused with RetryAfter", d)
		}
	}
	c.advance(4_000_000_000) // 4 s: the tenant bucket refills to 4
	if got := countAllowed(ctx, t, m, viaX, 10); got != 2 {
		t.Errorf("X granted %d after the refill, want its full sub-bucket burst 2", got)
	}
}

// 64 goroutines mix host X and first-party requests on one tenant. With a
// fixed clock nothing refills, so the tenant bucket must hand out exactly its
// burst: never more (it went below zero) and never less (a refusal spent a
// token). X never gets more than its share.
func TestRaceTwoBucketReserveNeverOverspends(t *testing.T) {
	t.Parallel()
	// A share well below half: X is refused while first-party tokens remain,
	// so a refusal that spent a tenant token would show in the total.
	const burst, share = 100, 0.25
	m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: burst}, newClock().now)
	ctxX := clientCtx(t, share)
	var grantedX, grantedFP atomic.Int64
	var wg sync.WaitGroup
	for g := range 64 {
		wg.Go(func() {
			for i := range 50 {
				ctx, key, n := t.Context(), ratelimit.Key{Tenant: tenantA}, &grantedFP
				if (g+i)%2 == 0 {
					ctx, key, n = ctxX, ratelimit.Key{Tenant: tenantA, ClientID: hostX}, &grantedX
				}
				d, err := m.Allow(ctx, key)
				if err != nil {
					t.Error(err)
					return
				}
				if d.Allowed {
					n.Add(1)
				}
			}
		})
	}
	wg.Wait()
	x, fp := grantedX.Load(), grantedFP.Load()
	if x > burst*share {
		t.Errorf("host X granted %d, more than its share %v of %d", x, share, burst)
	}
	if x+fp != burst {
		t.Errorf("tenant bucket handed out %d (X %d + first-party %d), want exactly %d", x+fp, x, fp, burst)
	}
	if d, _ := m.Allow(t.Context(), ratelimit.Key{Tenant: tenantA}); d.Allowed {
		t.Error("a request beyond the tenant burst was allowed")
	}
}

// Share 1.0 behaves as today's tenant bucket: the same decisions, Retry-After
// included, step for step as the clock moves.
func TestShareOneIsTheTenantBucket(t *testing.T) {
	t.Parallel()
	cfg := ratelimit.Config{Rate: 2, Burst: 5}
	c := newClock()
	plain, viaX := ratelimit.NewMemory(cfg, c.now), ratelimit.NewMemory(cfg, c.now)
	ctx := clientCtx(t, 1.0)
	for step := range 60 {
		want, _ := plain.Allow(t.Context(), ratelimit.Key{Tenant: tenantA})
		got, _ := viaX.Allow(ctx, ratelimit.Key{Tenant: tenantA, ClientID: hostX})
		if got != want {
			t.Fatalf("step %d: share 1.0 = %+v, tenant bucket = %+v", step, got, want)
		}
		if step%7 == 0 {
			c.advance(300_000_000) // 0.3 s
		}
	}
}

// A context with no client, or a share outside (0, 1], gets the default 50 %.
func TestInvalidOrMissingShareDefaultsToHalf(t *testing.T) {
	t.Parallel()
	const burst = 10
	viaX := ratelimit.Key{Tenant: tenantA, ClientID: hostX}
	for name, ctx := range map[string]context.Context{
		"no client in context": t.Context(),
		"zero share":           clientCtx(t, 0),
		"negative share":       clientCtx(t, -0.5),
		"share above one":      clientCtx(t, 1.5),
	} {
		m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: burst}, newClock().now)
		if got := countAllowed(ctx, t, m, viaX, burst); got != burst*ratelimit.DefaultShare {
			t.Errorf("%s: X granted %d, want the default share %v", name, got, burst*ratelimit.DefaultShare)
		}
	}
}

// A share changed by the tenant admin (TICK-815) resizes the live sub-bucket.
func TestShareChangeResizesSubBucket(t *testing.T) {
	t.Parallel()
	m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: 10}, newClock().now)
	viaX := ratelimit.Key{Tenant: tenantA, ClientID: hostX}
	if got := countAllowed(clientCtx(t, 0.5), t, m, viaX, 1); got != 1 {
		t.Fatalf("first request granted %d, want 1", got)
	}
	if got := countAllowed(clientCtx(t, 0.2), t, m, viaX, 10); got != 2 {
		t.Errorf("after share 0.2, X granted %d more, want the new burst 2", got)
	}
}

// A tiny share never rounds the sub-bucket down to zero tokens.
func TestTinyShareKeepsOneToken(t *testing.T) {
	t.Parallel()
	m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: 10}, newClock().now)
	viaX := ratelimit.Key{Tenant: tenantA, ClientID: hostX}
	if got := countAllowed(clientCtx(t, 0.01), t, m, viaX, 5); got != 1 {
		t.Errorf("share 0.01 of burst 10 granted %d, want 1", got)
	}
}

// keySpy records the keys the middleware asks for.
type keySpy struct {
	mu   sync.Mutex
	keys []ratelimit.Key
}

func (s *keySpy) Allow(_ context.Context, k ratelimit.Key) (ratelimit.Decision, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keys = append(s.keys, k)
	return ratelimit.Decision{Allowed: true}, nil
}

// The key comes from the resolved principal and the gate's context only: a
// first-party principal (azp set, no embedding client) gets no sub-bucket,
// and a client-id-looking header is ignored.
func TestMiddlewareKeyComesFromIdentityAndGate(t *testing.T) {
	t.Parallel()
	spy := &keySpy{}
	mw, err := ratelimit.New(spy, registry(t), slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	next := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	serve := func(ctx context.Context) {
		req := httptest.NewRequestWithContext(ctx, http.MethodGet, "/x", nil)
		req.Header.Set("X-Client-Id", "spoofed")
		mw.Handler(next).ServeHTTP(httptest.NewRecorder(), req)
	}
	firstParty := identity.NewContext(t.Context(), identity.Principal{TenantID: tenantA, Kind: identity.PrincipalKindUser, ClientID: "nava-web"})
	serve(firstParty)
	serve(embedding.WithClient(firstParty, embedding.Client{ClientID: hostX, Share: 0.3}))

	want := []ratelimit.Key{{Tenant: tenantA}, {Tenant: tenantA, ClientID: hostX}}
	if len(spy.keys) != len(want) || spy.keys[0] != want[0] || spy.keys[1] != want[1] {
		t.Errorf("keys = %+v, want %+v", spy.keys, want)
	}
}

// ADR-017 D16 (TICK-1515): outside users, who come through nava-portal with
// share 0.5, can use up only their half of the tenant's rate. Their refusals
// spend no tenant token, so the tenant's staff (first-party, no client) still
// get the other half; another tenant's portal bucket is its own.
func TestPortalHalfUsedUpStaffStillGetThrough(t *testing.T) {
	t.Parallel()
	const burst = 10
	m := ratelimit.NewMemory(ratelimit.Config{Rate: 1, Burst: burst}, newClock().now)
	h := newClientHandler(t, m, 0.5)

	granted := 0
	for range 3 * burst { // outside users keep hammering past their half
		if doAs(t, h, tenantA, identity.PortalClientID).Code == http.StatusNoContent {
			granted++
		}
	}
	if granted != burst/2 {
		t.Fatalf("portal granted %d, want its half %d", granted, burst/2)
	}
	if rec := doAs(t, h, tenantA, identity.PortalClientID); rec.Code != http.StatusTooManyRequests {
		t.Fatalf("portal over its half = %d, want 429", rec.Code)
	}
	staff := 0
	for range 2 * burst {
		if doAs(t, h, tenantA, "").Code == http.StatusNoContent {
			staff++
		}
	}
	if staff != burst-granted {
		t.Errorf("staff granted %d with the portal's half used up, want %d", staff, burst-granted)
	}
	if rec := doAs(t, h, tenantB, identity.PortalClientID); rec.Code != http.StatusNoContent {
		t.Errorf("tenant B's portal = %d, want 204 (own buckets)", rec.Code)
	}
}
