//go:build integration

// TICK-1514 PR 2 (S69 P17-05; ADR-017 D9, E1-6): the tenant's field lists and
// exposed types for outside users, through the real handler and PostgreSQL.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// portalTypeBody is a type with a free-text description beside the ticket's
// fields, so one data field can be left off the lists.
func portalTypeBody() string {
	schema := `{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "additionalProperties": false,
  "required": ["short_description", "state"],
  "properties": {"short_description": {"type": "string", "minLength": 1}, "description": {"type": "string"},
    "state": {"type": "string", "enum": ["new", "closed"], "default": "new"},
    "group": {"type": "string", "format": "uuid"}, "assignee": {"type": "string", "format": "uuid"},
    "requester": {"type": "string", "format": "uuid"}}}`
	return fmt.Sprintf(`{"key": "portal", "name": "Portal", "number_prefix": "PRT", "definition": {"schema": %s,
  "fixed_columns": {"state": "state", "group": "assignment_group_id", "assignee": "assignee_id", "requester": "requester_id"},
  "states": {"initial": "new", "states": ["new", "closed"], "transitions": [{"from": "new", "to": "closed"}]}}}`, schema)
}

// setExternalAccess writes tenant A's settings document with its audit entry,
// as S70's settings route will.
func (e *etEnv) setExternalAccess(t *testing.T, doc string) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), `WITH entry AS (INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, actor_system, source, content_sha256)
		VALUES ($1::uuid, gen_random_uuid(), 'config', 'update', 'external_access_settings', $1::uuid, 'system', 'system', sha256(convert_to($2::text, 'UTF8'))))
		INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1::uuid, $2::text::jsonb)
		ON CONFLICT (tenant_id) DO UPDATE SET doc = EXCLUDED.doc, version = external_access_settings.version + 1`, e.a.id, doc); err != nil {
		t.Fatal(err)
	}
}

const portalOpen = `{"enabled": true, "types": {"portal": {"read": ["short_description", "state", "requester", "assignee", "group"], "write": ["short_description", "requester", "assignee", "group", "description"]}}}`

// newPortalEnv is newRecEnv plus type "portal", an outside user "outside-a"
// whom a rule lets read and write (the own-tickets floor narrows it), and the
// settings above: description is writable only by staff and read by nobody
// outside, and assignee, group and requester are listed to prove they stay
// closed.
func newPortalEnv(t *testing.T) (*etEnv, uuid.UUID) { return newPortalEnvWith(t) }

// newPortalEnvWith is newPortalEnv with extra handler options.
func newPortalEnvWith(t *testing.T, extra ...server.Option) (*etEnv, uuid.UUID) {
	t.Helper()
	e := newRecEnvWith(t, extra...)
	x := e.addOutsideToken(t)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "t-portal", portalTypeBody()); rec.Code != http.StatusCreated {
		t.Fatalf("portal type = %d %s", rec.Code, rec.Body)
	}
	rules := []authz.Rule{acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID),
		{ID: "outside", Ops: []string{authz.OpRead, authz.OpWrite}, Who: authz.Subject{Users: []uuid.UUID{x}}}}
	for _, key := range []string{"portal", "ticket"} {
		e.publishACL(t, e.a.id, key, rules...)
	}
	e.setExternalAccess(t, portalOpen)
	return e, x
}

