// Package ratelimit is the core API's per-tenant rate limit (ADR-001,
// PLAN-001 T24). One token bucket (golang.org/x/time/rate) per tenant, keyed
// only on the tenant the authentication middleware resolved from the token
// (identity.FromContext), never on a header, query or body value. A tenant
// over its limit gets 429 rate_limited with Retry-After; other tenants have
// their own buckets and are unaffected.
//
// Limits are per replica: the buckets live in this process's memory, so N
// replicas of nava-core allow N times the configured rate for one tenant. The
// Limiter interface lets a shared store replace the in-memory one later.
//
// A bucket idle for IdleTTL is evicted, so the map is bounded by the tenants
// active within that window, not by every tenant ever seen.
//
// An embedding client (ADR-007 D6, PLAN-008 TICK-816) also has a sub-bucket
// keyed on (tenant, ClientID), with rate and burst = the client's
// rate_limit_share of the tenant's. A request through such a client needs a
// token from both buckets; both are reserved under one lock and both are
// cancelled if either would delay, so a refused host app never spends a tenant
// token and one busy host app cannot starve the tenant's own users. The key
// comes from the resolved identity and the client gate's context
// (embedding.FromContext), never from the request itself. Sub-buckets are per
// replica too (accepted risk AR-S23-01).
//
// No metric carries a tenant attribute (unbounded cardinality). The throttled
// tenant is a log field only.
package ratelimit

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"strconv"
	"sync"
	"time"

	"github.com/google/uuid"
	"golang.org/x/time/rate"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// Defaults for a zero Config field.
const (
	DefaultRate    = 50.0 // requests per second per tenant, per replica
	DefaultBurst   = 100
	DefaultIdleTTL = 10 * time.Minute
	// DefaultShare is an embedding client's fraction of its tenant's rate and
	// burst when the context carries no valid share (ADR-007 D6, D-8-6).
	DefaultShare = 0.50
)

// Config sets the bucket of every tenant.
type Config struct {
	Rate    float64       // tokens per second; <= 0 means DefaultRate
	Burst   int           // bucket size; <= 0 means DefaultBurst
	IdleTTL time.Duration // idle age after which a bucket is evicted; <= 0 means DefaultIdleTTL
}

func (c Config) withDefaults() Config {
	if c.Rate <= 0 {
		c.Rate = DefaultRate
	}
	if c.Burst <= 0 {
		c.Burst = DefaultBurst
	}
	if c.IdleTTL <= 0 {
		c.IdleTTL = DefaultIdleTTL
	}
	return c
}

// Decision is the outcome of one Allow call.
type Decision struct {
	Allowed    bool
	RetryAfter time.Duration // set when not Allowed
}

// Key names the buckets one request draws from: always the tenant's, and the
// (Tenant, ClientID) sub-bucket when ClientID is set. ClientID is empty for a
// request that came through no embedding client (first-party).
type Key struct {
	Tenant   uuid.UUID
	ClientID string
}

// Limiter decides whether a request may proceed now. A shared store (Redis,
// Postgres) can implement it later; the middleware depends only on this
// interface. For a key with a ClientID, the client's share is read from
// embedding.FromContext(ctx).
type Limiter interface {
	Allow(ctx context.Context, key Key) (Decision, error)
}

type entry struct {
	lim   *rate.Limiter
	last  time.Time
	share float64 // the share the bucket was sized for; 1 for a tenant bucket
}

// Memory is the in-process Limiter.
type Memory struct {
	cfg Config
	now func() time.Time

	mu        sync.Mutex
	buckets   map[Key]*entry // tenant buckets under Key{Tenant, ""}
	lastSweep time.Time
}

// NewMemory returns an in-memory Limiter. now may be nil (time.Now).
func NewMemory(cfg Config, now func() time.Time) *Memory {
	if now == nil {
		now = time.Now
	}
	return &Memory{cfg: cfg.withDefaults(), now: now, buckets: map[Key]*entry{}}
}

// Allow takes one token from the tenant's bucket and, for a key with a
// ClientID, one from the client's sub-bucket, atomically: if either bucket
// would delay, neither token is spent and RetryAfter is the longer delay.
func (m *Memory) Allow(ctx context.Context, key Key) (Decision, error) {
	now := m.now()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sweep(now)
	tenant := m.bucket(Key{Tenant: key.Tenant}, 1, now)
	if key.ClientID == "" {
		return reserve(now, tenant), nil
	}
	sub := m.bucket(key, shareOf(ctx), now)
	return reserve(now, tenant, sub), nil
}

