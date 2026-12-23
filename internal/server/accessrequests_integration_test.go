//go:build integration

// TICK-1422 (ADR-012-A1 A1-7, A1-8, A1-11, A1-12): the two-person rule over
// HTTP, through the real handler, as nava_app against real PostgreSQL. The
// engine's own rules are TICK-1420's tests (two_person_integration_test.go).

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

const (
	crPath      = "/api/v1/access-change-requests"
	crFilePath  = "/api/v1/entity-types/job/access-change-requests"
	crPutPath   = "/api/v1/entity-types/job/access"
	settingPath = "/api/v1/tenant/settings/access-two-person"
)

// apiEnv is tpEnv with tokens for the second admin of each tenant.
type apiEnv struct{ *tpEnv }

func newAPIEnv(t *testing.T) apiEnv {
	t.Helper()
	e := newTPEnv(t)
	for token, who := range map[string]struct {
		tn etTenant
		id uuid.UUID
	}{"bob-a": {e.a, e.bob}, "bob-b": {e.b, e.bobB}} {
		e.tokens[token] = identity.Principal{TenantID: who.tn.id, PrincipalID: who.id, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{who.tn.adminGroup}}
	}
	return apiEnv{e}
}

// users writes the body members of a policy that lets the users read and
// write.
func readWrite(ids ...uuid.UUID) string {
	return fmt.Sprintf(`"document": {"format": 2, "conditions": [], "policies": [{"name": "test_allow_users", "ops": ["read", "write"], "when": %s}]}, "masks": []`, users(ids...))
}

// widening adds bob to version 1's readers.
func (e apiEnv) widening() string {
	return "{" + readWrite(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob) + `, "base_acl_version": 1}`
}

type crBody struct {
	ID             uuid.UUID              `json:"id"`
	Kind           string                 `json:"kind"`
	EntityType     *string                `json:"entity_type"`
	BaseACLVersion *int                   `json:"base_acl_version"`
	Document       json.RawMessage        `json:"document"`
	Reasons        []problem.ChangeReason `json:"reasons"`
	RequestedBy    uuid.UUID              `json:"requested_by"`
	AIRunID        *uuid.UUID             `json:"ai_run_id"`
	State          string                 `json:"state"`
	Expired        bool                   `json:"expired"`
	Stale          bool                   `json:"stale"`
	DecidedBy      *uuid.UUID             `json:"decided_by"`
	AppliedVersion *int                   `json:"applied_version"`
}

func decodeInto[T any](t *testing.T, rec *httptest.ResponseRecorder, status int) T {
	t.Helper()
	var out T
	if rec.Code != status {
		t.Fatalf("status = %d, want %d: %s", rec.Code, status, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", rec.Body, err)
	}
	return out
}

func (e apiEnv) post(t *testing.T, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodPost, path, token, uuid.NewString(), body)
}

func (e apiEnv) filed(t *testing.T) crBody {
	t.Helper()
	return decodeInto[crBody](t, e.post(t, crFilePath, "admin-a", e.widening()), http.StatusCreated)
}

func (e apiEnv) decide(t *testing.T, id uuid.UUID, verb, token string) *httptest.ResponseRecorder {
	t.Helper()
	return e.post(t, crPath+"/"+id.String()+":"+verb, token, "")
}

// written counts what a refused request must not add to.
func (e apiEnv) written(t *testing.T) string {
	t.Helper()
	return fmt.Sprintf("requests %d, versions %d, audit %d",
		e.count(t, "SELECT count(*) FROM access_change_request"),
		e.count(t, "SELECT count(*) FROM acl_versions"),
		e.count(t, "SELECT count(*) FROM audit_log"))
}

func (e apiEnv) refused(t *testing.T, rec func() *httptest.ResponseRecorder, status int, code problem.Code) etProblem {
	t.Helper()
	before := e.written(t)
	p := wantProblem(t, rec(), status, code)
	if after := e.written(t); after != before {
		t.Errorf("a %s wrote: before %s, after %s", code, before, after)
	}
	return p
}

