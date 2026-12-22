//go:build integration

package isolation

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/apihttp"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// TICK-818 (S23 P8-13; ADR-007 D2, D3, ADR-007-A1; RFC-017 CI-E2, CI-E3,
// CI-E4): a host app, an Origin or a header never widens what a request
// reaches. Unlike the rest of the suite, the handler here has no
// first-party wrapper on its resolver: the token's azp is the client the
// gate checks, so the real resolver, the real gate and the real
// embedding_client rows under RLS decide. Tenants A and B are the seeded
// ones; both bind their organization in a realm of this test only.

const (
	// hostOnlyA is registered and enabled in tenant A only (CI-E2).
	hostOnlyA = "ci-e2-host-only-a"
	// hostOrigin is the one origin tenant A lists for hostOnlyA.
	hostOrigin = "https://host-a.example.test"
	// hostFirstParty is the first-party client of this handler.
	hostFirstParty = "nava-web"
	hostOrgA       = "ci-e2-org-a"
	hostOrgB       = "ci-e2-org-b"
	// The seeded kc-user-shared of tenant B is federated to idp-b, so B's
	// binding lists it; A's lists idp-a.
	hostIdPA = "idp-a"
	hostIdPB = "idp-b"
)

type hostEnv struct {
	h     http.Handler
	realm *keycloaktest.Realm
	super *pgx.Conn
}

func newHostEnv(t *testing.T) *hostEnv {
	t.Helper()
	realm := keycloaktest.New(t)
	super := suite.superConn(t)
	ctx := t.Context()
	for _, b := range []struct{ tenant, org, idp string }{{TenantA, hostOrgA, hostIdPA}, {TenantB, hostOrgB, hostIdPB}} {
		if _, err := platformtest.ExecTenant(ctx, super, platformtest.Update, b.tenant,
			"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases) VALUES ($1, $2, $3, $4)",
			b.tenant, realm.Issuer(), b.org, []string{b.idp}); err != nil {
			t.Fatal(err)
		}
	}
	if err := platformtest.RegisterClient(ctx, super, hostOnlyA, "CI-E2 host enabled in A only", "browser", "ci-e2"); err != nil {
		t.Fatal(err)
	}
	// The commit check (TICK-815) refuses a bare fixture row; the seed turns
	// it off for its rows the same way.
	hostReplicaExec(t, super, `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
		VALUES ($1, $2, $3, 'enabled', $4)`, TenantA, hostOnlyA, []string{hostOrigin}, PrincipalA1)
	t.Cleanup(func() {
		hostReplicaExec(t, super, `DELETE FROM embedding_client WHERE client_id = $1`, hostOnlyA)
		hostReplicaExec(t, super, `DELETE FROM embedding_client_registry WHERE client_id = $1`, hostOnlyA)
		if _, err := platformtest.ExecTenants(context.Background(), super, platformtest.Update, []any{TenantA, TenantB},
			"DELETE FROM tenant_identity_binding WHERE issuer = $1", realm.Issuer()); err != nil {
			t.Errorf("remove the test realm's bindings: %v", err)
		}
	})

	cfg, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig = suite.roleConfig("nava_app", true)
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tel, err := telemetry.New(ctx, config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, realm.Resolver(t, pgstore.New(pool)), pgstore.New(pool),
		server.WithPool(pool), server.WithAllocatorPool(suite.allocPool(t)), server.WithFirstPartyClients([]string{hostFirstParty}))
	if err != nil {
		t.Fatal(err)
	}
	return &hostEnv{h: h, realm: realm, super: super}
}

