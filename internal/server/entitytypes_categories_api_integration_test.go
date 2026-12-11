//go:build integration

// TICK-1465 (ADR-015 D11, D12): categories through the entity-type routes,
// against a real PostgreSQL through the real handler. Helpers are in
// entitytypes_integration_test.go.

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
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// apiCatSchema is etSchema with the selector "category".
//
//nolint:gochecknoglobals // read-only fixture
var apiCatSchema = strings.Replace(etSchema, `"note": {`, `"category": {"type": "string", "enum": ["hardware", "software"]}, "note": {`, 1)

const apiCats = `{"format":1,"field":"category","items":{
  "hardware":{"properties":{"device_model":{"type":"string"}},"required":["device_model"]},
  "software":{"properties":{"release":{"type":"integer"}}}}}`

// apiCatBody is the create body of key with categories ("" none, "null" null).
func apiCatBody(key, prefix, cats string) string {
	if cats != "" {
		cats = `, "categories": ` + cats
	}
	return fmt.Sprintf(`{"key": %q, "name": "Type %s", "number_prefix": %q, "definition": {"schema": %s, %s%s}}`,
		key, key, prefix, apiCatSchema, etDefTail, cats)
}

// apiCatPublish is a publish body; cats as for apiCatBody, and schema "" is apiCatSchema.
func apiCatPublish(schema, cats string) string {
	if schema == "" {
		schema = apiCatSchema
	}
	if cats != "" {
		cats = `, "categories": ` + cats
	}
	return fmt.Sprintf(`{"definition": {"schema": %s, %s%s}}`, schema, etDefTail, cats)
}

func members(t *testing.T, body []byte) map[string]json.RawMessage {
	t.Helper()
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func wantCatPointer(t *testing.T, p etProblem, pointer, rule string) {
	t.Helper()
	for _, f := range p.Errors {
		if f.Pointer == pointer && f.Rule == rule {
			return
		}
	}
	t.Errorf("no error at %s with rule %s in %+v", pointer, rule, p.Errors)
}

// covers: createEntityType 201
// covers: getEntityType 200
// covers: getEntityTypeVersion 200
func TestCategoriesAreStoredReadAndAbsentWithoutThem(t *testing.T) {
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cat", apiCatBody("incident", "INC", apiCats))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	if got := members(t, rec.Body.Bytes()); string(got["categories"]) != apiCats {
		t.Errorf("categories = %s, want the request bytes", got["categories"])
	}
	cur := members(t, e.getType(t, "/api/v1/entity-types/incident"))
	if string(cur["categories"]) != apiCats || len(cur["form_schema"]) == 0 {
		t.Errorf("current read: categories %s, form_schema %s", cur["categories"], cur["form_schema"])
	}
	if !strings.Contains(string(cur["form_schema"]), "device_model") {
		t.Errorf("form_schema lacks the category field: %s", cur["form_schema"])
	}
	v1 := members(t, e.getType(t, etVersionsPath+"/1"))
	if string(v1["categories"]) != apiCats {
		t.Errorf("version read: categories %s", v1["categories"])
	}
	if _, has := v1["form_schema"]; has {
		t.Error("a version read carries form_schema")
	}

	// A type without categories: neither member, null or not.
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-plain", etBody("plain", "PLN")); rec.Code != http.StatusCreated {
		t.Fatalf("create plain = %d: %s", rec.Code, rec.Body)
	}
	for _, path := range []string{"/api/v1/entity-types/plain", "/api/v1/entity-types/plain/versions/1"} {
		for name := range members(t, e.getType(t, path)) {
			if name == "categories" || name == "form_schema" {
				t.Errorf("GET %s has %s", path, name)
			}
		}
	}
	// Another tenant's key is the one 404.
	if rec := e.do(t, http.MethodGet, "/api/v1/entity-types/incident", "admin-b", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("cross-tenant read = %d, want 404", rec.Code)
	}
}