// The first ADR-012-A1 scenario: a widening PUT with the setting on is 409
// with its reasons and writes nothing; a narrowing one publishes.
//
// covers: putEntityTypeAccess 409
func TestTick1422WideningPutNeedsASecondAdmin(t *testing.T) {
	e := newAPIEnv(t)
	body := "{" + strings.Replace(readWrite(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob), `"document"`, `"rules"`, 1) + "}"
	before := e.written(t)
	rec := e.doIfMatch(t, http.MethodPut, crPutPath, "admin-a", uuid.NewString(), `W/"1"`, body)
	p := decodeInto[struct {
		Code    problem.Code           `json:"code"`
		Reasons []problem.ChangeReason `json:"reasons"`
	}](t, rec, http.StatusConflict)
	if p.Code != problem.SecondApprovalRequired || len(p.Reasons) == 0 || !strings.HasPrefix(p.Reasons[0].Pointer, "/rules/") {
		t.Errorf("409 = %s", rec.Body)
	}
	if after := e.written(t); after != before {
		t.Errorf("a refused PUT wrote: %s, then %s", before, after)
	}
	narrower := "{" + strings.Replace(readWrite(e.a.admin.PrincipalID), `"document"`, `"rules"`, 1) + `, "ai_run_id": null}`
	if rec := e.doIfMatch(t, http.MethodPut, crPutPath, "admin-a", uuid.NewString(), `W/"1"`, narrower); rec.Code != http.StatusOK {
		t.Errorf("narrowing = %d: %s", rec.Code, rec.Body)
	}
}

