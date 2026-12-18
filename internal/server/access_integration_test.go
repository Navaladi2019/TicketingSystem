//go:build integration

// P3-35 (TICK-620): the access routes, through the real handler against real
// PostgreSQL: read and publish an entity type's ACL, and the explainer.
// Helpers are in entitytypes_integration_test.go, records_integration_test.go
// and records_patch_integration_test.go.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const accessPath = "/api/v1/entity-types/job/access"

// access sends a request to an access route. An empty ifMatch or idemKey
// sends no such header.
func (e *etEnv) access(t *testing.T, method, path, token, idemKey, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if idemKey != "" {
		req.Header.Set("Idempotency-Key", idemKey)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

type accessBody struct {
	Version     int              `json:"version"`
	Rules       accessRules      `json:"rules"`
	Masks       []map[string]any `json:"masks"`
	PublishedBy *string          `json:"published_by"`
	PublishedAt string           `json:"published_at"`
	Warnings    []struct {
		Pointer string `json:"pointer"`
		Code    string `json:"code"`
	} `json:"warnings"`
}

// accessRules is the format-2 document every response carries.
type accessRules struct {
	Format     int              `json:"format"`
	Conditions []map[string]any `json:"conditions"`
	Policies   []map[string]any `json:"policies"`
}

func decodeAccess(t *testing.T, rec *httptest.ResponseRecorder) accessBody {
	t.Helper()
	var b accessBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("not an access policy: %v: %s", err, rec.Body)
	}
	return b
}

// aclCounts is the number of ACL versions and of config audit entries on
// entity definitions in tenant a.
func (e *etEnv) aclCounts(t *testing.T) (versions, entries int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM acl_versions WHERE tenant_id = $1", e.a.id).Scan(&versions); err != nil {
		t.Fatal(err)
	}
	if err := e.super.QueryRow(t.Context(),
		"SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND domain = 'config' AND subject_type = 'acl_policy'", e.a.id).Scan(&entries); err != nil {
		t.Fatal(err)
	}
	return versions, entries
}

func uuidList(ps ...uuid.UUID) string {
	out := make([]string, len(ps))
	for i, p := range ps {
		out[i] = `"` + p.String() + `"`
	}
	return strings.Join(out, ", ")
}

