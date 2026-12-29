//go:build identitystack && ci5

package identitystack

// ADR-007-A3 (TICK-1898, CI-N3) against the compose Keycloak and a real
// PostgreSQL (the CI-5 environment): a host backend's confidential client,
// registered and enabled under the release before, signs in with
// client_credentials. Retiring it refuses the token it already holds at once,
// and one real group sync closes its principal, never recording it as a person.

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// registerIntegration writes the registry row of a host backend's client in
// state, with its platform_audit_log entry in the same transaction (the
// registry's commit check, ADR-004-A3).
func registerIntegration(t *testing.T, e *ci5Env, clientID, state string) {
	t.Helper()
	if _, err := platformtest.Exec(context.Background(), e.super, subjects.PlatformEmbeddingClientRegistry, clientID, platformtest.Create,
		`INSERT INTO embedding_client_registry (client_id, display_name, kind, state, created_by) VALUES ($1, $1, 'integration', $2, 'tick-1898-test')`,
		clientID, state); err != nil {
		t.Fatalf("register %s: %v", clientID, err)
	}
}

// integrationRetiredCheck is the CHECK of the migration that retires them.
const integrationRetiredCheck = "embedding_client_registry_integration_retired_check"

// hostBackend registers a confidential client with only the service-account
// grant and the default scopes spike S2 proved (basic, roles, organization,
// nava-api-audience), as an operator could before ADR-007-A3. It returns the
// clientId, its secret and the service-account user's id; the client, and
// with it the user, are deleted after the test.
func hostBackend(t *testing.T) (clientID, secret, saUser string) {
	t.Helper()
	clientID = "tick821-host-" + uuid.NewString()[:8]
	code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": clientID, "protocol": "openid-connect", "enabled": true,
		"publicClient": false, "serviceAccountsEnabled": true, "clientAuthenticatorType": "client-secret",
		"standardFlowEnabled": false, "implicitFlowEnabled": false, "directAccessGrantsEnabled": false,
		"fullScopeAllowed":     false,
		"defaultClientScopes":  []string{"basic", "roles", "organization", "nava-api-audience"},
		"optionalClientScopes": []string{},
	})
	if code != http.StatusCreated {
		t.Fatalf("register host backend %s: %d %s", clientID, code, b)
	}
	_, b = adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(clientID), nil)
	var cs []struct{ ID string }
	if json.Unmarshal(b, &cs) != nil || len(cs) != 1 {
		t.Fatalf("look up host backend %s: %s", clientID, b)
	}
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/clients/"+cs[0].ID, nil) })
	var sec struct{ Value string }
	if code, b := adminRealm(t, "nava", http.MethodGet, "/clients/"+cs[0].ID+"/client-secret", nil); code != http.StatusOK || json.Unmarshal(b, &sec) != nil || sec.Value == "" {
		t.Fatalf("read the host backend's secret: %d", code)
	}
	var sa struct{ ID string }
	if code, b := adminRealm(t, "nava", http.MethodGet, "/clients/"+cs[0].ID+"/service-account-user", nil); code != http.StatusOK || json.Unmarshal(b, &sa) != nil || sa.ID == "" {
		t.Fatalf("read the service-account user: %d %s", code, b)
	}
	return clientID, sec.Value, sa.ID
}

