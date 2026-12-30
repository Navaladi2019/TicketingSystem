//go:build integration

// TICK-1883 (ADR-024 D1, D5): the workflow list, old versions and drafts
// against a real PostgreSQL, through the real handler. Helpers are in
// workflowdefs_integration_test.go and entitytypes_integration_test.go.

package server_test

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

const wfPath = "/api/v1/workflow-definitions"

// addAuditor gives tenant A an auditors group and signs a member in as
// "auditor-a".
func (e *etEnv) addAuditor(t *testing.T) {
	t.Helper()
	g, p := uuid.New(), uuid.New()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	exec("INSERT INTO groups (tenant_id, id, keycloak_group_id, path) VALUES ($1, $2, $3, $4)", e.a.id, g, "kc-aud-"+g.String(), "/t/"+e.a.id.String()+"/auditors")
	execTenant(t, e.super, platformtest.Update, e.a.id, "INSERT INTO tenant_auditor_group (tenant_id, group_id) VALUES ($1, $2)", e.a.id, g)
	exec("INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at) VALUES ($1, $2, $3, 'aud@a.test', true, '[]', now())",
		e.a.id, p, "kc-"+p.String())
	exec("INSERT INTO group_members (tenant_id, group_id, principal_id) VALUES ($1, $2, $3)", e.a.id, g, p)
	e.tokens["auditor-a"] = identity.Principal{TenantID: e.a.id, PrincipalID: p, Kind: identity.PrincipalKindUser, Groups: []uuid.UUID{g}}
}

// hdr sends a request with extra headers.
func (e *etEnv) hdr(t *testing.T, method, path, token, idem, body string, h map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	if idem != "" {
		req.Header.Set("Idempotency-Key", idem)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range h {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, req)
	return rec
}

// saveDraft PUTs a draft: with If-Match when etag is set, else as a new one.
func (e *etEnv) saveDraft(t *testing.T, token, key, etag, body string) *httptest.ResponseRecorder {
	t.Helper()
	h := map[string]string{"If-None-Match": "*"}
	if etag != "" {
		h = map[string]string{"If-Match": etag}
	}
	return e.hdr(t, http.MethodPut, wfPath+"/"+key+"/draft", token, uuid.NewString(), body, h)
}

func (e *etEnv) mustDraft(t *testing.T, token, key, body string) (etag string) {
	t.Helper()
	rec := e.saveDraft(t, token, key, "", body)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") == "" {
		t.Fatalf("create draft %s = %d, ETag %q: %s", key, rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	return rec.Header().Get("ETag")
}

func draftOf(body string, base int) string {
	return fmt.Sprintf(`{"body": %s, "base_version": %d}`, body, base)
}

type wfPerson struct {
	ID          uuid.UUID `json:"id"`
	DisplayName *string   `json:"display_name"`
}

type wfShow struct {
	Name         *string           `json:"name"`
	Labels       map[string]string `json:"labels"`
	ResultLabels map[string]string `json:"result_labels"`
	Layout       json.RawMessage   `json:"layout"`
}

type wfDraft struct {
	Key         string          `json:"key"`
	Body        json.RawMessage `json:"body"`
	BaseVersion int             `json:"base_version"`
	Version     int             `json:"version"`
	UpdatedBy   wfPerson        `json:"updated_by"`
	UpdatedAt   string          `json:"updated_at"`
	wfShow
}

type wfListItem struct {
	Key            string            `json:"key"`
	Name           *string           `json:"name"`
	Entity         *string           `json:"entity"`
	Enabled        bool              `json:"enabled"`
	CurrentVersion int               `json:"current_version"`
	PublishedAt    *string           `json:"published_at"`
	Trigger        map[string]string `json:"trigger"`
	Draft          *struct {
		BaseVersion int    `json:"base_version"`
		UpdatedAt   string `json:"updated_at"`
	} `json:"draft"`
}

type wfPage[T any] struct {
	Items      []T     `json:"items"`
	NextCursor *string `json:"next_cursor"`
}

func (e *etEnv) wfList(t *testing.T, token, query string) wfPage[wfListItem] {
	t.Helper()
	return decodeInto[wfPage[wfListItem]](t, e.do(t, http.MethodGet, wfPath+query, token, "", ""), http.StatusOK)
}

func wfKeys(items []wfListItem) []string {
	out := make([]string, len(items))
	for i, it := range items {
		out[i] = it.Key
	}
	return out
}

func (e *etEnv) draftRows(t *testing.T) string {
	t.Helper()
	var s string
	if err := e.super.QueryRow(t.Context(), `SELECT coalesce(string_agg(tenant_id::text || key || id::text || version::text || md5(body::text) || updated_at::text, ',' ORDER BY tenant_id, key), '') FROM workflow_drafts`).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// The published workflows and the draft-only keys, by key, over two pages; an
// auditor gets full pages without a draft-only key and with draft null.
// covers: listWorkflowDefinitions 200 400
func TestWorkflowListPagesAndHidesDraftsFromAnAuditor(t *testing.T) {
	e := newDateEnv(t)
	e.addAuditor(t)
	mustPublishID(t, e, "admin-a", "b_record", wfBody("incident", "short_description"))
	mustPublishID(t, e, "admin-a", "d_date", dueBody("due", "-P3D", ""))
	mustPublishID(t, e, "admin-a", "e_last", wfBody("incident", "short_description"))
	mustPublishID(t, e, "admin-b", "a_other", wfBody("incident", "short_description"))
	e.mustDraft(t, "admin-a", "a_new", `{"body": {}, "base_version": 0, "name": "Brand new"}`)
	e.mustDraft(t, "admin-a", "b_record", `{"body": {}, "base_version": 1, "name": "Renamed in the draft"}`)
	e.mustDraft(t, "admin-b", "c_other", draftOf(`{}`, 0))

	p1 := e.wfList(t, "admin-a", "?limit=2")
	if got := wfKeys(p1.Items); !slices.Equal(got, []string{"a_new", "b_record"}) || p1.NextCursor == nil {
		t.Fatalf("page 1 = %v, next %v", got, p1.NextCursor)
	}
	p2 := e.wfList(t, "admin-a", "?limit=2&cursor="+*p1.NextCursor)
	if got := wfKeys(p2.Items); !slices.Equal(got, []string{"d_date", "e_last"}) || p2.NextCursor != nil {
		t.Fatalf("page 2 = %v, next %v", got, p2.NextCursor)
	}
	n := p1.Items[0]
	if n.Name == nil || *n.Name != "Brand new" || n.Entity != nil || !n.Enabled || n.CurrentVersion != 0 || n.PublishedAt != nil || n.Trigger != nil ||
		n.Draft == nil || n.Draft.BaseVersion != 0 || n.Draft.UpdatedAt == "" {
		t.Errorf("draft-only key = %+v", n)
	}
	r := p1.Items[1]
	if r.Name != nil || r.Entity == nil || *r.Entity != "incident" || !r.Enabled || r.CurrentVersion != 1 || r.PublishedAt == nil ||
		len(r.Trigger) != 1 || r.Trigger["on"] != "record.created" || r.Draft == nil || r.Draft.BaseVersion != 1 {
		t.Errorf("published with a draft = %+v (the name must be the published one)", r)
	}
	if d := p2.Items[0]; len(d.Trigger) != 3 || d.Trigger["on"] != "date.due" || d.Trigger["field"] != "due" || d.Trigger["offset"] != "-P3D" || d.Draft != nil {
		t.Errorf("date workflow = %+v", d)
	}

	a1 := e.wfList(t, "auditor-a", "?limit=2")
	if got := wfKeys(a1.Items); !slices.Equal(got, []string{"b_record", "d_date"}) || a1.NextCursor == nil {
		t.Fatalf("auditor's page 1 = %v, next %v, want a full page without a_new", got, a1.NextCursor)
	}
	a2 := e.wfList(t, "auditor-a", "?limit=2&cursor="+*a1.NextCursor)
	if got := wfKeys(a2.Items); !slices.Equal(got, []string{"e_last"}) || a2.NextCursor != nil {
		t.Errorf("auditor's page 2 = %v", got)
	}
	if a1.Items[0].Draft != nil {
		t.Errorf("an auditor sees a draft: %+v", a1.Items[0].Draft)
	}

	if got := wfKeys(e.wfList(t, "admin-b", "").Items); !slices.Equal(got, []string{"a_other", "c_other"}) {
		t.Errorf("tenant B lists %v", got)
	}
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"?cursor=nonsense", "admin-a", "", ""), http.StatusBadRequest, problem.InvalidCursor)
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"?cursor="+*p1.NextCursor, "admin-b", "", ""), http.StatusBadRequest, problem.InvalidCursor)
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"?limit=101", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
}