// pointerRules is "pointer rule" for each error of a problem response.
func pointerRules(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var p struct {
		Errors []struct {
			Pointer string `json:"pointer"`
			Rule    string `json:"rule"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("not a problem: %v: %s", err, rec.Body)
	}
	out := make([]string, len(p.Errors))
	for i, e := range p.Errors {
		out[i] = e.Pointer + " " + e.Rule
	}
	return out
}

func containsStr(vs []string, v string) bool {
	for _, x := range vs {
		if x == v {
			return true
		}
	}
	return false
}

// covers: getEntityTypeAccess 200 403 404
func TestGetAccessReadsTheNewestPolicyForAnAdminOnly(t *testing.T) {
	e := newPatchEnv(t)

	rec := e.access(t, http.MethodGet, accessPath, "admin-a", "", "", "")
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `W/"1"` {
		t.Fatalf("admin GET = %d ETag %q: %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	b := decodeAccess(t, rec)
	if b.Version != 1 || b.Rules.Format != 2 || len(b.Rules.Policies) != 1 || b.Rules.Policies[0]["name"] != "test_allow_users" || b.Masks == nil || len(b.Masks) != 0 || b.PublishedBy != nil || b.PublishedAt == "" {
		t.Fatalf("policy = %+v, want version 1 with the test rule, no masks, no publisher", b)
	}

	// Tenant B's admin reads tenant B's policy: it names none of A's principals.
	recB := e.access(t, http.MethodGet, accessPath, "admin-b", "", "", "")
	if recB.Code != http.StatusOK || strings.Contains(recB.Body.String(), e.a.admin.PrincipalID.String()) || !strings.Contains(recB.Body.String(), e.b.admin.PrincipalID.String()) {
		t.Fatalf("tenant B GET = %d: %s", recB.Code, recB.Body)
	}

	// A user that is not an admin, and the lookalike of the admins group.
	for _, tok := range []string{"user-a", "lookalike-a"} {
		wantProblem(t, e.access(t, http.MethodGet, accessPath, tok, "", "", ""), http.StatusForbidden, problem.Forbidden)
	}

	// A type with no published version, an unknown type and an over-long key
	// give the one 404.
	e.noTestACL = true
	if r := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "widget-a", etBody("widget", "WGT")); r.Code != http.StatusCreated {
		t.Fatalf("create widget = %d: %s", r.Code, r.Body)
	}
	none := e.access(t, http.MethodGet, "/api/v1/entity-types/widget/access", "admin-a", "", "", "")
	unknown := e.access(t, http.MethodGet, "/api/v1/entity-types/nothing/access", "admin-a", "", "", "")
	long := e.access(t, http.MethodGet, "/api/v1/entity-types/"+strings.Repeat("k", 80)+"/access", "admin-a", "", "", "")
	for name, r := range map[string]*httptest.ResponseRecorder{"none published": none, "unknown": unknown, "over-long": long} {
		wantProblem(t, r, http.StatusNotFound, problem.NotFound)
		if r.Body.String() != unknown.Body.String() {
			t.Errorf("404 for %s differs from the unknown key's: %s vs %s", name, r.Body, unknown.Body)
		}
	}
	// Another tenant's key: tenant B has no widget.
	if r := e.access(t, http.MethodGet, "/api/v1/entity-types/widget/access", "admin-b", "", "", ""); r.Body.String() != unknown.Body.String() || r.Code != http.StatusNotFound {
		t.Errorf("tenant B reading tenant A's type = %d: %s", r.Code, r.Body)
	}
}

// covers: putEntityTypeAccess 200 412 428
func TestPutAccessPublishesTheNextVersionWithItsAuditEntry(t *testing.T) {
	e := newPatchEnv(t)
	e.noTestACL = true
	if r := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "widget-a", etBody("widget", "WGT")); r.Code != http.StatusCreated {
		t.Fatalf("create widget = %d: %s", r.Code, r.Body)
	}
	const path = "/api/v1/entity-types/widget/access"
	body := `{"rules": [{"id": "r1", "ops": ["read", "write"], "who": {"users": [` + uuidList(e.a.admin.PrincipalID, e.a.user.PrincipalID) + `], "groups": [` + uuidList(e.a.adminGroup) + `]},
		"where": [{"column": "state", "op": "in", "values": ["new"]}]}],
		"masks": [{"field": "note", "read": {"groups": [` + uuidList(e.a.adminGroup) + `]}, "write": {"groups": [` + uuidList(e.a.adminGroup) + `]}}]}`
	versions0, entries0 := e.aclCounts(t)

	// The first publish is based on W/"0": 200, version 1, its ETag.
	rec := e.access(t, http.MethodPut, path, "admin-a", "put-1", `W/"0"`, body)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `W/"1"` {
		t.Fatalf("first publish = %d ETag %q: %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	b := decodeAccess(t, rec)
	if b.Version != 1 || b.PublishedBy == nil || *b.PublishedBy != e.a.admin.PrincipalID.String() || len(b.Rules.Policies) != 1 || len(b.Masks) != 1 {
		t.Fatalf("published = %+v, want version 1 by the admin with one rule and one mask", b)
	}
	// GET returns what was published.
	if got := e.access(t, http.MethodGet, path, "admin-a", "", "", ""); got.Code != http.StatusOK || decodeAccess(t, got).Version != 1 || got.Header().Get("ETag") != `W/"1"` {
		t.Fatalf("GET after publish = %d: %s", got.Code, got.Body)
	}
	versions, entries := e.aclCounts(t)
	if versions != versions0+1 || entries != entries0+1 {
		t.Fatalf("acl versions %d -> %d, audit entries %d -> %d, want one of each", versions0, versions, entries0, entries)
	}
	var (
		action, source string
		before         *int64
		after          int64
		sum            []byte
		diff           *string
		actor          uuid.UUID
		subject, def   uuid.UUID
	)
	if err := e.super.QueryRow(t.Context(), `SELECT a.action, a.source, a.version_before, a.version_after, a.content_sha256, a.diff::text, a.actor_principal_id, a.subject_id, d.id
		FROM audit_log a JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.key = 'widget'
		WHERE a.tenant_id = $1 AND a.domain = 'config' AND a.subject_type = 'acl_policy' AND a.subject_id = d.id AND a.version_after = 1 AND a.action = 'publish'`,
		e.a.id).Scan(&action, &source, &before, &after, &sum, &diff, &actor, &subject, &def); err != nil {
		t.Fatalf("the publish has no audit entry: %v", err)
	}
	if source != "user" || before != nil || len(sum) != 32 || diff == nil || actor != e.a.admin.PrincipalID || subject != def {
		t.Errorf("audit entry: source %q before %v hash %d bytes diff %v actor %v, want a user entry for the admin with a hash and a diff", source, before, len(sum), diff, actor)
	}

	// Version 2 needs W/"1". A weak or strong form, and a list, are read the same.
	rec = e.access(t, http.MethodPut, path, "admin-a", "put-2", `"1"`, `{"rules": []}`)
	if rec.Code != http.StatusOK || decodeAccess(t, rec).Version != 2 || rec.Header().Get("ETag") != `W/"2"` {
		t.Fatalf("second publish = %d: %s", rec.Code, rec.Body)
	}
	if e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag") != `W/"2"` {
		t.Error("GET does not return the newest version")
	}

	// 428: no If-Match, or a star. 412: a stale one, with the current ETag.
	versions, entries = e.aclCounts(t)
	for name, im := range map[string]string{"missing": "", "star": "*"} {
		wantProblem(t, e.access(t, http.MethodPut, path, "admin-a", "nomatch-"+name, im, `{"rules": []}`), http.StatusPreconditionRequired, problem.IfMatchRequired)
	}
	for i, stale := range []string{`W/"1"`, `W/"0"`, `W/"3"`, `banana`, `W/"-1"`, `W/"01"`} {
		rec = e.access(t, http.MethodPut, path, "admin-a", fmt.Sprintf("stale-%d", i), stale, `{"rules": []}`)
		wantProblem(t, rec, http.StatusPreconditionFailed, problem.VersionConflict)
		if rec.Header().Get("ETag") != `W/"2"` || !strings.Contains(rec.Body.String(), `W/\"2\"`) {
			t.Errorf("If-Match %s: 412 ETag %q body %s, want the current W/\"2\"", stale, rec.Header().Get("ETag"), rec.Body)
		}
	}
	// A stale If-Match wins over a bad body: the version is checked first.
	wantProblem(t, e.access(t, http.MethodPut, path, "admin-a", "stale-bad", `W/"1"`, `{"nope": 1}`), http.StatusPreconditionFailed, problem.VersionConflict)
	if v, n := e.aclCounts(t); v != versions || n != entries {
		t.Errorf("refusals wrote: versions %d -> %d, entries %d -> %d", versions, v, entries, n)
	}
}

