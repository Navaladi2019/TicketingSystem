//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/jsonnum"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// TICK-1967: a number of 8 characters is stored, and written out in every
// answer, as up to 131,072 digits. The numbers of a record, a type, a workflow
// or an action document may take 1 MiB written out: eight times 1e131071.

const nlRule = "numbers_too_long"

// nlList is a JSON list of n numbers of 131,072 digits each.
func nlList(n int) string {
	return "[" + strings.TrimSuffix(strings.Repeat("1e131071,", n), ",") + "]"
}

// allocated is how many MB the process allocates while f runs.
func allocated(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return (after.TotalAlloc - before.TotalAlloc) >> 20
}

// newNLEnv has the type "incident" in tenant A, with fields that take any
// value and two categories with one such field each. Everyone in the tenant may
// read and write everything.
func newNLEnv(t *testing.T) *ccEnv {
	t.Helper()
	c := &ccEnv{etEnv: newETEnv(t)}
	c.desk = c.a.lookalikeGroup
	c.inTenant(t, c.a, func(tx pgx.Tx) {
		c.storeCreate(t, tx, c.a, catDefinition(t, `"any": {}, "amount": {"type": "number"}, "salary": {}, `,
			catItems(`"hardware":{"properties":{"h":{}}},"software":{"properties":{"s":{}}},"network":{"properties":{}}`)))
	})
	c.masks(t, c.a, nil)
	return c
}

// stored is create for numbers that a float64 can't hold.
func (c *ccEnv) stored(t *testing.T, token, data string) string {
	t.Helper()
	rec := c.post(t, token, data)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d: %.300s", rec.Code, rec.Body)
	}
	return path.Base(rec.Header().Get("Location"))
}

// covers: createRecord 201 422
// covers: patchRecord 200 422
func TestRecordNumbersWrittenOutAreLimited(t *testing.T) {
	c := newNLEnv(t)
	id := c.stored(t, "user-a", `{"short_description": "x"}`)
	before := rowCounts(t, c.etEnv)
	for _, n := range []int{9, 240, 2000} {
		data := `{"short_description": "x", "amount": 1, "any": {"deep": [` + nlList(n) + `]}}`
		for name, send := range map[string]func() *httptest.ResponseRecorder{
			"create": func() *httptest.ResponseRecorder { return c.post(t, "user-a", data) },
			"patch":  func() *httptest.ResponseRecorder { return c.patchNow(t, "user-a", id, data) },
		} {
			var rec *httptest.ResponseRecorder
			mb := allocated(func() { rec = send() })
			wantRefused(t, fmt.Sprintf("%s with %d numbers", name, n), rec, problem.RecordInvalid, "/data/any", nlRule)
			if mb >= 100 {
				t.Errorf("%s with %d numbers allocates %d MB, want less than 100", name, n, mb)
			}
		}
	}
	if after := rowCounts(t, c.etEnv); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}
	if rec := c.post(t, "user-a", `{"short_description": "x", "any": `+nlList(8)+`}`); rec.Code != http.StatusCreated {
		t.Errorf("create with 8 numbers = %d: %.300s", rec.Code, rec.Body)
	}
	c.mustPatch(t, "user-a", id, `{"any": `+nlList(8)+`}`)
	// Numbers in two fields count together, and the longer one is named.
	wantInvalid(t, "one digit more", c.patchNow(t, "user-a", id, `{"amount": 1}`), "/data/amount "+nlRule)
	wantInvalid(t, "both sent", c.patchNow(t, "user-a", id, `{"amount": 1, "any": `+nlList(8)+`}`), "/data/any "+nlRule)
	// A number PostgreSQL can't store isn't counted and keeps its own error.
	wantInvalid(t, "out of range", c.patchNow(t, "user-a", id, `{"any": [1e131072, `+nlList(7)+`]}`), "/data/any/0 range")
}

// covers: createRecord 201
func TestRecordTakesOneLongNumber(t *testing.T) {
	c := newNLEnv(t)
	for _, n := range []string{"1e131071", "7" + strings.Repeat("3", 99_999), "1e-1001"} {
		if rec := c.post(t, "user-a", `{"short_description": "x", "amount": `+n+`}`); rec.Code != http.StatusCreated {
			t.Errorf("%.20s: create = %d: %.300s", n, rec.Code, rec.Body)
		}
	}
}