// An AI run cannot be checked until S56.
//
// covers: createAccessChangeRequest 422
func TestTick1422AIRunIDIsRefused(t *testing.T) {
	e := newAPIEnv(t)
	run := `, "ai_run_id": "` + uuid.NewString() + `"}`
	put := "{" + strings.Replace(readWrite(e.a.admin.PrincipalID), `"document"`, `"rules"`, 1) + run
	e.refused(t, func() *httptest.ResponseRecorder {
		return e.doIfMatch(t, http.MethodPut, crPutPath, "admin-a", uuid.NewString(), `W/"1"`, put)
	}, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	file := strings.TrimSuffix(e.widening(), "}") + run
	e.refused(t, func() *httptest.ResponseRecorder { return e.post(t, crFilePath, "admin-a", file) },
		http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
}

// covers: createAccessChangeRequest 201 403 404 409 412 422
func TestTick1422FileAChangeRequest(t *testing.T) {
	e := newAPIEnv(t)
	etCreateIncident(t, e.etEnv) // a type that only tenant A has
	key := uuid.NewString()
	first := e.do(t, http.MethodPost, crFilePath, "admin-a", key, e.widening())
	got := decodeInto[crBody](t, first, http.StatusCreated)
	if got.State != "pending" || got.Kind != "acl" || got.EntityType == nil || *got.EntityType != "job" || got.AIRunID != nil ||
		got.RequestedBy != e.a.admin.PrincipalID || got.BaseACLVersion == nil || *got.BaseACLVersion != 1 || len(got.Reasons) == 0 {
		t.Errorf("filed = %s", first.Body)
	}
	before := e.written(t)
	if again := e.do(t, http.MethodPost, crFilePath, "admin-a", key, e.widening()); again.Code != http.StatusCreated || again.Body.String() != first.Body.String() {
		t.Errorf("replay = %d: %s", again.Code, again.Body)
	}
	if after := e.written(t); after != before {
		t.Errorf("the replay wrote: %s, then %s", before, after)
	}
	cases := []struct {
		name, path, token, body string
		status                  int
		code                    problem.Code
	}{
		{"not an admin", crFilePath, "user-a", e.widening(), http.StatusForbidden, problem.Forbidden},
		{"unknown type", "/api/v1/entity-types/nope/access-change-requests", "admin-a", e.widening(), http.StatusNotFound, problem.NotFound},
		{"another tenant's type", "/api/v1/entity-types/incident/access-change-requests", "admin-b", e.widening(), http.StatusNotFound, problem.NotFound},
		{"stale base", crFilePath, "admin-a", strings.Replace(e.widening(), `"base_acl_version": 1`, `"base_acl_version": 0`, 1), http.StatusPreconditionFailed, problem.VersionConflict},
		{"narrowing", crFilePath, "admin-a", "{" + readWrite(e.a.admin.PrincipalID) + `, "base_acl_version": 1}`, http.StatusConflict, problem.NotWidening},
		{"a user of another tenant", crFilePath, "admin-a", "{" + readWrite(e.b.user.PrincipalID) + `, "base_acl_version": 1}`, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy},
		{"a mask of no field", crFilePath, "admin-a", strings.Replace(e.widening(), `"masks": []`, `"masks": [{"field": "nope", "read": {"users": []}}]`, 1), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy},
		{"no base", crFilePath, "admin-a", "{" + readWrite(e.a.admin.PrincipalID) + "}", http.StatusUnprocessableEntity, problem.InvalidAccessPolicy},
		{"an unknown operation", crFilePath, "admin-a", strings.Replace(e.widening(), `"ops": ["read", "write"]`, `"ops": ["fly"]`, 1), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy},
		{"an unknown member", crFilePath, "admin-a", strings.Replace(e.widening(), "{", `{"tenant_id": "x", `, 1), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			e.refused(t, func() *httptest.ResponseRecorder { return e.post(t, c.path, c.token, c.body) }, c.status, c.code)
		})
	}
}

// A request filed with format-1 rules is stored as format 2, and its reasons
// point into what the API returns (TICK-1420 item 8).
func TestTick1422ReasonsPointIntoTheStoredDocument(t *testing.T) {
	e := newAPIEnv(t)
	body := fmt.Sprintf(`{"document": [{"id": "test_allow_users", "ops": ["read", "write"], "who": {"users": [%s]}}], "masks": [], "base_acl_version": 1}`,
		uuidList(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.bob))
	filed := decodeInto[crBody](t, e.post(t, crFilePath, "admin-a", body), http.StatusCreated)
	got := decodeInto[crBody](t, e.do(t, http.MethodGet, crPath+"/"+filed.ID.String(), "admin-a", "", ""), http.StatusOK)
	if len(got.Reasons) == 0 || !strings.HasPrefix(got.Reasons[0].Pointer, "/rules/policies/0") || !strings.Contains(string(got.Document), `"policies"`) {
		t.Errorf("request = %+v", got)
	}
}

// covers: approveAccessChangeRequest 200 403 404 409
func TestTick1422Approve(t *testing.T) {
	e := newAPIEnv(t)
	r := e.filed(t)
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "admin-a") }, http.StatusForbidden, problem.ApproverIsRequester)
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "user-a") }, http.StatusForbidden, problem.Forbidden)
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-b") }, http.StatusNotFound, problem.NotFound)
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, uuid.New(), "approve", "bob-a") }, http.StatusNotFound, problem.NotFound)

	key := uuid.NewString()
	path := crPath + "/" + r.ID.String() + ":approve"
	first := e.do(t, http.MethodPost, path, "bob-a", key, "")
	pub := decodeInto[struct {
		Version     int       `json:"version"`
		PublishedBy uuid.UUID `json:"published_by"`
	}](t, first, http.StatusOK)
	if pub.Version != 2 || pub.PublishedBy != e.bob || first.Header().Get("ETag") != `W/"2"` {
		t.Errorf("approved = %d %s %s", first.Code, first.Header().Get("ETag"), first.Body)
	}
	before := e.written(t)
	if again := e.do(t, http.MethodPost, path, "bob-a", key, ""); again.Code != http.StatusOK || again.Body.String() != first.Body.String() {
		t.Errorf("replay = %d: %s", again.Code, again.Body)
	}
	if after := e.written(t); after != before {
		t.Errorf("the replay wrote: %s, then %s", before, after)
	}
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-a") }, http.StatusConflict, problem.RequestDecided)
}