// covers: putEntityTypeAccess 200 409
func TestPutAccessReplayWithTheSameKeyWritesOneVersion(t *testing.T) {
	e := newPatchEnv(t)
	versions0, entries0 := e.aclCounts(t)
	body := `{"rules": [{"id": "r", "ops": ["read"], "who": {"users": [` + uuidList(e.a.admin.PrincipalID) + `]}}]}`
	first := e.access(t, http.MethodPut, accessPath, "admin-a", "replay", `W/"1"`, body)
	second := e.access(t, http.MethodPut, accessPath, "admin-a", "replay", `W/"1"`, body)
	if first.Code != http.StatusOK || second.Code != http.StatusOK || first.Body.String() != second.Body.String() || second.Header().Get("ETag") != `W/"2"` {
		t.Fatalf("first %d %s / replay %d %s (ETag %q)", first.Code, first.Body, second.Code, second.Body, second.Header().Get("ETag"))
	}
	if v, n := e.aclCounts(t); v != versions0+1 || n != entries0+1 {
		t.Errorf("after a replay: versions %d -> %d, entries %d -> %d, want exactly one of each", versions0, v, entries0, n)
	}
	// The same key with another body is refused as a reuse, and writes nothing.
	wantProblem(t, e.access(t, http.MethodPut, accessPath, "admin-a", "replay", `W/"1"`, `{"rules": []}`), http.StatusConflict, problem.IdempotencyKeyReuse)
	if v, _ := e.aclCounts(t); v != versions0+1 {
		t.Errorf("a key reuse wrote a version: %d", v)
	}
}

