//go:build integration

// TICK-1375 (CI-C9, CI-C13): the console's reads, GET /api/v1/principals,
// GET /api/v1/entity-types/{key}/capabilities and Me.display_name, through the
// real handler on real PostgreSQL.

package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

type principalItem struct {
	ID   uuid.UUID `json:"id"`
	Kind string    `json:"kind"`
	Name *string   `json:"display_name"`
}

func (e *etEnv) setName(t *testing.T, id uuid.UUID, name string) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), "UPDATE principals SET display_name = $2 WHERE id = $1", id, name); err != nil {
		t.Fatal(err)
	}
}

func (e *etEnv) principals(t *testing.T, token string, ids ...string) (map[uuid.UUID]principalItem, string) {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/principals?id="+strings.Join(ids, ","), token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("principals = %d: %s", rec.Code, rec.Body)
	}
	var body struct {
		Items []principalItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil || body.Items == nil {
		t.Fatalf("not a principals body: %v: %s", err, rec.Body)
	}
	out := map[uuid.UUID]principalItem{}
	for _, i := range body.Items {
		out[i.ID] = i
	}
	return out, rec.Body.String()
}

// covers: listPrincipals 200
func TestListPrincipalsResolvesOwnTenantOnly(t *testing.T) {
	e := newETEnv(t)
	e.setName(t, e.a.user.PrincipalID, "Ada Lovelace")
	e.setName(t, e.b.user.PrincipalID, "Bob Other")
	own, group := e.a.user.PrincipalID, e.a.adminGroup

	got, body := e.principals(t, "user-a", own.String(), group.String(), e.a.admin.PrincipalID.String())
	if u := got[own]; u.Kind != "user" || u.Name == nil || *u.Name != "Ada Lovelace" {
		t.Errorf("own user = %+v", u)
	}
	if g := got[group]; g.Kind != "group" || g.Name == nil || *g.Name != "/admins" {
		t.Errorf("own group = %+v, want the tenant-relative path", g)
	}
	if a, ok := got[e.a.admin.PrincipalID]; !ok || a.Name != nil {
		t.Errorf("a principal with no name = %+v, %v; want present with null", a, ok)
	}
	for _, leak := range []string{"email", "@", e.a.id.String()} {
		if strings.Contains(body, leak) {
			t.Errorf("body holds %q: %s", leak, body)
		}
	}

	mixed, _ := e.principals(t, "user-a", own.String(), e.b.user.PrincipalID.String(), e.b.adminGroup.String(), uuid.NewString(), "not-a-uuid")
	if len(mixed) != 1 || mixed[own].ID != own {
		t.Errorf("mixed ids = %v, want only tenant A's user", mixed)
	}
	_, foreign := e.principals(t, "user-a", e.b.user.PrincipalID.String())
	_, unknown := e.principals(t, "user-a", uuid.NewString())
	if foreign != unknown {
		t.Errorf("another tenant's id answers %s, an unknown id %s", foreign, unknown)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/principals", "user-a", "", ""); rec.Code != http.StatusOK || strings.TrimSpace(rec.Body.String()) != `{"items":[]}` {
		t.Errorf("no ids = %d %s", rec.Code, rec.Body)
	}

	forged := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/principals?id="+e.b.user.PrincipalID.String()+"&tenant_id="+e.b.id.String(), nil)
	forged.Header.Set("Authorization", "Bearer user-a")
	forged.Header.Set("X-Tenant-Id", e.b.id.String())
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, forged)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "Bob") {
		t.Errorf("forged tenant = %d %s", rec.Code, rec.Body)
	}
}

// covers: listPrincipals 200
func TestListPrincipalsDisabledAndRemovedAndReadOnly(t *testing.T) {
	e := newETEnv(t)
	disabled, removed := e.a.user.PrincipalID, e.a.lookalike.PrincipalID
	e.setName(t, removed, "Gone Person")
	if _, err := e.super.Exec(t.Context(), "UPDATE principals SET enabled = false WHERE id = $1", disabled); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), "UPDATE principals SET enabled = false, deleted_at = now() WHERE id = $1", removed); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM audit_log").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := count()
	got, _ := e.principals(t, "admin-a", disabled.String(), removed.String())
	if _, ok := got[disabled]; ok {
		t.Errorf("a disabled principal resolved: %v", got)
	}
	if r := got[removed]; r.Name == nil || *r.Name != "Gone Person" {
		t.Errorf("a removed principal = %+v, want it to resolve", r)
	}
	if after := count(); after != before {
		t.Errorf("a read wrote %d audit rows", after-before)
	}
}

