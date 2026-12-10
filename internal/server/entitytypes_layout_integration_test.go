//go:build integration

// P13A1-08 (TICK-1425, ADR-014 L1-L3): a definition's form layout, against a
// real PostgreSQL through the real handler. Helpers are in
// entitytypes_integration_test.go.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// etLayout fits etSchema.
const etLayout = `{"format":1,"pinned":["note"],"sections":[{"key":"main","title":"Main <1>","fields":["short_description","state"]}],
  "portal":{"fields":["short_description","note"],"steps":["main"]}}`

// layoutBody is a publish body for the etSchema definition with layout, or
// with no layout member when it is empty.
func layoutBody(schema, layout string) string {
	if layout != "" {
		layout = `, "layout": ` + layout
	}
	return fmt.Sprintf(`{"definition": {"schema": %s, %s%s}}`, schema, etDefTail, layout)
}

// wantLayout asserts the layout member of an entity-type body; want "null" is
// no layout. The member must be present either way.
func wantLayout(t *testing.T, body []byte, want string) {
	t.Helper()
	var got struct {
		Layout *json.RawMessage `json:"layout"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatal(err)
	}
	if got.Layout == nil { // absent, or null
		if want != "null" || !strings.Contains(string(body), `"layout":null`) {
			t.Errorf("layout = absent or null, want %s: %s", want, body)
		}
		return
	}
	var g, w any
	if json.Unmarshal(*got.Layout, &g) != nil || json.Unmarshal([]byte(want), &w) != nil || !reflect.DeepEqual(g, w) {
		t.Errorf("layout = %s, want %s", *got.Layout, want)
	}
}

func (e *etEnv) getType(t *testing.T, path string) []byte {
	t.Helper()
	rec := e.do(t, http.MethodGet, path, "user-a", "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d: %s", path, rec.Code, rec.Body)
	}
	return rec.Body.Bytes()
}

// recordStamp is every record of tenant A with its schema version and updated_at.
func (e *etEnv) recordStamp(t *testing.T) string {
	t.Helper()
	var s string
	if err := e.super.QueryRow(t.Context(), `
SELECT count(*) || ' ' || coalesce(string_agg(id || '@' || version || '@' || schema_version || '@' || updated_at, ',' ORDER BY id), '')
FROM records WHERE tenant_id = $1`, e.a.id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// covers: publishEntityTypeVersion 201
// covers: getEntityType 200
// covers: getEntityTypeVersion 200
func TestLayoutOnlyPublishIsCompatibleAndTouchesNoRecord(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	for i := range 3 {
		e.mustCreateRec(t, "user-a", "incident", fmt.Sprintf("r-%d", i), `{"short_description": "x"}`)
	}
	records, backfills := e.recordStamp(t), etBackfills(t, e, e.a.id)

	rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-layout", layoutBody(etSchema, etLayout))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"compat":"compatible"`) {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	wantLayout(t, rec.Body.Bytes(), etLayout)
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), etLayout)
	wantLayout(t, e.getType(t, etVersionsPath+"/2"), etLayout)
	wantLayout(t, e.getType(t, etVersionsPath+"/1"), "null")

	if got := e.recordStamp(t); got != records {
		t.Errorf("records changed: %s -> %s", records, got)
	}
	if got := etBackfills(t, e, e.a.id); got != backfills {
		t.Errorf("backfills = %+v, want %+v", got, backfills)
	}
	// The publish is audited, though its diff, which covers the schema, has nothing to show.
	var publishes int
	if err := e.super.QueryRow(t.Context(), `
SELECT count(*) FROM audit_log a JOIN entity_definitions d ON d.tenant_id = a.tenant_id AND d.id = a.subject_id
WHERE a.tenant_id = $1 AND d.key = 'incident' AND a.domain = 'config' AND a.subject_type = 'entity_definition' AND a.action = 'publish'`, e.a.id).Scan(&publishes); err != nil || publishes != 1 {
		t.Errorf("%d publish audit entries (err %v), want 1", publishes, err)
	}
	// The layout is outside the hashed schema bytes (L1).
	var same bool
	if err := e.super.QueryRow(t.Context(), `
SELECT count(DISTINCT schema_sha256) = 1 AND count(*) = 2 AND count(layout) = 1
FROM entity_definition_versions WHERE tenant_id = $1`, e.a.id).Scan(&same); err != nil || !same {
		t.Errorf("schema hash or layout column wrong (err %v)", err)
	}
}