// covers: publishEntityTypeVersion 201
// covers: publishEntityTypeVersion 422
func TestCategoriesPublishKeepsClearsAndRefuses(t *testing.T) {
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cat", apiCatBody("incident", "INC", apiCats)); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	// Absent keeps them.
	rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-keep", apiCatPublish("", ""))
	if rec.Code != http.StatusCreated || string(members(t, rec.Body.Bytes())["categories"]) != apiCats {
		t.Fatalf("publish without categories = %d: %s", rec.Code, rec.Body)
	}
	// A new category is Compatible.
	more := strings.Replace(apiCats, `"software":`, `"network":{"properties":{"vlan":{"type":"integer"}}},"software":`, 1)
	schema := strings.Replace(apiCatSchema, `["hardware", "software"]`, `["hardware", "software", "network"]`, 1)
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-more", apiCatPublish(schema, more)); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"compat":"compatible"`) {
		t.Fatalf("publish with a new category = %d: %s", rec.Code, rec.Body)
	}

	// From here every refused publish starts from what is stored, with one defect:
	// otherwise removing "network" is the breach that answers.
	before := e.etWrites(t)
	// null on a type that has categories is Breaking.
	p := wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-null", apiCatPublish(schema, "null")), http.StatusUnprocessableEntity, problem.SchemaBreakingChange)
	if len(p.Errors) == 0 {
		t.Error("the breaking refusal names no place")
	}
	// D3: the selector names a property the schema does not have.
	bad := strings.Replace(more, `"field":"category"`, `"field":"nope"`, 1)
	p = wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-d3", apiCatPublish(schema, bad)), http.StatusUnprocessableEntity, problem.InvalidDefinition)
	for _, f := range p.Errors {
		if !strings.HasPrefix(f.Pointer, "/definition/categories") {
			t.Errorf("pointer %q is not under /definition/categories", f.Pointer)
		}
	}
	// D2: a category field that is also a shared one.
	clash := strings.Replace(more, `"device_model":{"type":"string"}`, `"note":{"type":"integer"}`, 1)
	clash = strings.Replace(clash, `"required":["device_model"]`, `"required":[]`, 1)
	p = wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-d2", apiCatPublish(schema, clash)), http.StatusUnprocessableEntity, problem.InvalidDefinition)
	wantCatPointer(t, p, "/definition/categories/items/hardware/properties/note", "category_field_conflict")
	// A remote $ref is refused.
	ref := strings.Replace(more, `"device_model":{"type":"string"}`, `"device_model":{"$ref":"https://example.com/x.json"}`, 1)
	wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-ref", apiCatPublish(schema, ref)), http.StatusUnprocessableEntity, problem.InvalidDefinition)
	// A secret-shaped string with no marker: 422, never 500.
	token := "ghp_" + strings.Repeat("A1b2C3", 6)
	leak := strings.Replace(more, `"device_model":{"type":"string"}`, `"device_model":{"type":"string","title":"`+token+`"}`, 1)
	rec = e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-leak", apiCatPublish(schema, leak))
	p = wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
	if strings.Contains(rec.Body.String(), token) {
		t.Error("the refusal echoes the secret")
	}
	if len(p.Errors) == 0 || !strings.HasPrefix(p.Errors[0].Pointer, "/definition/categories") {
		t.Errorf("secret pointer: %+v", p.Errors)
	}
	// A required secret field in a category.
	sec := strings.Replace(more, `"device_model":{"type":"string"}`, `"device_model":{"type":"string","x-nava-secret":true}`, 1)
	p = wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-sec", apiCatPublish(schema, sec)), http.StatusUnprocessableEntity, problem.DefinitionSecretRequired)
	wantCatPointer(t, p, "/definition/categories/items/hardware/required/0", "secret_required")
	// A non-admin is refused; a stale If-Match is 412.
	wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "user-a", "k-user", apiCatPublish(schema, more)), http.StatusForbidden, problem.Forbidden)
	if rec := e.doIfMatch(t, http.MethodPost, etVersionsPath, "admin-a", "k-stale", `W/"1"`, apiCatPublish(schema, more)); rec.Code != http.StatusPreconditionFailed {
		t.Errorf("stale If-Match = %d, want 412", rec.Code)
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("refusals wrote: %v -> %v", before, after)
	}
}

