//go:build integration

// P19-07 (ADR-019 D10, D11; TICK-1580): publish accepts when and date.due, with
// a trial run, and an entity type refuses to drop the field a date trigger
// uses. Helpers are in workflowdefs_integration_test.go and
// entitytypes_*_integration_test.go.

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

const dueProp = `"due": {"type": "string", "format": "date", "x-nava-filterable": true}`

// dateSchema is etSchema with the filterable date property "due" and, beside
// it, one that is not a date ("seen") and one that is not flagged ("plain").
func dateSchema(t *testing.T) string {
	t.Helper()
	s := strings.Replace(etSchema, `"properties": {`, `"properties": {
    `+dueProp+`,
    "seen": {"type": "string", "format": "date-time", "x-nava-filterable": true},
    "plain": {"type": "string", "format": "date"}, `, 1)
	if s == etSchema {
		t.Fatal("etSchema has no properties")
	}
	return s
}

// newDateEnv is a workflow env whose incident type has the date property due,
// in both tenants, with the field's index ready in tenant a.
func newDateEnv(t *testing.T, opts ...server.Option) *etEnv {
	t.Helper()
	e := newETEnvWith(t, opts...)
	for _, tc := range []struct{ token, key string }{{"admin-a", "ka"}, {"admin-b", "kb"}} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tc.token, tc.key, etBody("incident", "INC")); rec.Code != http.StatusCreated {
			t.Fatalf("create incident (%s) = %d: %s", tc.token, rec.Code, rec.Body)
		}
		if rec := etPublishKey(t, e, "incident", tc.token, "date-schema-"+tc.token, dateSchema(t)); rec.Code != http.StatusCreated {
			t.Fatalf("publish the date schema (%s) = %d: %s", tc.token, rec.Code, rec.Body)
		}
	}
	e.indexState(t, e.a.id, "ready")
	e.indexState(t, e.b.id, "ready")
	return e
}

func (e *etEnv) indexState(t *testing.T, tenant uuid.UUID, state string) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), `UPDATE record_index_fields SET state = $2 WHERE tenant_id = $1 AND field_key = 'due'`, tenant, state); err != nil {
		t.Fatal(err)
	}
}

func dueBody(field, offset, extra string) string {
	return wfTriggerBody("date.due", fmt.Sprintf(`, "field": %q, "offset": %q`, field, offset)+extra)
}

type dateTriggerAnswer struct {
	DateTrigger *struct {
		AlreadyDue *struct {
			Count  int  `json:"count"`
			Capped bool `json:"capped"`
		} `json:"already_due"`
		Included bool `json:"included"`
	} `json:"date_trigger"`
}

func parseDate(t *testing.T, b []byte) dateTriggerAnswer {
	t.Helper()
	var a dateTriggerAnswer
	if err := json.Unmarshal(b, &a); err != nil {
		t.Fatalf("not an answer: %v: %s", err, b)
	}
	return a
}

func (e *etEnv) wfPublishQ(t *testing.T, token, key, idem, query, body string) (int, []byte) {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/api/v1/workflow-definitions/"+key+"/versions"+query, token, idem, body)
	return rec.Code, rec.Body.Bytes()
}

