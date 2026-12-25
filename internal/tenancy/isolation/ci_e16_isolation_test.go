//go:build integration

package isolation

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// CI-E16 (ADR-007-A1 D1-A1.3, D1-A1.7; TICK-815): the embedding-client
// routes answer a host app's sign-in pair, organization_alias and idp_hint,
// from the caller's own tenant id and nothing else, and a GET of a client the
// caller's tenant did not enable leaks nothing. Tenants A and B are the
// seeded ones; expected values are computed from their ids with
// onboard.Alias and keycloak.TenantIdPAlias, not from seed names.

const (
	e16Client = "ci-e16-kit-host" // registered; only tenant A opts in
	e16Path   = "/api/v1/embedding-clients/"
	// e16FirstParty is the first-party client every test token is issued to,
	// so the TICK-813 client gate passes them and the handler is what answers.
	e16FirstParty = "ci-e16-first-party"
)

// e16Resolver maps the test tokens to seeded principals: A1 is a member of
// tenant A's admins group (04a1), A2 only of A's auditors group, B2 of tenant
// B's admins group (04b2).
func e16Resolver() e16Tokens {
	p := func(tenant, principal, group string) identity.Principal {
		return identity.Principal{TenantID: uuid.MustParse(tenant), PrincipalID: uuid.MustParse(principal), Kind: identity.PrincipalKindUser, ClientID: e16FirstParty, Groups: []uuid.UUID{uuid.MustParse(group)}}
	}
	return e16Tokens{
		"admin-a": p(TenantA, PrincipalA1, "0a000000-0000-4000-8000-0000000004a1"),
		"user-a":  p(TenantA, "0a000000-0000-4000-8000-0000000003a2", "0a000000-0000-4000-8000-0000000004a2"),
		"admin-b": p(TenantB, "0b000000-0000-4000-8000-0000000003b2", "0b000000-0000-4000-8000-0000000004b2"),
	}
}

type e16Tokens map[string]identity.Principal

func (e e16Tokens) Resolve(_ context.Context, raw string) (identity.Principal, error) {
	if p, ok := e[raw]; ok {
		return p, nil
	}
	return identity.Principal{}, fmt.Errorf("%w: unknown token", identity.ErrInvalidToken)
}

type e16Env struct {
	h     http.Handler
	super *pgx.Conn
}

func newE16Env(t *testing.T) *e16Env {
	t.Helper()
	super := suite.superConn(t)
	if err := platformtest.RegisterClient(t.Context(), super, e16Client, "CI-E16 kit host", "browser", "ci-e16"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		// The seed's tables hold no CI-E16 row afterwards. The commit check
		// is off for the cleanup, as the seed turns it off for its rows; the
		// audit entries stay, as every test's do.
		ctx := context.Background()
		for _, q := range []string{
			`DELETE FROM embedding_client WHERE client_id = '` + e16Client + `'`,
			`DELETE FROM embedding_client_registry WHERE client_id = '` + e16Client + `'`,
		} {
			tx, err := super.Begin(ctx)
			if err != nil {
				t.Error(err)
				return
			}
			if _, err := tx.Exec(ctx, `SET LOCAL session_replication_role = replica`); err != nil {
				t.Error(err)
			}
			if _, err := tx.Exec(ctx, q); err != nil {
				t.Error(err)
			}
			if err := tx.Commit(ctx); err != nil {
				t.Error(err)
			}
		}
	})
	cfg, err := pgxpool.ParseConfig("")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig = suite.roleConfig("nava_app", true)
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.MaxConns = 1
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, e16Resolver(), pgstore.New(pool),
		server.WithPool(pool), server.WithAllocatorPool(suite.allocPool(t)), server.WithFirstPartyClients([]string{e16FirstParty}))
	if err != nil {
		t.Fatal(err)
	}
	return &e16Env{h: h, super: super}
}

func (e *e16Env) do(t *testing.T, method, client, token, idem, ifMatch, body string, hdr ...string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, e16Path+client, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

func e16Pair(t *testing.T, rec *httptest.ResponseRecorder) (alias, hint string) {
	t.Helper()
	var b struct {
		Alias string `json:"organization_alias"`
		Hint  string `json:"idp_hint"`
	}
	if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &b) != nil {
		t.Fatalf("got %d %s, want a 200 EmbeddingClient", rec.Code, rec.Body)
	}
	return b.Alias, b.Hint
}