// overLimit is a record stored before the limit, with 20 numbers.
func (c *ccEnv) overLimit(t *testing.T) string {
	t.Helper()
	id := c.stored(t, "user-a", `{"short_description": "x"}`)
	c.edit(t, id, `data = data || '{"any": `+nlList(20)+`}'`)
	return id
}

// A record stored over the limit is read, and saved as long as its numbers get
// no longer.
// covers: getRecord 200
// covers: patchRecord 200 422
func TestRecordStoredOverTheNumberLimit(t *testing.T) {
	c := newNLEnv(t)
	id := c.overLimit(t)
	if rec := c.do(t, http.MethodGet, "/api/v1/records/incident/"+id, "user-a", "", ""); rec.Code != http.StatusOK {
		t.Fatalf("GET = %d: %.300s", rec.Code, rec.Body)
	}
	c.mustPatch(t, "user-a", id, `{"short_description": "y"}`)
	c.mustPatch(t, "user-a", id, `{"any": `+nlList(20)+`}`)
	wantInvalid(t, "one number more", c.patchNow(t, "user-a", id, `{"any": `+nlList(21)+`}`), "/data/any "+nlRule)
	wantInvalid(t, "a short one more", c.patchNow(t, "user-a", id, `{"amount": 5}`), "/data/amount "+nlRule)
	c.mustPatch(t, "user-a", id, `{"any": `+nlList(19)+`, "amount": 5}`)
}

// The answer to a write tells nothing of a number the caller may not read:
// records that differ only in one of 1 or 100,000 digits get the same answer.
// covers: patchRecord 200 422
func TestNumberLimitHidesHiddenNumbers(t *testing.T) {
	c := newNLEnv(t)
	nine, long := "[1"+strings.Repeat(",1", 8)+"]", strings.Repeat("9", 100_000)
	// h is hidden too, so that a value set aside is hidden with it.
	seed := `{"short_description": "x", "category": "hardware", "salary": {"a": @}, "h": [@], "any": ` + nine + `}`
	desk := []uuid.UUID{c.desk}
	c.masks(t, c.a, []authz.Mask{
		{Field: "salary", Read: authz.Subject{Groups: desk}, Write: authz.Subject{Groups: desk, Users: []uuid.UUID{c.a.user.PrincipalID}}},
		{Field: "h", Read: authz.Subject{Groups: desk}, Write: authz.Subject{Groups: desk}},
	})
	// 1e131070 and "7" leave room for one more character below eight numbers.
	under := strings.TrimSuffix(nlList(7), "]") + ", 1e131070]"
	type step struct{ patch, want string }
	for name, steps := range map[string][]step{
		"just under":                      {{`{"any": ` + under + `}`, ""}},
		"at the limit":                    {{`{"any": ` + nlList(8) + `}`, ""}},
		"just over":                       {{`{"any": [` + nlList(8) + `, 1]}`, "/data/any " + nlRule}},
		"a hidden one sent, just under":   {{`{"any": ` + under + `, "salary": 1}`, ""}},
		"a hidden one sent, just over":    {{`{"any": ` + under + `, "salary": 12}`, "/data/any " + nlRule}},
		"a hidden object sent, under":     {{`{"any": ` + under + `, "salary": {"b": 1}}`, ""}},
		"a hidden object sent, just over": {{`{"any": ` + under + `, "salary": {"b": 12}}`, "/data/any " + nlRule}},
		"a hidden one removed":            {{`{"any": ` + nlList(8) + `, "salary": null}`, ""}},
		"on a full record": {
			{`{"any": ` + nlList(8) + `}`, ""},
			{`{"short_description": "y"}`, ""},
			{`{"salary": 1}`, "/data/salary " + nlRule},
			{`{"salary": ` + long + `}`, "/data/salary " + nlRule},
			{`{"salary": {"a": 1}}`, "/data/salary " + nlRule},
			{`{"amount": 123, "salary": {"b": 1}}`, "/data/amount " + nlRule}, // whatever salary holds
		},
		"set aside and brought back": {
			{`{"category": "software", "s": ` + nlList(8) + `, "any": null}`, ""},
			{`{"category": "network"}`, ""},
			{`{"any": ` + nlList(8) + `}`, ""},
			{`{"category": "hardware"}`, ""},
		},
	} {
		t.Run(name, func(t *testing.T) {
			short := c.stored(t, "lookalike-a", strings.ReplaceAll(seed, "@", "1"))
			large := c.stored(t, "lookalike-a", strings.ReplaceAll(seed, "@", long))
			for _, s := range steps {
				a, b := c.patchNow(t, "user-a", short, s.patch), c.patchNow(t, "user-a", large, s.patch)
				if s.want == "" {
					if a.Code != http.StatusOK || b.Code != http.StatusOK {
						t.Errorf("%.60s = %d and %d, want 200: %.300s %.300s", s.patch, a.Code, b.Code, a.Body, b.Body)
					}
					continue
				}
				wantInvalid(t, "1 digit", a, s.want)
				wantInvalid(t, "100,000 digits", b, s.want)
				if x, y := withoutInstance(t, a), withoutInstance(t, b); x != y {
					t.Errorf("the answers differ:\n%s\n%s", x, y)
				}
			}
		})
	}
	// Someone who reads the field has it counted.
	id := c.stored(t, "lookalike-a", strings.ReplaceAll(seed, "@", long))
	wantInvalid(t, "a reader", c.patchNow(t, "lookalike-a", id, `{"any": `+nlList(8)+`}`), "/data/any "+nlRule)
}