func dataKeys(t *testing.T, body []byte) []string {
	t.Helper()
	var r struct {
		Data map[string]any `json:"data"`
	}
	if err := json.Unmarshal(body, &r); err != nil {
		t.Fatal(err)
	}
	keys := make([]string, 0, len(r.Data))
	for k := range r.Data {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

// Each marked read: the outside user's own ticket is 200; another person's
// ticket and another tenant's are 404, the two answers identical.
//
// covers: getRecord 200 404
// covers: listRecordComments 200 404
// covers: getRecordHistory 200 404
// covers: listRecordTransitions 200 404
func TestExternalReadsOwnTicketOnly(t *testing.T) {
	e, x := newPortalEnv(t)
	own := e.mustCreateRec(t, "outside-a", "portal", "xr-own", `{"short_description": "mine"}`)
	other := e.mustCreateRec(t, "user-a", "portal", "xr-other", `{"short_description": "staff's"}`)
	inB := e.mustCreateRec(t, "user-b", "incident", "xr-b", `{"short_description": "b"}`)
	_ = x
	for _, suffix := range []string{"", "/comments", "/history", "/transitions"} {
		got := e.do(t, http.MethodGet, "/api/v1/records/portal/"+own.ID+suffix, "outside-a", "", "")
		if got.Code != http.StatusOK {
			t.Errorf("own %q = %d %s, want 200", suffix, got.Code, got.Body)
		}
		another := e.do(t, http.MethodGet, "/api/v1/records/portal/"+other.ID+suffix, "outside-a", "", "")
		foreign := e.do(t, http.MethodGet, "/api/v1/records/portal/"+inB.ID+suffix, "outside-a", "", "")
		wantProblem(t, another, http.StatusNotFound, problem.NotFound)
		if withoutInstance(t, another) != withoutInstance(t, foreign) {
			t.Errorf("%q: another person's 404 %s differs from another tenant's %s", suffix, another.Body, foreign.Body)
		}
	}
}

// An unlisted field: absent from the read, refused in a filter as a masked
// field is, and refused on create. assignee, group and requester stay closed
// though listed: never readable (assignee, group) or never writable.
//
// covers: createRecord 201 422
// covers: listRecords 400
func TestExternalUnlistedFieldsAreHiddenAndRefused(t *testing.T) {
	e, x := newPortalEnv(t)
	own := e.mustCreateRec(t, "outside-a", "portal", "xf-own", `{"short_description": "mine"}`)
	if rec := e.patch(t, "user-a", "portal", own.ID, `W/"1"`, fmt.Sprintf(`{"data": {"description": "staff only", "assignee": %q}}`, e.a.user.PrincipalID)); rec.Code != http.StatusOK {
		t.Fatalf("staff patch = %d %s", rec.Code, rec.Body)
	}
	got := e.do(t, http.MethodGet, "/api/v1/records/portal/"+own.ID, "outside-a", "", "")
	if got.Code != http.StatusOK {
		t.Fatalf("own read = %d %s", got.Code, got.Body)
	}
	if keys := dataKeys(t, got.Body.Bytes()); !slices.Equal(keys, []string{"requester", "short_description", "state"}) {
		t.Errorf("outside read shows %v, want requester, short_description, state", keys)
	}
	var r struct {
		Data map[string]any `json:"data"`
	}
	_ = json.Unmarshal(got.Body.Bytes(), &r)
	if r.Data["requester"] != x.String() {
		t.Errorf("requester = %v, want the caller %s (the create's default)", r.Data["requester"], x)
	}
	for _, q := range []string{"filter[assignee][empty]=true", "filter[group][empty]=true"} {
		wantProblem(t, e.do(t, http.MethodGet, "/api/v1/records/portal?"+q, "outside-a", "", ""), http.StatusBadRequest, problem.MaskedField)
	}
	// The same filter is fine for staff, so the refusal is the list's.
	if rec := e.do(t, http.MethodGet, "/api/v1/records/portal?filter[assignee][empty]=true", "user-a", "", ""); rec.Code != http.StatusOK {
		t.Errorf("staff filter on assignee = %d %s", rec.Code, rec.Body)
	}
	records := e.recordCount(t, "a")
	for name, body := range map[string]string{
		"read-only field": `{"short_description": "two", "state": "new"}`,
		"own requester":   fmt.Sprintf(`{"short_description": "two", "requester": %q}`, x),
		"other requester": fmt.Sprintf(`{"short_description": "two", "requester": %q}`, e.a.user.PrincipalID),
		"an assignee":     fmt.Sprintf(`{"short_description": "two", "assignee": %q}`, e.a.user.PrincipalID),
		"a group":         fmt.Sprintf(`{"short_description": "two", "group": %q}`, e.a.adminGroup),
	} {
		rec := e.createRec(t, "outside-a", "portal", "xf-"+uuid.NewString(), body)
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: create = %d %s, want 422 field_not_writable", name, rec.Code, rec.Body)
			continue
		}
		wantProblem(t, rec, http.StatusUnprocessableEntity, problem.FieldNotWritable)
	}
	if n := e.recordCount(t, "a"); n != records {
		t.Errorf("refused creates wrote %d records", n-records)
	}
	// Writable but not readable: the create succeeds and its answer hides it.
	wo := e.createRec(t, "outside-a", "portal", "xf-wo", `{"short_description": "three", "description": "write only"}`)
	if wo.Code != http.StatusCreated || slices.Contains(dataKeys(t, wo.Body.Bytes()), "description") {
		t.Errorf("write-only field: %d %s, want 201 without description", wo.Code, wo.Body)
	}
}

// A type the tenant does not list, and any type while access is off, answers
// exactly as a type that does not exist; the type list leaves it out.
//
// covers: getEntityType 404
// covers: getEntityTypeCapabilities 200 404
// covers: listEntityTypes 200
func TestExternalUnlistedTypeAnswersAsUnknown(t *testing.T) {
	e, _ := newPortalEnv(t)
	staffs := e.mustCreateRec(t, "user-a", "ticket", "xt-1", `{"short_description": "t"}`)
	paths := func(key string) map[string]struct{ method, path, body string } {
		return map[string]struct{ method, path, body string }{
			"getRecord":    {http.MethodGet, "/api/v1/records/" + key + "/" + staffs.ID, ""},
			"listRecords":  {http.MethodGet, "/api/v1/records/" + key, ""},
			"createRecord": {http.MethodPost, "/api/v1/records/" + key, `{"data": {"short_description": "x"}}`},
			"comments":     {http.MethodGet, "/api/v1/records/" + key + "/" + staffs.ID + "/comments", ""},
			"history":      {http.MethodGet, "/api/v1/records/" + key + "/" + staffs.ID + "/history", ""},
			"getType":      {http.MethodGet, "/api/v1/entity-types/" + key, ""},
			"capabilities": {http.MethodGet, "/api/v1/entity-types/" + key + "/capabilities", ""},
		}
	}
	same := func(when, key string) {
		t.Helper()
		unknown := paths("nosuch")
		for name, c := range paths(key) {
			u := unknown[name]
			got := e.do(t, c.method, c.path, "outside-a", uuid.NewString(), c.body)
			want := e.do(t, u.method, u.path, "outside-a", uuid.NewString(), u.body)
			if got.Code != http.StatusNotFound || got.Code != want.Code || withoutInstance(t, got) != withoutInstance(t, want) {
				t.Errorf("%s %s %s = %d %s, unknown type = %d %s", when, key, name, got.Code, got.Body, want.Code, want.Body)
			}
		}
	}
	listed := func() []string {
		t.Helper()
		rec := e.do(t, http.MethodGet, "/api/v1/entity-types", "outside-a", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("list types = %d %s", rec.Code, rec.Body)
		}
		var l struct {
			Items []struct {
				Key string `json:"key"`
			} `json:"items"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &l); err != nil {
			t.Fatal(err)
		}
		var keys []string
		for _, it := range l.Items {
			keys = append(keys, it.Key)
		}
		return keys
	}
	same("unlisted", "ticket")
	if got := listed(); !slices.Equal(got, []string{"portal"}) {
		t.Errorf("outside user lists %v, want only portal", got)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/entity-types/portal/capabilities", "outside-a", "", ""); rec.Code != http.StatusOK {
		t.Errorf("capabilities of the exposed type = %d %s", rec.Code, rec.Body)
	} else {
		var c struct {
			Readable []string `json:"readable"`
			Writable []string `json:"writable"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &c)
		if !slices.Equal(c.Readable, []string{"requester", "short_description", "state"}) || !slices.Equal(c.Writable, []string{"description", "short_description"}) {
			t.Errorf("capabilities = readable %v, writable %v", c.Readable, c.Writable)
		}
	}
	e.setExternalAccess(t, `{"enabled": false, "types": {"portal": {"read": ["short_description"], "write": ["short_description"]}}}`)
	same("access off", "portal")
	if got := listed(); len(got) != 0 {
		t.Errorf("access off: outside user lists %v, want none", got)
	}
}

// createRecord and addRecordComment with the same Idempotency-Key twice write
// once.
//
// covers: addRecordComment 201
func TestExternalRetriedWritesWriteOnce(t *testing.T) {
	e, _ := newPortalEnv(t)
	records := e.recordCount(t, "a")
	first := e.createRec(t, "outside-a", "portal", "xi-key", `{"short_description": "once"}`)
	again := e.createRec(t, "outside-a", "portal", "xi-key", `{"short_description": "once"}`)
	if first.Code != http.StatusCreated || again.Code != first.Code || dataKeys(t, again.Body.Bytes()) == nil {
		t.Fatalf("create twice = %d / %d: %s", first.Code, again.Code, again.Body)
	}
	if n := e.recordCount(t, "a"); n != records+1 {
		t.Errorf("two creates with one key wrote %d records", n-records)
	}
	var rec recBody
	if err := json.Unmarshal(first.Body.Bytes(), &rec); err != nil {
		t.Fatal(err)
	}
	count := func() (n int) {
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM comments WHERE tenant_id = $1 AND record_id = $2`, e.a.id, rec.ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	for range 2 {
		if got := e.do(t, http.MethodPost, "/api/v1/records/portal/"+rec.ID+"/comments", "outside-a", "xi-comment", `{"visibility": "public", "body": "hello"}`); got.Code != http.StatusCreated {
			t.Fatalf("comment = %d %s", got.Code, got.Body)
		}
	}
	if n := count(); n != 1 {
		t.Errorf("two comments with one key wrote %d", n)
	}
}

// problemPointers are the errors[].pointer of a problem answer, in order.
func problemPointers(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var p struct {
		Errors []struct {
			Pointer string `json:"pointer"`
		} `json:"errors"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatalf("problem body %s: %v", rec.Body, err)
	}
	out := make([]string, 0, len(p.Errors))
	for _, e := range p.Errors {
		out = append(out, e.Pointer)
	}
	return out
}

// recordIDs are the ids of a list answer, in order.
func recordIDs(t *testing.T, rec *httptest.ResponseRecorder) []string {
	t.Helper()
	var page struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
		t.Fatalf("list body %s: %v", rec.Body, err)
	}
	out := make([]string, 0, len(page.Items))
	for _, r := range page.Items {
		out = append(out, r.ID)
	}
	return out
}

