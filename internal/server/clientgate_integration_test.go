//go:build integration

// TICK-813 (S23 P8-08, ADR-007 D2, D3): the client gate against a real
// PostgreSQL, through the real handler. Helpers are in
// entitytypes_integration_test.go.

package server_test

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/cursor"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

type gateEnv struct {
	h      http.Handler
	super  *pgx.Conn
	lim    *spyLimiter
	a, b   etTenant
	tokens etTokens
}

const (
	gateOrigin   = "https://host.example"
	gateFirstCli = "nava-web"
)

func newGateEnv(t *testing.T) *gateEnv {
	t.Helper()
	super, pool := etCluster(t)
	a, b := etSeedTenant(t, super, "a"), etSeedTenant(t, super, "b")
	as := func(p identity.Principal, client string) identity.Principal { p.ClientID = client; return p }
	tokens := etTokens{
		"first-a":    as(a.admin, gateFirstCli),
		"host-a":     as(a.admin, "host-app"),
		"never-a":    as(a.admin, "host-never"),
		"bonly-a":    as(a.admin, "host-b-only"),
		"retired-a":  as(a.admin, "host-retired"),
		"noclient-a": as(a.admin, ""),
		"host-b":     as(b.admin, "host-app"),
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	kr, err := cursor.NewKeyring("k1", cursor.Key{ID: "k1", Secret: bytes.Repeat([]byte("s"), 32)})
	if err != nil {
		t.Fatal(err)
	}
	lim := &spyLimiter{}
	lim.reset(true)
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, tokens, stubPaths{},
		server.WithFirstPartyClients([]string{gateFirstCli}), server.WithLimiter(lim), server.WithPool(pool),
		server.WithAllocatorPool(etAllocPool(t, pool)), server.WithCursors(kr))
	if err != nil {
		t.Fatal(err)
	}
	e := &gateEnv{h: h, super: super, lim: lim, a: a, b: b, tokens: tokens}
	// The fixtures insert and update embedding_client rows with plain SQL, which the
	// audit commit check (TICK-815) refuses; the gate reads rows, it does not audit them.
	e.exec(t, `ALTER TABLE embedding_client DISABLE TRIGGER embedding_client_audit_commit_check`)
	t.Cleanup(func() {
		_, _ = super.Exec(context.Background(), `ALTER TABLE embedding_client ENABLE TRIGGER embedding_client_audit_commit_check`)
	})
	// Each registry write carries its platform_audit_log entry (ADR-004-A3
	// A3-9, TICK-1266); without one it fails at COMMIT.
	for _, c := range []string{"host-app", "host-never", "host-b-only", "host-retired", gateFirstCli} {
		if err := platformtest.RegisterClient(t.Context(), super, c, c, "browser", "test"); err != nil {
			t.Fatalf("register %s: %v", c, err)
		}
	}
	if _, err := platformtest.Exec(t.Context(), super, subjects.PlatformEmbeddingClientRegistry, "host-retired", platformtest.StateChange,
		`UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = 'host-retired'`); err != nil {
		t.Fatalf("retire host-retired: %v", err)
	}
	e.enable(t, a, "host-app")
	e.enable(t, b, "host-app")
	e.enable(t, b, "host-b-only")
	e.enable(t, a, "host-retired") // enabled for the tenant, retired by the operator
	return e
}

func (e *gateEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e *gateEnv) enable(t *testing.T, tn etTenant, client string) {
	t.Helper()
	e.exec(t, `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
		VALUES ($1, $2, $3, 'enabled', $4)`, tn.id, client, []string{gateOrigin}, tn.admin.PrincipalID)
}

