//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// rowCounts is how many rows tenant A has in each table a write of a record or
// a type touches.
func rowCounts(t *testing.T, e *etEnv) string {
	t.Helper()
	var counts string
	if err := e.super.QueryRow(t.Context(), `SELECT concat_ws(' ',
(SELECT count(*) FROM entity_definitions WHERE tenant_id = $1),
(SELECT count(*) FROM entity_definition_versions WHERE tenant_id = $1),
(SELECT count(*) FROM records WHERE tenant_id = $1),
(SELECT coalesce(sum(version), 0) FROM records WHERE tenant_id = $1),
(SELECT count(*) FROM record_counters WHERE tenant_id = $1),
(SELECT count(*) FROM outbox WHERE tenant_id = $1),
(SELECT count(*) FROM audit_log WHERE tenant_id = $1))`, e.a.id).Scan(&counts); err != nil {
		t.Fatal(err)
	}
	return counts
}

// wantRefused checks that rec is a 422 with code and that one error alone.
func wantRefused(t *testing.T, what string, rec *httptest.ResponseRecorder, code problem.Code, pointer, rule string) {
	t.Helper()
	var p etProblem
	want := []problem.FieldError{{Pointer: pointer, Rule: rule}}
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil || rec.Code != http.StatusUnprocessableEntity || p.Code != code || !slices.Equal(p.Errors, want) {
		t.Errorf("%s = %d: %.400s; want 422 %s, rule %s at %q", what, rec.Code, rec.Body, code, rule, pointer)
	}
}

// A record with a number PostgreSQL can't store is refused with the number's
// path, on a create and an update, and nothing is stored (TICK-1956: it was a
// 500). It makes no difference whether the field is unique or has a type.
// covers: createRecord 422
// covers: patchRecord 422
func TestRecordWithNumberOutOfRange(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"serial": {"x-nava-unique": true}, "amount": {"type": "number"}, "any": {}, `, 1)
	if rec := etCreateWithSchema(t, e, "incident", "INC", "type", schema); rec.Code != http.StatusCreated {
		t.Fatalf("create the type = %d: %s", rec.Code, rec.Body)
	}
	made := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", "made", `{"data": {"short_description": "x", "amount": 1}}`)
	if made.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", made.Code, made.Body)
	}
	id := path.Base(made.Header().Get("Location"))
	before := rowCounts(t, e)
	for i, tc := range []struct{ name, member, pointer string }{
		{"a unique field", `"serial": 1e999999`, "/data/serial"},
		{"a number field", `"amount": 1e999999`, "/data/amount"},
		{"a negative number", `"amount": -1e131072`, "/data/amount"},
		{"too many decimals", `"amount": 1e-16384`, "/data/amount"},
		{"too many decimals, written out", `"amount": 0.` + strings.Repeat("0", 16_383) + `1`, "/data/amount"},
		{"too many digits", `"amount": 1` + strings.Repeat("0", 131_072), "/data/amount"},
		{"inside a list and an object", `"any": [1, {"a/b": 1e999999}]`, "/data/any/1/a~1b"},
	} {
		body := `{"data": {"short_description": "x", ` + tc.member + `}}`
		create := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", fmt.Sprintf("create-%d", i), body)
		wantRefused(t, tc.name+": create", create, problem.RecordInvalid, tc.pointer, "range")
		patch, _ := e.recPatch(t, "user-a", id, 1, body)
		wantRefused(t, tc.name+": patch", patch, problem.RecordInvalid, tc.pointer, "range")
	}
	if after := rowCounts(t, e); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}
}

// A record is refused for exactly the numbers PostgreSQL can't store. Compared
// with PostgreSQL itself, by TestWorkflowBodyValuesFitJSONB.
// covers: createRecord 201
func TestRecordTakesEveryNumberPostgreSQLStores(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"any": {}, `, 1)
	if rec := etCreateWithSchema(t, e, "incident", "INC", "type", schema); rec.Code != http.StatusCreated {
		t.Fatalf("create the type = %d: %s", rec.Code, rec.Body)
	}
	raw, err := os.ReadFile("../workflow/def/testdata/jsonb-values.json")
	if err != nil {
		t.Fatal(err)
	}
	values := append(decodeValues(t, raw),
		jsonbValue{Value: "7" + strings.Repeat("3", 99_999), Holds: true},
		jsonbValue{Value: "1e-1001", Holds: true})
	for i, v := range values {
		if strings.HasPrefix(v.Value, `"`) {
			continue
		}
		want := http.StatusCreated
		if !v.Holds {
			want = http.StatusUnprocessableEntity
		}
		rec := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", fmt.Sprintf("n-%d", i), `{"data": {"short_description": "x", "any": `+v.Value+`}}`)
		if rec.Code != want {
			t.Errorf("%.40s: create = %d, want %d: %.300s", v.Value, rec.Code, want, rec.Body)
		}
	}
}