// idemKeys counts the tenant's stored idempotency keys. A real publish stores
// every answer below 500, a refusal too; only a trial run stores none.
func (e *etEnv) idemKeys(t *testing.T) int {
	t.Helper()
	var n int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM idempotency_keys WHERE tenant_id = $1`, e.a.id).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// wfWrites counts everything a publish writes for tenant a, but the
// idempotency keys (idemKeys).
func (e *etEnv) wfWrites(t *testing.T) string {
	t.Helper()
	var s string
	if err := e.super.QueryRow(t.Context(), `SELECT
  (SELECT count(*) FROM workflow_definitions WHERE tenant_id = $1) || '/' ||
  (SELECT count(*) FROM workflow_definition_versions WHERE tenant_id = $1) || '/' ||
  (SELECT count(*) FROM date_sweep_state WHERE tenant_id = $1) || '/' ||
  (SELECT count(*) FROM date_sweep_head WHERE tenant_id = $1) || '/' ||
  (SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind LIKE 'date_sweep%') || '/' ||
  (SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_type = 'workflow_definition')`, e.a.id).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

type dateSweepRow struct {
	From, Through *string
	Completed     string
}

func (s dateSweepRow) String() string {
	val := func(p *string) string {
		if p == nil {
			return "NULL"
		}
		return *p
	}
	return val(s.From) + " " + val(s.Through) + " " + s.Completed
}

func (e *etEnv) dateSweepOf(t *testing.T, key string) (dateSweepRow, bool) {
	t.Helper()
	var s dateSweepRow
	err := e.super.QueryRow(t.Context(), `SELECT s.sweep_from::text, s.swept_through::text, s.last_completed_at::text
FROM date_sweep_state s JOIN workflow_definitions d ON d.tenant_id = s.tenant_id AND d.id = s.definition_id
WHERE s.tenant_id = $1 AND d.key = $2`, e.a.id, key).Scan(&s.From, &s.Through, &s.Completed)
	if err != nil {
		return s, false
	}
	return s, true
}

func (e *etEnv) today(t *testing.T) string {
	t.Helper()
	var d string
	if err := e.super.QueryRow(t.Context(), `SELECT (now() AT TIME ZONE time_zone)::date::text FROM tenants WHERE id = $1`, e.a.id).Scan(&d); err != nil {
		t.Fatal(err)
	}
	return d
}

func (e *etEnv) chains(t *testing.T) (live int) {
	t.Helper()
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM date_sweep_head WHERE tenant_id = $1 AND next_outbox_id IS NOT NULL`, e.a.id).Scan(&live); err != nil {
		t.Fatal(err)
	}
	return live
}

func wfJoinQuery(q, extra string) string {
	if q == "" {
		return "?" + extra
	}
	return q + "&" + extra
}

// A when publishes, and a leaf naming a property the type lacks is 422
// unknown_field at its pointer, with nothing written and no value echoed.
// covers: publishWorkflowDefinitionVersion 201 422
func TestWorkflowPublishWhen(t *testing.T) {
	e := newDateEnv(t)
	ok := `, "when": {"all": [{"field": {"path": "/state", "op": "eq", "value": "new"}}, {"not": {"field": {"path": "/short_description", "op": "in", "value": ["a", "b"]}}}]}`
	code, b := e.wfPublish(t, "admin-a", "w_when", "w-1", wfTriggerBody("record.updated", ok))
	if code != http.StatusCreated {
		t.Fatalf("publish with when = %d: %s", code, b)
	}
	if !strings.Contains(string(b), `"date_trigger":null`) {
		t.Errorf("date_trigger is not null in %s", b)
	}
	// A wrong-typed value is accepted: it is just never equal.
	if code, b := e.wfPublish(t, "admin-a", "w_when_t", "w-2", wfTriggerBody("record.created", `, "when": {"field": {"path": "/state", "op": "eq", "value": 7}}`)); code != http.StatusCreated {
		t.Fatalf("a value of the wrong type = %d: %s", code, b)
	}
	before := e.wfWrites(t)
	bad := `, "when": {"all": [{"field": {"path": "/state", "op": "eq", "value": "new"}}, {"field": {"path": "/ghost_field/x", "op": "eq", "value": "secret_value"}}]}`
	code, b = e.wfPublish(t, "admin-a", "w_when_bad", "w-3", wfTriggerBody("record.created", bad))
	if code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown property = %d: %s", code, b)
	}
	var p etProblem
	if err := json.Unmarshal(b, &p); err != nil || p.Code != problem.WorkflowDefinitionInvalid {
		t.Fatalf("problem = %+v, %v", p, err)
	}
	want := []problem.FieldError{{Pointer: "/trigger/when/all/1/field/path", Rule: workflowdefs.RuleUnknownField}}
	if !slices.Equal(p.Errors, want) {
		t.Errorf("errors = %+v, want %+v", p.Errors, want)
	}
	if strings.Contains(string(b), "secret_value") {
		t.Errorf("the problem echoes a value: %s", b)
	}
	if after := e.wfWrites(t); after != before {
		t.Errorf("a refused publish wrote: %s -> %s", before, after)
	}
}

