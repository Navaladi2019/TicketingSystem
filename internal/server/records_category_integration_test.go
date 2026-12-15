//go:build integration

// TICK-1464 (ADR-015 D4, D5, D8): saving a record enforces its category's
// fields, and changing its category sets values aside and brings them back.
// Through the real handlers, on real PostgreSQL.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// ccCategories: hardware and software share vendor and serial. The %s are
// more of software's required fields and more members of the network item.
const ccCategories = `{"format":1,"field":"category","items":{
  "hardware":{"properties":{"device_model":{"type":"string"},"vendor":{"type":"string"},"serial":{"type":"string"}},"required":["device_model"]},
  "software":{"properties":{"release":{"type":"integer"},"vendor":{"type":"string"},"serial":{"type":"string"}},"required":["release"%s]},
  "network":{"properties":{"port":{"type":"integer"}}%s}}}`

const ccInvalid = "record_invalid: "

type ccEnv struct {
	*etEnv
	desk uuid.UUID
}

// newCCEnv: type "incident" with ccCategories in tenants A and B. Everyone
// in a tenant may read and write every record and field.
func newCCEnv(t *testing.T, softwareRequired string) *ccEnv {
	t.Helper()
	c := &ccEnv{etEnv: newETEnv(t)}
	c.desk = c.a.lookalikeGroup
	for _, tn := range []etTenant{c.a, c.b} {
		c.inTenant(t, tn, func(tx pgx.Tx) {
			c.storeCreate(t, tx, tn, catDefinition(t, "", fmt.Sprintf(ccCategories, softwareRequired, "")))
		})
		c.masks(t, tn, nil)
	}
	return c
}

// masks publishes tn's policy: open rows, with these field masks. It goes
// past the route's check that a mask's writers are among its readers.
func (c *ccEnv) masks(t *testing.T, tn etTenant, masks []authz.Mask) {
	t.Helper()
	c.inTenant(t, tn, func(tx pgx.Tx) {
		if _, err := acltest.PublishPolicy(t.Context(), tx, "incident",
			[]authz.Rule{acltest.AllowUsers(tn.admin.PrincipalID, tn.user.PrincipalID, tn.lookalike.PrincipalID)}, masks); err != nil {
			t.Fatal(err)
		}
	})
}

// hide masks tenant A's field from all but the desk. writers may write it.
func (c *ccEnv) hide(t *testing.T, field string, writers ...uuid.UUID) {
	t.Helper()
	desk := []uuid.UUID{c.desk}
	c.masks(t, c.a, []authz.Mask{{Field: field, Read: authz.Subject{Groups: desk}, Write: authz.Subject{Groups: desk, Users: writers}}})
}

// publish publishes tenant A's type with these categories.
func (c *ccEnv) publish(t *testing.T, softwareRequired, network string) {
	t.Helper()
	c.inTenant(t, c.a, func(tx pgx.Tx) {
		d := catDefinition(t, "", fmt.Sprintf(ccCategories, softwareRequired, network))
		if _, err := storePublish(t, tx, c.a, entitytypes.PublishInput{Definition: d}); err != nil {
			t.Fatalf("publish: %v", err)
		}
	})
}

// ccRow is a record's row as the superuser sees it, and its audit entries.
type ccRow struct {
	Version       int64
	Data, Dormant string
	Audits        int
}

func (c *ccEnv) row(t *testing.T, id string) ccRow {
	t.Helper()
	r := ccRow{Audits: c.auditCount(t, id)}
	if err := c.super.QueryRow(t.Context(), `SELECT version, data::text, coalesce(dormant_data::text, 'NULL') FROM records WHERE id = $1`, id).
		Scan(&r.Version, &r.Data, &r.Dormant); err != nil {
		t.Fatal(err)
	}
	return r
}

// patchNow patches the record at its stored version.
func (c *ccEnv) patchNow(t *testing.T, token, id, data string) *httptest.ResponseRecorder {
	t.Helper()
	return c.patch(t, token, "incident", id, fmt.Sprintf(`W/"%d"`, c.row(t, id).Version), `{"data": `+data+`}`)
}

