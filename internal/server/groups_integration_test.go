//go:build integration

// ADR-013-A2 A2-3 (TICK-1531): GET /api/v1/groups through the real handler on
// real PostgreSQL.

package server_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

type groupsBody struct {
	Items []struct {
		ID   uuid.UUID `json:"id"`
		Path string    `json:"path"`
	} `json:"items"`
	Truncated bool `json:"truncated"`
}

func (e *etEnv) groups(t *testing.T, token string) groupsBody {
	t.Helper()
	rec := e.do(t, http.MethodGet, "/api/v1/groups", token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("groups = %d: %s", rec.Code, rec.Body)
	}
	var b groupsBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil || b.Items == nil {
		t.Fatalf("not a group list: %v: %s", err, rec.Body)
	}
	return b
}

func (e *etEnv) addGroup(t *testing.T, tn etTenant, path string, removed bool) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := e.super.Exec(t.Context(), "INSERT INTO groups (tenant_id, id, keycloak_group_id, path, deleted_at) VALUES ($1, $2, $3, $4, CASE WHEN $5 THEN now() END)",
		tn.id, id, "kc-"+id.String(), "/t/"+tn.id.String()+path, removed); err != nil {
		t.Fatal(err)
	}
	return id
}

// covers: listGroups 200
func TestListGroupsTenantAdminSeesOwnLiveGroups(t *testing.T) {
	e := newETEnv(t)
	live := e.addGroup(t, e.a, "/desk/zeta", false)
	e.addGroup(t, e.a, "/desk/alpha", false)
	gone := e.addGroup(t, e.a, "/desk/gone", true)
	foreign := e.addGroup(t, e.b, "/desk/theirs", false)
	audits := func() (n int) {
		if err := e.super.QueryRow(t.Context(), "SELECT (SELECT count(*) FROM audit_log) + (SELECT count(*) FROM outbox)").Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := audits()

	got := e.groups(t, "admin-a")
	var paths []string
	seen := map[uuid.UUID]bool{}
	for _, g := range got.Items {
		paths = append(paths, g.Path)
		seen[g.ID] = true
		if !strings.HasPrefix(g.Path, "/") || strings.Contains(g.Path, e.a.id.String()) {
			t.Errorf("path %q is not tenant-relative", g.Path)
		}
	}
	want := []string{"/admins", "/admins", "/desk/alpha", "/desk/zeta"}
	if strings.Join(paths, ",") != strings.Join(want, ",") || got.Truncated {
		t.Errorf("paths = %v truncated %v, want %v sorted by path, not truncated", paths, got.Truncated, want)
	}
	if !seen[live] || seen[gone] || seen[foreign] {
		t.Errorf("live %v, removed %v, tenant B's %v: want true false false", seen[live], seen[gone], seen[foreign])
	}
	if strings.Contains(e.do(t, http.MethodGet, "/api/v1/groups", "admin-a", "", "").Body.String(), e.b.id.String()) {
		t.Error("the body holds tenant B's id")
	}
	// Tenant B's admin sees B's groups only.
	for _, g := range e.groups(t, "admin-b").Items {
		if seen[g.ID] {
			t.Errorf("tenant B's admin saw tenant A's group %s", g.ID)
		}
	}
	// A forged tenant header changes nothing; a forged tenant_id is refused,
	// never read as a tenant.
	for _, path := range []string{"/api/v1/groups", "/api/v1/groups?tenant_id=" + e.b.id.String()} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
		req.Header.Set("Authorization", "Bearer admin-a")
		req.Header.Set("X-Tenant-Id", e.b.id.String())
		rec := httptest.NewRecorder()
		e.h.ServeHTTP(rec, req)
		want := http.StatusOK
		if path != "/api/v1/groups" {
			want = http.StatusBadRequest
		}
		if rec.Code != want || strings.Contains(rec.Body.String(), "theirs") {
			t.Errorf("forged tenant %s = %d %s, want %d", path, rec.Code, rec.Body, want)
		}
	}
	if after := audits(); after != before {
		t.Errorf("reads wrote %d audit or outbox rows", after-before)
	}
}

