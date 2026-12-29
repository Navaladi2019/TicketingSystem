//go:build integration

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// TICK-1898 (ADR-007-A3): no operator creates a program's sign-in, and the
// accounts registered earlier are retired and read nothing.

func integrationBody(clientID string, tenant uuid.UUID, groups ...string) string {
	return `{"client_id":"` + clientID + `","display_name":"Sample backend","kind":"integration","tenant_id":"` + tenant.String() +
		`","groups":["` + strings.Join(groups, `","`) + `"],"redirect_uris":[],"web_origins":[]}`
}

// registerRetired writes the registry row of an account the migration retired.
func registerRetired(t *testing.T, db platformtest.Beginner, clientID string) {
	t.Helper()
	if _, err := platformtest.Exec(t.Context(), db, subjects.PlatformEmbeddingClientRegistry, clientID, platformtest.Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by) VALUES ($1, 'Old backend', 'integration', 'retired', 'op')`,
		clientID); err != nil {
		t.Fatal(err)
	}
}

// covers: registerEmbeddingClient 422
// CI-N1: complete, without tenant_id, with a group of another tenant, and
// repeated with the same key: 422 at /kind, and nothing is written anywhere.
func TestRegisterIntegrationClientIsRefusedAndWritesNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a, b := v.operatorToken(t), v.e.a, v.e.b
	entries := v.platformLogSize(t)
	admins := func(tn etTenant) string { return "/t/" + tn.id.String() + "/admins" }
	for _, c := range []struct{ name, key, body string }{
		{"complete", "k1", integrationBody("host-int", a.id, admins(a))},
		{"repeated", "k1", integrationBody("host-int", a.id, admins(a))},
		{"same key, another body", "k1", integrationBody("host-int-2", b.id, admins(b))},
		{"without tenant_id", "k2", `{"client_id":"host-int","display_name":"x","kind":"integration","redirect_uris":[],"web_origins":[]}`},
		{"a group of another tenant", "k3", integrationBody("host-int", a.id, admins(b))},
		{"an unknown tenant", "k4", integrationBody("host-int", uuid.New(), admins(a))},
	} {
		rec := v.call(t, http.MethodPost, embeddingClientsPath, op, c.key, c.body)
		wantStatus(t, rec, http.StatusUnprocessableEntity, problem.InvalidEmbeddingClient)
		if !strings.Contains(rec.Body.String(), `"errors":[{"pointer":"/kind","rule":"not_available"}]`) {
			t.Errorf("%s: %s, want the one entry /kind not_available", c.name, rec.Body)
		}
	}
	if clients, creates := v.hosts.snapshot(); clients != 0 || creates != 0 {
		t.Errorf("IdP clients = %d, creates = %d, want 0", clients, creates)
	}
	if n := v.count(t, `SELECT (SELECT count(*) FROM embedding_client_registry) + (SELECT count(*) FROM idempotency_keys)`); n != 0 {
		t.Errorf("%d registry and idempotency rows, want 0", n)
	}
	if n := v.platformLogSize(t); n != entries {
		t.Errorf("platform log entries = %d, want %d", n, entries)
	}
	// The key was stored nowhere: it registers a browser client.
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", registerBody("host-int", "Sample host app")); rec.Code != http.StatusCreated {
		t.Errorf("browser with the refused key = %d %s, want 201", rec.Code, rec.Body)
	}
}

// covers: registerEmbeddingClient 409
// CI-N5: a retired id never comes back as a browser client, whether its old
// Keycloak client is still there or was deleted.
func TestRegisterRetiredIntegrationIDAsBrowserIs409(t *testing.T) {
	for _, left := range []bool{true, false} {
		v := newIDEnv(t, nil)
		registerRetired(t, v.e.super, "old-backend")
		if left {
			v.hosts.clients["old-backend"] = fakeClient{spec: identity.HostClientSpec{ClientID: "old-backend"}, marked: true}
		}
		entries := v.platformLogSize(t)
		rec := v.call(t, http.MethodPost, embeddingClientsPath, v.operatorToken(t), "k", registerBody("old-backend", "Sample host app"))
		wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
		if n := v.count(t, `SELECT count(*) FROM embedding_client_registry WHERE client_id = 'old-backend' AND kind = 'integration' AND state = 'retired'`); n != 1 {
			t.Errorf("Keycloak client left %v: retired rows = %d, want 1", left, n)
		}
		if n := v.platformLogSize(t); n != entries {
			t.Errorf("Keycloak client left %v: platform log entries = %d, want %d", left, n, entries)
		}
	}
}

// covers: getRecord 403
// covers: putEmbeddingClient 404
// covers: getEmbeddingClient 404
// CI-N4: Security's test of TICK-1733, turned round. An account in the admins
// group that the tenant had enabled reads no ticket once it is retired, and
// the tenant's administrator can't enable it again.
func TestRetiredIntegrationAccountReadsNoTicket(t *testing.T) {
	e := newRecEnv(t)
	ticket := "/api/v1/records/ticket/" + e.mustCreateRec(t, "admin-a", "ticket", "r1", `{"short_description": "Secret plans"}`).ID
	registerRetired(t, e.super, "old-backend")
	if err := platformtest.RegisterClient(t.Context(), e.super, "host-app", "host-app", "browser", "op"); err != nil {
		t.Fatal(err)
	}
	// The rows as the older release left them: fixtures, so no audit entry.
	for _, q := range []string{
		"SET session_replication_role = replica",
		`INSERT INTO embedding_client (tenant_id, client_id, state, created_by)
			SELECT '` + e.a.id.String() + `', c, 'enabled', '` + e.a.admin.PrincipalID.String() + `' FROM unnest(ARRAY['old-backend', 'host-app']) c`,
		"SET session_replication_role = DEFAULT",
	} {
		if _, err := e.super.Exec(t.Context(), q); err != nil {
			t.Fatal(err)
		}
	}
	p := e.a.admin
	p.Kind = identity.PrincipalKindIntegration
	for _, client := range []string{"old-backend", "host-app"} {
		p.ClientID = client
		e.tokens["via-"+client] = p
	}
	// Control: the same account through a client that isn't retired reads it,
	// so the refusals below come from the retirement alone.
	if rec := e.do(t, http.MethodGet, ticket, "via-host-app", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("control = %d %s, want 200", rec.Code, rec.Body)
	}
	refused := func(when string) {
		t.Helper()
		for _, path := range []string{ticket, "/api/v1/records/ticket"} {
			rec := e.do(t, http.MethodGet, path, "via-old-backend", "", "")
			nfProblem(t, rec, http.StatusForbidden, "client_not_enabled")
			if strings.Contains(rec.Body.String(), "Secret plans") {
				t.Errorf("%s: %s holds the ticket", when, path)
			}
		}
	}
	const state = `SELECT (SELECT string_agg(c::text, ';' ORDER BY client_id) FROM embedding_client c) || (SELECT count(*) FROM audit_log)`
	read := func() (s string) {
		t.Helper()
		if err := e.super.QueryRow(t.Context(), state).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}

	refused("after the retirement")
	before := read()
	nfProblem(t, e.ecPut(t, "admin-a", "old-backend", "on", `W/"1"`, `{"state":"enabled","allowed_origins":[]}`), http.StatusNotFound, "embedding_client_not_registered")
	nfProblem(t, e.do(t, http.MethodGet, ecPath+"old-backend", "admin-a", "", ""), http.StatusNotFound, "not_found")
	if after := read(); after != before {
		t.Errorf("the refused PUT and GET wrote something:\n%s\nwant\n%s", after, before)
	}
	refused("after the administrator tried to enable it")
}