func (c *ccEnv) mustPatch(t *testing.T, token, id, data string) {
	t.Helper()
	if rec := c.patchNow(t, token, id, data); rec.Code != http.StatusOK {
		t.Fatalf("patch %s = %d: %s", data, rec.Code, rec.Body)
	}
}

// wantInvalid checks that rec is 422 with exactly these errors.
func wantInvalid(t *testing.T, name string, rec *httptest.ResponseRecorder, want string) {
	t.Helper()
	var p etProblem
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Errorf("%s: not a problem: %d %s", name, rec.Code, rec.Body)
		return
	}
	out := make([]string, len(p.Errors))
	for i, f := range p.Errors {
		out[i] = f.Pointer + " " + f.Rule
	}
	if got := string(p.Code) + ": " + strings.Join(out, ", "); rec.Code != http.StatusUnprocessableEntity || got != ccInvalid+want {
		t.Errorf("%s = %d %s, want 422 %s", name, rec.Code, got, ccInvalid+want)
	}
}

var ccKey int //nolint:gochecknoglobals // test-only counter for unique idempotency keys

func (c *ccEnv) post(t *testing.T, token, data string) *httptest.ResponseRecorder {
	t.Helper()
	ccKey++
	return c.createRec(t, token, "incident", fmt.Sprintf("cc-%d", ccKey), data)
}

func (c *ccEnv) create(t *testing.T, token, data string) string {
	t.Helper()
	ccKey++
	return c.mustCreateRec(t, token, "incident", fmt.Sprintf("cc-%d", ccKey), data).ID
}

