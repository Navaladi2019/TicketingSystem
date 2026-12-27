//go:build integration

// TICK-1514 (S69 P17-05; ADR-017 D9, E1-6) against a real PostgreSQL. Nothing
// can sign in as an outside user yet, so the test resolver (etTokens) hands
// the handler an external principal for a principals row the superuser wrote.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// addOutsideToken inserts an outside user in tenant A and signs it in as
// "outside-a", a customer with no groups, as the resolver builds it.
func (e *etEnv) addOutsideToken(t *testing.T) uuid.UUID {
	t.Helper()
	x := e.addExternal(t, e.a.adminGroup)
	e.tokens["outside-a"] = identity.Principal{TenantID: e.a.id, PrincipalID: x, Kind: identity.PrincipalKindExternal, ExternalMethod: "email"}
	return x
}

// tenantWrites counts every row a refused tenant write could leave behind.
func (e *etEnv) tenantWrites(t *testing.T) map[string]int {
	t.Helper()
	out := map[string]int{}
	for name, sql := range map[string]string{
		"records":          `SELECT count(*) FROM records WHERE tenant_id = $1`,
		"audit_log":        `SELECT count(*) FROM audit_log WHERE tenant_id = $1`,
		"idempotency_keys": `SELECT count(*) FROM idempotency_keys WHERE tenant_id = $1`,
		"record_versions":  `SELECT coalesce(sum(version), 0) FROM records WHERE tenant_id = $1`,
		"entity_versions":  `SELECT count(*) FROM entity_definition_versions WHERE tenant_id = $1`,
	} {
		var n int
		if err := e.super.QueryRow(t.Context(), sql, e.a.id).Scan(&n); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		out[name] = n
	}
	return out
}

// CI-X4 through the real handler and database: an outside user's write to an
// operation without the marker is 403 external_not_allowed, and no record,
// version, audit entry or idempotency key is written.
func TestExternalUnmarkedWritesWriteNothing(t *testing.T) {
	e := newRecEnv(t)
	e.addOutsideToken(t)
	rec := e.mustCreateRec(t, "user-a", "ticket", "xo-seed", `{"short_description": "one"}`)
	before := e.tenantWrites(t)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPatch, "/api/v1/records/ticket/" + rec.ID, `{"short_description": "changed"}`},
		{http.MethodPost, "/api/v1/records/ticket/" + rec.ID + "/links", fmt.Sprintf(`{"type": "relates_to", "target": {"entity": "ticket", "id": %q}}`, rec.ID)},
		{http.MethodPost, "/api/v1/entity-types", recTypeBody("outside", "OUT")},
		{http.MethodPut, "/api/v1/tenant/settings/display-name", `{"display_name": "Taken over"}`},
		{http.MethodPut, "/api/v1/me/time-zone", `{"time_zone": "Europe/Paris"}`},
	} {
		got := e.do(t, c.method, c.path, "outside-a", uuid.NewString(), c.body)
		wantProblem(t, got, http.StatusForbidden, problem.ExternalNotAllowed)
	}
	if after := e.tenantWrites(t); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("refused outside writes wrote: before %v, after %v", before, after)
	}
}

// Carried from the TICK-1513 review: GET /principals labels an outside user
// with its own kind, never as a person on staff.
//
// covers: listPrincipals 200
func TestListPrincipalsLabelsAnOutsideUser(t *testing.T) {
	e := newRecEnv(t)
	x := e.addOutsideToken(t)
	got := e.do(t, http.MethodGet, fmt.Sprintf("/api/v1/principals?id=%s,%s", x, e.a.user.PrincipalID), "admin-a", "", "")
	if got.Code != http.StatusOK {
		t.Fatalf("GET /principals = %d %s", got.Code, got.Body)
	}
	var body struct {
		Items []struct {
			ID   uuid.UUID `json:"id"`
			Kind string    `json:"kind"`
		} `json:"items"`
	}
	if err := json.Unmarshal(got.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	kinds := map[uuid.UUID]string{}
	for _, it := range body.Items {
		kinds[it.ID] = it.Kind
	}
	if kinds[x] != "external" || kinds[e.a.user.PrincipalID] != "user" {
		t.Errorf("kinds = %v, want the outside user %s external and the staff user user", kinds, x)
	}
}