// An outside user's plain list, and its sorts by the record columns that name
// no person, answer 200 with only their own ticket; a cursor pages it. A sort
// or filter on a hidden field is 400 masked_field naming that field, where the
// same query is fine for staff. description is a data field, which no list
// sorts by: its sort is refused before any mask is looked at, the same answer
// staff get.
//
// covers: listRecords 200 400
func TestExternalListSeesOnlyOwnTicketsAndRefusesHiddenFields(t *testing.T) {
	e, _ := newPortalEnv(t)
	own := e.mustCreateRec(t, "outside-a", "portal", "xl-own", `{"short_description": "mine"}`)
	other := e.mustCreateRec(t, "user-a", "portal", "xl-other", `{"short_description": "staff's"}`)
	for _, q := range []string{"", "?sort=-created_at", "?sort=updated_at", "?sort=created_at&limit=1"} {
		rec := e.do(t, http.MethodGet, "/api/v1/records/portal"+q, "outside-a", "", "")
		if rec.Code != http.StatusOK {
			t.Errorf("outside list %q = %d %s, want 200", q, rec.Code, rec.Body)
			continue
		}
		if ids := recordIDs(t, rec); !slices.Equal(ids, []string{own.ID}) {
			t.Errorf("outside list %q = %v, want only %s (not %s)", q, ids, own.ID, other.ID)
		}
	}
	for q, want := range map[string]string{
		"sort=assignee":         "/assignee",
		"sort=-group":           "/group",
		"filter[description]=x": "/description",
		"filter[assignee]=" + e.a.user.PrincipalID.String(): "/assignee",
	} {
		rec := e.do(t, http.MethodGet, "/api/v1/records/portal?"+q, "outside-a", "", "")
		wantProblem(t, rec, http.StatusBadRequest, problem.MaskedField)
		if got := problemPointers(t, rec); !slices.Equal(got, []string{want}) {
			t.Errorf("outside %s: pointers %v, want [%s]", q, got, want)
		}
		if staff := e.do(t, http.MethodGet, "/api/v1/records/portal?"+q, "user-a", "", ""); staff.Code == http.StatusBadRequest && patchProblemCode(t, staff) == string(problem.MaskedField) {
			t.Errorf("staff %s = %s: the refusal must be the outside user's", q, staff.Body)
		}
	}
	outside := e.do(t, http.MethodGet, "/api/v1/records/portal?sort=description", "outside-a", "", "")
	staff := e.do(t, http.MethodGet, "/api/v1/records/portal?sort=description", "user-a", "", "")
	wantProblem(t, outside, http.StatusBadRequest, problem.ValidationFailed)
	if withoutInstance(t, outside) != withoutInstance(t, staff) {
		t.Errorf("sort=description: outside %s differs from staff %s", outside.Body, staff.Body)
	}
}