// Every 422 of a date trigger writes nothing, trial run or not; 401, 403 and
// another tenant's entity type.
// covers: publishWorkflowDefinitionVersion 401 403 422
func TestWorkflowPublishDateRefusals(t *testing.T) {
	e := newDateEnv(t)
	before := e.wfWrites(t)
	for i, tc := range []struct {
		name, body, query string
		want              []problem.FieldError
	}{
		{"field is a date-time", dueBody("seen", "P0D", ""), "", []problem.FieldError{{Pointer: "/trigger/field", Rule: workflowdefs.RuleDateFieldRequired}}},
		{"field is not flagged", dueBody("plain", "P0D", ""), "", []problem.FieldError{{Pointer: "/trigger/field", Rule: workflowdefs.RuleDateFieldRequired}}},
		{"field is not a property", dueBody("ghost", "P0D", ""), "", []problem.FieldError{{Pointer: "/trigger/field", Rule: workflowdefs.RuleDateFieldRequired}}},
		{"field is not a date", dueBody("short_description", "P0D", ""), "", []problem.FieldError{{Pointer: "/trigger/field", Rule: workflowdefs.RuleDateFieldRequired}}},
		{"offset beyond 3650 days", dueBody("due", "P3651D", ""), "", []problem.FieldError{{Pointer: "/trigger/offset", Rule: workflowdefs.RuleInvalid}}},
		{"offset beyond -3650 days", dueBody("due", "-P3651D", ""), "", []problem.FieldError{{Pointer: "/trigger/offset", Rule: workflowdefs.RuleInvalid}}},
		{"include with record.created", wfTriggerBody("record.created", ""), "?include_already_due=true", []problem.FieldError{{Pointer: "/trigger/on", Rule: workflowdefs.RuleInvalid}}},
		{"misspelled on", `{"format": "nava.workflow/v1", "trigger": {"on": "date.du", "entity": "incident", "field": "due", "offset": "P1D"}, "start": "done", "steps": [{"key": "done", "type": "end"}]}`, "",
			[]problem.FieldError{{Pointer: "/trigger/on", Rule: workflowdefs.RuleInvalid}}},
		{"unknown entity", strings.Replace(dueBody("due", "P0D", ""), `"incident"`, `"no_such_type"`, 1), "", []problem.FieldError{{Pointer: "/trigger/entity", Rule: workflowdefs.RuleUnknownEntity}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, q := range []string{tc.query, wfJoinQuery(tc.query, "dry_run=true")} {
				keys := e.idemKeys(t)
				code, b := e.wfPublishQ(t, "admin-a", "w_date", fmt.Sprintf("w-r%d", i), q, tc.body)
				if code != http.StatusUnprocessableEntity {
					t.Fatalf("query %q: status = %d: %s", q, code, b)
				}
				var p etProblem
				if err := json.Unmarshal(b, &p); err != nil || p.Code != problem.WorkflowDefinitionInvalid {
					t.Fatalf("problem = %+v, %v: %s", p, err, b)
				}
				if !slices.Equal(p.Errors, tc.want) {
					t.Errorf("query %q: errors = %+v, want %+v", q, p.Errors, tc.want)
				}
				// A real refusal's 4xx is stored under its key and replays; a trial run stores nothing.
				want := keys
				if !strings.Contains(q, "dry_run") {
					want++
				}
				if got := e.idemKeys(t); got != want {
					t.Errorf("query %q: %d stored keys, want %d", q, got, want)
				}
				if want != keys { // the stored 422 replays under the same key
					code2, b2 := e.wfPublishQ(t, "admin-a", "w_date", fmt.Sprintf("w-r%d", i), q, tc.body)
					if code2 != code || string(b2) != string(b) {
						t.Errorf("query %q: the key did not replay the 422: %d %s", q, code2, b2)
					}
				}
			}
		})
	}
	// Another tenant's entity type is not visible.
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-b", "w-other", etBody("only_b", "OB")); rec.Code != http.StatusCreated {
		t.Fatalf("create only_b = %d: %s", rec.Code, rec.Body)
	}
	code, b := e.wfPublish(t, "admin-a", "w_date", "w-foreign", strings.Replace(dueBody("due", "P0D", ""), `"incident"`, `"only_b"`, 1))
	if code != http.StatusUnprocessableEntity || !strings.Contains(string(b), workflowdefs.RuleUnknownEntity) {
		t.Errorf("another tenant's entity type = %d: %s", code, b)
	}
	if code, _ := e.wfPublish(t, "", "w_date", "w-401", dueBody("due", "P0D", "")); code != http.StatusUnauthorized {
		t.Errorf("no token = %d, want 401", code)
	}
	if code, _ := e.wfPublish(t, "user-a", "w_date", "w-403", dueBody("due", "P0D", "")); code != http.StatusForbidden {
		t.Errorf("a plain user = %d, want 403", code)
	}
	if code, _ := e.wfPublishQ(t, "user-a", "w_date", "w-403d", "?dry_run=true", dueBody("due", "P0D", "")); code != http.StatusForbidden {
		t.Errorf("a plain user's trial run = %d, want 403", code)
	}
	if after := e.wfWrites(t); after != before {
		t.Errorf("a refused publish wrote: %s -> %s", before, after)
	}
}