// covers: listPrincipals 400
// covers: listPrincipals 401
// covers: listPrincipals 429
// covers: getEntityTypeCapabilities 400
// covers: getEntityTypeCapabilities 401
// covers: getEntityTypeCapabilities 429
func TestConsoleReadsRefusals(t *testing.T) {
	e := newETEnv(t)
	ids := make([]string, 101)
	for i := range ids {
		ids[i] = uuid.NewString()
	}
	if got, _ := e.principals(t, "user-a", ids[:100]...); len(got) != 0 {
		t.Errorf("100 unknown ids = %v", got)
	}
	caps := "/api/v1/entity-types/ticket/capabilities"
	bad := []string{"/api/v1/principals?id=" + strings.Join(ids, ","), caps + "?user=" + ids[0], caps + "?group=" + ids[0]}
	for _, p := range []string{"q", "name", "email", "user", "group"} {
		bad = append(bad, "/api/v1/principals?id="+ids[0]+"&"+p+"=x")
	}
	for _, path := range bad {
		wantProblem(t, e.do(t, http.MethodGet, path, "user-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	}
	for _, path := range []string{"/api/v1/principals", caps} {
		wantProblem(t, e.do(t, http.MethodGet, path, "", "", ""), http.StatusUnauthorized, problem.InvalidToken)
	}
	e.lim.reset(false)
	for _, path := range []string{"/api/v1/principals", caps} {
		rec := e.do(t, http.MethodGet, path, "user-a", "", "")
		if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
			t.Errorf("%s = %d Retry-After %q: %s", path, rec.Code, rec.Header().Get("Retry-After"), rec.Body)
		}
	}
}

// covers: listPrincipals 403
// covers: getEntityTypeCapabilities 403
func TestConsoleReadsNeedAnEnabledClient(t *testing.T) {
	e := newGateEnv(t)
	for _, path := range []string{"/api/v1/principals", "/api/v1/entity-types/ticket/capabilities"} {
		wantProblem(t, e.do(t, http.MethodGet, path, "never-a", ""), http.StatusForbidden, problem.ClientNotEnabled)
	}
}

// covers: listPrincipals 500
// covers: getEntityTypeCapabilities 500
func TestConsoleReadsDatabaseDownIs500(t *testing.T) {
	e := newETEnv(t)
	e.pool.Close()
	for _, path := range []string{"/api/v1/principals?id=" + uuid.NewString(), "/api/v1/entity-types/ticket/capabilities"} {
		wantProblem(t, e.do(t, http.MethodGet, path, "user-a", "", ""), http.StatusInternalServerError, problem.InternalError)
	}
}

type capsBody struct {
	Ops      []string `json:"ops"`
	Readable []string `json:"readable"`
	Writable []string `json:"writable"`
}

func (e *etEnv) capabilities(t *testing.T, token, key string) capsBody {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/entity-types/"+key+"/capabilities", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("capabilities = %d: %s", rec.Code, rec.Body)
	}
	var c capsBody
	if err := json.Unmarshal(rec.Body.Bytes(), &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// covers: getEntityTypeCapabilities 200
func TestCapabilitiesEqualAuthzForEveryMaskFixtureField(t *testing.T) {
	m := newMaskEnv(t)
	fields := []string{"assignee", "cost", "group", "requester", "serial", "short_description", "state", "triage"}
	for _, token := range []string{"admin-a", "user-a", "lookalike-a"} {
		got := m.capabilities(t, token, "job")
		p := m.tokens[token]
		var pol *authz.Policy
		if err := tenancy.InTenantTx(t.Context(), m.pool, m.a.id, func(tx pgx.Tx) (err error) {
			pol, err = authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}.Policy(t.Context(), tx, p, "job")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		for _, f := range fields {
			if want := authz.Readable(pol, p, f); slices.Contains(got.Readable, f) != want {
				t.Errorf("%s: readable %q = %v, authz says %v", token, f, !want, want)
			}
			if want := authz.Writable(pol, p, f); slices.Contains(got.Writable, f) != want {
				t.Errorf("%s: writable %q = %v, authz says %v", token, f, !want, want)
			}
		}
		for _, f := range append(slices.Clone(got.Readable), got.Writable...) {
			if !slices.Contains(fields, f) {
				t.Errorf("%s: %q is not a schema property", token, f)
			}
		}
		if want := []string{"read", "create", "write"}; !slices.Equal(got.Ops, want) {
			t.Errorf("%s: ops = %v, want %v", token, got.Ops, want)
		}
	}
}

// covers: getEntityTypeCapabilities 200
func TestCapabilitiesOpsFollowTheRules(t *testing.T) {
	e := newETEnv(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "cap-a", recTypeBody("job", "JOB")); rec.Code != http.StatusCreated {
		t.Fatalf("seed type = %d: %s", rec.Code, rec.Body)
	}
	e.publishACL(t, e.a.id, "job",
		authz.Rule{ID: "agents", Ops: []string{authz.OpRead, authz.OpWrite, authz.OpInternal}, Who: authz.Subject{Groups: []uuid.UUID{e.a.lookalikeGroup}}},
		authz.Rule{ID: "own", Ops: []string{authz.OpRead}, Who: authz.Subject{Requester: true}})
	audits := func() (n int) {
		if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM audit_log").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := audits()
	for token, want := range map[string][]string{
		"lookalike-a": {"read", "create", "write", "internal"},
		"user-a":      {"read"},
	} {
		if got := e.capabilities(t, token, "job"); !slices.Equal(got.Ops, want) {
			t.Errorf("%s: ops = %v, want %v", token, got.Ops, want)
		}
	}
	if after := audits(); after != before {
		t.Errorf("capabilities wrote %d audit rows, want none", after-before)
	}
	// The pipeline agrees on create.
	if rec := e.createRec(t, "user-a", "job", "cap-c1", `{"short_description": "s"}`); rec.Code != http.StatusForbidden {
		t.Errorf("user-a create = %d, want 403: %s", rec.Code, rec.Body)
	}
	e.mustCreateRec(t, "lookalike-a", "job", "cap-c2", `{"short_description": "s"}`)
}

// covers: getEntityTypeCapabilities 200
func TestCapabilitiesWithNoPublishedACLAreEmpty(t *testing.T) {
	e := newETEnv(t)
	e.noTestACL = true // do would publish the allow-all test ACL; this type has none, so the policy is nil
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "cap-bare", recTypeBody("bare", "BAR")); rec.Code != http.StatusCreated {
		t.Fatalf("seed type = %d: %s", rec.Code, rec.Body)
	}
	for _, token := range []string{"user-a", "admin-a"} {
		got := e.capabilities(t, token, "bare")
		if len(got.Ops) != 0 || len(got.Readable) != 0 || len(got.Writable) != 0 {
			t.Errorf("%s: no ACL published, got ops %v readable %v writable %v, want all empty", token, got.Ops, got.Readable, got.Writable)
		}
	}
	rec := e.do(t, http.MethodGet, "/api/v1/entity-types/bare/capabilities", "user-a", "", "")
	if !strings.Contains(rec.Body.String(), `"ops":[]`) || !strings.Contains(rec.Body.String(), `"readable":[]`) || !strings.Contains(rec.Body.String(), `"writable":[]`) {
		t.Errorf("body = %s, want three empty arrays, not null", rec.Body)
	}
}

// covers: getEntityTypeCapabilities 404
func TestCapabilitiesForeignKeyIsTheUnknownKey404(t *testing.T) {
	e := newETEnv(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-b", "cap-b", recTypeBody("only_b", "ONB")); rec.Code != http.StatusCreated {
		t.Fatalf("seed type = %d: %s", rec.Code, rec.Body)
	}
	e.capabilities(t, "user-b", "only_b") // control
	get := func(path string) string {
		rec := e.do(t, http.MethodGet, path, "user-a", "", "")
		if rec.Code != http.StatusNotFound {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	foreign, unknown := get("/api/v1/entity-types/only_b/capabilities"), get("/api/v1/entity-types/nope/capabilities")
	// A forged X-Tenant-Id naming tenant B changes nothing.
	forged := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/entity-types/only_b/capabilities", nil)
	forged.Header.Set("Authorization", "Bearer user-a")
	forged.Header.Set("X-Tenant-Id", e.b.id.String())
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, forged)
	if rec.Code != http.StatusNotFound || rec.Body.String() != unknown {
		t.Errorf("forged X-Tenant-Id = %d %s, want the unknown key's 404 %s", rec.Code, rec.Body, unknown)
	}
	if foreign != unknown || foreign != get("/api/v1/entity-types/nope") {
		t.Errorf("foreign %s, unknown %s: want the one reference 404", foreign, unknown)
	}
}

// covers: getMe 200
func TestGetMeDisplayName(t *testing.T) {
	e := newETEnv(t)
	for _, want := range []string{`"display_name":null`, `"display_name":"Ada Lovelace"`} {
		rec := e.do(t, http.MethodGet, "/api/v1/me", "user-a", "", "")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), want) || strings.Contains(rec.Body.String(), "@") {
			t.Errorf("me = %d %s, want %s and no email", rec.Code, rec.Body, want)
		}
		e.setName(t, e.a.user.PrincipalID, "Ada Lovelace")
	}
}
