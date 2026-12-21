//go:build integration

// TICK-1494 (S67 P16-06, ADR-016 D5): a suspended tenant's requests against a
// real PostgreSQL, through the real handler, client gate, Keycloak adapter and
// pgstore. Helpers are in me_onboard_integration_test.go.

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.yaml.in/yaml/v3"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const suspendedDetail = "Your organization's access is suspended. Contact your administrator."

func (v *idEnv) setState(t *testing.T, onboard *pgxpool.Pool, tenant uuid.UUID, state string) {
	t.Helper()
	if err := platformtest.SetTenantState(t.Context(), onboard, tenant, state); err != nil {
		t.Fatal(err)
	}
}

// wantSuspended is ADR-016 D5's answer: the code, the exact text, and no
// challenge, since signing in again would not help.
func wantSuspended(t *testing.T, what string, rec *httptest.ResponseRecorder) {
	t.Helper()
	var b problem.Body
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("%s: %v: %s", what, err, rec.Body)
	}
	if rec.Code != http.StatusForbidden || b.Code != problem.TenantSuspended || b.Detail != suspendedDetail {
		t.Fatalf("%s = %d %s, want 403 tenant_suspended with the fixed text", what, rec.Code, rec.Body)
	}
	if h := rec.Header().Get("WWW-Authenticate"); h != "" {
		t.Errorf("%s: WWW-Authenticate = %q, want none", what, h)
	}
}

// CI-4: the same token is 200, 403 tenant_suspended from the request after the
// suspension, and 200 again after the reactivation, for a user, a widget and an
// integration account. Tenant B's same three tokens work throughout.
func TestSuspendedTenantIsRefusedUntilReactivated(t *testing.T) {
	v := newIDEnv(t, nil)
	ctx := t.Context()
	onboardPool := roleLoginPool(t, "nava_onboard", 2)

	// The fixtures write embedding_client directly, which its audit commit
	// check refuses (as in clientgate_integration_test.go).
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := v.e.super.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec(`ALTER TABLE embedding_client DISABLE TRIGGER embedding_client_audit_commit_check`)
	t.Cleanup(func() {
		_, _ = v.e.super.Exec(context.Background(), `ALTER TABLE embedding_client ENABLE TRIGGER embedding_client_audit_commit_check`)
	})
	for client, kind := range map[string]string{"host-app": "browser", "host-backend": "integration"} {
		if err := platformtest.RegisterClient(ctx, v.e.super, client, client, kind, "test"); err != nil {
			t.Fatal(err)
		}
	}
	for _, tn := range []struct {
		etTenant
		tag string
	}{{v.e.a, "a"}, {v.e.b, "b"}} {
		exec(`INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
			VALUES ($1, 'host-app', $2, 'enabled', $3), ($1, 'host-backend', '{}', 'enabled', $3)`, tn.id, []string{gateOrigin}, tn.admin.PrincipalID)
		exec(`INSERT INTO principals (tenant_id, id, keycloak_user_id, kind, enabled, federated_links, synced_at)
			VALUES ($1, $2, $3, 'integration', true, '[]', now())`, tn.id, uuid.New(), tn.tag+"-backend")
	}

	// The handler with the real client gate: newIDEnv's makes every token
	// first-party.
	tel, err := telemetry.New(ctx, config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	store := pgstore.New(v.e.pool)
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, v.realm.Resolver(t, store), store,
		server.WithFirstPartyClients([]string{testFirstParty}), server.WithPool(v.e.pool), server.WithAllocatorPool(etAllocPool(t, v.e.pool)))
	if err != nil {
		t.Fatal(err)
	}

	type caller struct{ name, origin, token string }
	callers := func(tag string) []caller {
		mint := func(sub, azp string) string {
			return v.realm.Mint(t, keycloaktest.Token{Subject: tag + "-" + sub, Orgs: map[string]string{"tenant-" + tag: "org-" + tag}, AuthorizedParty: azp})
		}
		return []caller{
			{"user", "", mint("user", testFirstParty)},
			{"widget", gateOrigin, mint("user", "host-app")},
			{"integration", "", mint("backend", "host-backend")},
		}
	}
	// Minted once: the state decides, not the token.
	ofA, ofB := callers("a"), callers("b")
	send := func(c caller, method, path string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader("{}"))
		req.Header.Set("Authorization", "Bearer "+c.token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", uuid.NewString())
		if c.origin != "" {
			req.Header.Set("Origin", c.origin)
		}
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	wantOK := func(when string, tenant uuid.UUID, cs []caller) {
		t.Helper()
		for _, c := range cs {
			if rec := send(c, http.MethodGet, "/api/v1/me"); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tenant.String()) {
				t.Fatalf("%s: %s = %d %s, want 200 in tenant %s", when, c.name, rec.Code, rec.Body, tenant)
			}
		}
	}

	wantOK("active A", v.e.a.id, ofA)
	wantOK("active B", v.e.b.id, ofB)

	v.setState(t, onboardPool, v.e.a.id, "suspended")
	keys := v.count(t, "SELECT count(*) FROM idempotency_keys")
	for _, c := range ofA {
		for _, op := range gateOps() {
			rec := send(c, op.method, op.path)
			wantSuspended(t, fmt.Sprintf("%s %s %s", c.name, op.method, op.path), rec)
			if c.origin != "" && rec.Header().Get("Access-Control-Allow-Origin") != c.origin {
				t.Errorf("%s %s: 403 without CORS headers, so a browser hides it", op.method, op.path)
			}
		}
	}
	if n := v.count(t, "SELECT count(*) FROM idempotency_keys"); n != keys {
		t.Errorf("refused writes stored %d idempotency keys", n-keys)
	}
	wantOK("B while A is suspended", v.e.b.id, ofB)

	v.setState(t, onboardPool, v.e.a.id, "active")
	wantOK("reactivated A", v.e.a.id, ofA)
	wantOK("B after A's reactivation", v.e.b.id, ofB)
}