// TICK-1903: a key that has only a draft shows what starts the draft. A draft
// that is unfinished, or that PostgreSQL cannot read a member of, has null
// there and leaves the other rows as they are.
// covers: listWorkflowDefinitions 200
func TestWorkflowListShowsWhatStartsADraft(t *testing.T) {
	e := newDateEnv(t)
	e.addAuditor(t)
	const created = `{"on": "record.created", "entity": "incident"}`
	want := map[string]string{}
	for i, tc := range []struct{ body, want string }{
		{wfTriggerBody("record.created", ""), `incident map[on:record.created]`},
		{wfTriggerBody("record.updated", ""), `incident map[on:record.updated]`},
		{dueBody("due", "-P3D", ""), `incident map[field:due offset:-P3D on:date.due]`},
		{`{"trigger": {"on": "record.created", "entity": "no_such_type"}}`, `no_such_type map[on:record.created]`},
		{`{"note": "\u0000", "trigger": ` + created + `}`, `incident map[on:record.created]`},
		{`{"trigger": {"on": "record.created\u0000", "entity": "inc\u0000ident"}}`, `null map[]`},
		{`{"trigger": {"on": 7, "entity": "incident"}}`, `incident map[]`},
		{`{"trigger": "record.created"}`, `null map[]`},
		{`{"steps": []}`, `null map[]`},
	} {
		key := fmt.Sprintf("draft_%02d", i)
		want[key] = tc.want
		e.mustDraft(t, "admin-a", key, draftOf(tc.body, 0))
	}
	// Published, with a draft that starts on something else.
	mustPublishID(t, e, "admin-a", "live", wfBody("incident", "short_description"))
	e.mustDraft(t, "admin-a", "live", draftOf(dueBody("due", "P1D", ""), 1))
	want["live"] = `incident map[on:record.created]`
	// The other tenant has a draft under a key of this one.
	e.mustDraft(t, "admin-b", "draft_00", draftOf(wfTriggerBody("record.updated", ""), 0))

	started := func(token string) map[string]string {
		got := map[string]string{}
		for _, it := range e.wfList(t, token, "?limit=100").Items {
			entity := "null"
			if it.Entity != nil {
				entity = *it.Entity
			}
			got[it.Key] = fmt.Sprint(entity, " ", it.Trigger)
		}
		return got
	}
	if got := started("admin-a"); !maps.Equal(got, want) {
		t.Errorf("list = %v\nwant  %v", got, want)
	}
	if got, only := started("admin-b"), map[string]string{"draft_00": `incident map[on:record.updated]`}; !maps.Equal(got, only) {
		t.Errorf("tenant B's list = %v, want %v", got, only)
	}
	if got, only := started("auditor-a"), map[string]string{"live": want["live"]}; !maps.Equal(got, only) {
		t.Errorf("auditor's list = %v, want %v", got, only)
	}
}