// A type whose schema has a number PostgreSQL can't read as jsonb is refused
// with the number's path, on a create and a publish, and nothing is stored
// (TICK-1956: it was a 500).
// covers: createEntityType 422
// covers: publishEntityTypeVersion 422
func TestTypeWithNumberOutOfRange(t *testing.T) {
	e := newETEnv(t)
	if rec := etCreateWithSchema(t, e, "incident", "INC", "type", etSchema); rec.Code != http.StatusCreated {
		t.Fatalf("create the type = %d: %s", rec.Code, rec.Body)
	}
	before := rowCounts(t, e)
	for i, number := range []string{"1e999999", "-1e131072", "1e-16384"} {
		schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"n": {"type": "number", "maximum": `+number+`}, `, 1)
		create := etCreateWithSchema(t, e, "request", "REQ", fmt.Sprintf("create-%d", i), schema)
		publish := etPublishKey(t, e, "incident", "admin-a", fmt.Sprintf("publish-%d", i), schema)
		const pointer = "/definition/schema/properties/n/maximum"
		wantRefused(t, number+": create", create, problem.InvalidDefinition, pointer, "invalid")
		wantRefused(t, number+": publish", publish, problem.InvalidDefinition, pointer, "invalid")
	}
	if after := rowCounts(t, e); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}
}

// A record with a NUL character in a text or a name is refused at its place, on
// a create and an update, and nothing is stored: jsonb can't hold one, so it
// was a 500 (TICK-1956). The text \u0000, six characters, is no such
// character and is saved.
// covers: createRecord 201 422
// covers: patchRecord 422
func TestRecordWithNULCharacter(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"serial": {"x-nava-unique": true}, "any": {}, `, 1)
	if rec := etCreateWithSchema(t, e, "incident", "INC", "type", schema); rec.Code != http.StatusCreated {
		t.Fatalf("create the type = %d: %s", rec.Code, rec.Body)
	}
	made := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", "made", `{"data": {"short_description": "x", "note": "a\\u0000b"}}`)
	if made.Code != http.StatusCreated {
		t.Fatalf("create = %d: %s", made.Code, made.Body)
	}
	id := path.Base(made.Header().Get("Location"))
	before := rowCounts(t, e)
	for i, tc := range []struct{ name, member, pointer string }{
		{"a text", `"note": "a\u0000b"`, "/data/note"},
		{"a unique text", `"serial": "\u0000"`, "/data/serial"},
		{"inside a list and an object", `"any": [1, {"a": "\u0000"}]`, "/data/any/1/a"},
		{"a name", `"any": {"a\u0000b": 1}`, "/data/any/a\x00b"},
	} {
		body := `{"data": {"short_description": "x", ` + tc.member + `}}`
		create := e.do(t, http.MethodPost, "/api/v1/records/incident", "user-a", fmt.Sprintf("create-%d", i), body)
		wantRefused(t, tc.name+": create", create, problem.RecordInvalid, tc.pointer, "characters")
		patch, _ := e.recPatch(t, "user-a", id, 1, body)
		wantRefused(t, tc.name+": patch", patch, problem.RecordInvalid, tc.pointer, "characters")
	}
	if after := rowCounts(t, e); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}
}

// An action's input that jsonb can't hold is refused at the input, and the run
// stores nothing (TICK-1956).
// covers: runRecordAction 422
func TestActionInputJSONBCannotHold(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, `, "cost": 1`)
	for _, tc := range []struct{ name, action, inputs, want string }{
		{"a number too large", "price", `{"cost": 1e999999}`, "/inputs/cost range"},
		{"a negative one", "price", `{"cost": -1e131072}`, "/inputs/cost range"},
		{"too many decimals", "price", `{"cost": 1e-16384}`, "/inputs/cost range"},
		{"a NUL character", "rename", `{"text": "a\u0000b"}`, "/inputs/text format"},
	} {
		e.refused(t, tc.name, arReq{id: r.ID, action: tc.action, body: `{"inputs": ` + tc.inputs + `}`}, http.StatusUnprocessableEntity, "action_inputs_invalid", tc.want)
	}
	if got := e.ran(t, arReq{id: r.ID, action: "price", body: `{"inputs": {"cost": 2}}`}); got.Version != 2 {
		t.Errorf("a number that fits: version %d, want 2", got.Version)
	}
}
