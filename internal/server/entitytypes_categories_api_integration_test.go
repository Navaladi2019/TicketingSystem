//go:build integration

// TICK-1465 (ADR-015 D11, D12): categories through the entity-type routes,
// against a real PostgreSQL through the real handler. Helpers are in
// entitytypes_integration_test.go.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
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