// covers: createEntityType 422
// covers: publishEntityTypeVersion 422
// covers: putEntityTypeAccess 422
func TestCategoriesSwitchOffRefusesAndWritesNothing(t *testing.T) {
	e := newETEnv(t) // the switch is off by default
	before := e.etWrites(t)
	p := wantProblem(t, e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-off", apiCatBody("incident", "INC", apiCats)), http.StatusUnprocessableEntity, problem.CategoriesNotEnabled)
	wantCatPointer(t, p, "/definition/categories", "not_enabled")
	// A non-admin gets 403 first, not the switch.
	wantProblem(t, e.do(t, http.MethodPost, "/api/v1/entity-types", "user-a", "k-off-user", apiCatBody("incident", "INC", apiCats)), http.StatusForbidden, problem.Forbidden)
	if after := e.etWrites(t); after != before {
		t.Errorf("a refused create wrote: %v -> %v", before, after)
	}
	// null, and no member, still work while off.
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-null", apiCatBody("incident", "INC", "null")); rec.Code != http.StatusCreated {
		t.Fatalf("create with null categories = %d: %s", rec.Code, rec.Body)
	}
	if rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-pub-none", apiCatPublish("", "")); rec.Code != http.StatusCreated {
		t.Fatalf("publish without categories = %d: %s", rec.Code, rec.Body)
	}
	versions := etVersionCount(t, e)
	wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-pub-off", apiCatPublish("", apiCats)), http.StatusUnprocessableEntity, problem.CategoriesNotEnabled)
	// The coupled publish of PUT access: refused, and the access change is rolled back.
	const path = "/api/v1/entity-types/incident/access"
	etag := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag")
	body := `{"rules": [], "masks": [], ` + strings.TrimPrefix(apiCatPublish("", apiCats), "{")
	wantProblem(t, e.access(t, http.MethodPut, path, "admin-a", "k-put-off", etag, body), http.StatusUnprocessableEntity, problem.CategoriesNotEnabled)
	if got := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag"); got != etag {
		t.Errorf("access ETag %s -> %s: the refused change was kept", etag, got)
	}
	if got := etVersionCount(t, e); got != versions {
		t.Errorf("versions %d -> %d: a refused publish wrote", versions, got)
	}
}