// A date.due publish: 201, state row, one chain, the audit entry shows
// include_already_due, the same key again is one version and one chain, and
// the same key with another body or another include is 409.
// covers: publishWorkflowDefinitionVersion 201 409
func TestWorkflowPublishDateDue(t *testing.T) {
	e := newDateEnv(t)
	body := dueBody("due", "-P1D", "")
	code, b := e.wfPublish(t, "admin-a", "w_date", "w-d1", body)
	if code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", code, b)
	}
	a := parseDate(t, b)
	if a.DateTrigger == nil || a.DateTrigger.Included || a.DateTrigger.AlreadyDue == nil || a.DateTrigger.AlreadyDue.Count != 0 || a.DateTrigger.AlreadyDue.Capped {
		t.Fatalf("date_trigger = %+v, want 0 due, not included", a.DateTrigger)
	}
	st, ok := e.dateSweepOf(t, "w_date")
	if !ok || st.From == nil || st.Through == nil || *st.From != e.today(t) || *st.Through != e.today(t) {
		t.Fatalf("state = %+v (%v), want both the tenant's today %s", st, ok, e.today(t))
	}
	if n := e.chains(t); n != 1 {
		t.Fatalf("%d chains, want 1", n)
	}
	// The same key again replays: one version, one chain, the same answer.
	code2, b2 := e.wfPublish(t, "admin-a", "w_date", "w-d1", body)
	if code2 != http.StatusCreated || string(b2) != string(b) {
		t.Fatalf("replay = %d: %s", code2, b2)
	}
	var versions int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM workflow_definition_versions WHERE tenant_id = $1`, e.a.id).Scan(&versions); err != nil || versions != 1 {
		t.Fatalf("%d versions after a replay (%v), want 1", versions, err)
	}
	if n := e.chains(t); n != 1 {
		t.Fatalf("%d chains after a replay, want 1", n)
	}
	// The same key with another body, or another include: 409, nothing written.
	before := e.wfWrites(t)
	if code, _ := e.wfPublish(t, "admin-a", "w_date", "w-d1", dueBody("due", "-P2D", "")); code != http.StatusConflict {
		t.Errorf("same key, another body = %d, want 409", code)
	}
	if code, _ := e.wfPublishQ(t, "admin-a", "w_date", "w-d1", "?include_already_due=true", body); code != http.StatusConflict {
		t.Errorf("same key, another include_already_due = %d, want 409", code)
	}
	if after := e.wfWrites(t); after != before {
		t.Errorf("a 409 wrote: %s -> %s", before, after)
	}
	// The audit entry records include_already_due.
	var recorded bool
	if err := e.super.QueryRow(t.Context(), `SELECT bool_or(diff::jsonb @> '[{"path": "/include_already_due", "value": false}]'::jsonb)
