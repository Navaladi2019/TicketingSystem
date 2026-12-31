//go:build integration

// P19-13 (TICK-1645, ADR-019-A3): a record type's actions, read, published
// and tried, against a real PostgreSQL and through the real handler. The 401,
// 429 and 500 answers are in refusals_integration_test.go.

package server_test

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entityactions"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

const (
	actionsPath = "/api/v1/entity-types/desk/actions"
	emptyDoc    = `{"format":"nava.actions/v1","actions":{}}`
	noInputs    = `{"type":"object","additionalProperties":false,"properties":{}}`
	setNote     = `[{"set":{"field":"note","value":"x"}}]`
)

// deskType has a field for every check: the fixed columns, a secret, a list,
// a category with its own field, and 21 plain fields.
func deskType(key, prefix string) string {
	var plain strings.Builder
	for i := range 21 {
		fmt.Fprintf(&plain, `"f%02d":{"type":"string"},`, i)
	}
	return `{"key":"` + key + `","name":"Desk","number_prefix":"` + prefix + `","definition":{
"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["state"],"properties":{` + plain.String() + `
"state":{"type":"string","enum":["new","closed"],"default":"new"},"note":{"type":"string"},
"team":{"type":"string","format":"uuid"},"owner":{"type":"string","format":"uuid"},"asker":{"type":"string","format":"uuid"},
"token":{"type":"string","x-nava-secret":true},"tags":{"type":"array","items":{}},
"category":{"type":"string","enum":["hardware","software"]}}},
"fixed_columns":{"state":"state","team":"assignment_group_id","owner":"assignee_id","asker":"requester_id"},
"states":{"initial":"new","states":["new","closed"],"transitions":[{"from":"new","to":"closed"}]},
"categories":{"format":1,"field":"category","items":{"hardware":{"properties":{"device_model":{"type":"string"}}},"software":{"properties":{}}}}}}`
}

// newActionsEnv is an etEnv with the type "desk" in both tenants and "lamp"
// in tenant A.
func newActionsEnv(t *testing.T) *etEnv {
	t.Helper()
	e := newETEnvWith(t, server.WithCategoriesEnabled(true))
	for i, tc := range []struct{ token, key, prefix string }{{"admin-a", "desk", "DSK"}, {"admin-a", "lamp", "LMP"}, {"admin-b", "desk", "DSK"}} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tc.token, fmt.Sprintf("type-%d", i), deskType(tc.key, tc.prefix)); rec.Code != http.StatusCreated {
			t.Fatalf("create %s = %d: %s", tc.key, rec.Code, rec.Body)
		}
	}
	return e
}

// actionsDoc is a document with one action "a" of these members.
func actionsDoc(members string) string {
	return `{"format":"nava.actions/v1","actions":{"a":{` + members + `}}}`
}

// criteriaDoc is a document with one action that has no input and this criterion.
func criteriaDoc(node string) string {
	return actionsDoc(`"params":` + noInputs + `,"edits":` + setNote + `,"criteria":` + node)
}

func inputsDoc(properties, required, rest string) string {
	return actionsDoc(`"params":{"type":"object","additionalProperties":false,"required":[` + required + `],"properties":{` + properties + `}},` + rest)
}

type actionsBody struct {
	Version     int             `json:"version"`
	Document    json.RawMessage `json:"document"`
	PublishedBy *uuid.UUID      `json:"published_by"`
	PublishedAt time.Time       `json:"published_at"`
}

type actionsWarning struct {
	Pointer string `json:"pointer"`
	Rule    string `json:"rule"`
}

type publishedBody struct {
	Version  int              `json:"version"`
	Report   json.RawMessage  `json:"report"`
	Warnings []actionsWarning `json:"warnings"`
}

func decodeOK[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d, want 200: %s", rec.Code, rec.Body)
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("not JSON: %v: %s", err, rec.Body)
	}
	return v
}

func (e *etEnv) putActions(t *testing.T, key, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	return e.access(t, http.MethodPut, actionsPath, "admin-a", key, ifMatch, body)
}

// allRows is a hash of every row of every table, by table.
func (e *etEnv) allRows(t *testing.T) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, c := range e.rowCounts(t) {
		table, _, _ := strings.Cut(c, "=")
		var sum string
		if err := e.super.QueryRow(t.Context(), "SELECT md5(coalesce(string_agg(x::text, E'\\n' ORDER BY x::text), '')) FROM "+table+" x").Scan(&sum); err != nil {
			t.Fatalf("hash %s: %v", table, err)
		}
		out[table] = sum
	}
	return out
}

func changedTables(before, after map[string]string) []string {
	var out []string
	for table := range before {
		if before[table] != after[table] {
			out = append(out, table)
		}
	}
	slices.Sort(out)
	return out
}

func (e *etEnv) wantNoChange(t *testing.T, what string, before map[string]string) {
	t.Helper()
	if after := e.allRows(t); !maps.Equal(before, after) {
		t.Errorf("%s changed %v", what, changedTables(before, after))
	}
}