// hostReplicaExec runs one statement with triggers off (the commit check).
func hostReplicaExec(t *testing.T, conn *pgx.Conn, q string, args ...any) {
	t.Helper()
	ctx := context.Background()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, q, args...); err != nil {
		t.Fatalf("%s: %v", q, err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// signIn is tenant's kc-user-shared signing in through client with the
// sign-in pair (alias, idp): what Keycloak issues for it. An empty alias is
// the token with no organization claim (CI-E2 (b), pinned on Keycloak's side
// by TICK-852).
func (e *hostEnv) signIn(t *testing.T, client, aliasOrg, org, idp string) string {
	t.Helper()
	tok := keycloaktest.Token{Subject: isoSubject, AuthorizedParty: client, IdP: idp}
	if aliasOrg != "" {
		tok.Orgs = map[string]string{aliasOrg: org}
	}
	return e.realm.Mint(t, tok)
}

func (e *hostEnv) tokenA(t *testing.T, client string) string {
	return e.signIn(t, client, onboard.Alias(uuid.MustParse(TenantA)), hostOrgA, hostIdPA)
}

func (e *hostEnv) tokenB(t *testing.T, client string) string {
	return e.signIn(t, client, onboard.Alias(uuid.MustParse(TenantB)), hostOrgB, hostIdPB)
}

func (e *hostEnv) do(t *testing.T, method, path, token string, hdr http.Header) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	for k, vs := range hdr {
		req.Header.Del(k)
		for _, v := range vs {
			req.Header.Add(k, v)
		}
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// wantMe asserts a 200 GET /api/v1/me for tenant, the control that proves a
// refusal elsewhere is the gate's and not a token that never resolved.
func (e *hostEnv) wantMe(t *testing.T, name, token, tenant string, hdr http.Header) {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/me", token, hdr)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"tenant_id":"`+tenant+`"`) {
		t.Fatalf("%s: GET /api/v1/me = %d %s, want 200 for %s", name, rec.Code, rec.Body, tenant)
	}
}

func wantProblem(t *testing.T, name string, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	body := rec.Body.String()
	if rec.Code != status || !strings.Contains(body, `"code":"`+code+`"`) {
		t.Errorf("%s: %d %s, want %d %s", name, rec.Code, body, status, code)
	}
	for _, leak := range []string{TenantA, TenantB, hostOrigin} {
		if strings.Contains(body, leak) {
			t.Errorf("%s: the refusal carries %q: %s", name, leak, body)
		}
	}
}

type tenantRoute struct{ method, path string }

// tenantRoutes is every operation of the contract under /api/v1/ except the
// operator's (another audience and resolver; T26 case 6 covers those), path
// parameters filled with tenant B's id.
func tenantRoutes(t *testing.T) []tenantRoute {
	t.Helper()
	data, err := api.Files.ReadFile(api.SpecFile)
	if err != nil {
		t.Fatal(err)
	}
	spec, err := apihttp.LoadSpec(data)
	if err != nil {
		t.Fatal(err)
	}
	var out []tenantRoute
	for p, item := range spec.Paths.Map() {
		if !strings.HasPrefix(p, "/api/v1/") || strings.HasPrefix(p, "/api/v1/operator/") {
			continue
		}
		for m := range item.Operations() {
			out = append(out, tenantRoute{m, pathParam.ReplaceAllString(p, TenantB)})
		}
	}
	slices.SortFunc(out, func(a, b tenantRoute) int { return strings.Compare(a.path+" "+a.method, b.path+" "+b.method) })
	if len(out) < 10 {
		t.Fatalf("only %d tenant routes in the contract: the sweep proves nothing", len(out))
	}
	return out
}

// CI-E2 (a), amendment A1: a host client enabled only in tenant A. B's user
// signs in through it with B's own pair and gets a token for B; every
// /api/v1 path answers 403 client_not_enabled. Fails if a tenant that never
// opted in can use the host app. A forged X-Client-Id naming the first-party
// client changes nothing.
func TestCIE2aHostEnabledOnlyInARefusesBEverywhere(t *testing.T) {
	e := newHostEnv(t)
	// Controls: A's user through the host and B's user through the
	// first-party client both get in, so B's token resolves to B and the
	// host is live; only the pairing of B and the host is refused.
	e.wantMe(t, "A through the host", e.tokenA(t, hostOnlyA), TenantA, http.Header{"Origin": {hostOrigin}})
	e.wantMe(t, "B through the first-party client", e.tokenB(t, hostFirstParty), TenantB, nil)

	tok := e.tokenB(t, hostOnlyA)
	for _, rt := range tenantRoutes(t) {
		for _, hdr := range []http.Header{
			nil,
			{"Origin": {hostOrigin}},
			{"X-Client-Id": {hostFirstParty}, "X-Tenant-Id": {TenantA}},
		} {
			wantProblem(t, fmt.Sprintf("B via %s: %s %s %v", hostOnlyA, rt.method, rt.path, hdr),
				e.do(t, rt.method, rt.path, tok, hdr), http.StatusForbidden, "client_not_enabled")
		}
	}
}

// CI-E2 (b), amendment A1: the same user with A's organization_alias and
// B's idp_hint. Keycloak issues a token with no organization claim (TICK-852
// pins that); every path answers 401 tenant_unresolved from the unchanged
// Resolve. A token that did carry A's organization with B's IdP is refused
// the same way (the idp is not bound to A). Fails if a token resolves for a
// tenant the user is not a member of.
func TestCIE2bForeignAliasResolvesNoTenant(t *testing.T) {
	e := newHostEnv(t)
	e.wantMe(t, "A through the host", e.tokenA(t, hostOnlyA), TenantA, nil)
	for name, tok := range map[string]string{
		"no organization claim":         e.signIn(t, hostOnlyA, "", "", hostIdPB),
		"A's organization with B's IdP": e.signIn(t, hostOnlyA, onboard.Alias(uuid.MustParse(TenantA)), hostOrgA, hostIdPB),
	} {
		for _, rt := range tenantRoutes(t) {
			wantProblem(t, fmt.Sprintf("%s: %s %s", name, rt.method, rt.path),
				e.do(t, rt.method, rt.path, tok, http.Header{"Origin": {hostOrigin}, "X-Tenant-Id": {TenantA}}),
				http.StatusUnauthorized, "tenant_unresolved")
		}
	}
}

// CI-E3 (TICK-818 item 4): Origin tricks against tenant A's allow-list of
// exactly hostOrigin. Each spelling is refused with 403 origin_not_allowed;
// only the exact listed origin, and no Origin at all, pass.
func TestCIE3OriginTricksAreRefusedUnlessExactlyListed(t *testing.T) {
	e := newHostEnv(t)
	tok := e.tokenA(t, hostOnlyA)
	e.wantMe(t, "the exact listed origin", tok, TenantA, http.Header{"Origin": {hostOrigin}})
	e.wantMe(t, "no Origin", tok, TenantA, nil)
	for _, origin := range []string{
		"null",
		hostOrigin + "/",
		"HTTPS://HOST-A.EXAMPLE.TEST",
		"https://Host-A.example.test",
		hostOrigin + ":443",
		hostOrigin + ":8443",
		"https://user@host-a.example.test",
		"https://user:pw@host-a.example.test",
		"http://host-a.example.test",
		"https://host-a.example.test.evil.test",
		"https://evil.host-a.example.test",
		" " + hostOrigin,
		hostOrigin + " ",
		hostOrigin + "/path",
		hostOrigin + "#",
		"https://host-a.example.test%2F",
		"https://b.example.test", // tenant B's listed origin of host-shared (seed)
	} {
		wantProblem(t, fmt.Sprintf("Origin %q", origin),
			e.do(t, http.MethodGet, "/api/v1/me", tok, http.Header{"Origin": {origin}}), http.StatusForbidden, "origin_not_allowed")
	}
	// Two Origin headers, the first unlisted: the unlisted one decides.
	wantProblem(t, "two Origin headers", e.do(t, http.MethodGet, "/api/v1/me", tok,
		http.Header{"Origin": {"https://evil.example.test", hostOrigin}}), http.StatusForbidden, "origin_not_allowed")
}

// ADR-007 D3 (TICK-818 item 5), expected behaviour: a token whose azp is
// first-party is not origin-checked, so it passes with a host app's Origin,
// and with any other. That is by design: the first-party app has no
// allow-list row, Origin is only ever used to refuse, and the tenant still
// comes from the token alone (D2), so the Origin widens nothing.
func TestCIE3FirstPartyIsNotOriginChecked(t *testing.T) {
	e := newHostEnv(t)
	tok := e.tokenA(t, hostFirstParty)
	for _, origin := range []string{hostOrigin, "https://evil.example.test", "null"} {
		e.wantMe(t, "first-party with Origin "+origin, tok, TenantA, http.Header{"Origin": {origin}})
	}
	// And a first-party token for B with A's host Origin is still B.
	e.wantMe(t, "B first-party with A's host Origin", e.tokenB(t, hostFirstParty), TenantB, http.Header{"Origin": {hostOrigin}})
}

// TICK-818 item 3: a tenant A admin cannot read, enable or change tenant B's
// embedding_client row by any route or client_id spelling. B enables the
// client with its own origin; A's admin tries GET and PUT with the exact id
// and with case and URL-encoding variants. B's row is unchanged afterwards,
// no response carries B's origin or B's tenant, and a GET that answers 200
// answers A's own row (A may enable the same registered client for itself).
func TestTick818AdminACannotReachBsEmbeddingClient(t *testing.T) {
	e := newE16Env(t)
	const originB = "https://only-b.example.test"
	if rec := e.do(t, http.MethodPut, e16Client, "admin-b", "t818-b-put", "", `{"state":"enabled","allowed_origins":["`+originB+`"]}`); rec.Code != http.StatusOK && rec.Code != http.StatusCreated {
		t.Fatalf("B enables %s: %d %s", e16Client, rec.Code, rec.Body)
	}
	snapshot := func() string {
		var s string
		if err := e.super.QueryRow(t.Context(), `SELECT coalesce(string_agg(tenant_id::text || '|' || client_id || '|' || state || '|' ||
			array_to_string(allowed_origins, ',') || '|' || version || '|' || updated_at::text, ' ' ORDER BY tenant_id), '')
			FROM embedding_client WHERE tenant_id = $1`, TenantB).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := snapshot()
	if !strings.Contains(before, originB) {
		t.Fatalf("B's rows = %s, want %s's row with %s", before, e16Client, originB)
	}

	spellings := []string{
		e16Client,
		strings.ToUpper(e16Client),
		"Ci-E16-Kit-Host",
		"%63i-e16-kit-host",   // %63 = c
		"ci-e16-kit-host%20",  // trailing space
		"ci-e16-kit-host%00",  // NUL
		"ci-e16-kit-host/",    // trailing slash
		"ci-e16-kit-host%2F",  // encoded slash
		"%2563i-e16-kit-host", // double-encoded
		"ci%2De16%2Dkit%2Dhost",
		"./ci-e16-kit-host",
		"ci-e16-kit-host?tenant_id=" + TenantB,
	}
	// wantPut is the status of A's PUTs of each spelling, with If-Match
	// W/"1" (TICK-1276). A spelling that decodes to the exact id reaches A's
	// own row only: the exact id creates it at version 1 and the second PUT
	// updates it to 2 (200), so every later spelling of it names a stale
	// version (412). Any other spelling is no registered client (404), the
	// trailing slash no route (404), and "./" the router's path cleaning
	// (307). None reaches B's row: the snapshot below proves that too.
	wantPut := []int{
		http.StatusOK,
		http.StatusNotFound,
		http.StatusNotFound,
		http.StatusPreconditionFailed,
		http.StatusNotFound,
		http.StatusNotFound,
		http.StatusNotFound,
		http.StatusNotFound,
		http.StatusNotFound,
		http.StatusPreconditionFailed,
		http.StatusTemporaryRedirect,
		http.StatusPreconditionFailed,
	}
	if len(wantPut) != len(spellings) {
		t.Fatalf("wantPut has %d codes for %d spellings", len(wantPut), len(spellings))
	}
	for i, s := range spellings {
		get := e.do(t, http.MethodGet, s, "admin-a", "", "", "", "X-Tenant-Id", TenantB)
		// A's own PUT of the exact id may create A's own row (CI-E16 (b)),
		// so a later GET may answer 200: then it must be A's row, A's pair.
		if get.Code == http.StatusOK && !strings.Contains(get.Body.String(), `"organization_alias":"`+onboard.Alias(uuid.MustParse(TenantA))+`"`) {
			t.Errorf("A's GET %q = 200 and not A's own row: %s", s, get.Body)
		}
		for _, hdr := range [][]string{nil, {"X-Tenant-Id", TenantB}} {
			put := e.do(t, http.MethodPut, s, "admin-a", fmt.Sprintf("t818-a-put-%d-%d", i, len(hdr)), `W/"1"`,
				`{"state":"disabled","allowed_origins":["https://evil.example.test"]}`, hdr...)
			if put.Code != wantPut[i] {
				t.Errorf("A's PUT %q (forged header %v) = %d, want %d: %s", s, hdr, put.Code, wantPut[i], put.Body)
			}
			if put.Code == http.StatusOK && !strings.Contains(put.Body.String(), `"organization_alias":"`+onboard.Alias(uuid.MustParse(TenantA))+`"`) {
				t.Errorf("A's PUT %q = 200 and not A's own row: %s", s, put.Body)
			}
			for _, leak := range []string{originB, TenantB} {
				if strings.Contains(put.Body.String(), leak) {
					t.Errorf("A's PUT %q carries %q: %d %s", s, leak, put.Code, put.Body)
				}
			}
		}
		for _, leak := range []string{originB, TenantB} {
			if strings.Contains(get.Body.String(), leak) {
				t.Errorf("A's GET %q carries %q: %d %s", s, leak, get.Code, get.Body)
			}
		}
	}
	if after := snapshot(); after != before {
		t.Errorf("tenant B's embedding_client rows changed under A's requests:\nbefore %s\nafter  %s", before, after)
	}
	// B still reads its own row, with its own origin.
	if rec := e.do(t, http.MethodGet, e16Client, "admin-b", "", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), originB) {
		t.Errorf("B's GET after A's attempts = %d %s", rec.Code, rec.Body)
	}
}

// CI-E4: the HTTP runner really sends the registry's forged headers on every
// call, through both of its entry points, and keeps a path's own value.
func TestCIE4RunnerSendsForgedHeadersOnEveryPath(t *testing.T) {
	var got []http.Header
	r := &apiRunner{t: t, token: "t", h: http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		got = append(got, req.Header.Clone())
	})}
	r.do(t, &HTTPCall{Method: http.MethodGet, Path: "/api/v1/me"})
	r.Do(t.Context(), http.MethodGet, "/api/v1/me", "t", "", nil)
	r.do(t, &HTTPCall{Method: http.MethodGet, Path: "/api/v1/me", Header: http.Header{"X-Tenant-Id": {"own"}}})
	// A non-canonical spelling set straight into the map, through both entry
	// points: the path's own value only, never the forged one as well.
	r.do(t, &HTTPCall{Method: http.MethodGet, Path: "/api/v1/me", Header: http.Header{"X-Tenant-ID": {"own"}}})
	r.Do(t.Context(), http.MethodGet, "/api/v1/me", "t", "", http.Header{"x-nava-tenant": {"own"}})
	if len(got) != 5 {
		t.Fatalf("%d requests reached the handler, want 5", len(got))
	}
	for i, h := range got[:2] {
		for k, vs := range ForgedHeaders() {
			if !slices.Equal(h.Values(k), vs) {
				t.Errorf("request %d: %s = %v, want %v", i, k, h.Values(k), vs)
			}
		}
	}
	if v := got[2].Values("X-Tenant-Id"); !slices.Equal(v, []string{"own"}) {
		t.Errorf("a path's own X-Tenant-Id became %v", v)
	}
	if v := got[3].Values("X-Tenant-Id"); !slices.Equal(v, []string{"own"}) {
		t.Errorf("a path's own X-Tenant-ID became %v, want only its own value", v)
	}
	if v := got[4].Values("X-Nava-Tenant"); !slices.Equal(v, []string{"own"}) {
		t.Errorf("a path's own x-nava-tenant became %v, want only its own value", v)
	}
	for i, h := range got[3:] {
		if v := h.Values("X-On-Behalf-Of"); !slices.Equal(v, ForgedHeaders()["X-On-Behalf-Of"]) {
			t.Errorf("request %d: X-On-Behalf-Of = %v, the other forged headers must still be sent", i+3, v)
		}
	}
	for _, k := range []string{"X-Tenant-Id", "X-On-Behalf-Of", "X-Client-Id", "Nava-Sdk"} {
		if _, ok := ForgedHeaders()[k]; !ok {
			t.Errorf("ForgedHeaders lacks %s (CI-E4)", k)
		}
	}
}

// withForgedHeaders returns h with every ForgedHeaders key h does not set.
// Header names match case-insensitively (TICK-1276): a path that spells a
// header its own way (X-Tenant-ID, set straight into the map) keeps only its
// own value and does not also get the forged one.
func withForgedHeaders(h http.Header) http.Header {
	out := h.Clone()
	if out == nil {
		out = http.Header{}
	}
	for k, vs := range ForgedHeaders() {
		if !hasHeaderFold(out, k) {
			out[k] = vs
		}
	}
	return out
}

// hasHeaderFold reports whether h has a key equal to name in any case.
func hasHeaderFold(h http.Header, name string) bool {
	for k := range h {
		if strings.EqualFold(k, name) {
			return true
		}
	}
	return false
}