FROM audit_log WHERE tenant_id = $1 AND subject_type = 'workflow_definition'`, e.a.id).Scan(&recorded); err != nil || !recorded {
		t.Errorf("the audit diff does not record include_already_due (%v, %v)", recorded, err)
	}
}

// State rows (P19-07 step 2) and the P19-04 NB-1 contract: every reset moves
// last_completed_at, even one that leaves both dates NULL.
// covers: publishWorkflowDefinitionVersion 201
func TestWorkflowPublishDateState(t *testing.T) {
	e := newDateEnv(t)
	today := e.today(t)
	pub := func(idem, query, body string) dateTriggerAnswer {
		t.Helper()
		code, b := e.wfPublishQ(t, "admin-a", "w_date", idem, query, body)
		if code != http.StatusCreated {
			t.Fatalf("publish %s = %d: %s", idem, code, b)
		}
		return parseDate(t, b)
	}
	// Plain publish: both dates are today.
	if a := pub("w-s1", "", dueBody("due", "P0D", "")); a.DateTrigger.Included {
		t.Error("a plain publish reports included")
	}
	s1, _ := e.dateSweepOf(t, "w_date")
	if s1.From == nil || *s1.From != today || *s1.Through != today {
		t.Fatalf("plain: %+v, want both %s", s1, today)
	}
	// The same field and offset: unchanged, and include has no effect.
	if a := pub("w-s2", "?include_already_due=true", dueBody("due", "P0D", `, "when": {"field": {"path": "/state", "op": "eq", "value": "new"}}`)); a.DateTrigger.Included {
		t.Error("a republish of the same field and offset reports included")
	}
	if s2, _ := e.dateSweepOf(t, "w_date"); s2.String() != s1.String() {
		t.Errorf("same field and offset changed the state: %+v -> %+v", s1, s2)
	}
	// A changed offset with include: both NULL, last_completed_at moved.
	a := pub("w-s3", "?include_already_due=true", dueBody("due", "P5D", ""))
	if !a.DateTrigger.Included {
		t.Error("an include publish does not report included")
	}
	s3, _ := e.dateSweepOf(t, "w_date")
	if s3.From != nil || s3.Through != nil || s3.Completed == s1.Completed {
		t.Fatalf("include: %+v, want both NULL and a new last_completed_at (was %s)", s3, s1.Completed)
	}
	// A republish that changes only the offset, include on, leaves (NULL,
	// NULL) and still moves last_completed_at.
	pub("w-s4", "?include_already_due=true", dueBody("due", "P6D", ""))
	s4, _ := e.dateSweepOf(t, "w_date")
	if s4.From != nil || s4.Through != nil || s4.Completed == s3.Completed {
		t.Fatalf("offset change with include: %+v, want (NULL, NULL) and last_completed_at moved from %s", s4, s3.Completed)
	}
	// A changed offset without include: reset to today.
	pub("w-s5", "", dueBody("due", "P7D", ""))
	if s5, _ := e.dateSweepOf(t, "w_date"); s5.From == nil || *s5.From != today || *s5.Through != today || s5.Completed == s4.Completed {
		t.Fatalf("offset change: %+v, want both %s and a new last_completed_at", s5, today)
	}
	// The trigger removed: no row.
	pub("w-s6", "", wfTriggerBody("record.created", ""))
	if _, ok := e.dateSweepOf(t, "w_date"); ok {
		t.Error("the state row is still there after the date trigger was removed")
	}
}

// A trial run writes nothing, not even the idempotency record: the same key
// then works for the real publish, and the trial can be sent again.
// covers: publishWorkflowDefinitionVersion 200 201
func TestWorkflowPublishDryRun(t *testing.T) {
	e := newDateEnv(t)
	body := dueBody("due", "P0D", "")
	before, keys := e.wfWrites(t), e.idemKeys(t)
	for range 2 {
		code, b := e.wfPublishQ(t, "admin-a", "w_trial", "w-t1", "?dry_run=true", body)
		if code != http.StatusOK {
			t.Fatalf("dry run = %d: %s", code, b)
		}
		a := parseDate(t, b)
		if a.DateTrigger == nil || a.DateTrigger.AlreadyDue == nil || a.DateTrigger.Included {
			t.Fatalf("answer = %s", b)
		}
		if strings.Contains(string(b), "version") {
			t.Errorf("a trial run answers more than date_trigger: %s", b)
		}
		if after := e.wfWrites(t); after != before {
			t.Fatalf("a dry run wrote: %s -> %s", before, after)
		}
		if got := e.idemKeys(t); got != keys {
			t.Fatalf("a dry run stored an idempotency key: %d -> %d", keys, got)
		}
	}
	// A trial for a record trigger answers date_trigger null.
	code, b := e.wfPublishQ(t, "admin-a", "w_trial", "w-t2", "?dry_run=true", wfTriggerBody("record.created", ""))
	if code != http.StatusOK || strings.TrimSpace(string(b)) != `{"date_trigger":null}` {
		t.Errorf("dry run of a record trigger = %d: %s", code, b)
	}
	// A missing key is still refused, and so is a value that is not a boolean.
	if code, _ := e.wfPublishQ(t, "admin-a", "w_trial", "", "?dry_run=true", body); code != http.StatusBadRequest {
		t.Errorf("a trial run without Idempotency-Key = %d, want 400", code)
	}
	if code, _ := e.wfPublishQ(t, "admin-a", "w_trial", "w-t3", "?dry_run=maybe", body); code != http.StatusBadRequest {
		t.Errorf("dry_run=maybe = %d, want 400", code)
	}
	// dry_run=1 is a trial run too: it claims no key either.
	keys = e.idemKeys(t)
	if code, b := e.wfPublishQ(t, "admin-a", "w_trial", "w-t4", "?dry_run=1", body); code != http.StatusOK {
		t.Fatalf("dry_run=1 = %d: %s", code, b)
	}
	if got := e.idemKeys(t); got != keys {
		t.Fatalf("dry_run=1 stored a key: %d -> %d", keys, got)
	}
	if code, b := e.wfPublish(t, "admin-a", "w_trial_1", "w-t4", body); code != http.StatusCreated {
		t.Fatalf("real publish with the dry_run=1 key = %d: %s", code, b)
	}
	// The key the trial used now works for the real publish.
	if code, b := e.wfPublish(t, "admin-a", "w_trial", "w-t1", body); code != http.StatusCreated {
		t.Fatalf("real publish with the trial's key = %d: %s", code, b)
	}
}

func (e *etEnv) createDated(t *testing.T, token, due string) {
	t.Helper()
	rec := e.do(t, http.MethodPost, "/api/v1/records/incident", token, "rec-"+token+"-"+uuid.NewString(),
		fmt.Sprintf(`{"data": {"short_description": "r", "due": %q}}`, due))
	if rec.Code != http.StatusCreated {
		t.Fatalf("create record = %d: %s", rec.Code, rec.Body)
	}
}

func (e *etEnv) trial(t *testing.T, offset, extra string) []byte {
	t.Helper()
	code, b := e.wfPublishQ(t, "admin-a", "w_count", "w-c-"+uuid.NewString(), "?dry_run=true", dueBody("due", offset, extra))
	if code != http.StatusOK {
		t.Fatalf("dry run = %d: %s", code, b)
	}
	return b
}

// The count: 0, 3; tenant B's records are never counted; it ignores when;
// null while the index is backfilling or removing.
// covers: publishWorkflowDefinitionVersion 200
func TestWorkflowPublishDateCount(t *testing.T) {
	e := newDateEnv(t)
	e.allowTenantUsers(t, "admin-a", etBody("incident", "INC"))
	e.allowTenantUsers(t, "admin-b", etBody("incident", "INC"))
	if a := parseDate(t, e.trial(t, "P0D", "")); a.DateTrigger.AlreadyDue == nil || a.DateTrigger.AlreadyDue.Count != 0 {
		t.Fatalf("no records: %+v", a.DateTrigger)
	}
	for _, due := range []string{"2020-01-01", "2020-06-15", "2021-02-03"} {
		e.createDated(t, "user-a", due)
	}
	e.createDated(t, "user-a", "2999-01-01") // not due yet
	for range 5 {
		e.createDated(t, "user-b", "2020-01-01") // another tenant
	}
	if a := parseDate(t, e.trial(t, "P0D", "")); a.DateTrigger.AlreadyDue == nil || a.DateTrigger.AlreadyDue.Count != 3 || a.DateTrigger.AlreadyDue.Capped {
		t.Fatalf("three due records: %+v", a.DateTrigger.AlreadyDue)
	}
	// The count ignores when.
	b := e.trial(t, "P0D", `, "when": {"field": {"path": "/state", "op": "eq", "value": "closed"}}`)
	if a := parseDate(t, b); a.DateTrigger.AlreadyDue == nil || a.DateTrigger.AlreadyDue.Count != 3 {
		t.Errorf("count with a when that excludes them: %s", b)
	}
	// While the index is backfilling or removing: null.
	for _, state := range []string{"backfilling", "removing"} {
		e.indexState(t, e.a.id, state)
		if b := e.trial(t, "P0D", ""); !strings.Contains(string(b), `"already_due":null`) {
			t.Errorf("%s: %s", state, b)
		}
	}
}

// Past the limit the count stops and says capped.
// covers: publishWorkflowDefinitionVersion 200
func TestWorkflowPublishDateCountCapped(t *testing.T) {
	e := newDateEnv(t, server.WithDateCountLimit(2))
	e.allowTenantUsers(t, "admin-a", etBody("incident", "INC"))
	for _, due := range []string{"2020-01-01", "2020-06-15", "2021-02-03"} {
		e.createDated(t, "user-a", due)
	}
	a := parseDate(t, e.trial(t, "P0D", ""))
	if a.DateTrigger.AlreadyDue == nil || a.DateTrigger.AlreadyDue.Count != 2 || !a.DateTrigger.AlreadyDue.Capped {
		t.Fatalf("limit 2 with 3 due: %+v", a.DateTrigger.AlreadyDue)
	}
}

// CI-17 through the API, the window half: with "include" off the first sweep
// starts at today, so a record due yesterday is before it; on, it has no
// lower bound.
// covers: publishWorkflowDefinitionVersion 201
func TestWorkflowPublishIncludeSetsTheFirstSweepWindow(t *testing.T) {
	e := newDateEnv(t)
	pub := func(key, idem, query string) dateSweepRow {
		t.Helper()
		if code, b := e.wfPublishQ(t, "admin-a", key, idem, query, dueBody("due", "P0D", "")); code != http.StatusCreated {
			t.Fatalf("publish %s = %d: %s", key, code, b)
		}
		s, _ := e.dateSweepOf(t, key)
		return s
	}
	if s := pub("w_off", "w-i1", ""); s.From == nil || *s.From != e.today(t) {
		t.Errorf("include off: sweep_from = %v, want today %s", s.From, e.today(t))
	}
	if s := pub("w_on", "w-i2", "?include_already_due=true"); s.From != nil || s.Through != nil {
		t.Errorf("include on: %+v, want both NULL (no lower bound)", s)
	}
}

// CI-13 through the API: two publishes at once leave one chain; removing a
// trigger while another stays keeps it; the last one's removal racing a new
// publish leaves exactly one.
// covers: publishWorkflowDefinitionVersion 201
func TestWorkflowPublishOneChain(t *testing.T) {
	e := newDateEnv(t)
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i, key := range []string{"w_c1", "w_c2"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = e.wfPublish(t, "admin-a", key, fmt.Sprintf("w-race-%d", i), dueBody("due", "P0D", ""))
		}()
	}
	wg.Wait()
	if codes[0] != http.StatusCreated || codes[1] != http.StatusCreated {
		t.Fatalf("two publishes at once = %v", codes)
	}
	if n := e.chains(t); n != 1 {
		t.Fatalf("%d chains after two publishes at once, want 1", n)
	}
	var runs int
	if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM outbox WHERE tenant_id = $1 AND kind LIKE 'date_sweep%' AND dispatched_at IS NULL`, e.a.id).Scan(&runs); err != nil || runs != 1 {
		t.Fatalf("%d pending runs (%v), want 1", runs, err)
	}
	if code, b := e.wfPublish(t, "admin-a", "w_c1", "w-race-rm1", wfTriggerBody("record.created", "")); code != http.StatusCreated {
		t.Fatalf("remove one trigger = %d: %s", code, b)
	}
	if n := e.chains(t); n != 1 {
		t.Fatalf("%d chains with one date trigger left, want 1", n)
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		codes[0], _ = e.wfPublish(t, "admin-a", "w_c2", "w-race-rm2", wfTriggerBody("record.created", ""))
	}()
	go func() {
		defer wg.Done()
		codes[1], _ = e.wfPublish(t, "admin-a", "w_c3", "w-race-new", dueBody("due", "P0D", ""))
	}()
	wg.Wait()
	if codes[0] != http.StatusCreated || codes[1] != http.StatusCreated {
		t.Fatalf("the racing publishes = %v", codes)
	}
	if n := e.chains(t); n != 1 {
		t.Fatalf("%d chains after the race, want 1", n)
	}
}