// covers: putEntityTypeActions 200
// covers: getEntityTypeActions 200
// covers: getEntityTypeActionsVersion 200
func TestPutActionsStoresTheBytesAndOneAuditEntry(t *testing.T) {
	e := newActionsEnv(t)
	var def uuid.UUID
	if err := e.super.QueryRow(t.Context(), "SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = 'desk'", e.a.id).Scan(&def); err != nil {
		t.Fatal(err)
	}
	first := "\n " + strings.Replace(criteriaDoc(`{"field":{"path":"/note","op":"eq","value":"é <b>"}}`), ",", " ,\t", 3) + " \n"
	wantDiffs := []string{`"add"`, `[]`, `"/actions/a"`}
	for i, doc := range []string{first, first, emptyDoc} {
		n := i + 1
		rec := e.putActions(t, fmt.Sprintf("put-%d", n), fmt.Sprintf(`W/"%d"`, i), doc)
		b := decodeOK[publishedBody](t, rec)
		if tag := rec.Header().Get("ETag"); b.Version != n || tag != fmt.Sprintf(`W/"%d"`, n) {
			t.Fatalf("publish %d answered version %d, ETag %q", n, b.Version, tag)
		}
		if string(b.Report) != `{"workflows":[],"total":0}` || b.Warnings == nil || len(b.Warnings) != 0 {
			t.Errorf("publish %d: report %s, warnings %v, want both empty and present", n, b.Report, b.Warnings)
		}

		var stored, sum string
		var by *uuid.UUID
		if err := e.super.QueryRow(t.Context(), `SELECT doc::text, encode(doc_sha256, 'hex'), published_by FROM entity_action_versions
			WHERE tenant_id = $1 AND entity_definition_id = $2 AND version = $3`, e.a.id, def, n).Scan(&stored, &sum, &by); err != nil {
			t.Fatal(err)
		}
		if stored != doc || sum != etSHA(doc) || by == nil || *by != e.a.admin.PrincipalID {
			t.Errorf("version %d stored %q, hash %s, by %v; want the bytes sent, their hash and the admin", n, stored, sum, by)
		}

		var before *int64
		var content []byte
		var diff string
		var actor uuid.UUID
		if err := e.super.QueryRow(t.Context(), `SELECT version_before, content_sha256, diff::text, actor_principal_id FROM audit_log
			WHERE tenant_id = $1 AND domain = 'config' AND action = 'publish' AND subject_type = 'entity_actions' AND subject_id = $2 AND version_after = $3`,
			e.a.id, def, n).Scan(&before, &content, &diff, &actor); err != nil {
			t.Fatalf("audit entry of version %d: %v", n, err)
		}
		if (n == 1) != (before == nil) || n > 1 && *before != int64(i) || hex.EncodeToString(content) != etSHA(doc) || actor != e.a.admin.PrincipalID {
			t.Errorf("audit entry %d: before %v, hash %x, actor %v", n, before, content, actor)
		}
		if !strings.Contains(diff, wantDiffs[i]) {
			t.Errorf("audit diff %d = %s, want it to hold %s", n, diff, wantDiffs[i])
		}
	}
	var versions, entries int
	if err := e.super.QueryRow(t.Context(), `SELECT (SELECT count(*) FROM entity_action_versions), (SELECT count(*) FROM audit_log WHERE subject_type = 'entity_actions')`).Scan(&versions, &entries); err != nil {
		t.Fatal(err)
	}
	if versions != 3 || entries != 3 {
		t.Errorf("%d versions and %d audit entries, want 3 of each", versions, entries)
	}

	rec := e.access(t, http.MethodGet, actionsPath, "admin-a", "", "", "")
	got := decodeOK[actionsBody](t, rec)
	if got.Version != 3 || rec.Header().Get("ETag") != `W/"3"` || got.PublishedBy == nil || *got.PublishedBy != e.a.admin.PrincipalID || got.PublishedAt.IsZero() {
		t.Errorf("GET = %+v, ETag %q", got, rec.Header().Get("ETag"))
	}
	rec = e.access(t, http.MethodGet, actionsPath+"/versions/1", "admin-a", "", "", "")
	if got := decodeOK[actionsBody](t, rec); got.Version != 1 || rec.Header().Values("ETag") != nil {
		t.Errorf("GET version 1 = %+v, ETag %q, want no ETag", got, rec.Header().Get("ETag"))
	}
	if !strings.Contains(rec.Body.String(), `"document":`+first) {
		t.Errorf("the document is not returned as stored: %s", rec.Body)
	}

	// A version our own code wrote has no publisher.
	e.noTriggers(t, func() {
		if _, err := e.super.Exec(t.Context(), `INSERT INTO entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256)
			VALUES ($1, $2, 4, $3::text::json, sha256(convert_to($3::text, 'UTF8')))`, e.a.id, def, emptyDoc); err != nil {
			t.Fatal(err)
		}
	})
	if rec := e.access(t, http.MethodGet, actionsPath, "admin-a", "", "", ""); rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"published_by":null`) {
		t.Errorf("GET of a version without a publisher = %d: %s", rec.Code, rec.Body)
	}
}

// covers: putEntityTypeActions 200 400 403 409 412 428
func TestPutActionsOrderOfAnswers(t *testing.T) {
	e := newActionsEnv(t)
	first := e.putActions(t, "k1", `W/"0"`, emptyDoc)
	decodeOK[publishedBody](t, first)
	decodeOK[publishedBody](t, e.putActions(t, "k2", `"1"`, emptyDoc))

	before := e.allRows(t)
	// The replay is the stored answer, though W/"0" is stale by now.
	if again := e.putActions(t, "k1", `W/"0"`, emptyDoc); again.Code != http.StatusOK || again.Body.String() != first.Body.String() || again.Header().Get("ETag") != `W/"1"` {
		t.Errorf("replay = %d %q: %s, want the first answer", again.Code, again.Header().Get("ETag"), again.Body)
	}
	wantProblem(t, e.putActions(t, "k1", `W/"0"`, criteriaDoc(`{"field":{"path":"/note","op":"eq","value":"x"}}`)), http.StatusConflict, problem.IdempotencyKeyReuse)

	for _, tc := range []struct {
		name, token, key, ifMatch, body string
		status                          int
		code                            problem.Code
	}{
		{"no key", "admin-a", "", `W/"2"`, emptyDoc, 400, problem.ValidationFailed},
		{"no key, before the admin", "user-a", "", `W/"2"`, emptyDoc, 400, problem.ValidationFailed},
		{"a list", "admin-a", "r1", `W/"2"`, `[]`, 400, problem.ValidationFailed},
		{"not JSON, before the admin", "user-a", "r2", `W/"2"`, `{"a"`, 400, problem.ValidationFailed},
		{"not an admin", "user-a", "r3", "", `{}`, 403, problem.Forbidden},
		{"no If-Match, before the document", "admin-a", "r4", "", `{}`, 428, problem.IfMatchRequired},
		{"a star", "admin-a", "r5", "*", emptyDoc, 428, problem.IfMatchRequired},
		{"stale, before the document", "admin-a", "r6", `W/"1"`, `{}`, 412, problem.VersionConflict},
		{"malformed", "admin-a", "r7", "banana", emptyDoc, 412, problem.VersionConflict},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, path := range []string{actionsPath, actionsPath + "?dry_run=true"} {
				rec := e.access(t, http.MethodPut, path, tc.token, tc.key, tc.ifMatch, tc.body)
				wantProblem(t, rec, tc.status, tc.code)
				if tc.status == http.StatusPreconditionFailed && rec.Header().Get("ETag") != `W/"2"` {
					t.Errorf("412 with ETag %q, want the current one", rec.Header().Get("ETag"))
				}
			}
		})
	}
	e.wantNoChange(t, "a refusal or a replay", before)
}

// covers: putEntityTypeActions 200 422
func TestPutActionsChecksTheDocument(t *testing.T) {
	e := newActionsEnv(t)
	for _, tc := range []struct{ token, entity, key string }{{"admin-a", "desk", "own_flow"}, {"admin-a", "lamp", "lamp_flow"}, {"admin-b", "desk", "b_flow"}} {
		mustPublishID(t, e, tc.token, tc.key, wfBody(tc.entity, "note"))
	}
	group, foreignGroup := e.a.adminGroup.String(), e.b.adminGroup.String()
	user, foreignUser := e.a.user.PrincipalID.String(), e.b.user.PrincipalID.String()
	field := func(path, op, value string) string {
		return `{"field":{"path":"` + path + `","op":"` + op + `","value":` + value + `}}`
	}
	edit := func(f, value string) string {
		return actionsDoc(`"params":` + noInputs + `,"edits":[{"set":{"field":"` + f + `","value":` + value + `}}]`)
	}
	flow := func(key string) string {
		return actionsDoc(`"params":` + noInputs + `,"edits":[],"side_effects":[{"start_workflow":{"workflow":"` + key + `"}}]`)
	}
	// "to" is an input that sets the state, "other" one that sets a plain field.
	state := func(name, op, value string) string {
		return inputsDoc(`"to":{"type":"string"},"other":{"type":"string"}`, `"to"`,
			`"edits":[{"set":{"field":"state","param":"to"}},{"set":{"field":"note","param":"other"}}],"criteria":{"param":{"name":"`+name+`","op":"`+op+`","value":`+value+`}}`)
	}
	pair := func(required string) string {
		return inputsDoc(`"team":{"type":"string","format":"uuid","x-nava-ref":"group"},"person":{"type":"string","format":"uuid","x-nava-ref":"principal"}`, required,
			`"edits":[{"set":{"field":"team","param":"team"}}],"criteria":{"in_group_param":{"principal":"person","group":"team"}}`)
	}
	const crit, set, flowAt = "/actions/a/criteria", "/actions/a/edits/0/set", "/actions/a/side_effects/0/start_workflow/workflow"
	version := 0
	for i, tc := range []struct {
		name, doc string
		want      string // every "pointer rule"; "" when accepted
	}{
		{"own team, person and workflow", actionsDoc(`"params":` + noInputs + `,"edits":[{"set":{"field":"team","value":"` + group + `"}},{"set":{"field":"owner","value":"` + user + `"}}],
			"side_effects":[{"start_workflow":{"workflow":"own_flow"}}],"criteria":{"member_of":{"groups":["` + group + `"],"users":["` + user + `"]}}`), ""},
		{"unknown field in an edit", edit("nope", `"x"`), set + "/field unknown_field"},
		{"unknown field in a criterion", criteriaDoc(field("/nope", "eq", `1`)), crit + "/field/path unknown_field"},
		{"secret field in an edit", edit("token", `"x"`), set + "/field secret_field"},
		{"secret field in a criterion", criteriaDoc(field("/token", "eq", `"x"`)), crit + "/field/path secret_field"},
		{"unknown state in an edit", edit("state", `"closd"`), set + "/value unknown_state"},
		{"unknown state in a criterion", criteriaDoc(field("/state", "ne", `"closd"`)), crit + "/field/value unknown_state"},
		{"invalid value", edit("note", `5`), set + "/value invalid_value"},
		{"unknown team", edit("team", `"`+missingGroup+`"`), set + "/value unknown_reference"},
		{"another tenant's team", edit("team", `"`+foreignGroup+`"`), set + "/value unknown_reference"},
		{"unknown person", edit("owner", `"`+missingGroup+`"`), set + "/value unknown_reference"},
		{"another tenant's person", edit("owner", `"`+foreignUser+`"`), set + "/value unknown_reference"},
		{"another tenant's team in member_of", criteriaDoc(`{"member_of":{"groups":["` + foreignGroup + `"]}}`), crit + "/member_of/groups/0 unknown_reference"},
		{"unknown workflow", flow("nope"), flowAt + " unknown_workflow"},
		{"workflow of another type", flow("lamp_flow"), flowAt + " unknown_workflow"},
		{"another tenant's workflow", flow("b_flow"), flowAt + " unknown_workflow"},
		{"team set from an input without x-nava-ref", inputsDoc(`"g":{"type":"string","format":"uuid"}`, `"g"`, `"edits":[{"set":{"field":"team","param":"g"}}]`), set + "/param required_reference_input"},
		{"default", inputsDoc(`"n":{"type":"string","default":"x"}`, ``, `"edits":[{"set":{"field":"note","param":"n"}}]`), "/actions/a/params/properties/n/default input_default"},
		{"duplicate key", `{"format":"nava.actions/v1","actions":{},"actions":{}}`, "/actions duplicate_key"},
		{"NUL", edit("note", `"a\u0000"`), set + "/value nul_character"},
		{"a number too large for jsonb", edit("tags", `[1, 1e999999]`), set + "/value/1 invalid"},
		{"a number with too many decimals for jsonb", criteriaDoc(field("/tags", "eq", `1e-16384`)), crit + "/field/value invalid"},
		{"half a surrogate pair", edit("note", `"\ud800"`), set + "/value invalid"},
		{"rule sets", `{"format":"nava.actions/v1","actions":{},"rule_sets":{"r":{}}}`, "/rule_sets not_available"},
		{"link", actionsDoc(`"params":` + noInputs + `,"edits":[],"side_effects":[{"link":{}}]`), "/actions/a/side_effects/0/link not_available"},
		{"finished_states", `{"format":"nava.actions/v1","actions":{},"finished_states":["closed"]}`, "/finished_states not_available"},
		{"paused_states", `{"format":"nava.actions/v1","actions":{},"paused_states":["new"]}`, "/paused_states not_available"},
		{"open_states", `{"format":"nava.actions/v1","actions":{},"open_states":["new"]}`, "/open_states unknown_member"},
		{"an empty object", `{}`, "/actions required, /format required"},
		{"state input, a real state", state("to", "eq", `"closed"`), ""},
		{"state input, real states", state("to", "in", `["new","closed"]`), ""},
		{"state input, misspelt", state("to", "ne", `"closd"`), crit + "/param/value unknown_state"},
		{"state input, null", state("to", "eq", `null`), crit + "/param/value null_comparison"},
		{"plain input, not null", state("other", "ne", `null`), crit + "/param/value null_comparison"},
		{"input with null in a list", state("other", "in", `["x",null]`), crit + "/param/value/1 null_comparison"},
		{"somebody is assigned", criteriaDoc(field("/owner", "ne", `null`)), crit + "/field/value null_comparison"},
		{"no team", criteriaDoc(`{"not":` + field("/team", "eq", `null`) + `}`), crit + "/not/field/value null_comparison"},
		{"state null", criteriaDoc(field("/state", "eq", `null`)), crit + "/field/value null_comparison"},
		{"field with null in a list", criteriaDoc(field("/note", "in", `[null,"x"]`)), crit + "/field/value/0 null_comparison"},
		{"state input, one misspelt in a list", state("to", "in", `["new","closd"]`), crit + "/param/value/1 unknown_state"},
		{"an input that doesn't set the state", state("other", "eq", `"closd"`), ""},
		{"in_group_param, both required", pair(`"team","person"`), ""},
		{"in_group_param on an optional input (A3-T6)", pair(`"team"`), crit + "/in_group_param/principal required_reference_input"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key, ifMatch := fmt.Sprintf("doc-%d", i), fmt.Sprintf(`W/"%d"`, version)
			if tc.want == "" {
				if b := decodeOK[publishedBody](t, e.putActions(t, key, ifMatch, tc.doc)); b.Version != version+1 {
					t.Errorf("version %d, want %d", b.Version, version+1)
				}
				version++
				return
			}
			before := e.allRows(t)
			for _, path := range []string{actionsPath, actionsPath + "?dry_run=true"} {
				rec := e.access(t, http.MethodPut, path, "admin-a", key, ifMatch, tc.doc)
				wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidActions)
				if got := strings.Join(pointerRules(t, rec), ", "); got != tc.want {
					t.Errorf("%s: errors %q, want exactly %q", path, got, tc.want)
				}
				for _, value := range []string{"closd", foreignGroup, foreignUser, missingGroup} {
					if strings.Contains(withoutInstance(t, rec), value) {
						t.Errorf("the refusal repeats %q: %s", value, rec.Body)
					}
				}
			}
			e.wantNoChange(t, "the refusal", before)
		})
	}
}

// covers: putEntityTypeActions 422
func TestPutActionsRefusesASecretShapedValue(t *testing.T) {
	e := newActionsEnv(t)
	secret := "ghp_" + strings.Repeat("A1b2C3", 6)
	doc := actionsDoc(`"title":"` + secret + `","params":` + noInputs + `,"edits":` + setNote)
	before := e.allRows(t)
	for _, path := range []string{actionsPath + "?dry_run=true", actionsPath} {
		rec := e.access(t, http.MethodPut, path, "admin-a", "secret", `W/"0"`, doc)
		p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ConfigSecretInContent)
		if strings.Contains(rec.Body.String(), secret) || !slices.Equal(pointers(p), []string{"/actions/a/title"}) {
			t.Errorf("the refusal must name the place, not the value: %s", rec.Body)
		}
	}
	// A document that has a problem too is refused for that one.
	wantProblem(t, e.putActions(t, "both", `W/"0"`, strings.Replace(doc, `"note"`, `"nope"`, 1)), http.StatusUnprocessableEntity, problem.InvalidActions)
	e.wantNoChange(t, "the refusal", before)
}

// CI-1: another tenant's type answers as an unknown one.
//
// covers: putEntityTypeActions 404
// covers: getEntityTypeActions 403 404
// covers: getEntityTypeActionsVersion 403 404
func TestActionsOfATypeThatIsNotYoursAre404(t *testing.T) {
	e := newActionsEnv(t)
	decodeOK[publishedBody](t, e.putActions(t, "seed", `W/"0"`, emptyDoc))
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-b", "only-b", deskType("only_b", "OBB")); rec.Code != http.StatusCreated {
		t.Fatalf("create only_b = %d: %s", rec.Code, rec.Body)
	}
	decodeOK[publishedBody](t, e.access(t, http.MethodPut, "/api/v1/entity-types/only_b/actions", "admin-b", "seed-b", `W/"0"`, emptyDoc))

	// Both tenants have a "desk", and only A's has actions.
	for _, suffix := range []string{"", "/versions/1"} {
		wantProblem(t, e.access(t, http.MethodGet, actionsPath+suffix, "admin-b", "", "", ""), http.StatusNotFound, problem.NotFound)
	}

	before := e.allRows(t)
	base := func(key string) string { return "/api/v1/entity-types/" + key + "/actions" }
	for _, op := range []struct{ method, suffix string }{
		{http.MethodGet, ""}, {http.MethodGet, "/versions/1"}, {http.MethodPut, ""}, {http.MethodPut, "?dry_run=true"},
	} {
		send := func(token, path string) *httptest.ResponseRecorder {
			if op.method == http.MethodGet {
				return e.access(t, op.method, path, token, "", "", "")
			}
			return e.access(t, op.method, path, token, "k404", `W/"0"`, emptyDoc)
		}
		unknown := send("admin-a", base("nothing")+op.suffix)
		wantProblem(t, unknown, http.StatusNotFound, problem.NotFound)
		same := []string{"only_b", "Not-A-Key"}
		if op.method == http.MethodGet {
			same = append(same, "lamp") // a type with no document
		}
		for _, key := range same {
			if got := send("admin-a", base(key)+op.suffix); sameProblem(t, got) != sameProblem(t, unknown) {
				t.Errorf("%s %s of %s = %s, want the 404 of an unknown type", op.method, op.suffix, key, got.Body)
			}
		}
		wantProblem(t, send("user-a", actionsPath+op.suffix), http.StatusForbidden, problem.Forbidden)
	}
	for _, n := range []string{"2", "0", "-1", "01", "x", "1.0", "4294967297", "99999999999999999999"} {
		wantProblem(t, e.access(t, http.MethodGet, actionsPath+"/versions/"+n, "admin-a", "", "", ""), http.StatusNotFound, problem.NotFound)
	}
	e.wantNoChange(t, "a refusal or a read", before)
}

// Each limit is accepted, and refused one over (A3-T12).
//
// covers: putEntityTypeActions 200 400 422
func TestPutActionsLimits(t *testing.T) {
	e := newActionsEnv(t)
	for i := range 6 {
		mustPublishID(t, e, "admin-a", fmt.Sprintf("flow_%d", i), wfBody("desk", "note"))
	}
	if _, err := e.super.Exec(t.Context(), `INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
		SELECT $1::uuid, ('00000000-0000-4000-8000-' || lpad(i::text, 12, '0'))::uuid, 'many-' || i, '/t/' || $1::uuid || '/many-' || i FROM generate_series(0, 100) i`, e.a.id); err != nil {
		t.Fatal(err)
	}
	list := func(n int, f func(i int) string) string {
		out := make([]string, n)
		for i := range out {
			out[i] = f(i)
		}
		return strings.Join(out, ",")
	}
	const leaf = `{"field":{"path":"/note","op":"eq","value":"x"}}`
	leaves := func(n int) string { return `{"all":[` + list(n, func(int) string { return leaf }) + `]}` }
	plain := func(members string) string {
		return actionsDoc(members + `"params":` + noInputs + `,"edits":` + setNote)
	}
	set := func(field, value string) string {
		return actionsDoc(`"params":` + noInputs + `,"edits":[{"set":{"field":"` + field + `","value":` + value + `}}]`)
	}
	version := 0
	for _, tc := range []struct {
		name  string
		limit int
		doc   func(n int) string
		want  string // the end of one "pointer rule"
	}{
		{"bytes", 262_144, func(n int) string { return emptyDoc + strings.Repeat(" ", n-len(emptyDoc)) }, " limit_exceeded"},
		{"actions", 50, func(n int) string {
			return `{"format":"nava.actions/v1","actions":{` + list(n, func(i int) string { return fmt.Sprintf(`"a%d":{"params":%s,"edits":%s}`, i, noInputs, setNote) }) + `}}`
		}, "/actions limit_exceeded"},
		{"inputs", 20, func(n int) string {
			return inputsDoc(list(n, func(i int) string { return fmt.Sprintf(`"i%d":{"type":"string"}`, i) }), "", `"edits":`+setNote)
		}, "/actions/a/params/properties limit_exceeded"},
		{"edits", 20, func(n int) string {
			return actionsDoc(`"params":` + noInputs + `,"edits":[` + list(n, func(i int) string { return fmt.Sprintf(`{"set":{"field":"f%02d","value":"x"}}`, i) }) + `]`)
		}, "/actions/a/edits limit_exceeded"},
		{"side effects", 5, func(n int) string {
			return actionsDoc(`"params":` + noInputs + `,"edits":[],"side_effects":[` + list(n, func(i int) string { return fmt.Sprintf(`{"start_workflow":{"workflow":"flow_%d"}}`, i) }) + `]`)
		}, "/actions/a/side_effects limit_exceeded"},
		{"title", 120, func(n int) string { return plain(`"title":"` + strings.Repeat("é", n) + `",`) }, "/actions/a/title invalid"},
		{"description", 1000, func(n int) string { return plain(`"description":"` + strings.Repeat("é", n) + `",`) }, "/actions/a/description invalid"},
		{"enum", 25, func(n int) string {
			return inputsDoc(`"n":{"type":"string","enum":[`+list(n, func(i int) string { return fmt.Sprintf(`"v%d"`, i) })+`]}`, "", `"edits":[{"set":{"field":"note","param":"n"}}]`)
		}, "/actions/a/params/properties/n/enum invalid"},
		// An edit's "set" is level 6: document, actions, a, edits, edit, set.
		{"nesting", 64, func(n int) string { return set("tags", strings.Repeat("[", n-6)+strings.Repeat("]", n-6)) }, " invalid"},
		{"member name", 128, func(n int) string { return set("tags", `[{"`+strings.Repeat("n", n)+`":1}]`) }, " invalid"},
		{"conditions in all", 16, func(n int) string { return criteriaDoc(leaves(n)) }, "/actions/a/criteria/all invalid"},
		{"leaves", 64, func(n int) string {
			return criteriaDoc(`{"all":[` + list(4+n-64, func(i int) string { // four lists of 16, then single ones
				if i < 4 {
					return leaves(16)
				}
				return leaf
			}) + `]}`)
		}, " invalid"},
		{"levels", 8, func(n int) string {
			return criteriaDoc(strings.Repeat(`{"not":`, n-1) + leaf + strings.Repeat(`}`, n-1))
		}, " invalid"},
		{"values of in", 100, func(n int) string {
			return criteriaDoc(`{"field":{"path":"/note","op":"in","value":[` + list(n, func(i int) string { return fmt.Sprintf(`"v%d"`, i) }) + `]}}`)
		}, "/actions/a/criteria/field/value invalid"},
		{"ids of member_of", 100, func(n int) string {
			return criteriaDoc(`{"member_of":{"groups":[` + list(n, func(i int) string { return fmt.Sprintf(`"00000000-0000-4000-8000-%012d"`, i) }) + `]}}`)
		}, " invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ifMatch := fmt.Sprintf(`W/"%d"`, version)
			rec := e.putActions(t, fmt.Sprintf("over-%d", version), ifMatch, tc.doc(tc.limit+1))
			wantProblem(t, rec, http.StatusUnprocessableEntity, problem.InvalidActions)
			if got := pointerRules(t, rec); !slices.ContainsFunc(got, func(s string) bool { return strings.HasSuffix(s, tc.want) }) {
				t.Errorf("one over: %v, want %q", got, tc.want)
			}
			if b := decodeOK[publishedBody](t, e.putActions(t, fmt.Sprintf("at-%d", version), ifMatch, tc.doc(tc.limit))); b.Version != version+1 {
				t.Errorf("version %d, want %d", b.Version, version+1)
			}
			version++
		})
	}
	// The general limit of a body stays.
	wantProblem(t, e.putActions(t, "huge", `W/"0"`, emptyDoc+strings.Repeat(" ", 1<<20)), http.StatusBadRequest, problem.ValidationFailed)
}

// A3-T5: the warning is for a field with a mask, its own or its category's.
//
// covers: putEntityTypeActions 200
func TestPutActionsWarnsOfAMaskedCriterion(t *testing.T) {
	e := newActionsEnv(t)
	action := func(key, criteria string) string {
		return `"` + key + `":{"params":` + noInputs + `,"edits":` + setNote + `,"criteria":` + criteria + `}`
	}
	ne := func(f string) string { return `{"field":{"path":"/` + f + `","op":"ne","value":"x"}}` }
	doc := `{"format":"nava.actions/v1","actions":{` + strings.Join([]string{
		action("z_direct", `{"any":[`+ne("note")+`,{"not":`+ne("note")+`},`+ne("category")+`]}`),
		action("by_category", ne("device_model")),
		action("open", ne("f00")),
		`"no_criteria":{"params":` + noInputs + `,"edits":` + setNote + `}`,
	}, ",") + `}}`
	if b := decodeOK[publishedBody](t, e.putActions(t, "unmasked", `W/"0"`, doc)); len(b.Warnings) != 0 {
		t.Errorf("without a mask: %+v", b.Warnings)
	}
	admins := `{"groups":[` + uuidList(e.a.adminGroup) + `]}`
	mask := func(f string) string { return `{"field":"` + f + `","read":` + admins + `,"write":` + admins + `}` }
	if rec := e.access(t, http.MethodPut, "/api/v1/entity-types/desk/access", "admin-a", "acl", `W/"1"`,
		`{"rules":[{"id":"r","ops":["read","write"],"who":`+admins+`}],"masks":[`+mask("note")+`,`+mask("category")+`]}`); rec.Code != http.StatusOK {
		t.Fatalf("publish masks = %d: %s", rec.Code, rec.Body)
	}
	want := []actionsWarning{{"/actions/by_category/criteria", "criterion_field_masked"}, {"/actions/z_direct/criteria", "criterion_field_masked"}}
	for _, path := range []string{actionsPath + "?dry_run=true", actionsPath} {
		if b := decodeOK[publishedBody](t, e.access(t, http.MethodPut, path, "admin-a", "masked", `W/"1"`, doc)); !reflect.DeepEqual(b.Warnings, want) {
			t.Errorf("%s: warnings %+v, want %+v", path, b.Warnings, want)
		}
	}
}

// A3-T13.
//
// covers: putEntityTypeActions 200
func TestActionsTrialRunChangesNoRow(t *testing.T) {
	e := newActionsEnv(t)
	decodeOK[publishedBody](t, e.putActions(t, "real-1", `W/"0"`, emptyDoc))
	doc := criteriaDoc(`{"field":{"path":"/note","op":"eq","value":"x"}}`)
	before := e.allRows(t)
	trial := func(key string) string {
		rec := e.access(t, http.MethodPut, actionsPath+"?dry_run=true", "admin-a", key, `W/"1"`, doc)
		if b := decodeOK[publishedBody](t, rec); b.Version != 2 || rec.Header().Values("ETag") != nil {
			t.Errorf("trial = version %d, ETag %q, want 2 and none", b.Version, rec.Header().Get("ETag"))
		}
		return rec.Body.String()
	}
	first := trial("real-2")
	trial("real-1") // the key of a real publish: the trial runs, as a workflow's does
	e.wantNoChange(t, "a trial run", before)
	if rec := e.putActions(t, "real-2", `W/"1"`, doc); rec.Code != http.StatusOK || rec.Body.String() != first {
		t.Errorf("the publish with the trial's key = %d: %s, want the trial's answer %s", rec.Code, rec.Body, first)
	}
}

// Long names around many values: the secret check reads the path to each value,
// and an audit entry holds the path to each changed one, gigabytes from a
// document of 256 KB. The largest such document is refused at once. One that
// can be published is refused when every value changes. A trial run gets the
// same answers.
//
// covers: putEntityTypeActions 200 422
func TestPutActionsRefusesAChangeTooLargeToRecord(t *testing.T) {
	e := newActionsEnv(t)
	const depth = 54
	head := `"params":` + noInputs + `,"edits":[{"set":{"field":"tags","value":[` +
		strings.Repeat(`{"`+strings.Repeat("n", entityactions.MaxName)+`":`, depth) + `[`
	tail := `]` + strings.Repeat("}", depth) + `]}}]`
	costly := func(digit string, values int) string {
		return actionsDoc(head + strings.TrimSuffix(strings.Repeat(digit+",", values), ",") + tail)
	}
	refused := func(what, ifMatch, doc string) {
		t.Helper()
		before := e.allRows(t)
		for i, query := range []string{"?dry_run=true", ""} {
			rec := e.access(t, http.MethodPut, actionsPath+query, "admin-a", fmt.Sprintf("%s-%d", what, i), ifMatch, doc)
			wantProblem(t, rec, http.StatusUnprocessableEntity, problem.ChangeTooLarge)
			e.wantNoChange(t, what+query, before)
		}
	}
	refused("largest", `W/"0"`, costly("1", (entityactions.MaxBytes-len(actionsDoc(head+tail)))/2))

	const values = 7000 // 49 MB of paths: the check reads 64 MiB, a diff holds 32 MiB
	decodeOK[publishedBody](t, e.putActions(t, "first", `W/"0"`, costly("1", values)))
	refused("second", `W/"1"`, costly("2", values))
}

// waitForLockWaits returns once n backends of nava_app wait for a lock.
func (e *etEnv) waitForLockWaits(t *testing.T, n int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for {
		var waiting int
		if err := e.super.QueryRow(t.Context(), "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock' AND usename = 'nava_app'").Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting >= n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d backends wait for a lock, want %d", waiting, n)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// holdActions locks the table of the action documents, so a publish stops
// where it reads the newest version, holding its type's row. The returned
// function lets it go on.
func (e *etEnv) holdActions(t *testing.T) (release func()) {
	t.Helper()
	conn, err := pgx.ConnectConfig(t.Context(), e.super.Config().Copy())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close(t.Context()) })
	tx, err := conn.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "LOCK TABLE entity_action_versions IN ACCESS EXCLUSIVE MODE"); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := tx.Rollback(t.Context()); err != nil {
			t.Error(err)
		}
	}
}

// putInBackground sends a publish and gives its answer on a channel.
func (e *etEnv) putInBackground(t *testing.T, path, key, ifMatch string) <-chan *httptest.ResponseRecorder {
	t.Helper()
	out := make(chan *httptest.ResponseRecorder, 1)
	go func() { out <- e.access(t, http.MethodPut, path, "admin-a", key, ifMatch, emptyDoc) }()
	return out
}

// A3-T4. If the version were read before the lock, both publishes of one type
// would think they are the first.
//
// covers: putEntityTypeActions 200 412
func TestTwoPublishesOfActionsAtOnce(t *testing.T) {
	e := newActionsEnv(t)
	for _, tc := range []struct {
		name, key, second, ifMatch string
		want                       []int
	}{
		{"different types", "different", "/api/v1/entity-types/lamp/actions", `W/"0"`, []int{200, 200}},
		{"the same type", "same", actionsPath, `W/"1"`, []int{200, 412}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			release := e.holdActions(t)
			one := e.putInBackground(t, actionsPath, tc.key+"-1", tc.ifMatch)
			two := e.putInBackground(t, tc.second, tc.key+"-2", tc.ifMatch)
			e.waitForLockWaits(t, 2)
			release()
			a, b := <-one, <-two
			got := []int{a.Code, b.Code}
			slices.Sort(got)
			if !slices.Equal(got, tc.want) {
				t.Errorf("answers %v, want %v: %s %s", got, tc.want, a.Body, b.Body)
			}
		})
	}
}

// A save on a record of the type goes on while a publish is open.
//
// covers: putEntityTypeActions 200 409
func TestPublishOfActionsDoesNotBlockASave(t *testing.T) {
	e := newActionsEnv(t)
	r := e.mustCreateRec(t, "user-a", "desk", "rec-1", `{"note":"one"}`)
	release := e.holdActions(t)
	publish := e.putInBackground(t, actionsPath, "held", `W/"0"`)
	e.waitForLockWaits(t, 1)

	saved := make(chan string, 1)
	go func() {
		created := e.createRec(t, "user-a", "desk", "rec-2", `{"note":"two"}`)
		patched := e.patch(t, "user-a", "desk", r.ID, `W/"1"`, `{"data":{"note":"changed"}}`)
		saved <- fmt.Sprint(created.Code, patched.Code)
	}()
	select {
	case got := <-saved:
		if got != "201 200" {
			t.Errorf("create and patch during a publish = %s, want 201 200", got)
		}
	case <-time.After(15 * time.Second):
		t.Error("a save waits for the publish")
	}
	// The same key while the first request runs.
	rec := e.putActions(t, "held", `W/"0"`, emptyDoc)
	wantProblem(t, rec, http.StatusConflict, problem.IdempotencyInFlight)
	if got := rec.Header().Get("Retry-After"); got != "2" {
		t.Errorf("Retry-After %q, want 2", got)
	}
	release()
	if rec := <-publish; rec.Code != http.StatusOK {
		t.Errorf("the publish = %d: %s", rec.Code, rec.Body)
	}
}

// The report (D-19-13), with pins inserted by SQL and a step function that
// reads the member "uses" of a workflow body.
func TestPublishReportsTheWorkflowVersionsThatUseAChangedAction(t *testing.T) {
	e := newActionsEnv(t)
	action := func(title string) string {
		return `{"title":"` + title + `","params":` + noInputs + `,"edits":` + setNote + `}`
	}
	doc := func(actions string) string { return `{"format":"nava.actions/v1","actions":{` + actions + `}}` }
	for i, path := range []string{actionsPath, "/api/v1/entity-types/lamp/actions"} {
		decodeOK[publishedBody](t, e.access(t, http.MethodPut, path, "admin-a", fmt.Sprintf("v1-%d", i), `W/"0"`,
			doc(`"kept":`+action("k")+`,"changed":`+action("c")+`,"removed":`+action("r"))))
	}
	seed := func(entity, key string, current, versions int, pin any, body string) {
		t.Helper()
		e.noTriggers(t, func() {
			if _, err := e.super.Exec(t.Context(), `WITH e AS (SELECT id FROM entity_definitions WHERE tenant_id = $1 AND key = $2),
d AS (INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version) SELECT $1, gen_random_uuid(), $3, e.id, $4 FROM e RETURNING id)
INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id, action_version)
SELECT $1, gen_random_uuid(), d.id, n, $6::text::json, sha256(convert_to($6::text, 'UTF8')), '{}', 'record.created', e.id, $7 FROM d, e, generate_series(1, $5::int) n`,
				e.a.id, entity, key, current, versions, body, pin); err != nil {
				t.Fatalf("seed %s: %v", key, err)
			}
		})
	}
	seed("desk", "zeta", 2, 3, 1, `{"uses":{"changed":["s2","s1"],"removed":["s1"],"kept":["s9"]}}`)
	seed("desk", "alpha", 1, 2, 1, `{"uses":{"removed":["only"]}}`)
	seed("desk", "unused", 1, 1, 1, `{"uses":{"kept":["s1"]}}`)
	seed("desk", "unpinned", 1, 1, nil, `{"unpinned":true}`)
	seed("lamp", "other_type", 1, 1, 1, `{"uses":{"changed":["s1"]}}`)

	store := actionstore.Store{Steps: func(body json.RawMessage) map[string][]string {
		var b struct {
			Uses     map[string][]string `json:"uses"`
			Unpinned bool                `json:"unpinned"`
		}
		if err := json.Unmarshal(body, &b); err != nil || b.Unpinned {
			t.Errorf("the body of a version without a pin was read, or isn't JSON: %v", err)
		}
		return b.Uses
	}}
	next := []byte(doc(`"changed":` + action("C") + `,"kept":` + action("k") + `,"added":` + action("a")))
	report := func(trial bool) actionstore.Report {
		t.Helper()
		var out *actionstore.Published
		err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
			cur, err := store.Lock(t.Context(), tx, "desk")
			if err != nil {
				return err
			}
			if out, err = store.Publish(t.Context(), tx, cur, actionstore.Input{Document: next, By: e.a.admin.PrincipalID, Trial: trial}); err != nil {
				return err
			}
			return errRollback
		})
		if !errors.Is(err, errRollback) {
			t.Fatal(err)
		}
		return out.Report
	}
	want := actionstore.Report{Total: 5, Workflows: []actionstore.Usage{
		{Key: "alpha", Version: 1, Current: true, ActionVersion: 1, Steps: []string{"only"}},
		{Key: "zeta", Version: 2, Current: true, ActionVersion: 1, Steps: []string{"s1", "s2"}},
		{Key: "alpha", Version: 2, ActionVersion: 1, Steps: []string{"only"}},
		{Key: "zeta", Version: 3, ActionVersion: 1, Steps: []string{"s1", "s2"}},
		{Key: "zeta", Version: 1, ActionVersion: 1, Steps: []string{"s1", "s2"}},
	}}
	for _, trial := range []bool{true, false} {
		if got := report(trial); !reflect.DeepEqual(got, want) {
			t.Errorf("report (trial %v)\n%+v, want\n%+v", trial, got, want)
		}
	}
	seed("desk", "many", 250, 250, 1, `{"uses":{"changed":["s"]}}`)
	got := report(true)
	if got.Total != 255 || len(got.Workflows) != 200 || got.Workflows[1].Key != "many" || !got.Workflows[1].Current || got.Workflows[4].Version != 249 {
		t.Errorf("with 255 versions: total %d, %d listed, %+v", got.Total, len(got.Workflows), got.Workflows[:min(5, len(got.Workflows))])
	}
}
