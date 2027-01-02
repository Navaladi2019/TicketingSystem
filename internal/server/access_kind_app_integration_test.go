//go:build integration

// TICK-1685 part 1 (ADR-007-E4 E4-2, merge 1): an access rule cannot name an
// app or an agent. Every route answers as for an id nobody has, before the
// database's own refusal (acl2_tenant_ids, TICK-1684).

package server_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// installed adds an installation to tenant A, as install does.
func (e apiEnv) installed(t *testing.T, kind string) uuid.UUID {
	t.Helper()
	return e.install(t, e.a, kind)
}

// install adds an installation of kind "app" or "agent" to tn, with its
// account, and returns the id of both. The replica role skips the audit entry
// that the product writes with an installation, and the trigger that sets
// records_ever.
func (e *etEnv) install(t *testing.T, tn etTenant, kind string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	scopes := map[string]string{"app": "{number_format:read}", "agent": "{entity_type:read,records:read}"}[kind]
	err := pgx.BeginFunc(t.Context(), e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
			return err
		}
		if _, err := tx.Exec(t.Context(), "INSERT INTO principals (tenant_id, id, kind, enabled, display_name, synced_at) VALUES ($1, $2, 'app', true, 'App', now())", tn.id, id); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), "INSERT INTO app_installation (tenant_id, id, principal_id, kind, "+kind+"_key, display_name, scopes, records_ever, installed_by) VALUES ($1, $2, $2, $3, 'triage', 'App', $4::text::text[], $3 = 'agent', $5)",
			tn.id, id, kind, scopes, tn.admin.PrincipalID)
		return err
	})
	if err != nil {
		t.Fatalf("install an %s: %v", kind, err)
	}
	return id
}

// namings are the places an access document names a user, each with the
// pointer of that id under the document or the masks. Each keeps version 1's
// people and adds bob, so the change is a widening one.
func (e apiEnv) namings() map[string]struct {
	policy  func(id uuid.UUID) string
	pointer string
} {
	people := []uuid.UUID{e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob}
	doc := func(when, masks string) string {
		return fmt.Sprintf(`"document": {"format": 2, "conditions": [], "policies": [{"name": "test_allow_users", "ops": ["read", "write"], "when": %s}]}, "masks": [%s]`, when, masks)
	}
	return map[string]struct {
		policy  func(id uuid.UUID) string
		pointer string
	}{
		"member_of.users": {func(id uuid.UUID) string { return doc(users(append(slices.Clone(people), id)...), "") },
			"/policies/0/when/member_of/users/4"},
		"inside a not": {func(id uuid.UUID) string { return doc(`{"all": [`+users(people...)+`, {"not": `+users(id)+`}]}`, "") },
			"/policies/0/when/all/1/not/member_of/users/0"},
		"a mask": {func(id uuid.UUID) string {
			return doc(users(people...), `{"field": "note", "read": {"users": [`+uuidList(e.a.admin.PrincipalID, id)+`]}, "write": {"users": []}}`)
		}, "/masks/0/read/users/1"},
	}
}