// Who counts as a person (ADR-012-E1), and the refusals of time and change.
func TestTick1422ApproveRefusals(t *testing.T) {
	e := newAPIEnv(t)
	r := e.filed(t)
	refuse := func(name string, status int, code problem.Code, sql string, args ...any) {
		t.Run(name, func(t *testing.T) {
			e.sql(t, sql, args...)
			e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-a") }, status, code)
		})
	}
	const email = "UPDATE principals SET email = $2 WHERE id = $1"
	refuse("requester without email", http.StatusForbidden, problem.ApproverNotSeparate, email, e.a.admin.PrincipalID, nil)
	e.sql(t, email, e.a.admin.PrincipalID, "alice@a.test")
	refuse("approver with a blank email", http.StatusForbidden, problem.ApproverNotSeparate, email, e.bob, "  ")
	e.sql(t, email, e.bob, "bob@second.test")
	refuse("an integration approver", http.StatusForbidden, problem.Forbidden, "UPDATE principals SET kind = 'integration' WHERE id = $1", e.bob)
	e.sql(t, "UPDATE principals SET kind = 'user' WHERE id = $1", e.bob)
	// The request is backdated, so bob's membership must be older still.
	e.sql(t, "UPDATE group_members SET added_at = now() - interval '3 days' WHERE principal_id = $1", e.bob)
	refuse("expired", http.StatusConflict, problem.RequestExpired,
		"UPDATE access_change_request SET created_at = now() - interval '2 days', expires_at = now() - interval '1 day' WHERE id = $1", r.ID)
	list := decodeInto[struct{ Items []crBody }](t, e.do(t, http.MethodGet, crPath, "admin-a", "", ""), http.StatusOK)
	if len(list.Items) != 1 || !list.Items[0].Expired || list.Items[0].Stale {
		t.Errorf("an expired request lists as %+v", list.Items)
	}
}

func TestTick1422StaleRequest(t *testing.T) {
	e := newAPIEnv(t)
	r := e.filed(t)
	narrower := "{" + strings.Replace(readWrite(e.a.admin.PrincipalID, e.a.user.PrincipalID), `"document"`, `"rules"`, 1) + "}"
	if rec := e.doIfMatch(t, http.MethodPut, crPutPath, "admin-a", uuid.NewString(), `W/"1"`, narrower); rec.Code != http.StatusOK {
		t.Fatalf("narrow = %d: %s", rec.Code, rec.Body)
	}
	got := decodeInto[crBody](t, e.do(t, http.MethodGet, crPath+"/"+r.ID.String(), "admin-a", "", ""), http.StatusOK)
	if !got.Stale || got.Expired {
		t.Errorf("request = %+v", got)
	}
	e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-a") }, http.StatusConflict, problem.RequestStale)
}

func TestTick1422AnIntegrationFilesNothing(t *testing.T) {
	e := newAPIEnv(t)
	e.sql(t, "UPDATE principals SET kind = 'integration' WHERE id = $1", e.a.admin.PrincipalID)
	e.refused(t, func() *httptest.ResponseRecorder { return e.post(t, crFilePath, "admin-a", e.widening()) },
		http.StatusForbidden, problem.RequesterNotUser)
}