// Values set aside on a category change have a limit of their own, so data
// can't be filled again after each change. null is the way out.
// covers: patchRecord 200 422
func TestNumbersSetAsideAreLimited(t *testing.T) {
	c := newNLEnv(t)
	id := c.stored(t, "user-a", `{"short_description": "x", "category": "hardware", "h": `+nlList(5)+`}`)
	c.mustPatch(t, "user-a", id, `{"category": "software", "s": `+nlList(5)+`}`)
	before := c.row(t, id)
	const refused = "/data/category " + nlRule
	wantInvalid(t, "setting aside 10", c.patchNow(t, "user-a", id, `{"category": "network"}`), refused)
	wantInvalid(t, "with a number sent", c.patchNow(t, "user-a", id, `{"category": "network", "amount": 5}`), "/data/amount "+nlRule)
	if after := c.row(t, id); after != before {
		t.Error("a refused change of category changed the row")
	}
	c.mustPatch(t, "user-a", id, `{"category": "network", "s": null, "any": `+nlList(5)+`}`)
	// Bringing 5 back beside the 5 in any.
	wantInvalid(t, "bringing back", c.patchNow(t, "user-a", id, `{"category": "hardware"}`), refused)
	c.mustPatch(t, "user-a", id, `{"category": "hardware", "h": null}`)
	if r := c.row(t, id); r.Dormant != "NULL" {
		t.Errorf("dormant_data = %.100s, want none", r.Dormant)
	}
}

// Writes without a user's permissions count everything; the schema backfill
// isn't checked.
func TestNumberLimitOfSystemWrites(t *testing.T) {
	c := newNLEnv(t)
	c.hide(t, "salary")
	acl := authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}
	pipe := pipeline.New(acl, entitytypes.Store{}, pipeline.NoopSink{}, pipeline.PoolRunner{Pool: c.pool}, pipeline.SystemClock{})
	write := func(cmd pipeline.Command) (res pipeline.Result, err error) {
		cmd.EntityKey, cmd.Source, cmd.Actor = "incident", pipeline.SourceSystem, identity.Principal{TenantID: c.a.id}
		err = tenancy.InTenantTx(t.Context(), c.pool, c.a.id, func(tx pgx.Tx) error {
			res, err = pipe.Write(t.Context(), tx, cmd)
			return err
		})
		return res, err
	}
	id := c.stored(t, "lookalike-a", `{"short_description": "x", "salary": `+nlList(8)+`}`)
	_, err := write(pipeline.Command{Op: pipeline.OpUpdate, RecordID: uuid.MustParse(id), ExpectedVersion: 1, Data: map[string]any{"amount": 1}})
	if err == nil || !strings.Contains(err.Error(), "/amount ("+nlRule+")") {
		t.Errorf("a system update over the limit = %v, want %s", err, nlRule)
	}

	over := c.overLimit(t)
	c.inTenant(t, c.a, func(tx pgx.Tx) {
		d := catDefinition(t, `"any": {}, "amount": {"type": "number", "default": 7}, "salary": {}, `,
			catItems(`"hardware":{"properties":{"h":{}}},"software":{"properties":{"s":{}}},"network":{"properties":{}}`))
		if _, err := storePublish(t, tx, c.a, entitytypes.PublishInput{Definition: d}); err != nil {
			t.Fatal(err)
		}
	})
	res, err := write(pipeline.Command{Op: pipeline.OpMaterialize, RecordID: uuid.MustParse(over), ActorSystem: pipeline.ActorSchemaBackfill})
	if err != nil || !res.Written {
		t.Fatalf("backfill = %+v, %v; want it written", res, err)
	}
	var amount string
	if err := c.super.QueryRow(t.Context(), `SELECT data->>'amount' FROM records WHERE id = $1`, over).Scan(&amount); err != nil || amount != "7" {
		t.Errorf("amount = %q, %v; want the default", amount, err)
	}
	// Nor does a new default stand in the way of an edit.
	c.mustPatch(t, "user-a", c.overLimit(t), `{"short_description": "y"}`)
}