// edit changes the stored row as the superuser: a state the pipeline does
// not write.
func (c *ccEnv) edit(t *testing.T, id, set string) {
	t.Helper()
	if err := pgx.BeginFunc(t.Context(), c.super, func(tx pgx.Tx) error {
		var v int64
		if err := tx.QueryRow(t.Context(), `UPDATE records SET `+set+`, version = version + 1 WHERE id = $1 RETURNING version`, id).Scan(&v); err != nil {
			return err
		}
		_, err := tx.Exec(t.Context(), `INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_before, version_after, actor_system, source)
			VALUES ($1, $2, 'record', 'update', 'record', $3, $4, $5, 'system', 'system')`, c.a.id, uuid.Must(uuid.NewV7()), id, v-1, v)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// covers: createRecord 201 422
func TestCategoryFieldsOnCreate(t *testing.T) {
	c := newCCEnv(t, "")
	for name, tc := range map[string]struct{ data, want string }{
		"hardware":                      {`,"category":"hardware","device_model":"X1"`, ""},
		"software":                      {`,"category":"software","release":1,"vendor":"v"`, ""},
		"network, nothing required":     {`,"category":"network"`, ""},
		"no category":                   {``, ""},
		"required missing":              {`,"category":"hardware"`, "/data/device_model required"},
		"required null":                 {`,"category":"hardware","device_model":null`, "/data/device_model type"},
		"another category's field":      {`,"category":"network","device_model":"X1"`, "/data/device_model not_in_category"},
		"a field and no category":       {`,"device_model":"X1"`, "/data/device_model not_in_category"},
		"unknown field":                 {`,"category":"network","nope":1`, "/data/nope additionalProperties"},
		"all three, sorted":             {`,"category":"software","nope":1,"device_model":"X1"`, "/data/device_model not_in_category, /data/nope additionalProperties, /data/release required"},
		"required missing, another bad": {`,"category":"software","vendor":7`, "/data/release required, /data/vendor type"},
	} {
		t.Run(name, func(t *testing.T) {
			records := c.recordCount(t, "a")
			rec := c.post(t, "user-a", `{"short_description":"s"`+tc.data+`}`)
			if tc.want == "" {
				if rec.Code != http.StatusCreated {
					t.Fatalf("POST = %d: %s", rec.Code, rec.Body)
				}
				return
			}
			wantInvalid(t, "POST", rec, tc.want)
			if got := c.recordCount(t, "a"); got != records {
				t.Errorf("a refused create wrote a record")
			}
		})
	}
}

// covers: patchRecord 200 422
func TestCategoryFieldsOnPatch(t *testing.T) {
	c := newCCEnv(t, "")
	seed := `{"short_description":"s","category":"hardware","device_model":"X1","vendor":"V1"}`
	for name, tc := range map[string]struct{ patch, want string }{
		"shared field":                  {`{"short_description":"t"}`, ""},
		"own field":                     {`{"device_model":"X2"}`, ""},
		"to software":                   {`{"category":"software","release":1}`, ""},
		"to none":                       {`{"category":null}`, ""},
		"to software, required missing": {`{"category":"software"}`, "/data/release required"},
		"to software, required null":    {`{"category":"software","release":null}`, "/data/release required"},
		"to software, sent foreign":     {`{"category":"software","release":1,"device_model":"X2"}`, "/data/device_model not_in_category"},
		"foreign":                       {`{"port":1}`, "/data/port not_in_category"},
		"unknown":                       {`{"nope":1}`, "/data/nope additionalProperties"},
		"required cleared":              {`{"device_model":null}`, "/data/device_model required"},
		"merged and sorted":             {`{"category":"software","port":1,"nope":1}`, "/data/nope additionalProperties, /data/port not_in_category, /data/release required"},
	} {
		t.Run(name, func(t *testing.T) {
			id := c.create(t, "user-a", seed)
			before := c.row(t, id)
			rec := c.patchNow(t, "user-a", id, tc.patch)
			if tc.want == "" {
				if rec.Code != http.StatusOK {
					t.Fatalf("PATCH = %d: %s", rec.Code, rec.Body)
				}
				return
			}
			wantInvalid(t, "PATCH", rec, tc.want)
			if got := c.row(t, id); got != before {
				t.Errorf("row = %+v, want it unchanged: %+v", got, before)
			}
		})
	}
	// A refused change leaves a set-aside value as it was too.
	id := c.create(t, "user-a", seed)
	c.mustPatch(t, "user-a", id, `{"category":"network"}`)
	before := c.row(t, id)
	wantInvalid(t, "refused return", c.patchNow(t, "user-a", id, `{"category":"hardware","port":1}`), "/data/port not_in_category")
	if got := c.row(t, id); got != before {
		t.Errorf("row = %+v, want it unchanged: %+v", got, before)
	}
}

// covers: patchRecord 200
func TestCategoryChangeSetsAsideAndRestores(t *testing.T) {
	c := newCCEnv(t, "")
	type step struct{ patch, data, dormant string }
	hardware := `{"category":"hardware","device_model":"X1","vendor":"V1"`
	for name, tc := range map[string]struct {
		seed  string
		steps []step
	}{
		"there and back": {hardware, []step{
			{`{"category":"software","release":7}`, `{"category":"software","release":7,"vendor":"V1"}`, `{"hardware":{"device_model":"X1"}}`},
			{`{"category":"hardware"}`, `{"category":"hardware","device_model":"X1","vendor":"V1"}`, `{"software":{"release":7}}`},
			{`{"category":"software"}`, `{"category":"software","release":7,"vendor":"V1"}`, `{"hardware":{"device_model":"X1"}}`},
		}},
		"through a third, and a field two share returns with the one last left": {hardware, []step{
			{`{"category":"software","release":7}`, `{"category":"software","release":7,"vendor":"V1"}`, `{"hardware":{"device_model":"X1"}}`},
			{`{"category":"network","port":1}`, `{"category":"network","port":1}`, `{"hardware":{"device_model":"X1"},"software":{"release":7,"vendor":"V1"}}`},
			{`{"category":"hardware"}`, `{"category":"hardware","device_model":"X1"}`, `{"network":{"port":1},"software":{"release":7,"vendor":"V1"}}`},
			{`{"category":"software"}`, `{"category":"software","release":7,"vendor":"V1"}`, `{"network":{"port":1},"hardware":{"device_model":"X1"}}`},
		}},
		"sent beats set aside, which is dropped": {hardware, []step{
			{`{"category":"network"}`, `{"category":"network"}`, `{"hardware":{"device_model":"X1","vendor":"V1"}}`},
			{`{"category":"hardware","device_model":"X2"}`, `{"category":"hardware","device_model":"X2","vendor":"V1"}`, `NULL`},
		}},
		"sent beats current": {hardware, []step{
			{`{"category":"software","release":7,"vendor":"V2"}`, `{"category":"software","release":7,"vendor":"V2"}`, `{"hardware":{"device_model":"X1"}}`},
		}},
		"current beats set aside, which is dropped": {`{"category":"software","release":7,"vendor":"V1"`, []step{
			{`{"category":"network"}`, `{"category":"network"}`, `{"software":{"release":7,"vendor":"V1"}}`},
			{`{"category":"hardware","device_model":"X1","vendor":"V2"}`, `{"category":"hardware","device_model":"X1","vendor":"V2"}`, `{"software":{"release":7,"vendor":"V1"}}`},
			{`{"category":"software"}`, `{"category":"software","release":7,"vendor":"V2"}`, `{"hardware":{"device_model":"X1"}}`},
		}},
		"to and from no category": {hardware, []step{
			{`{"category":null}`, `{}`, `{"hardware":{"device_model":"X1","vendor":"V1"}}`},
			{`{"category":"hardware"}`, `{"category":"hardware","device_model":"X1","vendor":"V1"}`, `NULL`},
		}},
		"nothing to set aside": {`{"state":"new"`, []step{
			{`{"category":"network"}`, `{"category":"network"}`, `NULL`},
			{`{"category":null}`, `{}`, `NULL`},
		}},
		"null on entry is not restored": {hardware, []step{
			{`{"category":"network"}`, `{"category":"network"}`, `{"hardware":{"device_model":"X1","vendor":"V1"}}`},
			{`{"category":"hardware","vendor":null}`, `{"category":"hardware","device_model":"X1"}`, `NULL`},
		}},
		"null for a field the new category lacks clears it": {hardware, []step{
			{`{"category":"network","vendor":null}`, `{"category":"network"}`, `{"hardware":{"device_model":"X1"}}`},
			{`{"category":"hardware"}`, `{"category":"hardware","device_model":"X1"}`, `NULL`},
		}},
		"a number keeps its literal": {`{"category":"network","port":12345678901234567890`, []step{
			{`{"category":null}`, `{}`, `{"network":{"port":12345678901234567890}}`},
			{`{"category":"network"}`, `{"category":"network","port":12345678901234567890}`, `NULL`},
		}},
		"an ordinary save leaves it": {hardware, []step{
			{`{"category":"network"}`, `{"category":"network"}`, `{"hardware":{"device_model":"X1","vendor":"V1"}}`},
			{`{"port":1}`, `{"category":"network","port":1}`, `{"hardware":{"device_model":"X1","vendor":"V1"}}`},
			{`{"category":"network","port":2}`, `{"category":"network","port":2}`, `{"hardware":{"device_model":"X1","vendor":"V1"}}`},
		}},
	} {
		t.Run(name, func(t *testing.T) {
			id := c.create(t, "user-a", tc.seed+`,"short_description":"s"}`)
			for i, s := range tc.steps {
				c.mustPatch(t, "user-a", id, s.patch)
				got := c.row(t, id)
				if data := sameJSON(t, got.Data, "short_description", "state"); data != sameJSON(t, s.data) {
					t.Errorf("step %d %s: data = %s, want %s", i, s.patch, data, s.data)
				}
				if sameJSON(t, got.Dormant) != sameJSON(t, s.dormant) {
					t.Errorf("step %d %s: dormant_data = %s, want %s", i, s.patch, got.Dormant, s.dormant)
				}
				if got.Audits != i+2 {
					t.Errorf("step %d: %d audit entries, want %d", i, got.Audits, i+2)
				}
			}
		})
	}
}

// sameJSON is v, an object or NULL, with sorted keys and the literal of every
// number, less the keys in without.
func sameJSON(t *testing.T, v string, without ...string) string {
	t.Helper()
	if v == "NULL" {
		return v
	}
	var m map[string]any
	dec := json.NewDecoder(strings.NewReader(v))
	dec.UseNumber()
	if err := dec.Decode(&m); err != nil {
		t.Fatal(err)
	}
	for _, k := range without {
		delete(m, k)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

// covers: getRecord 200
// covers: listRecords 200
func TestSetAsideValuesAreNotReturnedOrFound(t *testing.T) {
	c := newCCEnv(t, "")
	c.flagField(t, c.a.id, "incident", "device_model", "text", "ready", 100)
	id := c.create(t, "user-a", `{"short_description":"s","category":"hardware","device_model":"X1"}`)
	if p := c.mustList(t, "user-a", "incident", "filter[device_model]=X1"); len(p.Items) != 1 {
		t.Fatalf("control: the filter found %d records, want 1", len(p.Items))
	}
	for name, r := range map[string]*httptest.ResponseRecorder{
		"PATCH": c.patchNow(t, "user-a", id, `{"category":"network"}`),
		"GET":   c.do(t, http.MethodGet, "/api/v1/records/incident/"+id, "user-a", "", ""),
		"list":  c.do(t, http.MethodGet, "/api/v1/records/incident", "user-a", "", ""),
	} {
		if b := r.Body.String(); r.Code != http.StatusOK || strings.Contains(b, "X1") || strings.Contains(b, "dormant") {
			t.Errorf("%s = %d: %s, want 200 and nothing set aside", name, r.Code, b)
		}
	}
	if p := c.mustList(t, "user-a", "incident", "filter[device_model]=X1"); len(p.Items) != 0 {
		t.Errorf("the filter found a record that left hardware")
	}
}

// One entry per change: the write's own actor, source and source_ref, a diff
// with the category and the moved field and no marker. The history replays to
// the saved values.
// covers: getRecordHistory 200
func TestCategoryChangeAudit(t *testing.T) {
	c := newCCEnv(t, "")
	id := c.create(t, "user-a", `{"short_description":"s","category":"hardware","device_model":"X1"}`)
	ref := uuid.NewString()
	pipe := pipeline.New(authz.ACL{Policies: authz.PolicyStore{}, Definitions: entitytypes.Store{}}, entitytypes.Store{},
		pipeline.NoopSink{}, pipeline.PoolRunner{Pool: c.pool}, pipeline.SystemClock{})
	byUser := func() { c.mustPatch(t, "user-a", id, `{"category":"network"}`) }
	byAI := func() {
		if err := tenancy.InTenantTx(t.Context(), c.pool, c.a.id, func(tx pgx.Tx) error {
			_, err := pipe.Write(t.Context(), tx, pipeline.Command{Op: pipeline.OpUpdate, EntityKey: "incident", RecordID: uuid.MustParse(id),
				ExpectedVersion: 2, Data: map[string]any{"category": "hardware"}, Actor: c.a.user, Source: pipeline.SourceAI, SourceRef: &ref})
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	for i, w := range []struct {
		write             func()
		source, ref, diff string
	}{
		{byUser, "user", "", `[{"op":"replace","path":"/category","value":"network"},{"op":"remove","path":"/device_model"}]`},
		{byAI, "ai", ref, `[{"op":"replace","path":"/category","value":"hardware"},{"op":"add","path":"/device_model","value":"X1"}]`},
	} {
		w.write()
		var source, sourceRef, diff string
		var actor uuid.UUID
		if err := c.super.QueryRow(t.Context(), `SELECT source, coalesce(source_ref, ''), actor_principal_id, diff::text FROM audit_log
			WHERE subject_type = 'record' AND subject_id = $1 AND version_after = $2`, id, i+2).Scan(&source, &sourceRef, &actor, &diff); err != nil {
			t.Fatal(err)
		}
		if source != w.source || sourceRef != w.ref || actor != c.a.user.PrincipalID {
			t.Errorf("entry is %s, ref %q, actor %s; want %s, %q", source, sourceRef, actor, w.source, w.ref)
		}
		if diff != w.diff {
			t.Errorf("%s: diff = %s, want %s", w.source, diff, w.diff)
		}
	}
	if got := c.row(t, id); got.Audits != 3 {
		t.Errorf("%d audit entries, want one per write", got.Audits)
	}
	var h struct {
		Items []struct {
			After map[string]any `json:"after"`
		} `json:"items"`
	}
	rec := c.do(t, http.MethodGet, "/api/v1/records/incident/"+id+"/history", "user-a", "", "")
	if err := json.Unmarshal(rec.Body.Bytes(), &h); err != nil || len(h.Items) != 3 {
		t.Fatalf("history = %d: %s", rec.Code, rec.Body)
	}
	for i, want := range []any{"X1", nil, "X1"} {
		if got := h.Items[i].After["device_model"]; got != want {
			t.Errorf("history %d replays device_model %v, want %v", i, got, want)
		}
	}
}

// covers: patchRecord 200 422
func TestRequiredFieldAddedByPublish(t *testing.T) {
	c := newCCEnv(t, "")
	seed := `{"short_description":"s","category":"software","release":1}`
	id := c.create(t, "user-a", seed)
	c.publish(t, `,"serial"`, "")
	c.mustPatch(t, "user-a", id, `{"short_description":"t"}`)
	c.mustPatch(t, "user-a", id, `{"serial":null}`) // not there: nothing removed
	c.mustPatch(t, "user-a", id, `{"serial":"S1"}`)
	wantInvalid(t, "clearing it", c.patchNow(t, "user-a", id, `{"serial":null}`), "/data/serial required")
	wantInvalid(t, "a new record", c.post(t, "user-a", seed), "/data/serial required")
}

// covers: createRecord 422
// covers: patchRecord 200 422
func TestRetiredCategory(t *testing.T) {
	c := newCCEnv(t, "")
	in := c.create(t, "user-a", `{"short_description":"s","category":"network"}`)
	left := c.create(t, "user-a", `{"short_description":"s","category":"network"}`)
	c.mustPatch(t, "user-a", left, `{"category":null}`)
	never := c.create(t, "user-a", `{"short_description":"s"}`)
	c.publish(t, "", `,"retired":true`)

	records := c.recordCount(t, "a")
	wantInvalid(t, "create in it", c.post(t, "user-a", `{"short_description":"s","category":"network","vendor":"v"}`),
		"/data/category category_retired, /data/vendor not_in_category")
	if got := c.recordCount(t, "a"); got != records {
		t.Error("a refused create wrote a record")
	}
	for name, id := range map[string]string{"enter": never, "return": left} {
		before := c.row(t, id)
		wantInvalid(t, name, c.patchNow(t, "user-a", id, `{"category":"network"}`), "/data/category category_retired")
		if got := c.row(t, id); got != before {
			t.Errorf("%s: row = %+v, want it unchanged: %+v", name, got, before)
		}
	}
	c.mustPatch(t, "user-a", in, `{"port":1}`)
	c.mustPatch(t, "user-a", in, `{"category":"network","port":2}`)
	c.mustPatch(t, "user-a", in, `{"category":null}`)
}

// The server makes the moves, so a write mask does not stop one; it does stop
// a field the caller sent.
// covers: patchRecord 200 422
func TestWriteMaskDoesNotStopAMove(t *testing.T) {
	c := newCCEnv(t, "")
	id := c.create(t, "lookalike-a", `{"short_description":"s","category":"hardware","device_model":"X1"}`)
	desk := []uuid.UUID{c.desk}
	c.masks(t, c.a, []authz.Mask{{Field: "device_model", Read: authz.Subject{Groups: desk, Users: []uuid.UUID{c.a.user.PrincipalID}}, Write: authz.Subject{Groups: desk}}})
	for _, patch := range []string{`{"category":"network","device_model":"X2"}`, `{"category":"network","device_model":null}`} {
		wantNotWritable(t, patch, c.patchNow(t, "user-a", id, patch), "/data/device_model")
	}
	c.mustPatch(t, "user-a", id, `{"category":"network"}`)
	wantNotWritable(t, "sent on entry", c.patchNow(t, "user-a", id, `{"category":"hardware","device_model":"X2"}`), "/data/device_model")
	c.mustPatch(t, "user-a", id, `{"category":"hardware"}`)
	if got := c.row(t, id); !strings.Contains(got.Data, `"X1"`) || got.Dormant != "NULL" {
		t.Errorf("row = %+v, want device_model back", got)
	}
}

var ccInstance = regexp.MustCompile(`"instance":"[^"]*"`)

// answer is the response apart from the request id.
func answer(rec *httptest.ResponseRecorder) string {
	return fmt.Sprint(rec.Code, " ", rec.Header().Get("Content-Type"), " ", rec.Header().Get("ETag"), " ", ccInstance.ReplaceAllString(rec.Body.String(), ""))
}

// D8, not to be cut: a caller who cannot read the required field gets one
// answer, byte for byte, wherever its value is, valid or not.
// covers: patchRecord 200 422
func TestHiddenRequiredFieldLooksMissingWhereverItIs(t *testing.T) {
	c := newCCEnv(t, `,"serial"`)
	hardware := func(extra string) string {
		return c.create(t, "lookalike-a", `{"short_description":"s","category":"hardware","device_model":"X1"`+extra+`}`)
	}
	aside := func() string {
		id := c.create(t, "lookalike-a", `{"short_description":"s","category":"software","release":1,"serial":"S-SECRET"}`)
		c.mustPatch(t, "lookalike-a", id, `{"category":"network"}`)
		return id
	}
	cases := map[string]string{
		"absent": hardware(""), "in data": hardware(`,"serial":"S-SECRET"`), "set aside": aside(),
		"in data, invalid": hardware(`,"serial":"S-SECRET"`), "set aside, invalid": aside(),
	}
	c.edit(t, cases["in data, invalid"], `data = jsonb_set(data, '{serial}', '5')`)
	c.edit(t, cases["set aside, invalid"], `dormant_data = jsonb_set(dormant_data, '{software,serial}', '5')`)

	for maskName, writers := range map[string][]uuid.UUID{"not writable": nil, "writable": {c.a.user.PrincipalID}} {
		c.hide(t, "serial", writers...)
		for patch, want := range map[string]string{
			`{"category":"software","release":2}`:                   "/data/serial required",
			`{"category":"software","release":null}`:                "/data/release required, /data/serial required",
			`{"category":"software","release":"x","nope":1}`:        "/data/nope additionalProperties, /data/release type, /data/serial required",
			`{"category":"software","release":2,"vendor":7}`:        "/data/serial required, /data/vendor type",
			`{"category":"software","release":2,"state":"nothing"}`: "/data/serial required, /data/state enum",
		} {
			first := ""
			for name, id := range cases {
				before := c.row(t, id)
				rec := c.patchNow(t, "user-a", id, patch)
				wantInvalid(t, maskName+", "+name+", "+patch, rec, want)
				if first == "" {
					first = answer(rec)
				}
				if got := answer(rec); got != first {
					t.Errorf("%s, %s, %s: the answer differs:\n%s\n%s", maskName, name, patch, got, first)
				}
				if got := c.row(t, id); got != before {
					t.Errorf("%s, %s: row = %+v, want it unchanged: %+v", maskName, name, got, before)
				}
			}
		}
	}
	// The caller may write it and sends it: it is there.
	c.hide(t, "serial", c.a.user.PrincipalID)
	c.mustPatch(t, "user-a", cases["absent"], `{"category":"software","release":2,"serial":"S2"}`)
	// Who reads it carries it, or brings it back.
	for _, name := range []string{"in data", "set aside"} {
		c.mustPatch(t, "lookalike-a", cases[name], `{"category":"software","release":2}`)
		if got := c.row(t, cases[name]); !strings.Contains(got.Data, "S-SECRET") {
			t.Errorf("%s: the desk's change lost the value: %+v", name, got)
		}
	}
}

// D8 with no category change: null for a required field the caller may write
// but not read says nothing of whether it has a value.
// covers: patchRecord 200 422
func TestNullForAHiddenRequiredField(t *testing.T) {
	c := newCCEnv(t, "")
	seed := `{"short_description":"s","category":"software","release":1`
	with, without := c.create(t, "lookalike-a", seed+`,"serial":"S-SECRET"}`), c.create(t, "lookalike-a", seed+`}`)
	c.publish(t, `,"serial"`, "")
	c.hide(t, "serial", c.a.user.PrincipalID)
	for _, patch := range []string{`{"serial":null}`, `{"serial":null,"category":"software","short_description":"t"}`} {
		a, b := c.patchNow(t, "user-a", with, patch), c.patchNow(t, "user-a", without, patch)
		wantInvalid(t, patch, a, "/data/serial required")
		if answer(a) != answer(b) {
			t.Errorf("%s: the answers differ:\n%s\n%s", patch, answer(a), answer(b))
		}
	}
	// Sending a value, or nothing, still works.
	c.mustPatch(t, "user-a", without, `{"short_description":"t"}`)
	c.mustPatch(t, "user-a", without, `{"serial":"S2"}`)
}

// covers: patchRecord 200 404 412
func TestCategoryChangeVersionReplayAndTenant(t *testing.T) {
	c := newCCEnv(t, "")
	id := c.create(t, "user-a", `{"short_description":"s","category":"hardware","device_model":"X1"}`)
	if rec := c.patch(t, "user-b", "incident", id, `W/"1"`, `{"data":{"category":"network"}}`); rec.Code != http.StatusNotFound {
		t.Errorf("tenant B = %d: %s", rec.Code, rec.Body)
	}
	ctx := t.Context()
	send := func(key, version, data string) *httptest.ResponseRecorder {
		req := httptest.NewRequestWithContext(ctx, http.MethodPatch, "/api/v1/records/incident/"+id, strings.NewReader(`{"data":`+data+`}`))
		for k, v := range map[string]string{"Authorization": "Bearer user-a", "Content-Type": "application/merge-patch+json", "Idempotency-Key": key, "If-Match": version} {
			req.Header.Set(k, v)
		}
		rec := httptest.NewRecorder()
		c.h.ServeHTTP(rec, req)
		return rec
	}
	first := send("replayed", `W/"1"`, `{"category":"network"}`)
	after := c.row(t, id)
	again := send("replayed", `W/"1"`, `{"category":"network"}`)
	if first.Code != http.StatusOK || again.Code != http.StatusOK || again.Body.String() != first.Body.String() || c.row(t, id) != after {
		t.Errorf("replay = %d then %d, row %+v, want one write: %+v", first.Code, again.Code, c.row(t, id), after)
	}
	if rec := send("stale", `W/"1"`, `{"category":null}`); rec.Code != http.StatusPreconditionFailed || c.row(t, id) != after {
		t.Errorf("stale = %d, row %+v", rec.Code, c.row(t, id))
	}
	// Two at once: one wins, the other is 412, and no value is lost.
	start, codes := make(chan struct{}), make(chan int, 2)
	for i, data := range []string{`{"category":"hardware"}`, `{"category":"software","release":1}`} {
		go func() {
			<-start
			codes <- send(fmt.Sprintf("race-%d", i), `W/"2"`, data).Code
		}()
	}
	close(start)
	if a, b := <-codes, <-codes; a+b != http.StatusOK+http.StatusPreconditionFailed {
		t.Errorf("two at once = %d and %d, want 200 and 412", a, b)
	}
	if got := c.row(t, id); got.Version != 3 || !strings.Contains(got.Data+got.Dormant, "X1") {
		t.Errorf("row = %+v, want version 3 and device_model kept", got)
	}
}
