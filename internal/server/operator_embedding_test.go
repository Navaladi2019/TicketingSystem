package server_test

import (
	"context"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

type countingHostAdmin struct{ calls atomic.Int32 }

func (c *countingHostAdmin) EnsureHostClient(context.Context, identity.HostClientSpec) error {
	c.calls.Add(1)
	return nil
}

func postEmbeddingClient(t *testing.T, h http.Handler, token, key, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/operator/embedding-clients", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func embeddingBody(mod func(string) string) string {
	return mod(`{"client_id":"host-1","display_name":"Sample host app","kind":"browser","redirect_uris":["https://host.example/cb"],"web_origins":["https://host.example"]}`)
}

func same(s string) string { return s }

// A pool that never connects: the refusals below happen before any query.
func lazyPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	p, err := pgxpool.New(t.Context(), "postgres://nobody@127.0.0.1:1/none?connect_timeout=1")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// refusedNotMalformed are the well-formed values the route refuses with 422
// invalid_embedding_client (a display_name that names a tenant); every other case below is a malformed body, 400.
var refusedNotMalformed = map[string]bool{ //nolint:gochecknoglobals // read-only test table
	"tenant id as name": true, "org alias in name": true,
	"idp alias in name": true, "upper alias in name": true,
}

func TestRegisterEmbeddingClientRefusesBeforeAnyWrite(t *testing.T) {
	ha := &countingHostAdmin{}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha))
	uuid1 := "0a000000-0000-4000-8000-00000000000a"
	for name, body := range map[string]string{
		"no client_id":        `{"display_name":"x","kind":"browser","redirect_uris":["https://h/cb"],"web_origins":[]}`,
		"bad client_id":       embeddingBody(func(s string) string { return strings.Replace(s, `"host-1"`, `"bad id/"`, 1) }),
		"no redirect uris":    embeddingBody(func(s string) string { return strings.Replace(s, `["https://host.example/cb"]`, `[]`, 1) }),
		"relative redirect":   embeddingBody(func(s string) string { return strings.Replace(s, `https://host.example/cb`, `/cb`, 1) }),
		"wildcard redirect":   embeddingBody(func(s string) string { return strings.Replace(s, `https://host.example/cb`, `https://*.example/cb`, 1) }),
		"javascript redirect": embeddingBody(func(s string) string { return strings.Replace(s, `https://host.example/cb`, `javascript:alert(1)`, 1) }),
		"fragment redirect": embeddingBody(func(s string) string {
			return strings.Replace(s, `https://host.example/cb`, `https://host.example/cb#x`, 1)
		}),
		"http redirect": embeddingBody(func(s string) string {
			return strings.Replace(s, `https://host.example/cb`, `http://host.example/cb`, 1)
		}),
		"origin with path": embeddingBody(func(s string) string {
			return strings.Replace(s, `"https://host.example"]`, `"https://host.example/x"]`, 1)
		}),
		"wildcard origin":     embeddingBody(func(s string) string { return strings.Replace(s, `"https://host.example"]`, `"*"]`, 1) }),
		"browser with groups": embeddingBody(func(s string) string { return strings.Replace(s, `"kind"`, `"groups":[],"kind"`, 1) }),
		"unknown kind":        embeddingBody(func(s string) string { return strings.Replace(s, `"browser"`, `"other"`, 1) }),
		"blank display_name":  embeddingBody(func(s string) string { return strings.Replace(s, `Sample host app`, `   `, 1) }),
		"tenant id as name":   embeddingBody(func(s string) string { return strings.Replace(s, `Sample host app`, uuid1, 1) }),
		"org alias in name":   embeddingBody(func(s string) string { return strings.Replace(s, `Sample host app`, `Portal for T-`+uuid1, 1) }),
		"idp alias in name":   embeddingBody(func(s string) string { return strings.Replace(s, `Sample host app`, `idp-`+uuid1+` app`, 1) }),
		"upper alias in name": embeddingBody(func(s string) string {
			return strings.Replace(s, `Sample host app`, `(IDP-`+strings.ToUpper(uuid1)+`)`, 1)
		}),
		"unknown extra member": embeddingBody(func(s string) string { return strings.Replace(s, `"kind"`, `"tenant_id":"`+uuid1+`","kind"`, 1) }),
	} {
		rec := postEmbeddingClient(t, h, "op-token", "k-"+name, body)
		wantCode, wantStatus := "validation_failed", http.StatusBadRequest
		if refusedNotMalformed[name] {
			wantCode, wantStatus = "invalid_embedding_client", http.StatusUnprocessableEntity
		}
		if rec.Code != wantStatus || code(t, rec) != wantCode {
			t.Errorf("%s = %d %s, want %d %s", name, rec.Code, rec.Body, wantStatus, wantCode)
		}
	}
	if n := ha.calls.Load(); n != 0 {
		t.Errorf("the IdP was called %d times for refused bodies, want 0", n)
	}
}