// A field the definition no longer has is refused when a request is filed and
// when one filed before is approved.
//
// The same holds for a property a policy lets its subject write and for a
// state a transition policy names.
//
// covers: approveAccessChangeRequest 422
func TestTick1422RemovedFieldRefusesFilingAndApproval(t *testing.T) {
	const (
		dropNote = "schema = (schema::jsonb #- '{properties,note}')::text::json, " +
			"schema_sha256 = sha256(convert_to((schema::jsonb #- '{properties,note}')::text, 'UTF8'))"
		dropClosed = `states = '{"initial": "new", "states": ["new"], "transitions": []}'::jsonb`
	)
	for name, c := range map[string]struct {
		body   func(e apiEnv) string
		change string
	}{
		"mask field": {func(e apiEnv) string {
			return strings.Replace(e.widening(), `"masks": []`, fmt.Sprintf(`"masks": [{"field": "note", "read": {"users": [%[1]s]}, "write": {"users": [%[1]s]}}]`, uuidList(e.a.admin.PrincipalID)), 1)
		}, dropNote},
		"policy field": {func(e apiEnv) string {
			return strings.Replace(e.widening(), `"ops": ["read", "write"]`, `"ops": ["read", "write"], "fields": ["note"]`, 1)
		}, dropNote},
		"transition target": {func(e apiEnv) string {
			return strings.Replace(e.widening(), `"policies": [`,
				fmt.Sprintf(`"policies": [{"name": "test_close", "ops": ["transition"], "to": ["closed"], "when": %s}, `, users(e.bob)), 1)
		}, dropClosed},
	} {
		t.Run(name, func(t *testing.T) {
			e := newAPIEnv(t)
			body := c.body(e)
			r := decodeInto[crBody](t, e.post(t, crFilePath, "admin-a", body), http.StatusCreated)
			e.sql(t, "UPDATE entity_definition_versions v SET "+c.change+
				" FROM entity_definitions d WHERE d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.key = 'job' AND d.tenant_id = $1", e.a.id)
			e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, "approve", "bob-a") }, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
			e.refused(t, func() *httptest.ResponseRecorder { return e.post(t, crFilePath, "admin-a", body) }, http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
			if s := e.state(t, r.ID); s != "pending" {
				t.Errorf("state = %s", s)
			}
		})
	}
}

// covers: rejectAccessChangeRequest 200 403 404 409
// covers: withdrawAccessChangeRequest 200 403 404 409
func TestTick1422RejectAndWithdraw(t *testing.T) {
	e := newAPIEnv(t)
	for _, c := range []struct{ verb, by, state string }{{"reject", "bob-a", "rejected"}, {"withdraw", "admin-a", "withdrawn"}} {
		t.Run(c.verb, func(t *testing.T) {
			r := e.filed(t)
			e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, c.verb, "user-a") }, http.StatusForbidden, problem.Forbidden)
			e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, c.verb, "admin-b") }, http.StatusNotFound, problem.NotFound)
			if c.verb == "withdraw" {
				e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, c.verb, "bob-a") }, http.StatusForbidden, problem.Forbidden)
			}
			got := decodeInto[crBody](t, e.decide(t, r.ID, c.verb, c.by), http.StatusOK)
			if got.State != c.state || got.DecidedBy == nil {
				t.Errorf("%s = %+v", c.verb, got)
			}
			e.refused(t, func() *httptest.ResponseRecorder { return e.decide(t, r.ID, c.verb, c.by) }, http.StatusConflict, problem.RequestDecided)
		})
	}
}