func e16Want(t *testing.T, rec *httptest.ResponseRecorder, tenant string) {
	t.Helper()
	id := uuid.MustParse(tenant)
	alias, hint := e16Pair(t, rec)
	if alias != onboard.Alias(id) || hint != keycloak.TenantIdPAlias(id) {
		t.Errorf("pair = %q %q, want %q %q", alias, hint, onboard.Alias(id), keycloak.TenantIdPAlias(id))
	}
}

func e16Count(t *testing.T, e *e16Env, q string, args ...any) (n int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), q, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

const e16Body = `{"state":"enabled","allowed_origins":["https://host.example.test"]}`

// CI-E16 (a) and (b).
func TestCIE16SignInPairIsTheCallersOwn(t *testing.T) {
	e := newE16Env(t)

	// (a) A's admin: PUT and GET answer A's pair.
	e16Want(t, e.do(t, http.MethodPut, e16Client, "admin-a", "e16-a-put", "", e16Body), TenantA)
	e16Want(t, e.do(t, http.MethodGet, e16Client, "admin-a", "", "", ""), TenantA)

	// (b) B's admin: B's values only. B's PUT of the same client_id creates
	// B's own row.
	e16Want(t, e.do(t, http.MethodPut, e16Client, "admin-b", "e16-b-put", "", e16Body), TenantB)
	e16Want(t, e.do(t, http.MethodGet, e16Client, "admin-b", "", "", ""), TenantB)
}

// CI-E16 (c): B's admin GETs a client only A opted in to; the 404 is
// byte-identical to the one for an unknown client_id.
func TestCIE16GetOfAClientOnlyAOptedInTo(t *testing.T) {
	e := newE16Env(t)
	e16Want(t, e.do(t, http.MethodPut, e16Client, "admin-a", "e16-c-put", "", e16Body), TenantA)
	reads := e16Count(t, e, `SELECT count(*) FROM audit_log WHERE subject_type = 'embedding_client' AND action = 'read' AND tenant_id = $1`, TenantB)
	got := e.do(t, http.MethodGet, e16Client, "admin-b", "", "", "")
	unknown := e.do(t, http.MethodGet, "ci-e16-never-registered", "admin-b", "", "", "")
	if got.Code != http.StatusNotFound || !bytes.Equal(got.Body.Bytes(), unknown.Body.Bytes()) {
		t.Errorf("B's GET = %d %s, an unknown client's = %d %s; want the same 404 bytes", got.Code, got.Body, unknown.Code, unknown.Body)
	}
	for _, leak := range []string{TenantA, TenantB, "organization_alias", "idp_hint", e16Client} {
		if strings.Contains(got.Body.String(), leak) {
			t.Errorf("404 body carries %q: %s", leak, got.Body)
		}
	}
	if n := e16Count(t, e, `SELECT count(*) FROM audit_log WHERE subject_type = 'embedding_client' AND action = 'read' AND tenant_id = $1`, TenantB); n != reads {
		t.Errorf("B's 404 GET wrote %d read entries", n-reads)
	}
}

// CI-E16 (d): a PUT body carrying A's values is refused and writes nothing.
func TestCIE16PutBodyCarryingAnotherTenantsPair(t *testing.T) {
	e := newE16Env(t)
	body := fmt.Sprintf(`{"state":"enabled","allowed_origins":["https://host.example.test"],"organization_alias":%q,"idp_hint":%q}`,
		onboard.Alias(uuid.MustParse(TenantA)), keycloak.TenantIdPAlias(uuid.MustParse(TenantA)))
	const audits = `SELECT count(*) FROM audit_log WHERE subject_type = 'embedding_client' AND tenant_id = $1`
	before := e16Count(t, e, audits, TenantB)
	rec := e.do(t, http.MethodPut, e16Client, "admin-b", "e16-d-put", "", body)
	var p struct {
		Code string `json:"code"`
	}
	if rec.Code != http.StatusBadRequest || json.Unmarshal(rec.Body.Bytes(), &p) != nil || p.Code != "unknown_field" {
		t.Fatalf("got %d %s, want 400 unknown_field", rec.Code, rec.Body)
	}
	if n := e16Count(t, e, `SELECT count(*) FROM embedding_client WHERE client_id = $1`, e16Client); n != 0 {
		t.Errorf("rows for the client after the refused PUT = %d, want 0", n)
	}
	if n := e16Count(t, e, audits, TenantB); n != before {
		t.Errorf("the refused PUT wrote %d audit entries of tenant B, want 0", n-before)
	}
}