// covers: listWorkflowDefinitionVersions 200 400 404
// covers: getWorkflowDefinitionVersion 200 400 404
func TestWorkflowOldVersions(t *testing.T) {
	e := newWFEnv(t)
	e.addAuditor(t)
	bodies := []string{wfBody("incident", "short_description"), wfBodyV2("incident", "short_description"), strings.Replace(wfBody("incident", "short_description"), "{", "{ \n", 1)}
	var ids []uuid.UUID
	for i, b := range bodies {
		code, out := e.wfPublish(t, "admin-a", "triage", fmt.Sprintf("v%d", i), b)
		if code != http.StatusCreated {
			t.Fatalf("publish %d = %d: %s", i+1, code, out)
		}
		ids = append(ids, wfParse(t, out).VersionID)
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	layout := `{ "mark" : {"y":1, "x":2} }`
	exec(`UPDATE workflow_definition_versions SET published_by = NULL WHERE id = $1`, ids[0])
	exec(`UPDATE workflow_definition_versions SET name = 'Triage', labels = '{"wait": "Wait an hour"}', result_labels = '{"ok": "Approved"}', layout = $2::text::json WHERE id = $1`, ids[1], layout)
	exec(`UPDATE principals SET display_name = 'Ada Admin' WHERE id = $1`, e.a.admin.PrincipalID)

	type version struct {
		Version     int       `json:"version"`
		Current     bool      `json:"current"`
		Name        *string   `json:"name"`
		PublishedAt string    `json:"published_at"`
		PublishedBy *wfPerson `json:"published_by"`
	}
	list := func(token, q string) wfPage[version] {
		t.Helper()
		return decodeInto[wfPage[version]](t, e.do(t, http.MethodGet, wfPath+"/triage/versions"+q, token, "", ""), http.StatusOK)
	}
	p1 := list("auditor-a", "?limit=2")
	if len(p1.Items) != 2 || p1.Items[0].Version != 3 || !p1.Items[0].Current || p1.Items[1].Version != 2 || p1.Items[1].Current || p1.NextCursor == nil {
		t.Fatalf("page 1 = %+v", p1)
	}
	if by := p1.Items[0].PublishedBy; by == nil || by.ID != e.a.admin.PrincipalID || by.DisplayName == nil || *by.DisplayName != "Ada Admin" || p1.Items[0].PublishedAt == "" {
		t.Errorf("published by = %+v", by)
	}
	if n := p1.Items[1].Name; n == nil || *n != "Triage" || p1.Items[0].Name != nil {
		t.Errorf("names = %v, %v", p1.Items[0].Name, n)
	}
	p2 := list("auditor-a", "?limit=2&cursor="+*p1.NextCursor)
	if len(p2.Items) != 1 || p2.Items[0].Version != 1 || p2.Items[0].PublishedBy != nil || p2.NextCursor != nil {
		t.Errorf("page 2 = %+v", p2)
	}

	for i, b := range bodies {
		rec := e.do(t, http.MethodGet, fmt.Sprintf("%s/triage/versions/%d", wfPath, i+1), "auditor-a", "", "")
		if rec.Code != http.StatusOK {
			t.Fatalf("version %d = %d: %s", i+1, rec.Code, rec.Body)
		}
		v := wfParse(t, rec.Body.Bytes())
		if !strings.Contains(rec.Body.String(), `"body":`+b+`,`) || v.BodySHA256 != etSHA(b) || v.VersionID != ids[i] || v.Current != (i == 2) || v.Entity != "incident" || len(v.StepIDs) == 0 {
			t.Errorf("version %d = %+v, its body is not the published bytes", i+1, v)
		}
		show := decodeInto[wfShow](t, rec, http.StatusOK)
		if i == 1 {
			if show.Name == nil || *show.Name != "Triage" || show.Labels["wait"] != "Wait an hour" || show.ResultLabels["ok"] != "Approved" || !strings.Contains(rec.Body.String(), `"layout":`+layout) {
				t.Errorf("version 2 shows %+v: %s", show, rec.Body)
			}
		} else if show.Name != nil || show.Labels == nil || len(show.Labels) != 0 || show.ResultLabels == nil || string(show.Layout) != "null" {
			t.Errorf("version %d without names shows %+v", i+1, show)
		}
	}

	e.mustDraft(t, "admin-a", "only_draft", draftOf(`{}`, 0))
	missing := e.do(t, http.MethodGet, wfPath+"/no_such/versions", "admin-a", "", "")
	wantProblem(t, missing, http.StatusNotFound, problem.NotFound)
	for _, tc := range []struct{ token, path string }{
		{"admin-b", "/triage/versions"}, {"admin-b", "/triage/versions/1"}, {"admin-a", "/triage/versions/4"}, {"admin-a", "/triage/versions/0"},
		{"admin-a", "/triage/versions/-1"}, {"admin-a", "/Bad-Key/versions"}, {"admin-a", "/Bad-Key/versions/1"}, {"admin-a", "/only_draft/versions"},
	} {
		rec := e.do(t, http.MethodGet, wfPath+tc.path, tc.token, "", "")
		if rec.Code != http.StatusNotFound || rec.Body.String() != missing.Body.String() {
			t.Errorf("%s %s = %d, want the one 404: %s", tc.token, tc.path, rec.Code, rec.Body)
		}
	}
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"/triage/versions/one", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"/triage/versions?limit=0", "admin-a", "", ""), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"/triage/versions?cursor=x", "admin-a", "", ""), http.StatusBadRequest, problem.InvalidCursor)
}