// covers: putEntityTypeAccess 400 403 404 422
func TestPutAccessRefusalsWriteNothing(t *testing.T) {
	e := newPatchEnv(t)
	own := uuidList(e.a.adminGroup)
	foreign := uuidList(e.b.adminGroup)
	rule := func(who, where string) string {
		if where != "" {
			where = `, "where": [` + where + `]`
		}
		return `{"rules": [{"id": "r", "ops": ["read"], "who": ` + who + where + `}]}`
	}
	mask := func(read, write string) string {
		return `{"rules": [], "masks": [{"field": "note", "read": ` + read + `, "write": ` + write + `}]}`
	}
	for i, tc := range []struct {
		name, body string
		want       string // "pointer rule"
	}{
		{"unknown column", rule(`{}`, `{"column": "priority", "op": "eq", "values": ["1"]}`), "/rules/0/where/0/column value"},
		{"unknown op", `{"rules": [{"id": "r", "ops": ["delete"], "who": {}}]}`, "/rules/0/ops/0 value"},
		{"unknown caller", rule(`{}`, `{"column": "assignee_id", "op": "eq", "caller": "boss"}`), "/rules/0/where/0/caller value"},
		{"unknown top-level key", `{"rules": [], "extra": 1}`, "/extra unknown_key"},
		{"duplicate rule id", `{"rules": [{"id": "r", "ops": ["read"], "who": {}}, {"id": "r", "ops": ["read"], "who": {}}]}`, "/rules/1/id duplicate"},
		{"group of another tenant", rule(`{"groups": [`+foreign+`]}`, ""), "/rules/0/who/groups/0 not_in_tenant"},
		{"group of no tenant", rule(`{"groups": ["`+missingGroup+`"]}`, ""), "/rules/0/who/groups/0 not_in_tenant"},
		{"user of another tenant", rule(`{"users": [`+uuidList(e.b.user.PrincipalID)+`]}`, ""), "/rules/0/who/users/0 not_in_tenant"},
		{"a group where a user belongs", rule(`{"users": [`+own+`]}`, ""), "/rules/0/who/users/0 not_in_tenant"},
		{"requester of another tenant in a condition", rule(`{"groups": [`+own+`]}`, `{"column": "requester_id", "op": "eq", "values": [`+uuidList(e.b.user.PrincipalID)+`]}`), "/rules/0/where/0/values/0 not_in_tenant"},
		{"assignee of another tenant in a condition", rule(`{"groups": [`+own+`]}`, `{"column": "assignee_id", "op": "in", "values": [`+uuidList(e.a.user.PrincipalID, e.b.admin.PrincipalID)+`]}`), "/rules/0/where/0/values/1 not_in_tenant"},
		{"assignment group of another tenant in a condition", rule(`{"groups": [`+own+`]}`, `{"column": "assignment_group_id", "op": "eq", "values": [`+foreign+`]}`), "/rules/0/where/0/values/0 not_in_tenant"},
		{"mask group of another tenant", mask(`{"groups": [`+foreign+`]}`, `{}`), "/masks/0/read/groups/0 not_in_tenant"},
		{"mask on a field the schema lacks", `{"rules": [], "masks": [{"field": "salary", "read": {}, "write": {}}]}`, "/masks/0/field field"},
		{"mask on a nested path", `{"rules": [], "masks": [{"field": "note/x", "read": {}, "write": {}}]}`, "/masks/0/field field"},
		{"mask read by the requester", mask(`{"requester": true}`, `{}`), "/masks/0/read/requester mask_subject"},
		{"mask read by the assignee", mask(`{"assignee": true}`, `{}`), "/masks/0/read/assignee mask_subject"},
		{"mask read by a share holder", mask(`{"shared": true}`, `{}`), "/masks/0/read/shared mask_subject"},
		{"mask write by the requester", mask(`{}`, `{"requester": true}`), "/masks/0/write/requester mask_subject"},
		{"mask write wider than read", mask(`{"groups": [`+own+`]}`, `{"groups": [`+own+`, `+uuidList(e.a.lookalikeGroup)+`]}`), "/masks/0/write/groups/1 mask_write"},
	} {
		versions, entries := e.aclCounts(t)
		rec := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("refuse-%d", i), `W/"1"`, tc.body)
		wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
		if got := pointerRules(t, rec); !containsStr(got, tc.want) {
			t.Errorf("%s: errors %v, want %q", tc.name, got, tc.want)
		}
		// The response names pointers and rules, never a value of the request,
		// in any encoding of the id (TICK-895). `instance` is dropped first
		// (withoutInstance, records_integration_test.go): it is
		// "urn:nava:request:" plus a 32-hex request id, the alphabet and length
		// of a dash-less UUID, so a dash-less match on the raw body would be
		// ambiguous. The other members are re-encoded by encoding/json, which
		// writes hex digits and dashes as plain ASCII, so an id the handler
		// escaped as \u00XX would still be found.
		body := withoutInstance(t, rec)
		for _, id := range []string{e.b.adminGroup.String(), e.b.user.PrincipalID.String(), e.b.admin.PrincipalID.String(), missingGroup} {
			for _, leak := range idEncodings(id) {
				if strings.Contains(body, leak) {
					t.Errorf("%s: the 422 body repeats %q (id %s): %s", tc.name, leak, id, rec.Body)
				}
			}
		}
		if v, n := e.aclCounts(t); v != versions || n != entries {
			t.Errorf("%s: wrote versions %d -> %d, entries %d -> %d", tc.name, versions, v, entries, n)
		}
	}
	// A body that is not a JSON object fails the contract's validator: 400, not
	// 422 (A3). Nothing is written, and the cases below it in this test still run.
	versions, entries := e.aclCounts(t)
	for i, body := range []string{`[]`, `"rules"`, `5`} {
		rec := e.access(t, http.MethodPut, accessPath, "admin-a", fmt.Sprintf("notobject-%d", i), `W/"1"`, body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("body %s = %d, want 400 validation_failed: %s", body, rec.Code, rec.Body)
			continue
		}
		wantProblem(t, rec, http.StatusBadRequest, problem.ValidationFailed)
	}
	if v, n := e.aclCounts(t); v != versions || n != entries {
		t.Errorf("a non-object body wrote: versions %d -> %d, entries %d -> %d", versions, v, entries, n)
	}
	// A foreign id and an id that does not exist are refused alike.
	a := e.access(t, http.MethodPut, accessPath, "admin-a", "alike-1", `W/"1"`, rule(`{"groups": [`+foreign+`]}`, ""))
	b := e.access(t, http.MethodPut, accessPath, "admin-a", "alike-2", `W/"1"`, rule(`{"groups": ["`+missingGroup+`"]}`, ""))
	// The bodies differ only in `instance`, the request id of each response:
	// compare status, code, detail and errors.
	if sa, sb := sameProblem(t, a), sameProblem(t, b); a.Code != b.Code || sa != sb {
		t.Errorf("foreign id %d %s vs unknown id %d %s: the 422 must be the same", a.Code, a.Body, b.Code, b.Body)
	}

	// Own-tenant ids of every kind are accepted.
	good := `{"rules": [{"id": "r", "ops": ["read", "write"], "who": {"groups": [` + own + `], "users": [` + uuidList(e.a.user.PrincipalID) + `]},
		"where": [{"column": "assignment_group_id", "op": "in", "values": [` + own + `]}, {"column": "requester_id", "op": "eq", "values": [` + uuidList(e.a.user.PrincipalID) + `]}]}],
		"masks": [{"field": "note", "read": {"groups": [` + own + `]}, "write": {}}]}`
	if rec := e.access(t, http.MethodPut, accessPath, "admin-a", "good", `W/"1"`, good); rec.Code != http.StatusOK {
		t.Fatalf("own-tenant ids = %d: %s", rec.Code, rec.Body)
	}

	// 403: not an admin, before the body or the version is looked at. 404: an
	// unknown type, before the body.
	versions, entries = e.aclCounts(t)
	for _, tok := range []string{"user-a", "lookalike-a"} {
		wantProblem(t, e.access(t, http.MethodPut, accessPath, tok, "403-"+tok, `W/"9"`, `{"nope": 1}`), http.StatusForbidden, problem.Forbidden)
	}
	// Tenant B's admin writes tenant B's type, so tenant A's group is a foreign id there.
	if rec := e.access(t, http.MethodPut, accessPath, "admin-b", "b-foreign", `W/"1"`, `{"rules": [{"id": "r", "ops": ["read"], "who": {"groups": [`+own+`]}}]}`); rec.Code != http.StatusUnprocessableEntity {
		t.Errorf("tenant B naming tenant A's group = %d, want 422: %s", rec.Code, rec.Body)
	}
	wantProblem(t, e.access(t, http.MethodPut, "/api/v1/entity-types/nothing/access", "admin-a", "404", `W/"0"`, `{"nope": 1}`), http.StatusNotFound, problem.NotFound)
	wantProblem(t, e.access(t, http.MethodPut, accessPath, "admin-a", "", `W/"2"`, `{"rules": []}`), http.StatusBadRequest, problem.ValidationFailed)
	if v, n := e.aclCounts(t); v != versions || n != entries {
		t.Errorf("403, 404 and 400 wrote: versions %d -> %d, entries %d -> %d", versions, v, entries, n)
	}
}

// A tenant admin of tenant B cannot publish for tenant A's type: the key is
// resolved in B's own tenant, so it is B's type that changes.
// covers: putEntityTypeAccess 200
func TestPutAccessAdminOfAnotherTenantChangesOnlyItsOwnTenant(t *testing.T) {
	e := newPatchEnv(t)
	versions, entries := e.aclCounts(t)
	rec := e.access(t, http.MethodPut, accessPath, "admin-b", "b-own", `W/"1"`, `{"rules": [{"id": "b", "ops": ["read"], "who": {"users": [`+uuidList(e.b.admin.PrincipalID)+`]}}]}`)
	if rec.Code != http.StatusOK || decodeAccess(t, rec).Version != 2 {
		t.Fatalf("tenant B publish = %d: %s", rec.Code, rec.Body)
	}
	if v, n := e.aclCounts(t); v != versions || n != entries {
		t.Errorf("tenant A changed: versions %d -> %d, entries %d -> %d", versions, v, entries, n)
	}
	if got := e.access(t, http.MethodGet, accessPath, "admin-a", "", "", ""); decodeAccess(t, got).Version != 1 {
		t.Errorf("tenant A's policy moved: %s", got.Body)
	}
}