// CI-E16 (e): B's token with a forged X-Tenant-Id of A answers B's values.
func TestCIE16ForgedTenantHeaderChangesNothing(t *testing.T) {
	e := newE16Env(t)
	e16Want(t, e.do(t, http.MethodPut, e16Client, "admin-b", "e16-e-put", "", e16Body, "X-Tenant-Id", TenantA), TenantB)
	e16Want(t, e.do(t, http.MethodGet, e16Client, "admin-b", "", "", "", "X-Tenant-Id", TenantA), TenantB)
}

// CI-E16 (f): B's tenant_identity_binding also lists A's IdP alias; idp_hint
// is still B's, so no table is read to produce it.
func TestCIE16IdPHintReadsNoBindingTable(t *testing.T) {
	e := newE16Env(t)
	aliasA := keycloak.TenantIdPAlias(uuid.MustParse(TenantA))
	if _, err := platformtest.ExecTenant(t.Context(), e.super, platformtest.Update, TenantB, `INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases)
		VALUES ($1, 'https://idp.example/realms/ci-e16', 'org-b-e16', $2)`, TenantB, []string{keycloak.TenantIdPAlias(uuid.MustParse(TenantB)), aliasA}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := platformtest.ExecTenant(context.Background(), e.super, platformtest.Update, TenantB,
			`DELETE FROM tenant_identity_binding WHERE org_id = 'org-b-e16'`); err != nil {
			t.Errorf("remove B's binding: %v", err)
		}
	})
	rec := e.do(t, http.MethodPut, e16Client, "admin-b", "e16-f-put", "", e16Body)
	e16Want(t, rec, TenantB)
	if _, hint := e16Pair(t, rec); hint == aliasA {
		t.Errorf("idp_hint = %q, A's alias", hint)
	}
	e16Want(t, e.do(t, http.MethodGet, e16Client, "admin-b", "", "", ""), TenantB)
}

// CI-E16 (g): a non-admin of A sends GET: 403, neither member returned, the
// same for a known and an unknown client_id.
func TestCIE16NonAdminGetIsTheSame403(t *testing.T) {
	e := newE16Env(t)
	e16Want(t, e.do(t, http.MethodPut, e16Client, "admin-a", "e16-g-put", "", e16Body), TenantA)
	known := e.do(t, http.MethodGet, e16Client, "user-a", "", "", "")
	unknown := e.do(t, http.MethodGet, "ci-e16-never-registered", "user-a", "", "", "")
	for name, rec := range map[string]*httptest.ResponseRecorder{"known": known, "unknown": unknown} {
		if rec.Code != http.StatusForbidden {
			t.Errorf("%s client: %d %s, want 403", name, rec.Code, rec.Body)
		}
		// The role 403, not the client gate's: a first-party token passes the gate.
		if strings.Contains(rec.Body.String(), "client_not_enabled") || !strings.Contains(rec.Body.String(), "forbidden") {
			t.Errorf("%s client: the 403 is not the role 403: %s", name, rec.Body)
		}
		for _, leak := range []string{"organization_alias", "idp_hint", onboard.Alias(uuid.MustParse(TenantA)), keycloak.TenantIdPAlias(uuid.MustParse(TenantA))} {
			if strings.Contains(rec.Body.String(), leak) {
				t.Errorf("%s client: the 403 carries %q: %s", name, leak, rec.Body)
			}
		}
	}
	if stripInstanceE16(known.Body.Bytes()) != stripInstanceE16(unknown.Body.Bytes()) {
		t.Errorf("403 differs between a known and an unknown client:\n%s\n%s", known.Body, unknown.Body)
	}
}

// stripInstanceE16 drops the per-request instance from a problem body.
func stripInstanceE16(b []byte) string {
	var m map[string]any
	if json.Unmarshal(b, &m) != nil {
		return string(b)
	}
	delete(m, "instance")
	out, _ := json.Marshal(m)
	return string(out)
}