// covers: listAccessChangeRequests 200 400 403
// covers: getAccessChangeRequest 200 403 404
func TestTick1422ListAndGet(t *testing.T) {
	e := newAPIEnv(t)
	for range 51 {
		e.filed(t)
	}
	type page struct {
		Items      []crBody `json:"items"`
		NextCursor *string  `json:"next_cursor"`
	}
	first := decodeInto[page](t, e.do(t, http.MethodGet, crPath+"?state=pending&entity_type=job", "admin-a", "", ""), http.StatusOK)
	if len(first.Items) != 50 || first.NextCursor == nil {
		t.Fatalf("first page: %d items, cursor %v", len(first.Items), first.NextCursor)
	}
	second := decodeInto[page](t, e.do(t, http.MethodGet, crPath+"?state=pending&entity_type=job&cursor="+*first.NextCursor, "admin-a", "", ""), http.StatusOK)
	if len(second.Items) != 1 || second.NextCursor != nil || second.Items[0].ID == first.Items[49].ID {
		t.Errorf("second page: %+v", second)
	}
	for _, q := range []string{"?state=approved", "?entity_type=nope"} {
		if got := decodeInto[page](t, e.do(t, http.MethodGet, crPath+q, "admin-a", "", ""), http.StatusOK); len(got.Items) != 0 {
			t.Errorf("%s gave %d items", q, len(got.Items))
		}
	}
	wantProblem(t, e.do(t, http.MethodGet, crPath+"?cursor="+*first.NextCursor, "admin-a", "", ""), http.StatusBadRequest, problem.InvalidCursor)
	wantProblem(t, e.do(t, http.MethodGet, crPath+"?state=open", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.do(t, http.MethodGet, crPath, "user-a", "", ""), http.StatusForbidden, problem.Forbidden)
	if got := decodeInto[page](t, e.do(t, http.MethodGet, crPath, "admin-b", "", ""), http.StatusOK); len(got.Items) != 0 {
		t.Errorf("tenant B sees %d of A's requests", len(got.Items))
	}
	one := crPath + "/" + first.Items[0].ID.String()
	decodeInto[crBody](t, e.do(t, http.MethodGet, one, "bob-a", "", ""), http.StatusOK)
	wantProblem(t, e.do(t, http.MethodGet, one, "user-a", "", ""), http.StatusForbidden, problem.Forbidden)
	wantProblem(t, e.do(t, http.MethodGet, one, "admin-b", "", ""), http.StatusNotFound, problem.NotFound)
}

// covers: getTenantAccessTwoPerson 200 403
// covers: putTenantAccessTwoPerson 200 403 409 412 422 428
// covers: createAccessSettingChangeRequest 201 403 409 422
func TestTick1422TwoPersonSetting(t *testing.T) {
	e := newAPIEnv(t)
	get := e.do(t, http.MethodGet, settingPath, "admin-a", "", "")
	if get.Code != http.StatusOK || strings.TrimSpace(get.Body.String()) != `{"enabled":true}` {
		t.Fatalf("get = %d %s", get.Code, get.Body)
	}
	on := get.Header().Get("ETag")
	put := func(token, ifMatch, body string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			return e.doIfMatch(t, http.MethodPut, settingPath, token, uuid.NewString(), ifMatch, body)
		}
	}
	e.refused(t, put("user-a", on, `{"enabled": false}`), http.StatusForbidden, problem.Forbidden)
	wantProblem(t, e.do(t, http.MethodGet, settingPath, "user-a", "", ""), http.StatusForbidden, problem.Forbidden)
	e.refused(t, put("admin-a", "", `{"enabled": false}`), http.StatusPreconditionRequired, problem.IfMatchRequired)
	e.refused(t, put("admin-a", on, `{"enabled": "no"}`), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	e.refused(t, put("admin-a", `"stale"`, `{"enabled": false}`), http.StatusPreconditionFailed, problem.VersionConflict)
	e.refused(t, put("admin-a", on, `{"enabled": false}`), http.StatusConflict, problem.SecondApprovalRequired)

	file := func(token, body string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder { return e.post(t, crPath, token, body) }
	}
	const off = `{"kind": "setting", "setting_value": false}`
	e.refused(t, file("user-a", off), http.StatusForbidden, problem.Forbidden)
	e.refused(t, file("admin-a", `{"kind": "acl", "setting_value": false}`), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	e.refused(t, file("admin-a", `{"kind": "setting", "setting_value": true}`), http.StatusConflict, problem.NotWidening)
	e.refused(t, file("admin-a", `{"kind": "setting", "setting_value": "no"}`), http.StatusUnprocessableEntity, problem.InvalidAccessPolicy)
	r := decodeInto[crBody](t, file("admin-a", off)(), http.StatusCreated)
	if r.Kind != "setting" || r.EntityType != nil || len(r.Reasons) != 0 {
		t.Errorf("setting request = %+v", r)
	}
	approved := e.decide(t, r.ID, "approve", "bob-a")
	if approved.Code != http.StatusOK || strings.TrimSpace(approved.Body.String()) != `{"enabled":false}` {
		t.Fatalf("approve = %d %s", approved.Code, approved.Body)
	}
	before := e.count(t, "SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_setting'")
	if rec := put("admin-a", approved.Header().Get("ETag"), `{"enabled": true}`)(); rec.Code != http.StatusOK || rec.Header().Get("ETag") != on {
		t.Errorf("turn on = %d %s", rec.Code, rec.Body)
	}
	if after := e.count(t, "SELECT count(*) FROM audit_log WHERE subject_type = 'tenant_setting'"); after != before+1 {
		t.Errorf("turning on wrote %d entries, want 1", after-before)
	}
}

// GET /api/v1/groups with q, cursor and name (ADR-012-A1 A1-11).
func TestTick1422GroupsSearchAndPages(t *testing.T) {
	e := newAPIEnv(t)
	e.sql(t, `INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
		SELECT $1, gen_random_uuid(), 'bulk-' || n, '/t/' || $2::text || '/bulk/' || lpad(n::text, 5, '0') FROM generate_series(1, 1001) n`, e.a.id, e.a.id.String())
	type page struct {
		Items []struct {
			Name, Path string
		} `json:"items"`
		Truncated  bool    `json:"truncated"`
		NextCursor *string `json:"next_cursor"`
	}
	get := func(query string) page {
		t.Helper()
		return decodeInto[page](t, e.do(t, http.MethodGet, "/api/v1/groups"+query, "admin-a", "", ""), http.StatusOK)
	}
	first := get("?q=BULK/")
	if len(first.Items) != 1000 || !first.Truncated || first.NextCursor == nil || first.Items[0].Name != "00001" || first.Items[0].Path != "/bulk/00001" {
		t.Fatalf("first page: %d items, truncated %v", len(first.Items), first.Truncated)
	}
	second := get("?q=BULK/&cursor=" + *first.NextCursor)
	if len(second.Items) != 1 || second.Truncated || second.Items[0].Name != "01001" {
		t.Errorf("second page: %+v", second)
	}
	// The tenant id is not part of what q searches.
	if got := get("?q=" + e.a.id.String()); len(got.Items) != 0 {
		t.Errorf("q of the tenant id gave %d groups", len(got.Items))
	}
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/groups?q=other&cursor="+*first.NextCursor, "admin-a", "", ""), http.StatusBadRequest, problem.InvalidCursor)
}

// Every new route refuses a caller with no token and one over the rate limit,
// and a request the contract does not allow.
//
// covers: createAccessChangeRequest 400 401 429
// covers: createAccessSettingChangeRequest 400 401 429
// covers: listAccessChangeRequests 401 429
// covers: getAccessChangeRequest 400 401 429
// covers: approveAccessChangeRequest 400 401 429
// covers: rejectAccessChangeRequest 400 401 429
// covers: withdrawAccessChangeRequest 400 401 429
// covers: getTenantAccessTwoPerson 401 429
// covers: putTenantAccessTwoPerson 400 401 429
func TestTick1422EdgeRefusals(t *testing.T) {
	e := newAPIEnv(t)
	id := crPath + "/" + uuid.NewString()
	routes := []struct{ method, path, body string }{
		{http.MethodPost, crFilePath, e.widening()},
		{http.MethodPost, crPath, `{"kind": "setting", "setting_value": false}`},
		{http.MethodGet, crPath, ""},
		{http.MethodGet, id, ""},
		{http.MethodPost, id + ":approve", ""},
		{http.MethodPost, id + ":reject", ""},
		{http.MethodPost, id + ":withdraw", ""},
		{http.MethodGet, settingPath, ""},
		{http.MethodPut, settingPath, `{"enabled": true}`},
	}
	before := e.written(t)
	for _, r := range routes {
		wantProblem(t, e.do(t, r.method, r.path, "", uuid.NewString(), r.body), http.StatusUnauthorized, problem.InvalidToken)
		if r.method != http.MethodGet { // a write without an Idempotency-Key
			wantProblem(t, e.do(t, r.method, r.path, "admin-a", "", r.body), http.StatusBadRequest, problem.ValidationFailed)
		}
	}
	wantProblem(t, e.do(t, http.MethodGet, crPath+"/not-a-uuid", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	// A verb the contract does not declare is not a route.
	wantProblem(t, e.post(t, id+":delete", "admin-a", ""), http.StatusNotFound, problem.NotFound)
	e.lim.reset(false)
	for _, r := range routes {
		wantProblem(t, e.do(t, r.method, r.path, "admin-a", uuid.NewString(), r.body), http.StatusTooManyRequests, problem.RateLimited)
	}
	if after := e.written(t); after != before {
		t.Errorf("a refused request wrote: %s, then %s", before, after)
	}
}