// S12 D-3-22 (TICK-902, folding TICK-903): an ACL may grant the op internal,
// in a format-1 rule and in a format-2 policy, and it is stored and returned;
// an unknown op such as internals is a 422 at its pointer.
// covers: putEntityTypeAccess 200
func TestPutAccessGrantsInternal(t *testing.T) {
	e := newPatchEnv(t)
	admin := uuidList(e.a.admin.PrincipalID)
	f1 := `{"rules": [{"id": "desk", "ops": ["read", "write", "internal"], "who": {"users": [` + admin + `]}}]}`
	rec := e.access(t, http.MethodPut, accessPath, "admin-a", "internal-f1", `W/"1"`, f1)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"internal"`) {
		t.Fatalf("format 1 with internal = %d: %s", rec.Code, rec.Body)
	}
	f2 := `{"rules": {"format": 2, "conditions": [], "policies": [{"name": "notes", "ops": ["read", "internal"], "when": {"member_of": {"users": [` + admin + `]}}}]}}`
	rec = e.access(t, http.MethodPut, accessPath, "admin-a", "internal-f2", `W/"2"`, f2)
	if rec.Code != http.StatusOK || decodeAccess(t, rec).Version != 3 || !strings.Contains(rec.Body.String(), `"internal"`) {
		t.Fatalf("format 2 with internal = %d: %s", rec.Code, rec.Body)
	}
	versions, entries := e.aclCounts(t)
	bad := `{"rules": [{"id": "desk", "ops": ["internals"], "who": {"users": [` + admin + `]}}]}`
	rec = e.access(t, http.MethodPut, accessPath, "admin-a", "internals", `W/"3"`, bad)
	wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	if got := pointerRules(t, rec); !containsStr(got, "/rules/0/ops/0 value") {
		t.Errorf("internals: errors %v, want /rules/0/ops/0 value", got)
	}
	if v, n := e.aclCounts(t); v != versions || n != entries {
		t.Errorf("the refused publish wrote: versions %d -> %d, entries %d -> %d", versions, v, entries, n)
	}
}

func (e *etEnv) explain(t *testing.T, token, entity, record, user string) *httptest.ResponseRecorder {
	t.Helper()
	return e.access(t, http.MethodGet, fmt.Sprintf("/api/v1/access/explain?entity=%s&record=%s&user=%s", entity, record, user), token, "", "", "")
}

type explanation struct {
	Decision     string   `json:"decision"`
	RuleID       *string  `json:"rule_id"`
	ACLVersion   int      `json:"acl_version"`
	MaskedFields []string `json:"masked_fields"`
	Policy       *string  `json:"policy"`
	Trace        []struct {
		Policy, Condition string
		Value             bool
	} `json:"trace"`
	Invalid []struct{ Policy, Code, Pointer string } `json:"invalid"`
}

func decodeExplanation(t *testing.T, rec *httptest.ResponseRecorder) explanation {
	t.Helper()
	var x explanation
	if err := json.Unmarshal(rec.Body.Bytes(), &x); err != nil {
		t.Fatalf("not an explanation: %v: %s", err, rec.Body)
	}
	return x
}

// covers: explainAccess 200 400 403 404
func TestExplainAccessNamesTheRuleAndHidesWhatTheAdminCannotRead(t *testing.T) {
	e := newPatchEnv(t)
	rec := e.mustCreateRec(t, "user-a", "job", "explain-1", `{"short_description": "one"}`)
	recB := e.mustCreateRec(t, "user-b", "job", "explain-b", `{"short_description": "tenant B"}`)

	// Version 2: the admin and the user may read, and write; note is hidden
	// from everyone outside the admins group; code only the lookalike group (of
	// which the asking admin is not a member) may read.
	put := e.access(t, http.MethodPut, accessPath, "admin-a", "explain-put", `W/"1"`,
		`{"rules": [{"id": "r-desk", "ops": ["read", "write"], "who": {"users": [`+uuidList(e.a.admin.PrincipalID, e.a.user.PrincipalID)+`]}}],
		 "masks": [{"field": "note", "read": {"groups": [`+uuidList(e.a.adminGroup)+`]}, "write": {"groups": [`+uuidList(e.a.adminGroup)+`]}},
		           {"field": "code", "read": {"groups": [`+uuidList(e.a.lookalikeGroup)+`]}, "write": {"groups": [`+uuidList(e.a.lookalikeGroup)+`]}}]}`)
	if put.Code != http.StatusOK {
		t.Fatalf("publish = %d: %s", put.Code, put.Body)
	}

	// Allow: the granting rule's id and the ACL version.
	got := e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String())
	if got.Code != http.StatusOK {
		t.Fatalf("explain = %d: %s", got.Code, got.Body)
	}
	if x := decodeExplanation(t, got); x.Decision != "allow" || x.RuleID == nil || *x.RuleID != "r_desk" || x.ACLVersion != 2 {
		t.Errorf("allow = %+v, want allow by r_desk (the stored name of format-1 rule r-desk) at version 2", x)
	}
	// The policy is the converted rule's name, which the format-1 id r-desk
	// is not (a hyphen is not a valid name): it is derived, and r-desk stays
	// as rule_id.
	wantPolicy := authz.ConvertFormat1([]authz.Rule{{ID: "r-desk"}}).Policies[0].Name
	if x := decodeExplanation(t, got); x.Policy == nil || *x.Policy != wantPolicy || x.Invalid == nil || len(x.Invalid) != 0 {
		t.Errorf("allow = %+v, want policy %q and an empty invalid list", x, wantPolicy)
	}
	// The user is hidden note (not in the admins group) and code (not in the
	// lookalike group); the admin cannot read code itself, so only note shows.
	if x := decodeExplanation(t, got); len(x.MaskedFields) != 1 || x.MaskedFields[0] != "note" {
		t.Errorf("masked fields = %v, want [note]: code is a field the admin cannot read", x.MaskedFields)
	}
	if strings.Contains(got.Body.String(), "code") {
		t.Errorf("the explanation mentions a field the admin cannot read: %s", got.Body)
	}
	// The admin as target: reads note; code is hidden from it too, and from the asker.
	if x := decodeExplanation(t, e.explain(t, "admin-a", "job", rec.ID, e.a.admin.PrincipalID.String())); x.Decision != "allow" || len(x.MaskedFields) != 0 {
		t.Errorf("admin as target = %+v, want allow with no listed field", x)
	}
	// Deny: no rule names the lookalike, and rule_id is null, not omitted.
	deny := e.explain(t, "admin-a", "job", rec.ID, e.a.lookalike.PrincipalID.String())
	if x := decodeExplanation(t, deny); deny.Code != http.StatusOK || x.Decision != "deny" || x.RuleID != nil || x.ACLVersion != 2 {
		t.Errorf("deny = %d %+v, want deny with a null rule at version 2", deny.Code, x)
	}
	if x := decodeExplanation(t, deny); x.Policy != nil || x.Invalid == nil || x.Trace == nil {
		t.Errorf("deny = %+v, want no policy and empty, non-null trace and invalid lists", x)
	}
	if !strings.Contains(deny.Body.String(), `"rule_id":null`) {
		t.Errorf("deny body = %s, want rule_id null", deny.Body)
	}
	// The explanation is the enforcement: the lookalike really cannot read it,
	// and the user really can.
	if r := e.do(t, http.MethodGet, "/api/v1/records/job/"+rec.ID, "lookalike-a", "", ""); r.Code != http.StatusNotFound {
		t.Errorf("lookalike reads the record = %d, the explainer said deny", r.Code)
	}
	if r := e.do(t, http.MethodGet, "/api/v1/records/job/"+rec.ID, "user-a", "", ""); r.Code != http.StatusOK {
		t.Errorf("user reads the record = %d, the explainer said allow", r.Code)
	}

	// 404: another tenant's record, another tenant's user, an unknown record, an
	// unknown user, the wrong entity and malformed ids all give the same bytes.
	missing := e.explain(t, "admin-a", "job", uuid.NewString(), e.a.user.PrincipalID.String())
	wantProblem(t, missing, http.StatusNotFound, problem.NotFound)
	for name, r := range map[string]*httptest.ResponseRecorder{
		"record of tenant B":  e.explain(t, "admin-a", "job", recB.ID, e.a.user.PrincipalID.String()),
		"user of tenant B":    e.explain(t, "admin-a", "job", rec.ID, e.b.user.PrincipalID.String()),
		"unknown user":        e.explain(t, "admin-a", "job", rec.ID, uuid.NewString()),
		"wrong entity":        e.explain(t, "admin-a", "nothing", rec.ID, e.a.user.PrincipalID.String()),
		"malformed record":    e.explain(t, "admin-a", "job", "not-a-uuid", e.a.user.PrincipalID.String()),
		"malformed user":      e.explain(t, "admin-a", "job", rec.ID, "not-a-uuid"),
		"over-long entity":    e.explain(t, "admin-a", strings.Repeat("k", 80), rec.ID, e.a.user.PrincipalID.String()),
		"user is a group id":  e.explain(t, "admin-a", "job", rec.ID, e.a.adminGroup.String()),
		"record is a user id": e.explain(t, "admin-a", "job", e.a.user.PrincipalID.String(), e.a.user.PrincipalID.String()),
	} {
		if r.Code != http.StatusNotFound || r.Body.String() != missing.Body.String() {
			t.Errorf("%s = %d %s, want the same 404 as a missing record", name, r.Code, r.Body)
		}
	}
	// Tenant B's admin asking about tenant A's record gets the same 404.
	if r := e.explain(t, "admin-b", "job", rec.ID, e.b.user.PrincipalID.String()); r.Code != http.StatusNotFound || r.Body.String() != missing.Body.String() {
		t.Errorf("tenant B's admin asking about tenant A's record = %d %s", r.Code, r.Body)
	}

	// 403: not an admin, before any lookup.
	for _, tok := range []string{"user-a", "lookalike-a"} {
		wantProblem(t, e.explain(t, tok, "job", rec.ID, e.a.user.PrincipalID.String()), http.StatusForbidden, problem.Forbidden)
		wantProblem(t, e.explain(t, tok, "job", uuid.NewString(), uuid.NewString()), http.StatusForbidden, problem.Forbidden)
	}
	// 400: a missing parameter.
	wantProblem(t, e.access(t, http.MethodGet, "/api/v1/access/explain?entity=job&record="+rec.ID, "admin-a", "", "", ""), http.StatusBadRequest, problem.ValidationFailed)
}

// An empty policy allows nothing: the explainer says deny with a null rule and
// an empty (not absent) masked list. Version 0 (no policy) is the unit test.
// covers: explainAccess 200
func TestExplainAccessUnderAnEmptyPolicyDenies(t *testing.T) {
	e := newPatchEnv(t)
	rec := e.mustCreateRec(t, "user-a", "job", "explain-none", `{"short_description": "one"}`)
	// Replace the policy with an empty one: it allows nothing.
	if r := e.access(t, http.MethodPut, accessPath, "admin-a", "explain-empty", `W/"1"`, `{"rules": []}`); r.Code != http.StatusOK {
		t.Fatalf("publish = %d: %s", r.Code, r.Body)
	}
	x := decodeExplanation(t, e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String()))
	if x.Decision != "deny" || x.RuleID != nil || x.ACLVersion != 2 || x.MaskedFields == nil {
		t.Errorf("explanation under an empty policy = %+v", x)
	}
}

// Regression (contract amendment A3): an entity type's version 1 and its ACL
// version 1 written in one transaction. Both audit entries used to share the
// key (transaction, entity_definition, definition id, version 1) and the
// second append failed with a duplicate; the ACL has its own subject, acl_policy.
// The fixtures of the records pipeline do exactly this, and the transaction
// must stay one.
// covers: putEntityTypeAccess 200
func TestEntityTypeAndItsACLInOneTransactionHaveOneAuditEntryEach(t *testing.T) {
	e := newPatchEnv(t)
	err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		def := metadata.Definition{
			Key: "oneshot", NumberPrefix: "ONE", Schema: json.RawMessage(patchSchema), FixedColumns: map[string]string{"state": "state"},
			States: metadata.StateModel{Initial: "new", States: []string{"new", "closed"}, Transitions: []metadata.Transition{{From: "new", To: "closed"}}},
		}
		if _, err := (entitytypes.Store{}).Create(t.Context(), tx, e.a.id, entitytypes.NewInput{Name: "One shot", PublishedBy: e.a.admin.PrincipalID, Definition: def}); err != nil {
			return err
		}
		_, err := acltest.Publish(t.Context(), tx, "oneshot", acltest.AllowUsers(e.a.admin.PrincipalID))
		return err
	})
	if err != nil {
		t.Fatalf("type and ACL in one transaction: %v", err)
	}
	for subject, want := range map[string]int{"entity_definition": 1, "acl_policy": 1} {
		var n int
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM audit_log a JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.subject_id
			WHERE a.tenant_id = $1 AND d.key = 'oneshot' AND a.subject_type = $2 AND a.version_after = 1`, e.a.id, subject).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n != want {
			t.Errorf("%d %s entries at version 1, want %d", n, subject, want)
		}
	}
}