// covers: createEntityType 201 422
// covers: publishEntityTypeVersion 422
// covers: createRecord 201
func TestTypeNumbersWrittenOutAreLimited(t *testing.T) {
	e := newETEnv(t)
	// Every number of the schema counts, so its minLength leaves no room for eight.
	schema := func(n int) string {
		return strings.Replace(etSchema, `"properties": {`, `"properties": {"any": {"default": `+nlList(n)+`}, `, 1)
	}
	if rec := etCreateWithSchema(t, e, "incident", "INC", "type", schema(7)); rec.Code != http.StatusCreated {
		t.Fatalf("a type with 7 numbers = %d: %.300s", rec.Code, rec.Body)
	}
	before := rowCounts(t, e)
	for _, n := range []int{9, 2000} {
		var create, publish *httptest.ResponseRecorder
		mb := allocated(func() {
			create = etCreateWithSchema(t, e, "request", "REQ", fmt.Sprintf("create-%d", n), schema(n))
			publish = etPublishKey(t, e, "incident", "admin-a", fmt.Sprintf("publish-%d", n), schema(n))
		})
		wantRefused(t, "create", create, problem.InvalidDefinition, "/definition/schema", "invalid")
		wantRefused(t, "publish", publish, problem.InvalidDefinition, "/definition/schema", "invalid")
		if mb >= 100 {
			t.Errorf("refusing %d numbers allocates %d MB, want less than 100", n, mb)
		}
	}
	if after := rowCounts(t, e); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}

	// A type stored before the limit still loads.
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE entity_definition_versions SET schema = $2::text::json, schema_sha256 = sha256(convert_to($2::text, 'UTF8')) WHERE tenant_id = $1`, e.a.id, schema(9))
	})
	if rec := e.createRec(t, "user-a", "incident", "old-type", `{"short_description": "x"}`); rec.Code != http.StatusCreated {
		t.Errorf("create in a type stored earlier = %d: %.300s", rec.Code, rec.Body)
	}
}

// covers: publishWorkflowDefinitionVersion 201 422
func TestWorkflowNumbersWrittenOutAreLimited(t *testing.T) {
	e := newETEnv(t)
	schema := strings.Replace(etSchema, `"properties": {`, `"properties": {"any": {}, `, 1)
	if rec := etCreateWithSchema(t, e, "incident", "INC", "type", schema); rec.Code != http.StatusCreated {
		t.Fatalf("create the type = %d: %s", rec.Code, rec.Body)
	}
	body := func(n int) string { return strings.Replace(wfBody("incident", "any"), `"x"`, nlList(n), 1) }
	before := rowCounts(t, e)
	for _, n := range []int{9, 240, 2000} {
		var code int
		var b []byte
		mb := allocated(func() { code, b = e.wfPublish(t, "admin-a", "long", fmt.Sprintf("wf-%d", n), body(n)) })
		var p etProblem
		if err := json.Unmarshal(b, &p); err != nil || code != http.StatusUnprocessableEntity || p.Code != "workflow_definition_invalid" ||
			!slices.Equal(p.Errors, []problem.FieldError{{Pointer: "", Rule: "invalid"}}) {
			t.Errorf("publish with %d numbers = %d: %.300s", n, code, b)
		}
		if mb >= 100 {
			t.Errorf("publish with %d numbers allocates %d MB, want less than 100", n, mb)
		}
	}
	if after := rowCounts(t, e); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}
	if code, b := e.wfPublish(t, "admin-a", "long", "wf-8", body(8)); code != http.StatusCreated {
		t.Errorf("publish with 8 numbers = %d: %.300s", code, b)
	}
}

// covers: putEntityTypeActions 200 422
func TestActionNumbersWrittenOutAreLimited(t *testing.T) {
	e := newActionsEnv(t)
	// An action document takes no exponent over 308, so 309 digits a number.
	doc := func(n int) string {
		list := strings.TrimSuffix(strings.Repeat("1e308,", n), ",")
		return actionsDoc(`"params":` + noInputs + `,"edits":[{"set":{"field":"tags","value":[` + list + `]}}]`)
	}
	const fits = (1 << 20) / 309
	before := rowCounts(t, e)
	for _, n := range []int{40_000, fits + 1} {
		var rec *httptest.ResponseRecorder
		mb := allocated(func() { rec = e.putActions(t, fmt.Sprintf("put-%d", n), `W/"0"`, doc(n)) })
		t.Logf("%d numbers: %d, %d MB allocated", n, rec.Code, mb)
		wantRefused(t, fmt.Sprintf("%d numbers", n), rec, problem.InvalidActions, "", "limit_exceeded")
	}
	if after := rowCounts(t, e); after != before {
		t.Errorf("rows %s after the refusals, want %s", after, before)
	}
	if rec := e.putActions(t, "fits", `W/"0"`, doc(fits)); rec.Code != http.StatusOK {
		t.Errorf("%d numbers = %d: %.300s", fits, rec.Code, rec.Body)
	}
}

// An action writes the record as the user does, so its edits count.
// covers: runRecordAction 422
func TestActionRunKeepsTheNumberLimit(t *testing.T) {
	e := newAREnv(t)
	r := e.job(t, "")
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE records SET data = data || '{"cost": 1e131071}' WHERE id = $1`, r.ID)
	})
	if got := e.ran(t, arReq{id: r.ID, action: "price", body: `{"inputs": {"cost": 2}}`}); got.Version != 2 {
		t.Errorf("a shorter number: version %d, want 2", got.Version)
	}
	// Eight fields' worth of digits in a field the action doesn't touch.
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE entity_definition_versions SET schema = replace(schema::text, '"cost": {', '"any": {}, "cost": {')::json,
			schema_sha256 = sha256(convert_to(replace(schema::text, '"cost": {', '"any": {}, "cost": {'), 'UTF8')) WHERE tenant_id = $1`, e.a.id)
		e.superExec(t, `UPDATE records SET data = data || '{"any": `+nlList(8)+`}' WHERE id = $1`, r.ID)
	})
	e.refused(t, "one digit more", arReq{id: r.ID, action: "price", ifMatch: `W/"2"`, body: `{"inputs": {"cost": 12}}`},
		http.StatusUnprocessableEntity, "record_invalid", "/data/cost "+nlRule)
}

// The length worked out for a number is the length PostgreSQL prints.
func TestNumberLengthIsPostgreSQLs(t *testing.T) {
	e := newETEnv(t)
	raw, err := os.ReadFile(path.Join("..", "workflow", "def", "testdata", "jsonb-values.json"))
	if err != nil {
		t.Fatal(err)
	}
	var numbers []string
	for _, v := range decodeValues(t, raw) {
		if !strings.HasPrefix(v.Value, `"`) {
			numbers = append(numbers, v.Value)
		}
	}
	for _, sign := range []string{"", "-"} {
		for _, digits := range []string{"0", "0.0", "0.000", "1", "1.0", "1.50", "10", "100", "100.00", "12.345", "0.1", "0.10", "0.00120", "9.99", "123456789012345678901234567890.5"} {
			for _, exponent := range []string{"", "e0", "e1", "E+2", "e5", "e-1", "e-2", "E-7", "e40", "e-40", "e16000", "e-16000", "e131040", "e131071", "e131073", "e-16383", "e-16384"} {
				numbers = append(numbers, sign+digits+exponent)
			}
		}
	}
	for _, n := range numbers {
		var valid bool
		if err := e.super.QueryRow(t.Context(), `SELECT pg_input_is_valid($1, 'jsonb')`, n).Scan(&valid); err != nil {
			t.Fatal(err)
		}
		want := 0
		if valid {
			if err := e.super.QueryRow(t.Context(), `SELECT length($1::text::jsonb::text)`, n).Scan(&want); err != nil {
				t.Fatal(err)
			}
		}
		if got := jsonnum.WrittenLength(n); got != want {
			t.Errorf("WrittenLength(%.40s) = %d, PostgreSQL prints %d characters", n, got, want)
		}
	}
}