// CI-1 (API), the draft half: a draft keeps the bytes of body and layout, for
// every workflow fixture of the configuration surface, and for a body that is
// no workflow at all.
// covers: putWorkflowDefinitionDraft 200
// covers: getWorkflowDefinitionDraft 200
func TestWorkflowDraftKeepsTheBytes(t *testing.T) {
	e := newWFEnv(t)
	files, err := filepath.Glob("../configsurface/testdata/fixtures/workflow/*.json")
	if err != nil || len(files) < 10 {
		t.Fatalf("%d fixtures, %v", len(files), err)
	}
	bodies := []string{`{ "z" : 1.0,  "a":"\u0041\/\u0000", "steps": 7 }`}
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		bodies = append(bodies, strings.TrimSpace(string(b)))
	}
	layout := `{ "b":[1,  2.50], "a" : null }`
	for i, b := range bodies {
		key := fmt.Sprintf("bytes_%d", i)
		put := e.saveDraft(t, "admin-a", key, "", `{"layout": `+layout+`, "name": "Größe", "labels": {"s": "Schritt"}, "result_labels": {"ok": "Gut"}, "base_version": 0, "body": `+b+`}`)
		get := e.do(t, http.MethodGet, wfPath+"/"+key+"/draft", "admin-a", "", "")
		for name, rec := range map[string]*httptest.ResponseRecorder{"put": put, "get": get} {
			d := decodeInto[wfDraft](t, rec, http.StatusOK)
			if !strings.Contains(rec.Body.String(), `"body":`+b+`,`) || !strings.Contains(rec.Body.String(), `"layout":`+layout) {
				t.Errorf("%s %d does not keep the bytes: %s", name, i, rec.Body)
			}
			if d.Key != key || d.Name == nil || *d.Name != "Größe" || d.Labels["s"] != "Schritt" || d.ResultLabels["ok"] != "Gut" || d.Version != 1 ||
				d.UpdatedBy.ID != e.a.admin.PrincipalID || d.UpdatedAt == "" {
				t.Errorf("%s %d = %+v", name, i, d)
			}
		}
		if put.Header().Get("ETag") == "" || put.Header().Get("ETag") != get.Header().Get("ETag") || put.Body.String() != get.Body.String() {
			t.Errorf("%d: PUT and GET differ: %q %q", i, put.Header().Get("ETag"), get.Header().Get("ETag"))
		}
		var stored string
		if err := e.super.QueryRow(t.Context(), `SELECT body::text FROM workflow_drafts WHERE tenant_id = $1 AND key = $2`, e.a.id, key).Scan(&stored); err != nil || stored != b {
			t.Errorf("%d: stored %q, %v", i, stored, err)
		}
	}
}

type draftConflict struct {
	Code      problem.Code `json:"code"`
	UpdatedBy wfPerson     `json:"updated_by"`
	UpdatedAt string       `json:"updated_at"`
}