// Staff link the outside user's own ticket to a record of a type the tenant
// does not expose: the outside user's history stays 200 and holds no link
// entry, as if the other end did not exist; staff still see the link.
func TestExternalHistoryHidesALinkToAHiddenType(t *testing.T) {
	e, _ := newPortalEnv(t)
	own := e.mustCreateRec(t, "outside-a", "portal", "xh-own", `{"short_description": "mine"}`)
	hidden := e.mustCreateRec(t, "user-a", "ticket", "xh-t", `{"short_description": "internal"}`)
	if rec := e.addLink(t, "admin-a", "portal", own.ID, "", fmt.Sprintf(`{"target_entity": "ticket", "target_id": %q, "link_type": "relates_to"}`, hidden.ID)); rec.Code != http.StatusCreated {
		t.Fatalf("staff link = %d %s", rec.Code, rec.Body)
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/records/portal/"+own.ID+"/history", "admin-a", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"record_link"`) {
		t.Fatalf("staff history = %d %s, want the link entry", rec.Code, rec.Body)
	}
	rec := e.do(t, http.MethodGet, "/api/v1/records/portal/"+own.ID+"/history", "outside-a", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("outside history = %d %s, want 200", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), `"record_link"`) || strings.Contains(rec.Body.String(), hidden.ID) {
		t.Errorf("outside history shows the link to the hidden type: %s", rec.Body)
	}
}
