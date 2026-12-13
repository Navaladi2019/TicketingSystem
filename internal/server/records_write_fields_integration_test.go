//go:build integration

// TICK-1550 (ADR-010-A7): the default incident ACL lets a requester write
// short_description and description of their own new incident and no other
// field. One test row per row of the ADR's answer table, through the real
// handler, against a real PostgreSQL.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// newWriteFieldsEnv is newTransitionEnv with the group lookalike-a is in as
// tenant A's service desk.
func newWriteFieldsEnv(t *testing.T) *etEnv {
	t.Helper()
	e := newTransitionEnv(t)
	e.publishACL(t, e.a.id, "incident", onboard.DefaultIncidentRules(e.a.adminGroup, []uuid.UUID{e.a.lookalikeGroup})...)
	return e
}

// writtenRows is the row count of every table a record write touches.
func (e *etEnv) writtenRows(t *testing.T) []string {
	t.Helper()
	return slices.DeleteFunc(e.rowCounts(t), func(s string) bool {
		return !strings.HasPrefix(s, "public.records=") && !strings.HasPrefix(s, "public.audit_log") && !strings.HasPrefix(s, "public.outbox") &&
			!strings.HasPrefix(s, "public.record_counters")
	})
}

// refusedWrite is a write that must be refused with status and code, name
// exactly fields, and leave no record, audit or outbox row.
func (e *etEnv) refusedWrite(t *testing.T, name string, status int, code string, fields []string, send func() *httptest.ResponseRecorder) {
	t.Helper()
	before := e.writtenRows(t)
	if len(before) < 3 {
		t.Fatalf("counting %v: want records, audit_log and outbox", before)
	}
	rec := send()
	var p struct {
		Code   string `json:"code"`
		Errors []struct {
			Pointer string `json:"pointer"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != status || p.Code != code {
		t.Errorf("%s = %d %s, want %d %s", name, rec.Code, rec.Body, status, code)
	}
	var got []string
	for _, f := range p.Errors {
		got = append(got, f.Pointer[strings.LastIndexByte(f.Pointer, '/')+1:])
	}
	if fields != nil && !slices.Equal(got, fields) {
		t.Errorf("%s names %v, want %v", name, got, fields)
	}
	if after := e.writtenRows(t); !slices.Equal(after, before) {
		t.Errorf("%s wrote: %v -> %v", name, before, after)
	}
}

// The POST rows of the table, S1 and TA-4.
// covers: createRecord 201 403 422
func TestRequesterCreateWritesOnlyTheListedFields(t *testing.T) {
	e := newWriteFieldsEnv(t)
	me, other, group := e.a.user.PrincipalID.String(), e.a.lookalike.PrincipalID.String(), e.a.lookalikeGroup.String()
	key := 0
	post := func(body string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			key++
			return e.createRec(t, "user-a", "incident", fmt.Sprintf("wf-%d", key), `{"short_description": "x", `+body+`}`)
		}
	}
	for _, c := range []struct {
		name, body string
		status     int
		code       string
		fields     []string
	}{
		{"assignee", `"assignee": "` + other + `"`, 422, "field_not_writable", []string{"assignee"}},
		{"assignment_group", `"assignment_group": "` + group + `"`, 422, "field_not_writable", []string{"assignment_group"}},
		{"an unknown assignment_group", `"assignment_group": "` + uuid.NewString() + `"`, 422, "field_not_writable", []string{"assignment_group"}},
		{"priority", `"priority": 1`, 422, "field_not_writable", []string{"priority"}},
		{"priority as the default", `"priority": 3`, 422, "field_not_writable", []string{"priority"}},
		{"all three", `"priority": 1, "assignment_group": "` + group + `", "assignee": "` + other + `"`, 422, "field_not_writable", []string{"assignee", "assignment_group", "priority"}},
		{"another requester", `"requester": "` + other + `"`, 403, "forbidden", nil},
		{"themselves as requester", `"requester": "` + me + `"`, 422, "field_not_writable", []string{"requester"}},
		{"state new", `"state": "new"`, 422, "field_not_writable", []string{"state"}},
		{"another state", `"state": "in_progress"`, 422, "illegal_transition", nil},
		// S1: the row check answers before the field check.
		{"another requester and an assignee", `"requester": "` + other + `", "assignee": "` + other + `"`, 403, "forbidden", nil},
	} {
		e.refusedWrite(t, "POST with "+c.name, c.status, c.code, c.fields, post(c.body))
	}

	// TA-4: the defaults the server adds are not the caller's writes.
	r := e.mustCreateRec(t, "user-a", "incident", "wf-ok", `{"short_description": "x", "description": "y"}`)
	if r.State != "new" || r.Data["requester"] != me || r.Data["priority"] != float64(3) {
		t.Errorf("created %+v, want state new, requester the caller and the default priority", r)
	}
	// The same key and body again: one record.
	n := e.recordCount(t, "a")
	if again := e.mustCreateRec(t, "user-a", "incident", "wf-ok", `{"short_description": "x", "description": "y"}`); again.ID != r.ID || e.recordCount(t, "a") != n {
		t.Errorf("the replay = %s with %d records, want %s with %d", again.ID, e.recordCount(t, "a"), r.ID, n)
	}
}

// The PATCH rows of the table.
// covers: patchRecord 200 403 422
func TestRequesterPatchWritesOnlyTheListedFields(t *testing.T) {
	e := newWriteFieldsEnv(t)
	me, other, group := e.a.user.PrincipalID.String(), e.a.lookalike.PrincipalID.String(), e.a.lookalikeGroup.String()
	id, v := e.incidentAt(t, "user-a", "new")
	stored := e.storedRow(t, id)
	for _, c := range []struct {
		name, body string
		status     int
		code       string
		fields     []string
	}{
		{"assignee", `{"assignee": "` + other + `"}`, 422, "field_not_writable", []string{"assignee"}},
		{"assignment_group", `{"assignment_group": "` + group + `"}`, 422, "field_not_writable", []string{"assignment_group"}},
		{"priority", `{"priority": 1}`, 422, "field_not_writable", []string{"priority"}},
		{"priority removed", `{"priority": null}`, 422, "field_not_writable", []string{"priority"}},
		{"a listed field and priority", `{"description": "y", "priority": 1}`, 422, "field_not_writable", []string{"priority"}},
		{"another requester", `{"requester": "` + other + `"}`, 403, "forbidden", nil},
		{"another requester and priority", `{"requester": "` + other + `", "priority": 1}`, 403, "forbidden", nil},
		{"a state with an edge", `{"state": "in_progress"}`, 403, "forbidden", nil},
		{"a state with no edge", `{"state": "closed"}`, 422, "illegal_transition", nil},
	} {
		e.refusedWrite(t, "PATCH "+c.name, c.status, c.code, c.fields, func() *httptest.ResponseRecorder {
			return e.patch(t, "user-a", "incident", id, etag1(v), `{"data": `+c.body+`}`)
		})
	}
	if got := e.storedRow(t, id); !reflect.DeepEqual(got, stored) {
		t.Errorf("a refused PATCH changed the record: %v -> %v", stored, got)
	}

	// An unchanged value is not a write.
	rec := e.patch(t, "user-a", "incident", id, etag1(v), `{"data": {"description": "more", "requester": "`+me+`", "state": "new", "priority": 3}}`)
	if rec.Code != http.StatusOK {
		t.Errorf("PATCH re-sending requester, state and priority = %d: %s", rec.Code, rec.Body)
	}
}

// S2: on another requester's incident the field check says nothing: the
// answer is the one without the field, 404 unread and 403 readable.
// covers: patchRecord 403 404
func TestWriteFieldsSayNothingAboutAnotherRequestersIncident(t *testing.T) {
	e := newWriteFieldsEnv(t)
	id, v := e.incidentAt(t, "user-a", "new") // unassigned: the desk cannot read it
	with, without := `{"assignee": "`+uuid.NewString()+`"}`, `{"description": "y"}`
	patch := func(body string) func() *httptest.ResponseRecorder {
		return func() *httptest.ResponseRecorder {
			return e.patch(t, "lookalike-a", "incident", id, etag1(v), `{"data": `+body+`}`)
		}
	}
	for _, body := range []string{with, without} {
		e.refusedWrite(t, "unreadable: "+body, 404, "not_found", nil, patch(body))
	}
	e.publishACL(t, e.a.id, "incident", append(onboard.DefaultIncidentRules(e.a.adminGroup, nil),
		authz.Rule{ID: "read-all", Ops: []string{authz.OpRead}, Who: authz.Subject{Users: []uuid.UUID{e.a.lookalike.PrincipalID}}})...)
	for _, body := range []string{with, without} {
		e.refusedWrite(t, "readable: "+body, 403, "forbidden", nil, patch(body))
	}
}

// The admins and the service desk still write all seven fields.
// covers: createRecord 201
// covers: patchRecord 200
func TestAdminsAndServiceDeskWriteEveryIncidentField(t *testing.T) {
	e := newWriteFieldsEnv(t)
	all := func(priority int) string {
		return fmt.Sprintf(`{"short_description": "s%[1]d", "description": "d%[1]d", "state": "new", "priority": %[1]d, "requester": %[2]q, "assignee": %[3]q, "assignment_group": %[4]q}`,
			priority, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.a.lookalikeGroup)
	}
	for _, who := range []string{"admin-a", "lookalike-a"} {
		r := e.mustCreateRec(t, who, "incident", "all-"+who, all(1))
		patch := strings.Replace(strings.Replace(all(2), `"state": "new"`, `"state": "in_progress"`, 1),
			`"requester": "`+e.a.user.PrincipalID.String(), `"requester": "`+e.a.admin.PrincipalID.String(), 1)
		if rec := e.patch(t, who, "incident", r.ID, etag1(r.Version), `{"data": `+patch+`}`); rec.Code != http.StatusOK {
			t.Errorf("%s PATCH of every field = %d: %s", who, rec.Code, rec.Body)
		}
	}
}

// A7-6: writable lists what a write grant covers.
// covers: getEntityTypeCapabilities 200
func TestCapabilitiesWritableFollowsTheWriteFields(t *testing.T) {
	e := newWriteFieldsEnv(t)
	all := []string{"assignee", "assignment_group", "description", "priority", "requester", "short_description", "state"}
	for token, want := range map[string][]string{
		"user-a": {"description", "short_description"}, "lookalike-a": all, "admin-a": all,
	} {
		got := e.capabilities(t, token, "incident")
		if !slices.Equal(got.Writable, want) || !slices.Equal(got.Readable, all) {
			t.Errorf("%s: writable %v, readable %v; want writable %v", token, got.Writable, got.Readable, want)
		}
	}
}