// covers: putWorkflowDefinitionDraft 200 404 412 428
// covers: deleteWorkflowDefinitionDraft 204 404 412 428
// covers: getWorkflowDefinitionDraft 404
func TestWorkflowDraftETag(t *testing.T) {
	e := newWFEnv(t)
	path := wfPath + "/triage/draft"
	conflict := func(name string, rec *httptest.ResponseRecorder, current string) {
		t.Helper()
		c := decodeInto[draftConflict](t, rec, http.StatusPreconditionFailed)
		if c.Code != problem.VersionConflict || c.UpdatedBy.ID != e.a.admin.PrincipalID || c.UpdatedAt == "" || rec.Header().Get("ETag") != current {
			t.Errorf("%s: %+v, ETag %q, want %q", name, c, rec.Header().Get("ETag"), current)
		}
	}
	wantProblem(t, e.do(t, http.MethodGet, path, "admin-a", "", ""), http.StatusNotFound, problem.NotFound)
	wantProblem(t, e.do(t, http.MethodPut, path, "admin-a", "n1", draftOf(`{}`, 0)), http.StatusPreconditionRequired, problem.IfMatchRequired)
	wantProblem(t, e.hdr(t, http.MethodPut, path, "admin-a", "n2", draftOf(`{}`, 0), map[string]string{"If-None-Match": `"x"`}), http.StatusPreconditionRequired, problem.IfMatchRequired)
	wantProblem(t, e.saveDraft(t, "admin-a", "triage", `"x"`, draftOf(`{}`, 0)), http.StatusNotFound, problem.NotFound)
	if got := e.draftRows(t); got != "" {
		t.Fatalf("a refused save wrote %s", got)
	}

	e1 := e.mustDraft(t, "admin-a", "triage", draftOf(`{"n":1}`, 0))
	conflict("create over a draft", e.saveDraft(t, "admin-a", "triage", "", draftOf(`{"n":2}`, 0)), e1)
	rec := e.saveDraft(t, "admin-a", "triage", e1, draftOf(`{"n":2}`, 0))
	if d := decodeInto[wfDraft](t, rec, http.StatusOK); d.Version != 2 || string(d.Body) != `{"n":2}` {
		t.Fatalf("replaced = %+v", d)
	}
	e2 := rec.Header().Get("ETag")
	if e2 == e1 {
		t.Fatal("a save kept the ETag")
	}
	before := e.draftRows(t)
	conflict("a stale save", e.saveDraft(t, "admin-a", "triage", e1, draftOf(`{"n":3}`, 0)), e2)
	conflict("a stale discard", e.hdr(t, http.MethodDelete, path, "admin-a", "d1", "", map[string]string{"If-Match": e1}), e2)
	wantProblem(t, e.do(t, http.MethodDelete, path, "admin-a", "d2", ""), http.StatusPreconditionRequired, problem.IfMatchRequired)
	if after := e.draftRows(t); after != before {
		t.Errorf("a refused write changed the draft:\n%s\n%s", before, after)
	}

	for range 2 { // the second is the stored answer
		if rec := e.hdr(t, http.MethodDelete, path, "admin-a", "d3", "", map[string]string{"If-Match": e2}); rec.Code != http.StatusNoContent || rec.Body.Len() != 0 {
			t.Fatalf("discard = %d: %s", rec.Code, rec.Body)
		}
	}
	wantProblem(t, e.hdr(t, http.MethodDelete, path, "admin-a", "d4", "", map[string]string{"If-Match": e2}), http.StatusNotFound, problem.NotFound)

	// Discarded and made again: the same version number, and no old ETag fits.
	e3 := e.mustDraft(t, "admin-a", "triage", draftOf(`{"n":1}`, 0))
	conflict("an ETag of the discarded draft", e.saveDraft(t, "admin-a", "triage", e1, draftOf(`{"n":4}`, 0)), e3)

	var audited int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_type = 'workflow_definition'`, e.a.id).Scan(&audited); err != nil || audited != 0 {
		t.Errorf("%d audit entries for drafts, %v, want 0", audited, err)
	}
}

// A repeat with the same Idempotency-Key saves once and gets the same answer;
// the key with another body is refused.
func TestWorkflowDraftReplaySavesOnce(t *testing.T) {
	e := newWFEnv(t)
	h := map[string]string{"If-None-Match": "*"}
	first := e.hdr(t, http.MethodPut, wfPath+"/triage/draft", "admin-a", "same", draftOf(`{ "n": 1 }`, 0), h)
	rows := e.draftRows(t)
	again := e.hdr(t, http.MethodPut, wfPath+"/triage/draft", "admin-a", "same", draftOf(`{ "n": 1 }`, 0), h)
	if first.Code != http.StatusOK || again.Code != http.StatusOK || first.Body.String() != again.Body.String() || first.Header().Get("ETag") != again.Header().Get("ETag") {
		t.Errorf("first %d %s, repeat %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	if got := e.draftRows(t); got != rows {
		t.Errorf("the repeat saved again")
	}
	wantProblem(t, e.hdr(t, http.MethodPut, wfPath+"/triage/draft", "admin-a", "same", draftOf(`{ "n": 2 }`, 0), h), http.StatusConflict, problem.IdempotencyKeyReuse)
}

// covers: putWorkflowDefinitionDraft 400 422
// covers: deleteWorkflowDefinitionDraft 400 422
func TestWorkflowDraftInvalidInputWritesNothing(t *testing.T) {
	e := newWFEnv(t)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	mustPublishID(t, e, "admin-a", "other", wfBody("incident", "short_description"))
	if code, b := e.wfPublish(t, "admin-a", "other", "o2", wfBody("incident", "short_description")); code != http.StatusCreated {
		t.Fatalf("other v2 = %d: %s", code, b)
	}
	const invalidDef = problem.WorkflowDefinitionInvalid
	before := e.draftRows(t)
	for _, tc := range []struct {
		name, key, body string
		status          int
		code            problem.Code
		pointer, rule   string
	}{
		{"not JSON", "triage", `{"body":`, 400, problem.ValidationFailed, "/body", ""},
		{"an array", "triage", `[]`, 400, problem.ValidationFailed, "", ""},
		{"null", "triage", `null`, 400, problem.ValidationFailed, "", ""},
		{"no body member", "triage", `{"base_version": 0}`, 400, problem.ValidationFailed, "/body", "required"},
		{"body is text", "triage", `{"body": "{}", "base_version": 0}`, 400, problem.ValidationFailed, "/body", "type"},
		{"body is null", "triage", `{"body": null, "base_version": 0}`, 400, problem.ValidationFailed, "/body", "type"},
		{"body is an array", "triage", `{"body": [], "base_version": 0}`, 400, problem.ValidationFailed, "/body", "type"},
		{"no base_version", "triage", `{"body": {}}`, 400, problem.ValidationFailed, "/base_version", "required"},
		{"base_version is text", "triage", `{"body": {}, "base_version": "1"}`, 400, problem.ValidationFailed, "/base_version", "type"},
		{"base_version is a fraction", "triage", `{"body": {}, "base_version": 0.5}`, 400, problem.ValidationFailed, "/base_version", "type"},
		{"layout is an array", "triage", `{"body": {}, "base_version": 0, "layout": []}`, 400, problem.ValidationFailed, "/layout", "type"},
		{"name is a number", "triage", `{"body": {}, "base_version": 0, "name": 1}`, 400, problem.ValidationFailed, "/name", "type"},
		{"an empty name", "triage", `{"body": {}, "base_version": 0, "name": ""}`, 400, problem.ValidationFailed, "/name", "min_length"},
		{"NUL in the name", "triage", `{"body": {}, "base_version": 0, "name": "a\u0000"}`, 400, problem.ValidationFailed, "/name", "pattern"},
		{"a label is a number", "triage", `{"body": {}, "base_version": 0, "labels": {"s": 1}}`, 400, problem.ValidationFailed, "/labels", "type"},
		{"labels is an array", "triage", `{"body": {}, "base_version": 0, "labels": []}`, 400, problem.ValidationFailed, "/labels", "type"},
		{"NUL in a label", "triage", `{"body": {}, "base_version": 0, "result_labels": {"s": "\u0000"}}`, 400, problem.ValidationFailed, "/result_labels", "pattern"},
		{"a member the server sets", "triage", `{"body": {}, "base_version": 0, "version": 9}`, 400, problem.UnknownField, "", ""},
		{"a duplicate member in the body", "triage", `{"body": {"a": 1, "a": 2}, "base_version": 0}`, 422, invalidDef, "/body/body/a", "duplicate"},
		{"a malformed key", "Bad-Key", draftOf(`{}`, 0), 422, invalidDef, "/key", "key"},
		{"a version that does not exist", "triage", draftOf(`{}`, 2), 422, invalidDef, "/base_version", "invalid"},
		{"a negative version", "triage", draftOf(`{}`, -1), 422, invalidDef, "/base_version", "invalid"},
		{"a version over int4", "triage", `{"body": {}, "base_version": 99999999999}`, 422, invalidDef, "/base_version", "invalid"},
		{"a version of an unpublished key", "new_one", draftOf(`{}`, 1), 422, invalidDef, "/base_version", "invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p := wantProblem(t, e.saveDraft(t, "admin-a", tc.key, "", tc.body), tc.status, tc.code)
			if tc.pointer != "" && (len(p.Errors) != 1 || p.Errors[0].Pointer != tc.pointer || tc.rule != "" && p.Errors[0].Rule != tc.rule) {
				t.Errorf("errors = %+v, want %s (%s)", p.Errors, tc.pointer, tc.rule)
			}
		})
	}
	wantProblem(t, e.hdr(t, http.MethodPut, wfPath+"/triage/draft", "admin-a", "", draftOf(`{}`, 0), map[string]string{"If-None-Match": "*"}), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.hdr(t, http.MethodDelete, wfPath+"/triage/draft", "admin-a", "", "", map[string]string{"If-Match": `"x"`}), http.StatusBadRequest, problem.ValidationFailed)
	wantProblem(t, e.hdr(t, http.MethodDelete, wfPath+"/Bad-Key/draft", "admin-a", "bk", "", map[string]string{"If-Match": `"x"`}), http.StatusUnprocessableEntity, invalidDef)
	wantProblem(t, e.do(t, http.MethodGet, wfPath+"/Bad-Key/draft", "admin-a", "", ""), http.StatusNotFound, problem.NotFound)
	if after := e.draftRows(t); after != before {
		t.Errorf("invalid input wrote a draft: %s", after)
	}
	// Every existing version, and 0, is accepted.
	for i, base := range []int{0, 1, 2} {
		etag := ""
		if i > 0 {
			etag = e.do(t, http.MethodGet, wfPath+"/other/draft", "admin-a", "", "").Header().Get("ETag")
		}
		if d := decodeInto[wfDraft](t, e.saveDraft(t, "admin-a", "other", etag, draftOf(`{}`, base)), http.StatusOK); d.BaseVersion != base {
			t.Errorf("base_version = %d, want %d", d.BaseVersion, base)
		}
	}
}

// Each part at its limit is saved, and one more is 422: the server's measure
// is the table's CHECK.
// covers: putWorkflowDefinitionDraft 422
func TestWorkflowDraftSizeLimits(t *testing.T) {
	e := newWFEnv(t)
	x := func(n int) string { return strings.Repeat("x", n) }
	// jsonb writes {"k": "<v>"}: 9 characters around the value; é takes two
	// bytes, and \n and \u0001 are written escaped.
	labels := func(n int) string { return `{"k":"é\n\u0001` + x(n-9-2-2-6) + `"}` }
	for i, tc := range []struct{ name, pointer, at, over string }{
		{"layout", "/layout", `"layout": {"k":"` + x(262144-8) + `"}`, `"layout": {"k":"` + x(262144-7) + `"}`},
		{"labels", "/labels", `"labels": ` + labels(65536), `"labels": ` + labels(65537)},
		{"result labels", "/result_labels", `"result_labels": ` + labels(65536), `"result_labels": ` + labels(65537)},
		{"name", "/name", `"name": "` + strings.Repeat("é", 200) + `"`, `"name": "` + strings.Repeat("é", 201) + `"`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := fmt.Sprintf("size_%d", i)
			p := wantProblem(t, e.saveDraft(t, "admin-a", key, "", `{"body": {}, "base_version": 0, `+tc.over+`}`), http.StatusUnprocessableEntity, "draft_too_large")
			if len(p.Errors) != 1 || p.Errors[0].Pointer != tc.pointer {
				t.Errorf("errors = %+v, want %s", p.Errors, tc.pointer)
			}
			if e.draftRows(t) != "" {
				t.Error("a draft over the limit was written")
			}
			etag := e.mustDraft(t, "admin-a", key, `{"body": {}, "base_version": 0, `+tc.at+`}`)
			if rec := e.hdr(t, http.MethodDelete, wfPath+"/"+key+"/draft", "admin-a", uuid.NewString(), "", map[string]string{"If-Match": etag}); rec.Code != http.StatusNoContent {
				t.Fatalf("discard = %d", rec.Code)
			}
		})
	}
	// The request limit is the body column's, so a body can't be over it alone.
	p := wantProblem(t, e.saveDraft(t, "admin-a", "size_body", "", draftOf(`{"k":"`+x(1<<20)+`"}`, 0)), http.StatusBadRequest, problem.ValidationFailed)
	if len(p.Errors) != 1 || p.Errors[0].Rule != "max_size" {
		t.Errorf("errors = %+v, want max_size", p.Errors)
	}
}

// covers: putWorkflowDefinitionDraft 422
func TestWorkflowDraftLimitPerTenant(t *testing.T) {
	e := newWFEnv(t)
	fill := func(tn etTenant, n int) {
		t.Helper()
		if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_drafts (tenant_id, key, id, body, base_version, created_by, updated_by)
			SELECT $1, 'fill_' || g, gen_random_uuid(), '{}', 0, $2, $2 FROM generate_series(1, $3::int) g`, tn.id, tn.admin.PrincipalID, n); err != nil {
			t.Fatal(err)
		}
	}
	fill(e.b, 500)
	fill(e.a, 499)
	etag := e.mustDraft(t, "admin-a", "last_one", draftOf(`{}`, 0)) // tenant B's drafts don't count
	before := e.draftRows(t)
	wantProblem(t, e.saveDraft(t, "admin-a", "one_more", "", draftOf(`{}`, 0)), http.StatusUnprocessableEntity, "too_many_drafts")
	if e.draftRows(t) != before {
		t.Error("the refused create changed the drafts")
	}
	rec := e.saveDraft(t, "admin-a", "last_one", etag, draftOf(`{"n":2}`, 0))
	if rec.Code != http.StatusOK {
		t.Fatalf("replace at the limit = %d: %s", rec.Code, rec.Body)
	}
	if d := e.hdr(t, http.MethodDelete, wfPath+"/last_one/draft", "admin-a", "del", "", map[string]string{"If-Match": rec.Header().Get("ETag")}); d.Code != http.StatusNoContent {
		t.Fatalf("discard = %d", d.Code)
	}
	e.mustDraft(t, "admin-a", "one_more", draftOf(`{}`, 0))
}