func TestRegisterEmbeddingClientAuth(t *testing.T) {
	ha := &countingHostAdmin{}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha))
	if rec := postEmbeddingClient(t, h, "", "k", embeddingBody(same)); rec.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d, want 401", rec.Code)
	}
	if rec := postEmbeddingClient(t, h, "tenant-token", "k", embeddingBody(same)); rec.Code != http.StatusUnauthorized && rec.Code != http.StatusForbidden {
		t.Errorf("tenant token = %d, want 401 or 403", rec.Code)
	}
	if ha.calls.Load() != 0 {
		t.Error("an unauthenticated request reached the IdP")
	}
}

func TestRegisterEmbeddingClientNotConfiguredIs501(t *testing.T) {
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}))
	if rec := postEmbeddingClient(t, h, "op-token", "k", embeddingBody(same)); rec.Code != http.StatusNotImplemented {
		t.Errorf("= %d %s, want 501", rec.Code, rec.Body)
	}
}

// display_name is readable by every tenant: a neutral label passes the check.
func TestRegisterEmbeddingClientAcceptsNeutralNamesPastValidation(t *testing.T) {
	ha := &countingHostAdmin{}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha))
	for _, name := range []string{"Sample host app", "Support portal (v2)", "host-1234", "t-shirt shop", "idp-tool"} {
		rec := postEmbeddingClient(t, h, "op-token", "k", embeddingBody(func(s string) string { return strings.Replace(s, `Sample host app`, name, 1) }))
		if rec.Code == http.StatusBadRequest {
			t.Errorf("name %q refused: %s", name, rec.Body)
		}
	}
	if ha.calls.Load() == 0 {
		t.Error("valid bodies never reached the IdP step")
	}
}

// PA-8, the part that needs no audit sink (TICK-1267 adds the rest): the
// operator the registration is recorded under is the ResolveOperator subject,
// never a body member. A body that names an operator is refused, so no spoofed
// name can reach the audit actor, and the IdP is never called.
func TestRegisterEmbeddingClientRefusesAnOperatorInTheBody(t *testing.T) {
	ha := &countingHostAdmin{}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha))
	for _, member := range []string{`"operator":"operator:someone-else"`, `"created_by":"someone-else"`, `"actor":"operator:someone-else"`} {
		body := embeddingBody(func(s string) string { return strings.Replace(s, `"kind"`, member+`,"kind"`, 1) })
		rec := postEmbeddingClient(t, h, "op-token", "k-"+member, body)
		if rec.Code != http.StatusBadRequest || code(t, rec) != "validation_failed" {
			t.Errorf("%s = %d %s, want 400 validation_failed", member, rec.Code, rec.Body)
		}
	}
	if ha.calls.Load() != 0 {
		t.Error("a body naming an operator reached the IdP")
	}
}

// A first-party client id (NAVA_FIRST_PARTY_CLIENTS) skips the client gate, so
// it is never registered as a host app, whether or not the realm holds it.
func TestRegisterEmbeddingClientRefusesAFirstPartyClientID(t *testing.T) {
	ha := &countingHostAdmin{}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.WithoutCancel(t.Context())) })
	// NewHandler directly: operatorHandler sets its own first-party list.
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, stubResolver{}, stubPaths{},
		server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha),
		server.WithFirstPartyClients([]string{"nava-web", "nava-test"}))
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"nava-web", "nava-test"} {
		named := func(s string) string { return strings.Replace(s, `"host-1"`, `"`+id+`"`, 1) }
		rec := postEmbeddingClient(t, h, "op-token", "k-"+id, embeddingBody(named))
		if rec.Code != http.StatusConflict || code(t, rec) != "embedding_client_exists" {
			t.Errorf("%s = %d %s, want 409 embedding_client_exists", id, rec.Code, rec.Body)
		}
	}
	if n := ha.calls.Load(); n != 0 {
		t.Errorf("the IdP was called %d times for a first-party id, want 0", n)
	}
}