func TestIntegrationPrincipalSync(t *testing.T) {
	e := newCI5Env(t)
	clientID, secret, sa := hostBackend(t)
	token := func() string {
		t.Helper()
		return mustToken(t, url.Values{"grant_type": {"client_credentials"}, "client_id": {clientID}, "client_secret": {secret}})
	}
	h := gatedHandler(t, e)
	get := func(tok string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec
	}
	refused := func(when, tok string, status int, code problem.Code) {
		t.Helper()
		rec := get(tok)
		var b problem.Body
		if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || rec.Code != status || b.Code != code {
			t.Fatalf("%s: %d %s, want %d %s", when, rec.Code, rec.Body, status, code)
		}
	}

	// The release before: an active, enabled client that one sync recorded.
	mustExec(t, e.super, "ALTER TABLE embedding_client_registry DROP CONSTRAINT "+integrationRetiredCheck)
	registerIntegration(t, e, clientID, "active")
	addOrgMember(t, e.orgA, sa)
	if code, b := adminRealm(t, "nava", http.MethodPut, "/users/"+sa+"/groups/"+kcGroupID(t, "/t/"+tenantA.String()), nil); code != http.StatusNoContent {
		t.Fatalf("place the service account in tenant A: %d %s", code, b)
	}
	e.sync(t)
	principal := e.principalID(t, tenantA, sa)
	mustExec(t, e.super, "ALTER TABLE embedding_client DISABLE TRIGGER embedding_client_audit_commit_check")
	mustExec(t, e.super, `INSERT INTO embedding_client (tenant_id, client_id, state, created_by) VALUES ($1, $2, 'enabled', $3)`, tenantA, clientID, principal)
	mustExec(t, e.super, "ALTER TABLE embedding_client ENABLE TRIGGER embedding_client_audit_commit_check")
	before := token()
	if rec := get(before); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), tenantA.String()) {
		t.Fatalf("control, before the retirement: %d %s, want 200 in tenant A", rec.Code, rec.Body)
	}

	// The upgrade: the row is retired and the CHECK is back.
	if _, err := platformtest.Exec(t.Context(), e.super, subjects.PlatformEmbeddingClientRegistry, clientID, platformtest.StateChange,
		`UPDATE embedding_client_registry SET state = 'retired' WHERE client_id = $1`, clientID); err != nil {
		t.Fatalf("retire %s: %v", clientID, err)
	}
	mustExec(t, e.super, "ALTER TABLE embedding_client_registry ADD CONSTRAINT "+integrationRetiredCheck+" CHECK (kind <> 'integration' OR state = 'retired')")
	refused("the token issued before, after the retirement", before, http.StatusForbidden, problem.ClientNotEnabled)

	// The next sync closes the principal: no person takes its place.
	e.sync(t)
	refused("the token issued before, after the sync", before, http.StatusUnauthorized, problem.TenantUnresolved)
	var closed, others int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FILTER (WHERE id = $2 AND kind = 'integration' AND NOT enabled AND deleted_at IS NOT NULL),
		count(*) FILTER (WHERE id <> $2) FROM principals WHERE keycloak_user_id = $1`, sa, principal).Scan(&closed, &others); err != nil {
		t.Fatal(err)
	}
	if closed != 1 || others != 0 {
		t.Fatalf("closed integration principals = %d, other rows of the account = %d, want 1 and 0", closed, others)
	}
	// Keycloak still signs the account in until its client is deleted
	// (docs/operator/retire-integration-accounts.md): no use to it here.
	refused("a new token", token(), http.StatusUnauthorized, problem.TenantUnresolved)
}

// gatedHandler is nava-core's handler with the real client gate, over e's
// resolver and database.
func gatedHandler(t *testing.T, e *ci5Env) http.Handler {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	cfg := e.app.Config().Copy()
	if err := tenancy.AllocPoolConfig(cfg); err != nil {
		t.Fatal(err)
	}
	alloc, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(alloc.Close)
	h, err := server.NewHandler(slog.New(slog.DiscardHandler), tel, e.resolver, pgstore.New(e.app),
		server.WithFirstPartyClients([]string{"nava-web"}), server.WithPool(e.app), server.WithAllocatorPool(alloc))
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// TestServiceAccountUsernameSquat pins the Keycloak behaviour the
// registry-based kind rests on (TICK-821 review, Technical Lead and Security):
// an admin-created person named service-account-<x> never becomes the
// integration principal of client <x>.
//  1. Keycloak refuses to create client <x> while the username is taken
//     (409), and no client <x> exists afterwards, so a registry row <x>
//     never belongs to a squatted username.
//  2. Even if a registry row for <x> appears (by hand), the squatter, synced
//     earlier as kind = user, is tombstoned, never promoted: kind is
//     INSERT-only and a mismatch fails closed.
//
// A Keycloak upgrade that let the client be created would fail case 1.
func TestServiceAccountUsernameSquat(t *testing.T) {
	e := newCI5Env(t)
	rootA := "/t/" + tenantA.String()
	x := "tick821-squat-" + uuid.NewString()[:8]
	code, b := adminRealm(t, "nava", http.MethodPost, "/users", map[string]any{"username": "service-account-" + x, "enabled": true})
	if code != http.StatusCreated {
		t.Fatalf("create the squatting person: %d %s", code, b)
	}
	squatter := userID(t, serviceToken(t), "service-account-"+x)
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/users/"+squatter, nil) })

	// Case 1: the client cannot be created over the squatted username.
	code, b = adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": x, "protocol": "openid-connect", "enabled": true,
		"publicClient": false, "serviceAccountsEnabled": true, "clientAuthenticatorType": "client-secret",
		"standardFlowEnabled": false, "directAccessGrantsEnabled": false,
	})
	if code == http.StatusCreated {
		// Clean up before failing, so the realm is left as found.
		_, lb := adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(x), nil)
		var cs []struct{ ID string }
		if json.Unmarshal(lb, &cs) == nil && len(cs) == 1 {
			adminRealm(t, "nava", http.MethodDelete, "/clients/"+cs[0].ID, nil)
		}
	}
	if code != http.StatusConflict {
		t.Fatalf("create client %s over a squatted service-account username: %d %s, want 409", x, code, b)
	}
	_, lb := adminRealm(t, "nava", http.MethodGet, "/clients?clientId="+url.QueryEscape(x), nil)
	var cs []struct{ ID string }
	if err := json.Unmarshal(lb, &cs); err != nil || len(cs) != 0 {
		t.Fatalf("clients named %s after the refused create = %s, want none", x, lb)
	}

	// Case 2: the squatter in tenant A's root group, no registry row: a person.
	if code, b := adminRealm(t, "nava", http.MethodPut, "/users/"+squatter+"/groups/"+kcGroupID(t, rootA), nil); code != http.StatusNoContent {
		t.Fatalf("place the squatter in %s: %d %s", rootA, code, b)
	}
	e.sync(t)
	var kind string
	if err := e.super.QueryRow(t.Context(), `SELECT kind FROM principals WHERE tenant_id = $1 AND keycloak_user_id = $2
		AND deleted_at IS NULL`, tenantA, squatter).Scan(&kind); err != nil || kind != identity.PrincipalKindUser {
		t.Fatalf("unregistered squatter: kind = %q (%v), want a live user row", kind, err)
	}
	// A registry row for <x> appears: the squatter is tombstoned, not promoted.
	registerIntegration(t, e, x, "retired")
	e.sync(t)
	var live int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM principals WHERE keycloak_user_id = $1
		AND (deleted_at IS NULL OR kind = 'integration')`, squatter).Scan(&live); err != nil || live != 0 {
		t.Fatalf("squatter after a registry row appeared: %d live or integration rows (%v), want 0", live, err)
	}
}