// Eight admins at once: one create wins, then one replace of the same ETag.
// covers: putWorkflowDefinitionDraft 200 412
func TestWorkflowDraftConcurrentSaves(t *testing.T) {
	e := newWFEnv(t)
	race := func(etag string) string {
		t.Helper()
		var wg sync.WaitGroup
		recs := make([]*httptest.ResponseRecorder, 8)
		for i := range recs {
			wg.Go(func() { recs[i] = e.saveDraft(t, "admin-a", "race", etag, draftOf(fmt.Sprintf(`{"n":%d}`, i), 0)) })
		}
		wg.Wait()
		won := ""
		for i, r := range recs {
			switch {
			case r.Code == http.StatusOK && won == "":
				won = r.Header().Get("ETag")
			case r.Code != http.StatusPreconditionFailed:
				t.Errorf("save %d = %d: %s", i, r.Code, r.Body)
			}
		}
		if won == "" {
			t.Fatal("no save won")
		}
		return won
	}
	race(race(""))
	d := decodeInto[wfDraft](t, e.do(t, http.MethodGet, wfPath+"/race/draft", "admin-a", "", ""), http.StatusOK)
	if d.Version != 2 {
		t.Errorf("version = %d, want 2", d.Version)
	}
}

// A request that waits for another user's save of the draft gets a 412 that
// names that user, on every route that locks the draft.
// covers: putWorkflowDefinitionDraft 412
// covers: deleteWorkflowDefinitionDraft 412
// covers: publishWorkflowDefinitionDraft 412
func TestWorkflowDraftConflictAfterAWaitNamesTheOtherUser(t *testing.T) {
	e := newWFEnv(t)
	ctx := t.Context()
	for id, name := range map[uuid.UUID]string{e.a.admin.PrincipalID: "Ada", e.a.user.PrincipalID: "Bob"} {
		if _, err := e.super.Exec(ctx, `UPDATE principals SET display_name = $2 WHERE id = $1`, id, name); err != nil {
			t.Fatal(err)
		}
	}
	for name, send := range map[string]func(key, etag string) *httptest.ResponseRecorder{
		"put": func(key, etag string) *httptest.ResponseRecorder {
			return e.saveDraft(t, "admin-a", key, etag, draftOf(`{"n":2}`, 0))
		},
		"delete": func(key, etag string) *httptest.ResponseRecorder {
			return e.hdr(t, http.MethodDelete, wfPath+"/"+key+"/draft", "admin-a", uuid.NewString(), "", map[string]string{"If-Match": etag})
		},
		"publish": func(key, etag string) *httptest.ResponseRecorder {
			return e.publishDraft(t, "admin-a", key, "", etag, `{}`)
		},
	} {
		t.Run(name, func(t *testing.T) {
			etag := e.mustDraft(t, "admin-a", name, draftOf(`{"n":1}`, 0))
			tx, err := e.super.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
			var holder int
			if err := tx.QueryRow(ctx, `UPDATE workflow_drafts SET version = version + 1, updated_by = $3 WHERE tenant_id = $1 AND key = $2 RETURNING pg_backend_pid()`,
				e.a.id, name, e.a.user.PrincipalID).Scan(&holder); err != nil {
				t.Fatal(err)
			}
			answer := make(chan *httptest.ResponseRecorder, 1)
			go func() { answer <- send(name, etag) }()
			for deadline := time.Now().Add(30 * time.Second); ; time.Sleep(10 * time.Millisecond) {
				var waits bool
				if err := e.super.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1 = ANY (pg_blocking_pids(pid)))`, holder).Scan(&waits); err != nil {
					t.Fatal(err)
				}
				if waits {
					break
				}
				if time.Now().After(deadline) {
					t.Fatal("the request does not wait for the save")
				}
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatal(err)
			}
			rec := <-answer
			var p struct {
				UpdatedBy wfPerson `json:"updated_by"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusPreconditionFailed {
				t.Fatalf("status %d, %v: %s", rec.Code, err, rec.Body)
			}
			if p.UpdatedBy.ID != e.a.user.PrincipalID || p.UpdatedBy.DisplayName == nil || *p.UpdatedBy.DisplayName != "Bob" {
				t.Errorf("the 412 names %s, want Bob", rec.Body)
			}
		})
	}
}