// jsonKeys is the top-level member names of a JSON object, in order.
func jsonKeys(t *testing.T, body []byte) []string {
	t.Helper()
	dec := json.NewDecoder(strings.NewReader(string(body)))
	if _, err := dec.Token(); err != nil {
		t.Fatal(err)
	}
	var keys []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		keys = append(keys, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	return keys
}

// covers: publishEntityTypeVersion 201
// covers: publishEntityTypeVersion 422
// covers: getEntityType 200
func TestCategoriesReplayMoreRefusalsAuditAndUnchangedBody(t *testing.T) {
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cat", apiCatBody("incident", "INC", apiCats)); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	sum1, first := e.versionEntry(t, 1)

	// Replay: the same key and body write one version.
	more := strings.Replace(apiCats, `"software":`, `"network":{"properties":{"vlan":{"type":"integer"}}},"software":`, 1)
	schema := strings.Replace(apiCatSchema, `["hardware", "software"]`, `["hardware", "software", "network"]`, 1)
	body := apiCatPublish(schema, more)
	versions := etVersionCount(t, e)
	r1 := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-replay", body)
	r2 := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-replay", body)
	if r1.Code != http.StatusCreated || r2.Code != http.StatusCreated || r1.Body.String() != r2.Body.String() {
		t.Fatalf("replay = %d, %d; bodies equal %v", r1.Code, r2.Code, r1.Body.String() == r2.Body.String())
	}
	if got := etVersionCount(t, e); got != versions+1 {
		t.Errorf("versions %d -> %d, want one more", versions, got)
	}
	// The audit entry covers categories: its hash changed and its diff names them.
	sum2, ops := e.versionEntry(t, 2)
	if sum2 == sum1 {
		t.Error("content_sha256 did not change with the categories")
	}
	if !slices.ContainsFunc(ops, func(op etPatchOp) bool { return strings.HasPrefix(op.Path, "/categories") }) {
		t.Errorf("the diff of a categories change names no /categories path: %+v (create entry: %d ops)", ops, len(first))
	}

	// Refusals, each from the stored definition with one defect; nothing is written.
	before := e.etWrites(t)
	deep := `{"type":"string"}`
	for range 200 {
		deep = `{"type":"object","properties":{"a":` + deep + `}}`
	}
	var quota strings.Builder
	for i := range 6 {
		fmt.Fprintf(&quota, `,"f%d":{"type":"string","x-nava-filterable":true}`, i)
	}
	for name, c := range map[string]struct{ cats, code string }{
		"root $ref":     {strings.Replace(more, `"format":1,`, `"format":1,"$ref":"#/items/hardware",`, 1), string(problem.InvalidDefinition)},
		"duplicate key": {strings.Replace(more, `"hardware":{`, `"hardware":{"properties":{},"properties":{`, 1), string(problem.InvalidDefinition)},
		"excess depth":  {strings.Replace(more, `"device_model":{"type":"string"}`, `"device_model":`+deep, 1), string(problem.InvalidDefinition)},
		"over quota":    {strings.Replace(more, `"device_model":{"type":"string"}`, `"device_model":{"type":"string"}`+quota.String(), 1), string(problem.IndexQuotaExceeded)},
	} {
		rec := e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-"+strings.NewReplacer(" ", "-", "$", "").Replace(name), apiCatPublish(schema, c.cats))
		if rec.Code != http.StatusUnprocessableEntity || !strings.Contains(rec.Body.String(), `"code":"`+c.code+`"`) && !strings.Contains(rec.Body.String(), `"code": "`+c.code+`"`) {
			t.Errorf("%s = %d: %s, want 422 %s", name, rec.Code, rec.Body, c.code)
		}
	}
	// A layout that leaves out a field a category requires.
	layout := `{"definition": {"schema": ` + schema + `, ` + etDefTail + `, "layout": ` + etLayout + `}}`
	p := wantProblem(t, e.do(t, http.MethodPost, etVersionsPath, "admin-a", "k-layout", layout), http.StatusUnprocessableEntity, problem.InvalidLayout)
	wantCatPointer(t, p, "/definition/layout/portal/fields", "required:device_model")
	if after := e.etWrites(t); after != before {
		t.Errorf("refusals wrote: %v -> %v", before, after)
	}

	// A type without categories reads exactly as it did: no new member.
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-plain", etBody("plain", "PLN")); rec.Code != http.StatusCreated {
		t.Fatalf("create plain = %d: %s", rec.Code, rec.Body)
	}
	want := []string{"key", "name", "number_prefix", "numbering_mode", "version", "current", "schema", "schema_sha256", "fixed_columns", "states", "compat", "number_format", "layout", "published_at"}
	for _, path := range []string{"/api/v1/entity-types/plain", "/api/v1/entity-types/plain/versions/1"} {
		if got := jsonKeys(t, e.getType(t, path)); !slices.Equal(got, want) {
			t.Errorf("GET %s members %v, want %v", path, got, want)
		}
	}
}