// CI-N1 (ADR-007-A3 A3-2, TICK-1898): kind integration is refused at /kind
// before any other check of the handler and before the IdP or the database is
// asked, so the answer is the same whatever else the body holds.
func TestRegisterEmbeddingClientRefusesIntegrationFirst(t *testing.T) {
	ha := &countingHostAdmin{}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha),
		server.WithFirstPartyClients([]string{"nava-web"}))
	integration := func(mod func(string) string) string {
		return mod(`{"client_id":"host-1","display_name":"x","kind":"integration","redirect_uris":[],"web_origins":[]}`)
	}
	with := func(old, repl string) string {
		return integration(func(s string) string { return strings.Replace(s, old, repl, 1) })
	}
	const tenant = "0a000000-0000-4000-8000-00000000000a"
	for name, body := range map[string]string{
		"no tenant":             integration(same),
		"complete":              with(`"kind"`, `"tenant_id":"`+tenant+`","groups":["/t/`+tenant+`/admins"],"kind"`),
		"bad redirect":          with(`"redirect_uris":[]`, `"redirect_uris":["javascript:alert(1)"]`),
		"blank name":            with(`"x"`, `"   "`),
		"tenant id as name":     with(`"x"`, `"`+tenant+`"`),
		"the portal's id":       with("host-1", identity.PortalClientID),
		"a first-party id":      with("host-1", "nava-web"),
		"everything of browser": strings.Replace(embeddingBody(same), `"browser"`, `"integration"`, 1),
	} {
		rec := postEmbeddingClient(t, h, "op-token", "k-"+name, body)
		if rec.Code != http.StatusUnprocessableEntity || code(t, rec) != "invalid_embedding_client" ||
			!strings.Contains(rec.Body.String(), `"errors":[{"pointer":"/kind","rule":"not_available"}]`) {
			t.Errorf("%s = %d %s, want 422 with /kind not_available alone", name, rec.Code, rec.Body)
		}
	}
	// What the request checks refuse before the handler stays a 400.
	for name, r := range map[string][2]string{
		"a required member missing": {"k", with(`"display_name":"x",`, "")},
		"a wrong type":              {"k", with(`"client_id":"host-1"`, `"client_id":1`)},
		"an unknown member":         {"k", with(`"kind"`, `"secret":"x","kind"`)},
		"no Idempotency-Key":        {"", integration(same)},
	} {
		if rec := postEmbeddingClient(t, h, "op-token", r[0], r[1]); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d %s, want 400", name, rec.Code, rec.Body)
		}
	}
	if n := ha.calls.Load(); n != 0 {
		t.Errorf("the IdP was called %d times, want 0", n)
	}
}

// kind browser takes neither tenant_id nor groups (deprecated members).
func TestRegisterEmbeddingClientBrowserRefusesTenantAndGroups(t *testing.T) {
	ha := &countingHostAdmin{}
	h := operatorHandler(t, server.WithOperator(stubOperators{}, &stubOnboarder{}), server.WithOperatorEmbeddingClients(lazyPool(t), ha))
	for _, member := range []string{`"tenant_id":"0a000000-0000-4000-8000-00000000000a"`, `"groups":[]`} {
		rec := postEmbeddingClient(t, h, "op-token", "k", embeddingBody(func(s string) string { return strings.Replace(s, `"kind"`, member+`,"kind"`, 1) }))
		if rec.Code != http.StatusBadRequest || code(t, rec) != "validation_failed" ||
			!strings.Contains(rec.Body.String(), `"errors":[{"pointer":"/tenant_id","rule":"integration_only"}]`) {
			t.Errorf("%s = %d %s, want 400 with /tenant_id integration_only", member, rec.Code, rec.Body)
		}
	}
	if n := ha.calls.Load(); n != 0 {
		t.Errorf("the IdP was called %d times, want 0", n)
	}
}