// covers: publishEntityTypeVersion 422
func TestLayoutRefusalsNameThePointerAndWriteNothing(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	before := e.etWrites(t)
	// Optional properties f0..f6, so seven can be pinned.
	var props strings.Builder
	for i := range 7 {
		fmt.Fprintf(&props, `"f%d": {"type": "string"}, `, i)
	}
	schema := strings.Replace(etSchema, `"note": {`, props.String()+`"note": {`, 1)
	sections := make([]string, 51)
	for i := range sections {
		sections[i] = fmt.Sprintf(`{"key":"s%d","title":"S","fields":[]}`, i)
	}
	sec := func(key, title string) string {
		return `{"format":1,"sections":[{"key":` + key + `,"title":` + title + `,"fields":[]}]}`
	}
	for name, c := range map[string]struct{ layout, pointer, rule string }{
		"unknown-pinned":    {`{"format":1,"pinned":["nope"]}`, "/pinned/0", "unknown_property"},
		"unknown-section":   {`{"format":1,"sections":[{"key":"a","title":"A","fields":["nope"]}]}`, "/sections/0/fields/0", "unknown_property"},
		"unknown-portal":    {`{"format":1,"portal":{"fields":["short_description","nope"]}}`, "/portal/fields/1", "unknown_property"},
		"not-disjoint":      {`{"format":1,"pinned":["note"],"sections":[{"key":"a","title":"A","fields":["note"]}]}`, "/sections/0/fields/0", "duplicate"},
		"twice":             {`{"format":1,"pinned":["note","note"]}`, "/pinned/1", "duplicate"},
		"seven-pinned":      {`{"format":1,"pinned":["f0","f1","f2","f3","f4","f5","f6"]}`, "/pinned", "max_items"},
		"51-sections":       {`{"format":1,"sections":[` + strings.Join(sections, ",") + `]}`, "/sections", "max_items"},
		"section-key":       {sec(`"A"`, `"T"`), "/sections/0/key", "pattern"},
		"section-key-twice": {`{"format":1,"sections":[{"key":"a","title":"A","fields":[]},{"key":"a","title":"A","fields":[]}]}`, "/sections/1/key", "duplicate"},
		"title-empty":       {sec(`"a"`, `""`), "/sections/0/title", "length"},
		"title-long":        {sec(`"a"`, `"`+strings.Repeat("x", 81)+`"`), "/sections/0/title", "length"},
		"title-nul":         {sec(`"a"`, `"a\u0000b"`), "/sections/0/title", "invalid_character"}, // jsonb refuses a NUL: 500 without the check
		"portal-required":   {`{"format":1,"portal":{"fields":["note"]}}`, "/portal/fields", "required:short_description"},
		"step-unknown":      {`{"format":1,"pinned":["short_description"],"portal":{"fields":["short_description"],"steps":["nope"]}}`, "/portal/steps/0", "unknown_section"},
		"step-twice":        {`{"format":1,"pinned":["short_description"],"sections":[{"key":"a","title":"A","fields":[]}],"portal":{"fields":["short_description"],"steps":["a","a"]}}`, "/portal/steps/1", "duplicate"},
		"not-in-a-step":     {`{"format":1,"sections":[{"key":"a","title":"A","fields":["note"]}],"portal":{"fields":["short_description"],"steps":["a"]}}`, "/portal/fields/0", "not_in_step"},
		"no-format":         {`{}`, "/format", "required"},
		"not-an-object":     {`[]`, "", "type"},
		"unknown-member":    {`{"format":1,"x":1}`, "/x", "unknown_member"},
	} {
		rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-"+name, layoutBody(schema, c.layout))
		if rec.Code != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d: %s", name, rec.Code, rec.Body)
			continue
		}
		p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidLayout)
		want := problem.FieldError{Pointer: "/definition/layout" + c.pointer, Rule: c.rule}
		if len(p.Errors) != 1 || p.Errors[0] != want {
			t.Errorf("%s: errors = %+v, want %+v", name, p.Errors, want)
		}
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("refused layouts wrote rows: %v -> %v", before, after)
	}
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), "null")
}

// A valid layout does not hide a breaking schema change (L3).
// covers: publishEntityTypeVersion 422
func TestLayoutDoesNotMaskABreakingChange(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	schema := strings.Replace(etSchema, `"maxLength": 160`, `"maxLength": 10`, 1)
	wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(schema, etLayout)), http.StatusUnprocessableEntity, problem.SchemaBreakingChange)
	if n := etVersionCount(t, e); n != 1 {
		t.Errorf("%d versions, want 1", n)
	}
}