// The same Idempotency-Key with another If-Match is another discard: it is not
// answered with the 204 of the first one while the newer draft stays.
// covers: deleteWorkflowDefinitionDraft 204 409
func TestWorkflowDraftDiscardKeyBelongsToItsIfMatch(t *testing.T) {
	e := newWFEnv(t)
	discard := func(etag string) *httptest.ResponseRecorder {
		return e.hdr(t, http.MethodDelete, wfPath+"/triage/draft", "admin-a", "same", "", map[string]string{"If-Match": etag})
	}
	first := e.mustDraft(t, "admin-a", "triage", draftOf(`{"n":1}`, 0))
	if rec := discard(first); rec.Code != http.StatusNoContent {
		t.Fatalf("discard = %d: %s", rec.Code, rec.Body)
	}
	second := e.mustDraft(t, "admin-a", "triage", draftOf(`{"n":2}`, 0))
	wantProblem(t, discard(second), http.StatusConflict, problem.IdempotencyKeyReuse)
	if rec := discard(first); rec.Code != http.StatusNoContent {
		t.Errorf("a repeat of the first discard = %d: %s", rec.Code, rec.Body)
	}
	if got := e.do(t, http.MethodGet, wfPath+"/triage/draft", "admin-a", "", "").Header().Get("ETag"); got != second {
		t.Errorf("the draft is %q, want %q", got, second)
	}
}