// covers: putEntityTypeAccess 200
// covers: getEntityTypeAccess 200
// covers: getEntityTypeCapabilities 200
func TestCategoriesAccessMaskCapabilitiesAndNoComputedMask(t *testing.T) {
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cat", apiCatBody("incident", "INC", apiCats)); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	const path = "/api/v1/entity-types/incident/access"
	admins := uuidList(e.a.adminGroup)
	users := uuidList(e.a.admin.PrincipalID) + `,` + uuidList(e.a.user.PrincipalID) + `,` + uuidList(e.a.lookalike.PrincipalID)
	put := func(key, etag, body string) *httptest.ResponseRecorder {
		return e.access(t, http.MethodPut, path, "admin-a", key, etag, body)
	}
	etag := func() string { return e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag") }
	// A mask on a category field: 200.
	body := `{"rules": [{"id": "all", "ops": ["read", "write"], "who": {"users": [` + users + `]}}],
	  "masks": [{"field": "device_model", "read": {"groups": [` + admins + `]}, "write": {"groups": [` + admins + `]}}]}`
	if rec := put("k-mask", etag(), body); rec.Code != http.StatusOK {
		t.Fatalf("mask on a category field = %d: %s", rec.Code, rec.Body)
	}
	// GET then PUT of what GET returned stores no computed mask.
	get := e.access(t, http.MethodGet, path, "admin-a", "", "", "")
	var cur struct {
		Rules json.RawMessage  `json:"rules"`
		Masks []map[string]any `json:"masks"`
	}
	if err := json.Unmarshal(get.Body.Bytes(), &cur); err != nil {
		t.Fatal(err)
	}
	if len(cur.Masks) != 1 || cur.Masks[0]["field"] != "device_model" {
		t.Fatalf("masks read = %v, want only the published one", cur.Masks)
	}
	again, _ := json.Marshal(map[string]any{"rules": cur.Rules, "masks": cur.Masks})
	if rec := put("k-again", get.Header().Get("ETag"), string(again)); rec.Code != http.StatusOK {
		t.Fatalf("PUT of the GET body = %d: %s", rec.Code, rec.Body)
	}
	var after struct {
		Masks []map[string]any `json:"masks"`
	}
	if err := json.Unmarshal(e.access(t, http.MethodGet, path, "admin-a", "", "", "").Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if len(after.Masks) != 1 {
		t.Errorf("after GET then PUT the policy holds %d masks, want 1: %v", len(after.Masks), after.Masks)
	}

	// A hidden selector: no category field in capabilities. The mask on
	// category is for the desk group; the admin and the plain user are hidden.
	desk := authz.Subject{Groups: []uuid.UUID{e.a.lookalikeGroup}}
	rules := acltest.AllowUsers(e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID)
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, "incident", []authz.Rule{rules}, []authz.Mask{{Field: "category", Read: desk, Write: desk}})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	categoryFields := []string{"category", "device_model", "release"}
	for _, token := range []string{"admin-a", "user-a"} {
		c := e.capabilities(t, token, "incident")
		for _, f := range categoryFields {
			if slices.Contains(c.Readable, f) || slices.Contains(c.Writable, f) {
				t.Errorf("%s: capabilities list the hidden %q: %+v", token, f, c)
			}
		}
	}
	c := e.capabilities(t, "lookalike-a", "incident")
	for _, f := range categoryFields {
		if !slices.Contains(c.Readable, f) {
			t.Errorf("the desk group's capabilities lack %q: %+v", f, c)
		}
	}
	if rec := e.do(t, http.MethodGet, "/api/v1/entity-types/incident/capabilities", "admin-b", "", ""); rec.Code != http.StatusNotFound {
		t.Errorf("cross-tenant capabilities = %d, want 404", rec.Code)
	}
}

// A secret-shaped string in categories with no secret marker is 422
// config_secret_in_content at /definition/categories/..., never a 500, on
// create and on the coupled publish of PUT access, and nothing is written.
//
// covers: createEntityType 422
// covers: putEntityTypeAccess 422
func TestCategoriesSecretShapeIsRefusedOnCreateAndCoupledAccess(t *testing.T) {
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	token := "ghp_" + strings.Repeat("A1b2C3", 6)
	leak := strings.Replace(apiCats, `"device_model":{"type":"string"}`, `"device_model":{"type":"string","title":"`+token+`"}`, 1)
	check := func(name string, rec *httptest.ResponseRecorder) {
		t.Helper()
		p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
		if strings.Contains(rec.Body.String(), token) {
			t.Errorf("%s echoes the secret", name)
		}
		if len(p.Errors) == 0 || !strings.HasPrefix(p.Errors[0].Pointer, "/definition/categories") {
			t.Errorf("%s: pointer %+v", name, p.Errors)
		}
	}
	before := e.etWrites(t)
	check("create", e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-leak-create", apiCatBody("incident", "INC", leak)))
	if after := e.etWrites(t); after != before {
		t.Errorf("a refused create wrote: %v -> %v", before, after)
	}

	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "k-cat", apiCatBody("incident", "INC", apiCats)); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", rec.Code, rec.Body)
	}
	const path = "/api/v1/entity-types/incident/access"
	etag := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag")
	before = e.etWrites(t)
	body := `{"rules": [], "masks": [], ` + strings.TrimPrefix(apiCatPublish("", leak), "{")
	check("coupled access", e.access(t, http.MethodPut, path, "admin-a", "k-leak-put", etag, body))
	if got := e.access(t, http.MethodGet, path, "admin-a", "", "", "").Header().Get("ETag"); got != etag {
		t.Errorf("access ETag %s -> %s: the refused change was kept", etag, got)
	}
	if after := e.etWrites(t); after != before {
		t.Errorf("a refused coupled publish wrote: %v -> %v", before, after)
	}
}