// reserve takes one token from every limiter or from none. m.mu is held, so
// no reservation interleaves and CancelAt restores each token exactly.
func reserve(now time.Time, lims ...*rate.Limiter) Decision {
	rs := make([]*rate.Reservation, 0, len(lims))
	var wait time.Duration
	refused := false
	for _, l := range lims {
		r := l.ReserveN(now, 1)
		if !r.OK() {
			refused, wait = true, max(wait, time.Second)
			continue // nothing reserved, nothing to cancel
		}
		rs = append(rs, r)
		if d := r.DelayFrom(now); d > 0 {
			refused, wait = true, max(wait, d)
		}
	}
	if !refused {
		return Decision{Allowed: true}
	}
	for _, r := range rs {
		r.CancelAt(now) // a refused request does not spend a token
	}
	return Decision{RetryAfter: wait}
}

// bucket returns the limiter for k, creating it, or resizing it when the
// client's share changed since it was created. m.mu is held.
func (m *Memory) bucket(k Key, share float64, now time.Time) *rate.Limiter {
	lim, burst := rate.Limit(m.cfg.Rate*share), subBurst(m.cfg.Burst, share)
	e, ok := m.buckets[k]
	switch {
	case !ok:
		e = &entry{lim: rate.NewLimiter(lim, burst), share: share}
		m.buckets[k] = e
	case e.share != share:
		e.lim.SetLimitAt(now, lim)
		e.lim.SetBurstAt(now, burst)
		e.share = share
	}
	e.last = now
	return e.lim
}

// subBurst is share × burst, at least one token so the client is never
// locked out by rounding.
func subBurst(burst int, share float64) int {
	return max(1, int(math.Floor(float64(burst)*share+1e-9)))
}

// shareOf is the request's embedding client share, DefaultShare when the
// context carries none or one outside (0, 1].
func shareOf(ctx context.Context) float64 {
	c, ok := embedding.FromContext(ctx)
	if !ok || !(c.Share > 0 && c.Share <= 1) {
		return DefaultShare
	}
	return c.Share
}

// Len is the number of live buckets.
func (m *Memory) Len() int {
	m.mu.Lock()
	defer m.mu.Unlock()
	return len(m.buckets)
}

// sweep removes buckets idle past IdleTTL. It runs at most once per half TTL,
// so the cost is amortised over requests and needs no goroutine to stop.
// m.mu is held.
func (m *Memory) sweep(now time.Time) {
	if now.Sub(m.lastSweep) < m.cfg.IdleTTL/2 {
		return
	}
	m.lastSweep = now
	for id, e := range m.buckets {
		if now.Sub(e.last) >= m.cfg.IdleTTL {
			delete(m.buckets, id)
		}
	}
}

// Middleware limits the requests it wraps by tenant and embedding client. It
// must run after the authentication middleware and the client gate (contract
// C2): a request with no resolved principal is a wiring bug and gets 500.
type Middleware struct {
	limiter Limiter
	reg     *problem.Registry
	log     *slog.Logger
}

// New returns the middleware. All arguments are required.
func New(l Limiter, reg *problem.Registry, log *slog.Logger) (*Middleware, error) {
	if l == nil || reg == nil || log == nil {
		return nil, errors.New("ratelimit: limiter, registry and logger are required")
	}
	return &Middleware{limiter: l, reg: reg, log: log}, nil
}

var errNoPrincipal = errors.New("ratelimit: no resolved principal in the request context")

// Handler wraps next.
func (m *Middleware) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		p, ok := identity.FromContext(ctx)
		if !ok {
			m.reg.WriteError(w, r, m.log, problem.InternalError, errNoPrincipal, slog.String("route", r.Pattern))
			return
		}
		key := Key{Tenant: p.TenantID}
		if c, ok := embedding.FromContext(ctx); ok {
			key.ClientID = c.ClientID
		}
		d, err := m.limiter.Allow(ctx, key)
		if err != nil {
			m.reg.WriteError(w, r, m.log, problem.InternalError, err, slog.String("route", r.Pattern))
			return
		}
		if !d.Allowed {
			secs := max(1, int(math.Ceil(d.RetryAfter.Seconds())))
			// tenant_id is added from ctx by the logging ContextHandler.
			m.log.InfoContext(ctx, "request rate limited", slog.Int("retry_after_s", secs))
			w.Header().Set("Retry-After", strconv.Itoa(secs))
			m.reg.Write(w, r, problem.RateLimited)
			return
		}
		next.ServeHTTP(w, r)
	})
}
