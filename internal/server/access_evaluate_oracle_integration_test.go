//go:build integration

package server_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// Another tenant's group, user and unit must answer byte for byte as ids
// nobody has, also when tenant B's two units nest.
func TestEvaluateAccessIsNoOracleForAnotherTenantsIDs(t *testing.T) {
	e := newPatchEnv(t)
	parent, child := uuid.New(), uuid.New()
	for _, u := range []uuid.UUID{parent, child} {
		e.superExec(t, "INSERT INTO org_units (tenant_id, id, keycloak_group_id, name) VALUES ($1, $2, $3, $3)", e.b.id, u, "u"+u.String()[:8])
	}
	e.superExec(t, "INSERT INTO org_unit_closure (tenant_id, ancestor_id, descendant_id) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING", e.b.id, parent, child)
	for name, c := range map[string]struct {
		foreign []uuid.UUID
		when    func(ids ...uuid.UUID) string
	}{
		"group": {[]uuid.UUID{e.b.adminGroup}, func(ids ...uuid.UUID) string { return `{"member_of":{"groups":[` + uuidList(ids...) + `]}}` }},
		"user":  {[]uuid.UUID{e.b.user.PrincipalID}, func(ids ...uuid.UUID) string { return `{"member_of":{"users":[` + uuidList(ids...) + `]}}` }},
		"units": {[]uuid.UUID{parent, child}, func(ids ...uuid.UUID) string { return `{"under":{"of":[` + uuidList(ids...) + `]}}` }},
	} {
		t.Run(name, func(t *testing.T) {
			random := make([]uuid.UUID, len(c.foreign))
			for i := range random {
				random[i] = uuid.New()
			}
			foreign := e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", evalDraft("", `"read"`, c.when(c.foreign...)))
			unknown := e.access(t, http.MethodPost, evaluatePath, "admin-a", "", "", evalDraft("", `"read"`, c.when(random...)))
			if foreign.Code != http.StatusOK || !strings.Contains(foreign.Body.String(), `"foreign_id"`) {
				t.Errorf("foreign = %d %s, want 200 with a foreign_id problem", foreign.Code, foreign.Body)
			}
			if unknown.Code != foreign.Code || unknown.Body.String() != foreign.Body.String() {
				t.Errorf("foreign %s, unknown %s, want the same answer", foreign.Body, unknown.Body)
			}
		})
	}
}