// Entity type publish: refuses to remove or un-flag the field a current
// date.due version uses, or to take its format: date; writes nothing; 201 once
// the workflow no longer uses it; another tenant's trigger does not block.
// covers: publishEntityTypeVersion 201 422
func TestEntityTypeProtectsTheDateTriggerField(t *testing.T) {
	e := newDateEnv(t)
	if code, b := e.wfPublish(t, "admin-a", "w_ref", "w-e1", dueBody("due", "P0D", "")); code != http.StatusCreated {
		t.Fatalf("publish = %d: %s", code, b)
	}
	versions := func(tenant uuid.UUID) int {
		var n int
		if err := e.super.QueryRow(t.Context(), `SELECT count(*) FROM entity_definition_versions WHERE tenant_id = $1`, tenant).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	registry := func() string { return fmt.Sprint(etRegistry(t, e, e.a.id)) }
	before, regBefore := versions(e.a.id), registry()
	removed := strings.Replace(dateSchema(t), dueProp+",", ``, 1)
	unflagged := strings.Replace(dateSchema(t), dueProp, `"due": {"type": "string", "format": "date"}`, 1)
	datetime := strings.Replace(dateSchema(t), dueProp, `"due": {"type": "string", "format": "date-time", "x-nava-filterable": true}`, 1)
	for i, tc := range []struct{ name, schema string }{{"removed", removed}, {"un-flagged", unflagged}, {"format date lost", datetime}} {
		t.Run(tc.name, func(t *testing.T) {
			rec := etPublishKey(t, e, "incident", "admin-a", fmt.Sprintf("e-ref-%d", i), tc.schema)
			p := wantProblem(t, rec, http.StatusUnprocessableEntity, problem.TriggerReference)
			if len(p.Errors) != 1 || p.Errors[0].Pointer != "/definition/schema/properties/due" || !strings.Contains(p.Errors[0].Detail, "w_ref") {
				t.Errorf("errors = %+v, want the pointer of due naming workflow w_ref", p.Errors)
			}
		})
	}
	if versions(e.a.id) != before || registry() != regBefore {
		t.Errorf("a refused publish wrote: %d versions (was %d), registry %s (was %s)", versions(e.a.id), before, registry(), regBefore)
	}
	// Tenant b has no trigger: the same publish is not refused for a trigger.
	bBefore := versions(e.b.id)
	if rec := etPublishKey(t, e, "incident", "admin-b", "e-b", unflagged); rec.Code != http.StatusCreated {
		t.Fatalf("tenant b's un-flag = %d: %s", rec.Code, rec.Body)
	}
	if versions(e.b.id) != bBefore+1 {
		t.Error("tenant b's publish wrote no version")
	}
	// The workflow's new version no longer uses the field: the same publish goes through.
	if code, b := e.wfPublish(t, "admin-a", "w_ref", "w-e2", wfTriggerBody("record.created", "")); code != http.StatusCreated {
		t.Fatalf("workflow v2 = %d: %s", code, b)
	}
	if rec := etPublishKey(t, e, "incident", "admin-a", "e-ref-ok", unflagged); rec.Code != http.StatusCreated {
		t.Fatalf("un-flag after the trigger is gone = %d: %s", rec.Code, rec.Body)
	}
}

// A trigger publish and an un-flag of its field at once: one of them is
// refused, whichever commits first.
// covers: publishWorkflowDefinitionVersion 201 422
func TestDateTriggerPublishRacesAnUnflag(t *testing.T) {
	e := newDateEnv(t)
	unflagged := strings.Replace(dateSchema(t), dueProp, `"due": {"type": "string", "format": "date"}`, 1)
	var wg sync.WaitGroup
	var wfCode, etCode int
	wg.Add(2)
	go func() {
		defer wg.Done()
		wfCode, _ = e.wfPublish(t, "admin-a", "w_race", "w-x1", dueBody("due", "P0D", ""))
	}()
	go func() {
		defer wg.Done()
		etCode = etPublishKey(t, e, "incident", "admin-a", "e-x1", unflagged).Code
	}()
	wg.Wait()
	switch {
	case wfCode == http.StatusCreated && etCode == http.StatusUnprocessableEntity,
		wfCode == http.StatusUnprocessableEntity && etCode == http.StatusCreated:
	default:
		t.Fatalf("workflow publish = %d, un-flag = %d: exactly one must be refused", wfCode, etCode)
	}
}

// A refused publish's error list is capped at 100 and the same on a repeat.
// covers: publishWorkflowDefinitionVersion 422
func TestWorkflowPublishErrorListIsCapped(t *testing.T) {
	e := newDateEnv(t)
	leaf := "{}"
	for range 3 {
		leaf = `{"all":[` + strings.TrimSuffix(strings.Repeat(leaf+",", 16), ",") + `]}`
	}
	unknown := make([]string, 150)
	for i := range unknown {
		unknown[i] = fmt.Sprintf(`"zz%03d": 1`, i)
	}
	for name, body := range map[string]string{
		"when":         wfTriggerBody("record.created", `, "when": `+leaf),
		"unknown keys": strings.Replace(wfTriggerBody("record.created", ""), `"start"`, strings.Join(unknown, ", ")+`, "start"`, 1),
	} {
		t.Run(name, func(t *testing.T) {
			var first []problem.FieldError
			for i := range 2 {
				code, b := e.wfPublish(t, "admin-a", "w_cap", fmt.Sprintf("w-cap-%s-%d", name[:2], i), body)
				if code != http.StatusUnprocessableEntity {
					t.Fatalf("status = %d: %.200s", code, b)
				}
				var p etProblem
				if err := json.Unmarshal(b, &p); err != nil {
					t.Fatal(err)
				}
				if len(p.Errors) != 100 {
					t.Fatalf("%d errors, want 100", len(p.Errors))
				}
				if i == 0 {
					first = p.Errors
				} else if !slices.Equal(first, p.Errors) {
					t.Error("a repeat gave another list")
				}
			}
		})
	}
}