// covers: listGroups 200
func TestListGroupsTruncatesAt1000(t *testing.T) {
	e := newETEnv(t)
	if _, err := e.super.Exec(t.Context(), `INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
		SELECT $1::uuid, gen_random_uuid(), 'kc-bulk-' || n, '/t/' || $1::uuid::text || '/bulk/' || lpad(n::text, 5, '0') FROM generate_series(1, 999) n`, e.a.id); err != nil {
		t.Fatal(err)
	}
	// 999 + admins + the look-alike = 1,001.
	got := e.groups(t, "admin-a")
	if len(got.Items) != 1000 || !got.Truncated {
		t.Errorf("1,001 groups gave %d items, truncated %v; want 1000 and true", len(got.Items), got.Truncated)
	}
	// Exactly 1,000: not truncated.
	if _, err := e.super.Exec(t.Context(), "DELETE FROM groups WHERE tenant_id = $1 AND path = $2", e.a.id, "/t/"+e.a.id.String()+"/bulk/00999"); err != nil {
		t.Fatal(err)
	}
	if got := e.groups(t, "admin-a"); len(got.Items) != 1000 || got.Truncated {
		t.Errorf("1,000 groups gave %d items, truncated %v; want 1000 and false", len(got.Items), got.Truncated)
	}
}

// covers: listGroups 400
// covers: listGroups 401
// covers: listGroups 403
// covers: listGroups 429
func TestListGroupsRefusals(t *testing.T) {
	e := newETEnv(t)
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups", "", "", ""), http.StatusUnauthorized, problem.InvalidToken)
	// A non-admin, and a member of a group that is called admins but is not the
	// tenant's admin group.
	for _, token := range []string{"user-a", "lookalike-a"} {
		wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups", token, "", ""), http.StatusForbidden, problem.Forbidden)
	}
	// A member of a subgroup of admins is not a tenant admin.
	sub := e.addGroup(t, e.a, "/admins/sub", false)
	member := identity.Principal{TenantID: e.a.id, PrincipalID: uuid.New(), Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{sub}}
	if _, err := e.super.Exec(t.Context(), "INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at) VALUES ($1, $2, 'a-sub', 'sub@a.test', true, '[]', now())",
		e.a.id, member.PrincipalID); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), "INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)", e.a.id, sub, member.PrincipalID); err != nil {
		t.Fatal(err)
	}
	e.tokens["sub-a"] = member
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups", "sub-a", "", ""), http.StatusForbidden, problem.Forbidden)
	// Parameters are refused, not ignored.
	for _, q := range []string{"limit", "name", "tenant_id", "anything"} {
		wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups?"+q+"=x", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	}
	// Tenant B has no admins group: its former admin is refused too.
	execTenant(t, e.super, platformtest.Update, e.b.id, "DELETE FROM tenant_admin_group WHERE tenant_id = $1", e.b.id)
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups", "admin-b", "", ""), http.StatusForbidden, problem.Forbidden)
	// 429.
	e.lim.reset(false)
	rec := e.do(t, http.MethodGet, "/api/v1/groups", "admin-a", "", "")
	if rec.Code != http.StatusTooManyRequests || rec.Header().Get("Retry-After") == "" {
		t.Errorf("limited = %d Retry-After %q: %s", rec.Code, rec.Header().Get("Retry-After"), rec.Body)
	}
}

// covers: listGroups 403
func TestListGroupsNeedsAnEnabledClient(t *testing.T) {
	e := newGateEnv(t)
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups", "never-a", ""), http.StatusForbidden, problem.ClientNotEnabled)
}

// covers: listGroups 500
func TestListGroupsDatabaseDownIs500(t *testing.T) {
	e := newETEnv(t)
	e.pool.Close()
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups", "admin-a", "", ""), http.StatusInternalServerError, problem.InternalError)
}