// CI-5: a token that fails another check gets the answer it gets while the
// tenant is active, byte for byte but the request id, so nobody but a real
// member learns of the suspension.
func TestSuspensionIsHiddenFromTokensThatFailAnotherCheck(t *testing.T) {
	v := newIDEnv(t, nil)
	onboardPool := roleLoginPool(t, "nava_onboard", 2)
	for _, p := range []struct {
		sub, links string
		enabled    bool
	}{{"a-disabled", "[]", false}, {"a-foreign-link", `[{"identityProvider":"idp-b","userId":"x","userName":"x"}]`, true}} {
		if _, err := v.e.super.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, federated_links, synced_at)
			VALUES ($1, $2, $3, $4, $5::jsonb, now())`, v.e.a.id, uuid.New(), p.sub, p.enabled, p.links); err != nil {
			t.Fatal(err)
		}
	}
	org := map[string]string{"tenant-a": "org-a"}
	tokens := map[string]string{}
	for name, tok := range map[string]keycloaktest.Token{
		"disabled user":               {Subject: "a-disabled", Orgs: org},
		"unsynced user":               {Subject: "a-nobody", Orgs: org},
		"unbound identity provider":   {Subject: "a-user", Orgs: org, IdP: "idp-b"},
		"foreign link":                {Subject: "a-foreign-link", Orgs: org},
		"user of another tenant only": {Subject: "b-user", Orgs: org},
	} {
		tokens[name] = v.realm.Mint(t, tok)
	}
	answers := func() map[string]string {
		out := map[string]string{}
		for name, token := range tokens {
			rec := v.call(t, http.MethodGet, "/api/v1/me", token, "", "")
			wantStatus(t, rec, http.StatusUnauthorized, problem.TenantUnresolved)
			var b problem.Body
			if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
				t.Fatal(err)
			}
			b.Instance = ""
			hdr := rec.Header().Clone()
			hdr.Del("X-Request-Id")
			hdr.Del("Content-Length") // follows the instance
			out[name] = fmt.Sprintf("%d %+v %v", rec.Code, b, hdr)
		}
		return out
	}

	active := answers()
	v.setState(t, onboardPool, v.e.a.id, "suspended")
	suspended := answers()
	for name := range tokens {
		if active[name] != suspended[name] {
			t.Errorf("%s:\nactive    %s\nsuspended %s", name, active[name], suspended[name])
		}
	}
	// Control: the tenant is suspended, and its real member is told so.
	wantSuspended(t, "member", v.call(t, http.MethodGet, "/api/v1/me", v.tenantToken(t, "a-user", "tenant-a", "org-a"), "", ""))
}

// A suspended tenant's token is a tenant token: 403 forbidden on every
// operator route of the contract, as an active tenant's is.
func TestSuspendedTenantTokenIsForbiddenOnEveryOperatorRoute(t *testing.T) {
	v := newIDEnv(t, nil)
	data, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	var spec struct {
		Paths map[string]map[string]yaml.Node `yaml:"paths"`
	}
	if err := yaml.Unmarshal(data, &spec); err != nil {
		t.Fatal(err)
	}
	fill := strings.NewReplacer("{tenant}", v.e.a.id.String(), "{type}", "incident", "{field}", "title")
	token := v.tenantToken(t, "a-admin", "tenant-a", "org-a")
	before := v.footprint(t)
	v.setState(t, roleLoginPool(t, "nava_onboard", 2), v.e.a.id, "suspended")
	n := 0
	for path, item := range spec.Paths {
		if !strings.HasPrefix(path, "/api/v1/operator/") {
			continue
		}
		for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete} {
			if _, ok := item[strings.ToLower(method)]; !ok {
				continue
			}
			n++
			rec := v.call(t, method, fill.Replace(path), token, "k-"+uuid.NewString(), "{}")
			if rec.Code != http.StatusForbidden || problemCode(rec) != problem.Forbidden {
				t.Errorf("%s %s = %d %s, want 403 forbidden", method, path, rec.Code, rec.Body)
			}
		}
	}
	if n < 8 {
		t.Errorf("checked %d operator operations, want at least 8", n)
	}
	sameFootprint(t, before, v.footprint(t))
}

// CI-9: repeating the onboarding request of a suspended tenant is 409
// onboarding_tenant_suspended. Keycloak is not called, the state and version
// stay, no audit entry is written; after reactivation the same request is the
// 200 replay again.
func TestOnboardReplayOfASuspendedTenantIsRefused(t *testing.T) {
	v := newIDEnv(t, nil)
	onboardPool := roleLoginPool(t, "nava_onboard", 2)
	op, key, body := v.operatorToken(t), "onboard-"+uuid.NewString(), onboardJSON("acme-suspended.test")
	post := func() *httptest.ResponseRecorder {
		return v.call(t, http.MethodPost, "/api/v1/operator/tenants", op, key, body)
	}
	if rec := post(); rec.Code != http.StatusCreated {
		t.Fatalf("onboard = %d: %s", rec.Code, rec.Body)
	}
	id := derivedTenantID(key)
	v.setState(t, onboardPool, id, "suspended")

	tenantRow := func() string {
		var s string
		if err := v.e.super.QueryRow(t.Context(), "SELECT t::text || xmin::text FROM tenants t WHERE id = $1", id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	row, rows, all := tenantRow(), v.tenantRows(t, id), v.footprint(t)
	auditEntries := func() int {
		n, err := platformtest.Count(t.Context(), v.e.super)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	entries := auditEntries()
	// Any Keycloak call from here on fails the request with a 500.
	v.dir.forbid()
	for range 2 {
		wantStatus(t, post(), http.StatusConflict, problem.OnboardingTenantSuspended)
	}
	if n := v.dir.forbiddenCalls(); n != 0 {
		t.Errorf("the refused replay called Keycloak %d times", n)
	}
	if got := tenantRow(); got != row {
		t.Errorf("tenants row = %s, want %s (unchanged)", got, row)
	}
	if fmt.Sprint(v.tenantRows(t, id)) != fmt.Sprint(rows) {
		t.Errorf("rows = %v, want %v", v.tenantRows(t, id), rows)
	}
	sameFootprint(t, all, v.footprint(t))
	if n := auditEntries(); n != entries {
		t.Errorf("the refused replay wrote %d platform audit entries", n-entries)
	}

	v.setState(t, onboardPool, id, "active")
	if rec := post(); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), id.String()) {
		t.Errorf("replay after reactivation = %d: %s, want 200", rec.Code, rec.Body)
	}
	if n := v.dir.forbiddenCalls(); n != 0 {
		t.Errorf("the replay after reactivation called Keycloak %d times", n)
	}
}