func (e *gateEnv) do(t *testing.T, method, path, token, origin string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Idempotency-Key", uuid.NewString())
	req.Header.Set("Content-Type", "application/json")
	if origin != "" {
		req.Header.Set("Origin", origin)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// gateOps is every tenant operation the gate had no 403 declared for before
// TICK-813, one request each; the gate refuses before routing, so the path
// only has to look like the operation.
func gateOps() []struct{ method, path string } {
	return []struct{ method, path string }{
		{http.MethodGet, "/api/v1/me"},
		{http.MethodGet, "/api/v1/entity-types"},
		{http.MethodGet, "/api/v1/entity-types/ticket"},
		{http.MethodGet, "/api/v1/entity-types/ticket/backfill/failures"},
		{http.MethodGet, "/api/v1/entity-types/ticket/versions/1"},
		{http.MethodGet, "/api/v1/number-formats"},
		{http.MethodGet, "/api/v1/number-formats/00000000-0000-4000-8000-000000000001"},
		{http.MethodGet, "/api/v1/records/ticket"},
		{http.MethodGet, "/api/v1/records/ticket/00000000-0000-4000-8000-000000000001"},
		{http.MethodGet, "/api/v1/records/ticket/00000000-0000-4000-8000-000000000001/history"},
		{http.MethodGet, "/api/v1/records/ticket/00000000-0000-4000-8000-000000000001/comments"},
		{http.MethodGet, "/api/v1/records/ticket/00000000-0000-4000-8000-000000000001/links"},
		{http.MethodPost, "/api/v1/entity-types"},
		{http.MethodPatch, "/api/v1/records/ticket/00000000-0000-4000-8000-000000000001"},
	}
}

// covers: getMe 403
// covers: listEntityTypes 403
// covers: getEntityType 403
// covers: listEntityTypeBackfillFailures 403
// covers: getEntityTypeVersion 403
// covers: listNumberFormats 403
// covers: getNumberFormat 403
// covers: listRecords 403
// covers: getRecord 403
// covers: getRecordHistory 403
// covers: listRecordComments 403
// covers: listRecordLinks 403
// CI-E1: client_not_enabled for a client never enabled, one registered and
// enabled only in another tenant (CI-E2), an operator-retired one with an
// enabled tenant row, an empty ClientID, and a client the registry never
// heard of; each draws no limiter token and carries the CORS headers.
func TestClientGateRefusesAClientTheTenantHasNotEnabled(t *testing.T) {
	e := newGateEnv(t)
	for _, token := range []string{"never-a", "bonly-a", "retired-a", "noclient-a"} {
		for _, op := range gateOps() {
			e.lim.reset(true)
			rec := e.do(t, op.method, op.path, token, gateOrigin)
			nfProblem(t, rec, 403, "client_not_enabled")
			if n := len(e.lim.calls()); n != 0 {
				t.Errorf("%s %s %s: %d limiter tokens for a refused request", token, op.method, op.path, n)
			}
			if rec.Header().Get("Access-Control-Allow-Origin") != gateOrigin {
				t.Errorf("%s %s %s: 403 without CORS headers", token, op.method, op.path)
			}
		}
	}
}

// A client token that is not in embedding_client_registry at all is refused
// even though its token is valid (ADR-007 I2, fail closed).
func TestClientGateRefusesAnUnregisteredRealmClient(t *testing.T) {
	e := newGateEnv(t)
	e.tokens["stranger-a"] = func() identity.Principal { p := e.a.admin; p.ClientID = "some-realm-client"; return p }()
	nfProblem(t, e.do(t, http.MethodGet, "/api/v1/me", "stranger-a", ""), 403, "client_not_enabled")
}

// CI-E1: a disabled client is refused on the very next request; enabling it
// again lets it through at once (no cache).
func TestClientGateDisableAndReenableTakeEffectOnTheNextRequest(t *testing.T) {
	e := newGateEnv(t)
	if r := e.do(t, http.MethodGet, "/api/v1/me", "host-a", gateOrigin); r.Code != 200 {
		t.Fatalf("enabled = %d %s", r.Code, r.Body)
	}
	e.exec(t, `UPDATE embedding_client SET state = 'disabled' WHERE tenant_id = $1 AND client_id = 'host-app'`, e.a.id)
	nfProblem(t, e.do(t, http.MethodGet, "/api/v1/me", "host-a", gateOrigin), 403, "client_not_enabled")
	// Tenant B's row for the same client is unaffected.
	if r := e.do(t, http.MethodGet, "/api/v1/me", "host-b", gateOrigin); r.Code != 200 {
		t.Errorf("tenant B = %d %s", r.Code, r.Body)
	}
	e.exec(t, `UPDATE embedding_client SET state = 'enabled' WHERE tenant_id = $1 AND client_id = 'host-app'`, e.a.id)
	if r := e.do(t, http.MethodGet, "/api/v1/me", "host-a", gateOrigin); r.Code != 200 {
		t.Errorf("re-enabled = %d %s", r.Code, r.Body)
	}
}

// CI-E3, AR-TICK-792-03: an Origin off the allow-list is 403
// origin_not_allowed on a GET, a POST and a PATCH, with the CORS headers; no
// Origin header is not checked; a listed one passes.
func TestClientGateOriginAllowList(t *testing.T) {
	e := newGateEnv(t)
	for _, op := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/me"}, {http.MethodPost, "/api/v1/entity-types"},
		{http.MethodPatch, "/api/v1/records/ticket/00000000-0000-4000-8000-000000000001"},
	} {
		e.lim.reset(true)
		rec := e.do(t, op.method, op.path, "host-a", "https://evil.example")
		nfProblem(t, rec, 403, "origin_not_allowed")
		if rec.Header().Get("Access-Control-Allow-Origin") != "https://evil.example" {
			t.Errorf("%s: 403 without CORS headers", op.method)
		}
		if n := len(e.lim.calls()); n != 0 {
			t.Errorf("%s: %d limiter tokens for a refused request", op.method, n)
		}
	}
	if r := e.do(t, http.MethodGet, "/api/v1/me", "host-a", ""); r.Code != 200 {
		t.Errorf("no Origin = %d %s", r.Code, r.Body)
	}
	if r := e.do(t, http.MethodGet, "/api/v1/me", "host-a", gateOrigin); r.Code != 200 {
		t.Errorf("listed Origin = %d %s", r.Code, r.Body)
	}
}

// A first-party client needs no row, and no row (a disabled one, an
// unlisted-origin one) changes that; the gate never changes the tenant.
func TestClientGateFirstPartyIsUnaffectedAndTenantIsTheTokens(t *testing.T) {
	e := newGateEnv(t)
	e.enable(t, e.a, gateFirstCli)
	e.exec(t, `UPDATE embedding_client SET state = 'disabled', allowed_origins = '{}' WHERE client_id = $1`, gateFirstCli)
	rec := e.do(t, http.MethodGet, "/api/v1/me", "first-a", "https://anything.example")
	if rec.Code != 200 || !strings.Contains(rec.Body.String(), e.a.id.String()) {
		t.Fatalf("first-party = %d %s", rec.Code, rec.Body)
	}
	// An embedding client of tenant A and of tenant B each see their own tenant.
	if r := e.do(t, http.MethodGet, "/api/v1/me", "host-b", gateOrigin); !strings.Contains(r.Body.String(), e.b.id.String()) {
		t.Errorf("tenant B's client answered %s", r.Body)
	}
}

// A client with allowed_origins = [], called with no Origin, passes the gate
// only once the tenant enables it, and the very next request after it is
// disabled is 403.
func TestClientGateClientWithNoOrigin(t *testing.T) {
	e := newGateEnv(t)
	if err := platformtest.RegisterClient(t.Context(), e.super, "host-backend", "Sample backend", "browser", "test"); err != nil {
		t.Fatal(err)
	}
	e.tokens["backend-a"] = func() identity.Principal { p := e.a.admin; p.ClientID = "host-backend"; return p }()
	nfProblem(t, e.do(t, http.MethodGet, "/api/v1/me", "backend-a", ""), 403, "client_not_enabled")
	e.exec(t, `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
		VALUES ($1, 'host-backend', '{}', 'enabled', $2)`, e.a.id, e.a.admin.PrincipalID)
	if r := e.do(t, http.MethodGet, "/api/v1/me", "backend-a", ""); r.Code != 200 {
		t.Fatalf("enabled, no Origin = %d %s, want 200", r.Code, r.Body)
	}
	e.exec(t, `UPDATE embedding_client SET state = 'disabled' WHERE tenant_id = $1 AND client_id = 'host-backend'`, e.a.id)
	nfProblem(t, e.do(t, http.MethodGet, "/api/v1/me", "backend-a", ""), 403, "client_not_enabled")
}

// ADR-007-A3 A3-5: an integration client that a tenant had enabled is refused
// on every operation once it is retired, with or without an Origin.
func TestClientGateRefusesARetiredIntegrationClient(t *testing.T) {
	e := newGateEnv(t)
	if _, err := platformtest.Exec(t.Context(), e.super, subjects.PlatformEmbeddingClientRegistry, "old-backend", platformtest.Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by) VALUES ('old-backend', 'x', 'integration', 'retired', 'test')`); err != nil {
		t.Fatal(err)
	}
	e.enable(t, e.a, "old-backend")
	p := e.a.admin
	p.ClientID, p.Kind = "old-backend", identity.PrincipalKindIntegration
	e.tokens["old-backend-a"] = p
	for _, op := range gateOps() {
		for _, origin := range []string{"", gateOrigin} {
			nfProblem(t, e.do(t, op.method, op.path, "old-backend-a", origin), 403, "client_not_enabled")
		}
	}
}