// covers: publishEntityTypeVersion 412
func TestLayoutPublishStaleIfMatch(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	if rec := e.doIfMatch(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", `W/"1"`, layoutBody(etSchema, etLayout)); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	before := e.etWrites(t)
	rec := e.doIfMatch(t, http.MethodPost, etVersionsPath, "admin-a", "k-2", `W/"1"`, layoutBody(etSchema, `{"format":1}`))
	wantProblem(t, rec, http.StatusPreconditionFailed, problem.VersionConflict)
	if after := e.etWrites(t); after != before {
		t.Errorf("a stale publish wrote rows: %v -> %v", before, after)
	}
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), etLayout)
}

// covers: publishEntityTypeVersion 201
func TestLayoutPublishIdempotentReplay(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	first := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(etSchema, etLayout))
	again := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(etSchema, etLayout))
	if first.Code != http.StatusCreated || again.Code != http.StatusCreated || first.Body.String() != again.Body.String() {
		t.Fatalf("replay differs: %d %s / %d %s", first.Code, first.Body, again.Code, again.Body)
	}
	if n := etVersionCount(t, e); n != 2 {
		t.Errorf("%d versions, want 2", n)
	}
}

// covers: publishEntityTypeVersion 403 404
// covers: getEntityType 404
func TestLayoutIsTenantAdminAndOwnTenantOnly(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(etSchema, etLayout)); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	before := e.etWrites(t)
	// The admin check precedes the body, so a bad layout is still 403.
	wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "user-a", "k-u", layoutBody(etSchema, `[]`)), http.StatusForbidden, problem.Forbidden)
	wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-b", "k-b", layoutBody(etSchema, `{"format":1}`)), http.StatusNotFound, problem.NotFound)
	wantProblem(t, e.do(t, http.MethodGet, "/api/v1/entity-types/incident", "admin-b", "", ""), http.StatusNotFound, problem.NotFound)
	// The same key in tenant B is its own type: A's layout never shows there.
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-b", "k-cb", etBody("incident", "INC")); rec.Code != http.StatusCreated {
		t.Fatalf("create in B = %d: %s", rec.Code, rec.Body)
	}
	wantLayout(t, e.do(t, http.MethodGet, "/api/v1/entity-types/incident", "admin-b", "", "").Body.Bytes(), "null")
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-b", "k-pb", layoutBody(etSchema, `{"format":1}`)); rec.Code != http.StatusCreated {
		t.Fatalf("publish in B = %d: %s", rec.Code, rec.Body)
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("tenant A's rows changed: %v -> %v", before, after)
	}
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), etLayout)
}

// A publish with no layout member keeps the stored one, also on a version
// that adds a property; null removes it. Both are compatible.
// covers: publishEntityTypeVersion 201
func TestPublishWithoutALayoutKeepsItAndNullRemovesIt(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	wider := strings.Replace(etSchema, `"note": {`, `"extra": {"type": "string"}, "note": {`, 1)
	const other = `{"format":1,"pinned":["state"],"sections":[]}`
	for i, c := range []struct{ body, want string }{
		{layoutBody(etSchema, ""), "null"},
		{layoutBody(etSchema, other), other}, // one schema, two layouts: no cached layout
		{layoutBody(etSchema, etLayout), etLayout},
		{layoutBody(wider, ""), etLayout},
		{layoutBody(wider, "null"), "null"},
		{layoutBody(wider, ""), "null"},
	} {
		rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", fmt.Sprintf("k-%d", i), c.body)
		if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"compat":"compatible"`) {
			t.Fatalf("step %d = %d: %s", i, rec.Code, rec.Body)
		}
		wantLayout(t, rec.Body.Bytes(), c.want)
	}
	var jsonNulls int // NULL is the column's only "no layout" value
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM entity_definition_versions WHERE jsonb_typeof(layout) = 'null'`).Scan(&jsonNulls); err != nil || jsonNulls != 0 {
		t.Errorf("%d versions store a JSON null (err %v), want 0", jsonNulls, err)
	}
}

// "Re-publish linked types" publishes a version of its own: it keeps the layout.
// covers: republishLinkedTypes 200
func TestRepublishLinkedKeepsTheLayout(t *testing.T) {
	e := newLinkEnv(t)
	e.createType(t, "incident", "INC")
	f := e.createFormat(t, "admin-a", "monthly", linkSlash)
	body := strings.TrimSuffix(layoutBody(etSchema, etLayout), "}") + `, "number_format": ` + ref(f, 1) + `}`
	if rec := e.publish(t, "admin-a", "incident", "", body); rec.Code != http.StatusCreated {
		t.Fatalf("link = %d: %s", rec.Code, rec.Body)
	}
	e.publishFormat(t, f, 1, linkMonthly)
	got := decodeRepublish(t, e.republish(t, "admin-a", f, 2))
	if len(got.Results) != 1 || got.Results[0].Status != "published" {
		t.Fatalf("republish = %+v", got.Results)
	}
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), etLayout)
}