// covers: putEntityTypeAccess 422
// covers: createAccessChangeRequest 422
// covers: evaluateEntityTypeAccess 200
func TestTick1685AnAccessRuleCannotNameAnApp(t *testing.T) {
	e := newAPIEnv(t)
	accounts := map[string]uuid.UUID{"app": e.installed(t, "app"), "agent": e.installed(t, "agent")}
	for where, n := range e.namings() {
		published, filed := n.pointer, n.pointer
		if !strings.HasPrefix(n.pointer, "/masks") {
			published, filed = "/rules"+n.pointer, "/document"+n.pointer
		}
		routes := map[string]struct {
			send    func(id uuid.UUID) *httptest.ResponseRecorder
			pointer string
		}{
			"publish": {func(id uuid.UUID) *httptest.ResponseRecorder {
				return e.doIfMatch(t, http.MethodPut, crPutPath, "admin-a", uuid.NewString(), `W/"1"`, "{"+strings.Replace(n.policy(id), `"document"`, `"rules"`, 1)+"}")
			}, published},
			"file": {func(id uuid.UUID) *httptest.ResponseRecorder {
				return e.post(t, crFilePath, "admin-a", "{"+n.policy(id)+`, "base_acl_version": 1}`)
			}, filed},
		}
		for kind, id := range accounts {
			for route, r := range routes {
				t.Run(route+"/"+where+"/"+kind, func(t *testing.T) {
					for who, id := range map[string]uuid.UUID{"the " + kind: id, "an unknown id": uuid.New()} {
						p := e.refused(t, func() *httptest.ResponseRecorder { return r.send(id) }, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
						if len(p.Errors) != 1 || p.Errors[0].Pointer != r.pointer || p.Errors[0].Rule != authz.RuleForeignID {
							t.Errorf("%s: errors = %+v, want one %s at %s", who, p.Errors, authz.RuleForeignID, r.pointer)
						}
					}
				})
			}
			// The dry run answers 200 and lists what a publish would refuse.
			t.Run("dry run/"+where+"/"+kind, func(t *testing.T) {
				before := e.written(t)
				for who, id := range map[string]uuid.UUID{"the " + kind: id, "an unknown id": uuid.New()} {
					got := e.evaluate(t, "{"+n.policy(id)+"}")
					if len(got.Problems) != 1 || got.Problems[0].Pointer != n.pointer || got.Problems[0].Code != authz.RuleForeignID || got.Classification != nil || got.Impact != nil {
						t.Errorf("%s: %+v, want only a %s problem at %s", who, got, authz.RuleForeignID, n.pointer)
					}
				}
				if after := e.written(t); after != before {
					t.Errorf("the dry run wrote: %s, then %s", before, after)
				}
			})
		}
		t.Run("control/"+where, func(t *testing.T) {
			if got := e.evaluate(t, "{"+n.policy(e.a.user.PrincipalID)+"}"); len(got.Problems) != 0 {
				t.Errorf("a person in the same place: problems = %+v", got.Problems)
			}
		})
	}
}

// A request that names an app is refused at approval too. No route can file
// one, so the named person becomes an app after the filing. The database's own
// check is off, so the refusal is the code's.
//
// covers: approveAccessChangeRequest 422
func TestTick1685ApprovalRefusesARequestThatNamesAnApp(t *testing.T) {
	e := newAPIEnv(t)
	named := e.addAdmin(t, e.a, "named")
	n := e.namings()["member_of.users"]
	r := decodeInto[crBody](t, e.post(t, crFilePath, "admin-a", "{"+n.policy(named)+`, "base_acl_version": 1}`), http.StatusCreated)
	e.sql(t, "UPDATE principals SET kind = 'app', keycloak_user_id = NULL WHERE id = $1", named)
	e.sql(t, "ALTER TABLE acl_versions DISABLE TRIGGER acl_versions_tenant_ids")
	p := e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-a") }, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	if len(p.Errors) != 1 || p.Errors[0].Pointer != "/document"+n.pointer || p.Errors[0].Rule != authz.RuleForeignID {
		t.Errorf("errors = %+v, want one %s at /document%s", p.Errors, authz.RuleForeignID, n.pointer)
	}
	if s := e.state(t, r.ID); s != "pending" {
		t.Errorf("state = %s, want pending", s)
	}
}

// The explainer knows no app: the same bytes as for an id nobody has.
//
// covers: explainAccess 404
func TestTick1685TheExplainerKnowsNoApp(t *testing.T) {
	e := newAPIEnv(t)
	rec := e.mustCreateRec(t, "user-a", "job", "explain-app", `{"short_description": "one"}`)
	unknown := e.explain(t, "admin-a", "job", rec.ID, uuid.NewString())
	wantProblem(t, unknown, http.StatusNotFound, problem.NotFound)
	for _, kind := range []string{"app", "agent"} {
		got := e.explain(t, "admin-a", "job", rec.ID, e.installed(t, kind).String())
		if got.Code != unknown.Code || got.Body.String() != unknown.Body.String() {
			t.Errorf("%s = %d %s, want %d %s", kind, got.Code, got.Body, unknown.Code, unknown.Body)
		}
	}
	if got := e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String()); got.Code != http.StatusOK {
		t.Errorf("control, a person = %d: %s", got.Code, got.Body)
	}
}

// An app is no admin, whatever groups it is given.
func TestTick1685AnAppIsNoTenantAdmin(t *testing.T) {
	e := newAPIEnv(t)
	for kind, c := range map[string]struct {
		id   uuid.UUID
		want error
	}{
		identity.PrincipalKindApp:  {e.installed(t, "agent"), authz.ErrForbidden},
		identity.PrincipalKindUser: {e.a.admin.PrincipalID, nil},
	} {
		p := identity.Principal{TenantID: e.a.id, PrincipalID: c.id, Kind: kind, Groups: []uuid.UUID{e.a.adminGroup}}
		err := e.inTx(t, e.a.id, func(ctx context.Context, tx pgx.Tx) error { return authz.RequireTenantAdminTx(ctx, tx, p) })
		if !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", kind, err, c.want)
		}
	}
}