// Who may call: staff who are neither admin nor auditor get 403 everywhere,
// an auditor on the draft and write routes, an outside user everywhere; and
// before the body is read, so an unusable body is 403 too.
// covers: listWorkflowDefinitions 403
// covers: listWorkflowDefinitionVersions 403
// covers: getWorkflowDefinitionVersion 403
// covers: getWorkflowDefinitionDraft 403
// covers: putWorkflowDefinitionDraft 403
// covers: deleteWorkflowDefinitionDraft 403
// covers: putWorkflowDefinitionState 403
// covers: checkWorkflowDefinitionDraft 403
// covers: publishWorkflowDefinitionDraft 403
func TestWorkflowBuilderRoutesAreForAdmins(t *testing.T) {
	e := newWFEnv(t)
	e.addAuditor(t)
	e.addOutsideToken(t)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	etag := e.mustDraft(t, "admin-a", "triage", draftOf(`{}`, 1))
	before := e.wfWrites(t) + e.draftRows(t)
	for _, op := range []struct {
		method, path, body string
		auditor            bool
	}{
		{http.MethodGet, "", "", true},
		{http.MethodGet, "/triage/versions", "", true},
		{http.MethodGet, "/triage/versions/1", "", true},
		{http.MethodGet, "/triage/draft", "", false},
		{http.MethodPut, "/triage/draft", draftOf(`{"n":1}`, 0), false},
		{http.MethodPut, "/triage/draft", `{"body": 1}`, false},
		{http.MethodPut, "/Bad-Key/draft", `{"body": 1}`, false},
		{http.MethodDelete, "/triage/draft", "", false},
		{http.MethodPut, "/triage/state", `{"enabled": false}`, false},
		{http.MethodPut, "/triage/state", `{"enabled": 7}`, false},
		{http.MethodPost, "/triage/draft:check", "", false},
		{http.MethodPost, "/triage/draft:publish", `{}`, false},
		{http.MethodPost, "/Bad-Key/draft:publish", `{"x": 1}`, false},
	} {
		for _, token := range []string{"user-a", "lookalike-a", "auditor-a", "outside-a"} {
			idem := ""
			if op.method != http.MethodGet {
				idem = uuid.NewString()
			}
			rec := e.hdr(t, op.method, wfPath+op.path, token, idem, op.body, map[string]string{"If-Match": etag})
			want, code := http.StatusForbidden, problem.Forbidden
			if token == "outside-a" {
				code = "external_not_allowed"
			}
			if token == "auditor-a" && op.auditor {
				want = http.StatusOK
			}
			if rec.Code != want {
				t.Errorf("%s %s %s = %d, want %d: %s", token, op.method, op.path, rec.Code, want, rec.Body)
			} else if want == http.StatusForbidden {
				wantProblem(t, rec, want, code)
			}
		}
	}
	if after := e.wfWrites(t) + e.draftRows(t); after != before {
		t.Errorf("a refused request wrote:\n%s\n%s", before, after)
	}
}

// CI-9: tenant B gets, on every route, the answer of a key that does not
// exist, and nothing of A's changes.
// covers: getWorkflowDefinitionDraft 404
// covers: putWorkflowDefinitionState 404
// covers: checkWorkflowDefinitionDraft 404
// covers: publishWorkflowDefinitionDraft 404
func TestWorkflowBuilderRoutesAreTenantScoped(t *testing.T) {
	e := newWFEnv(t)
	mustPublishID(t, e, "admin-a", "triage", wfBody("incident", "short_description"))
	etag := e.mustDraft(t, "admin-a", "triage", draftOf(`{"secret":"a"}`, 1))
	before := e.wfWrites(t) + e.draftRows(t)
	for _, op := range []struct{ method, tail, body string }{
		{http.MethodGet, "", ""}, {http.MethodGet, "/versions", ""}, {http.MethodGet, "/versions/1", ""}, {http.MethodGet, "/draft", ""},
		{http.MethodPut, "/draft", draftOf(`{}`, 0)}, {http.MethodDelete, "/draft", ""}, {http.MethodPut, "/state", `{"enabled": false}`},
		{http.MethodPost, "/draft:check", ""}, {http.MethodPost, "/draft:publish", `{}`},
	} {
		send := func(key string) *httptest.ResponseRecorder {
			idem := ""
			if op.method != http.MethodGet {
				idem = uuid.NewString()
			}
			return e.hdr(t, op.method, wfPath+"/"+key+op.tail, "admin-b", idem, op.body, map[string]string{"If-Match": etag})
		}
		foreign, missing := send("triage"), send("no_such")
		if foreign.Code != http.StatusNotFound || foreign.Body.String() != missing.Body.String() {
			t.Errorf("%s %s: foreign %d %s, missing %d %s", op.method, op.tail, foreign.Code, foreign.Body, missing.Code, missing.Body)
		}
	}
	// A base_version is one of B's own versions, never A's.
	wantProblem(t, e.saveDraft(t, "admin-b", "triage", "", draftOf(`{}`, 1)), http.StatusUnprocessableEntity, problem.WorkflowDefinitionInvalid)
	if after := e.wfWrites(t) + e.draftRows(t); after != before {
		t.Errorf("tenant B changed tenant A:\n%s\n%s", before, after)
	}
	e.mustDraft(t, "admin-b", "triage", draftOf(`{}`, 0)) // B's own draft of the same key
	if d := decodeInto[wfDraft](t, e.do(t, http.MethodGet, wfPath+"/triage/draft", "admin-a", "", ""), http.StatusOK); string(d.Body) != `{"secret":"a"}` {
		t.Errorf("A's draft = %s", d.Body)
	}
}