// The coupled publish of PUT access takes a layout as POST .../versions does.
// covers: putEntityTypeAccess 200 422
func TestCoupledPublishTakesALayout(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	path := "/api/v1/entity-types/incident/access"
	put := func(key, def string) (int, []byte) {
		etag := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag")
		rules := `[{"id":"r1","ops":["read"],"who":{"groups":[` + uuidList(e.a.adminGroup) + `]}}]`
		rec := e.access(t, http.MethodPut, path, "admin-a", key, etag, strings.Replace(def, "{", `{"rules":`+rules+`,`, 1))
		return rec.Code, rec.Body.Bytes()
	}
	aclBefore, _ := e.aclCounts(t)
	code, body := put("k-bad", layoutBody(etSchema, `{"format":1,"pinned":["nope"]}`))
	var p etProblem
	if json.Unmarshal(body, &p) != nil || code != http.StatusUnprocessableEntity || p.Code != problem.InvalidLayout ||
		!slices.Equal(pointers(p), []string{"/definition/layout/pinned/0"}) {
		t.Errorf("bad layout = %d: %s", code, body)
	}
	if acl, _ := e.aclCounts(t); acl != aclBefore || etVersionCount(t, e) != 1 {
		t.Errorf("a refused coupled publish wrote a version")
	}
	for i, c := range []struct{ layout, want string }{{etLayout, etLayout}, {"", etLayout}, {"null", "null"}} {
		if code, body := put(fmt.Sprintf("k-%d", i), layoutBody(etSchema, c.layout)); code != http.StatusOK {
			t.Fatalf("coupled publish %d = %d: %s", i, code, body)
		}
		wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), c.want)
	}
}

// A type is created with no layout; one in the body is refused, not dropped.
// covers: createEntityType 422
func TestCreateWithALayoutIsRefusedAndWritesNothing(t *testing.T) {
	e := newETEnv(t)
	before := e.etWrites(t)
	body := strings.TrimSuffix(etBody("incident", "INC"), "}}") + `, "layout": ` + etLayout + `}}`
	p := wantProblem(t, e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-1", body), http.StatusUnprocessableEntity, problem.InvalidLayout)
	if !slices.Equal(pointers(p), []string{"/definition/layout"}) {
		t.Errorf("errors = %+v, want /definition/layout", p.Errors)
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("a refused create wrote rows: %v -> %v", before, after)
	}
}

// A kept layout does not hide why a publish is refused: removing a property
// it places answers schema_breaking_change, on both publish routes.
// covers: publishEntityTypeVersion 422
// covers: putEntityTypeAccess 422
func TestKeptLayoutDoesNotHideABreakingChange(t *testing.T) {
	e := newETEnv(t)
	etCreateIncident(t, e)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-1", layoutBody(etSchema, etLayout)); rec.Code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", rec.Code, rec.Body)
	}
	noNote := strings.Replace(etSchema, `,
    "note": {"type": "string", "description": "a <b>&amp; tag"}`, "", 1)
	if noNote == etSchema {
		t.Fatal("etSchema has no note property to remove")
	}
	before := e.etWrites(t)
	aclBefore, _ := e.aclCounts(t)
	want := func(route string, p etProblem) {
		t.Helper()
		if !slices.Equal(pointers(p), []string{"/definition/schema/properties/note"}) {
			t.Errorf("%s: errors = %+v, want the removed property", route, p.Errors)
		}
	}
	want("POST versions", wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-2", layoutBody(noNote, "")),
		http.StatusUnprocessableEntity, problem.SchemaBreakingChange))

	path := "/api/v1/entity-types/incident/access"
	etag := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag")
	rules := `{"rules":[{"id":"r1","ops":["read"],"who":{"groups":[` + uuidList(e.a.adminGroup) + `]}}],`
	want("PUT access", wantProblem(t, e.access(t, http.MethodPut, path, "admin-a", "k-3", etag, strings.Replace(layoutBody(noNote, ""), "{", rules, 1)),
		http.StatusUnprocessableEntity, problem.SchemaBreakingChange))

	if after := e.etWrites(t); after != before {
		t.Errorf("refused publishes wrote rows: %v -> %v", before, after)
	}
	if acl, _ := e.aclCounts(t); acl != aclBefore {
		t.Errorf("a refused coupled publish wrote an ACL version: %d -> %d", aclBefore, acl)
	}
	wantLayout(t, e.getType(t, "/api/v1/entity-types/incident"), etLayout)
}