// missingGroup is a well-formed group id that exists in no tenant. Match it
// whole: a short tail such as "dead" can occur in the random hex request id of
// the problem's `instance` and fail the test about 1 run in 100.
const missingGroup = "00000000-0000-4000-8000-00000000dead"

// sameProblem is a problem response without its per-request `instance`: its
// status, code, title, detail and errors, as one comparable string.
func sameProblem(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var p struct {
		Status int             `json:"status"`
		Code   string          `json:"code"`
		Title  string          `json:"title"`
		Detail string          `json:"detail"`
		Errors json.RawMessage `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("not a problem: %v: %s", err, rec.Body)
	}
	return fmt.Sprintf("%d %s %q %q %s", p.Status, p.Code, p.Title, p.Detail, p.Errors)
}

// idEncodings lists the forms a UUID could be echoed in: canonical, dash-less,
// and the upper-case of both.
func idEncodings(id string) []string {
	lower := strings.ToLower(id)
	bare := strings.ReplaceAll(lower, "-", "")
	return []string{lower, bare, strings.ToUpper(lower), strings.ToUpper(bare)}
}

// A group or user of this tenant that has been tombstoned is refused like an
// unknown id: the same 422 body, and nothing written (TICK-642).
// covers: putEntityTypeAccess 422
func TestPutAccessRefusesATombstonedGroupOrUserLikeAnUnknownId(t *testing.T) {
	e := newPatchEnv(t)
	rule := func(who string) string {
		return `{"rules": [{"id": "r", "ops": ["read"], "who": ` + who + `}]}`
	}
	// A tombstoned group or principal may not keep memberships (the live FKs).
	for _, q := range []struct {
		sql string
		id  uuid.UUID
	}{
		{"DELETE FROM group_members WHERE tenant_id = $1 AND group_id = $2", e.a.lookalikeGroup},
		{"DELETE FROM group_members WHERE tenant_id = $1 AND principal_id = $2", e.a.user.PrincipalID},
	} {
		if _, err := e.super.Exec(t.Context(), q.sql, e.a.id, q.id); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := e.super.Exec(t.Context(), "UPDATE groups SET deleted_at = now() WHERE tenant_id = $1 AND id = $2", e.a.id, e.a.lookalikeGroup); err != nil {
		t.Fatal(err)
	}
	if _, err := e.super.Exec(t.Context(), "UPDATE principals SET enabled = false, deleted_at = now() WHERE tenant_id = $1 AND id = $2", e.a.id, e.a.user.PrincipalID); err != nil {
		t.Fatal(err)
	}
	dead := "00000000-0000-4000-8000-00000000dead"
	for _, tc := range []struct{ name, kind, tombstoned, pointer string }{
		{"tombstoned group", "groups", e.a.lookalikeGroup.String(), "/rules/0/who/groups/0 not_in_tenant"},
		{"tombstoned user", "users", e.a.user.PrincipalID.String(), "/rules/0/who/users/0 not_in_tenant"},
	} {
		versions, entries := e.aclCounts(t)
		got := e.access(t, http.MethodPut, accessPath, "admin-a", "tomb-"+tc.kind, `W/"1"`, rule(`{"`+tc.kind+`": ["`+tc.tombstoned+`"]}`))
		unknown := e.access(t, http.MethodPut, accessPath, "admin-a", "unk-"+tc.kind, `W/"1"`, rule(`{"`+tc.kind+`": ["`+dead+`"]}`))
		wantProblem(t, got, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
		if p := pointerRules(t, got); !containsStr(p, tc.pointer) {
			t.Errorf("%s: errors %v, want %q", tc.name, p, tc.pointer)
		}
		if got.Code != unknown.Code || sameProblem(t, got) != sameProblem(t, unknown) {
			t.Errorf("%s: %d %s differs from the unknown id's %d %s", tc.name, got.Code, got.Body, unknown.Code, unknown.Body)
		}
		if v, n := e.aclCounts(t); v != versions || n != entries {
			t.Errorf("%s: wrote versions %d -> %d, entries %d -> %d", tc.name, versions, v, entries, n)
		}
	}
}

// ADR-012-A1 A1-10 (TICK-1418): when the decision reads a field masked from
// the asking admin, the explainer answers 400 masked_field with no decision,
// no trace and no field named; otherwise it would tell the admin one bit of
// the masked value per call. job maps its state property to the state column.
// covers: explainAccess 200 400
func TestExplainAccessRefusesADecisionThatReadsAFieldMaskedFromTheAdmin(t *testing.T) {
	e := newPatchEnv(t)
	rec := e.mustCreateRec(t, "user-a", "job", "explain-masked", `{"short_description": "one"}`)
	// Both explain targets are in who, so each one's planned read tree tests
	// state: a target outside who plans to nothing, and a decision that reads
	// no masked field is given (A1-10 is about the planned tree).
	users := uuidList(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID)
	byState := `"rules": [{"id": "r-new", "ops": ["read", "write"], "who": {"users": [` + users + `]},
		"where": [{"column": "state", "op": "in", "values": ["new"]}]}]`
	stateMask := func(group uuid.UUID) string {
		return `"masks": [{"field": "state", "read": {"groups": [` + uuidList(group) + `]}, "write": {"groups": [` + uuidList(group) + `]}}]`
	}
	publish := func(etag, idem, body string) {
		t.Helper()
		if r := e.access(t, http.MethodPut, accessPath, "admin-a", idem, etag, body); r.Code != http.StatusOK {
			t.Fatalf("publish %s = %d: %s", idem, r.Code, r.Body)
		}
	}

	// Version 2: read depends on state, and state is hidden from the asking
	// admin (only the lookalike group reads it).
	publish(`W/"1"`, "masked-v2", `{`+byState+`, `+stateMask(e.a.lookalikeGroup)+`}`)
	for _, target := range []uuid.UUID{e.a.user.PrincipalID, e.a.lookalike.PrincipalID} {
		got := e.explain(t, "admin-a", "job", rec.ID, target.String())
		wantProblem(t, got, http.StatusBadRequest, problem.MaskedField)
		body := got.Body.String()
		for _, leak := range []string{`"decision"`, `"trace"`, `"policy"`, `"rule_id"`, `"state"`, `"errors"`} {
			if strings.Contains(body, leak) {
				t.Errorf("masked_field body for %s carries %s: %s", target, leak, body)
			}
		}
	}

	// Version 3: the same rules, with state readable by the admins group: the
	// same request is answered as today.
	publish(`W/"2"`, "masked-v3", `{`+byState+`, `+stateMask(e.a.adminGroup)+`}`)
	got := e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String())
	if got.Code != http.StatusOK {
		t.Fatalf("explain with state readable = %d: %s", got.Code, got.Body)
	}
	if x := decodeExplanation(t, got); x.Decision != "allow" || x.ACLVersion != 3 {
		t.Errorf("explain with state readable = %+v, want allow at version 3", x)
	}

	// Version 4: state hidden from the admin again, but no rule reads it:
	// the decision does not depend on the masked field, so it is given.
	publish(`W/"3"`, "masked-v4", `{"rules": [{"id": "r-desk", "ops": ["read"], "who": {"users": [`+users+`]}}], `+stateMask(e.a.lookalikeGroup)+`}`)
	got = e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String())
	if got.Code != http.StatusOK {
		t.Fatalf("explain with a mask no rule reads = %d: %s", got.Code, got.Body)
	}
	if x := decodeExplanation(t, got); x.Decision != "allow" || len(x.MaskedFields) != 0 {
		t.Errorf("explain with a mask no rule reads = %+v, want allow listing no field the admin cannot read", x)
	}

	// Version 5: only an internal rule reads state: the internal answer is a
	// decision too, so it is refused as well.
	publish(`W/"4"`, "masked-v5", `{"rules": [{"id": "r-desk", "ops": ["read"], "who": {"users": [`+users+`]}},
		{"id": "r-notes", "ops": ["internal"], "who": {"users": [`+users+`]}, "where": [{"column": "state", "op": "eq", "values": ["new"]}]}], `+stateMask(e.a.lookalikeGroup)+`}`)
	wantProblem(t, e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String()), http.StatusBadRequest, problem.MaskedField)

	// Version 6: the target is let in by member_of, so the decision does not
	// depend on state, but the trace would still say whether is_new holds.
	publish(`W/"5"`, "masked-v6", `{"rules": {"format": 2,
		"conditions": [{"name": "is_new", "expr": {"cmp": {"column": "state", "op": "in", "values": ["new"]}}}],
		"policies": [{"name": "p_read", "ops": ["read"], "when": {"any": [{"member_of": {"users": [`+users+`]}}, {"ref": "is_new"}]}}]}, `+stateMask(e.a.lookalikeGroup)+`}`)
	got = e.explain(t, "admin-a", "job", rec.ID, e.a.user.PrincipalID.String())
	wantProblem(t, got, http.StatusBadRequest, problem.MaskedField)
	for _, leak := range []string{`"decision"`, `"trace"`, `is_new`} {
		if strings.Contains(got.Body.String(), leak) {
			t.Errorf("masked_field body carries %s: %s", leak, got.Body)
		}
	}
}
