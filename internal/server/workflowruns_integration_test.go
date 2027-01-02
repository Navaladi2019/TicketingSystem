//go:build integration

package server_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/authz/acltest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/steptype/registry"
)

// The runs and their logs are inserted as the engine writes them (TICK-1958);
// the engine's own writes are tested with it.

const runPath = "/api/v1/workflow-runs/"

// runSteps is the workflow most runs here follow: a choice that reads note, a
// change that can be refused, a wait and two results.
const runSteps = `
  {"key": "a", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "save", "else": "no"},
  {"key": "save", "type": "update_record", "set": {"plan": "p"}, "next": "wait", "on_rejected": "no"},
  {"key": "wait", "type": "timer", "duration": "PT1H", "next": "yes"},
  {"key": "yes", "type": "end", "result": "approved"},
  {"key": "no", "type": "end", "result": "refused"}`

// openSteps has no choice that reads a field.
const openSteps = `
  {"key": "a", "type": "timer", "duration": "PT1H", "next": "b"},
  {"key": "b", "type": "update_record", "set": {"plan": "p"}, "next": "z"},
  {"key": "z", "type": "end", "result": "approved"}`

type runEnv struct {
	*etEnv
	record string // tenant A's record of type case, raised by lookalike-a
	number string
	hidden uuid.UUID // the version of runSteps
	open   uuid.UUID // the version of openSteps
	ids    map[uuid.UUID]map[string]uuid.UUID
	at     time.Time
}

// newRunEnv is tenants A and B with a record type case. The timer step called
// peek reads note: a step with one way out that depends on a field, as an app's
// or an AI's step will. A definition here may have AI steps.
func newRunEnv(t *testing.T, extra ...server.Option) *runEnv {
	t.Helper()
	types := func() []steptype.Type {
		all := registry.All()
		for i := range all {
			all[i].Publishable = true
			if all[i].Name == def.TypeTimer {
				all[i].Reads = func(s *def.Step) steptype.Reads {
					if s.Key == "peek" {
						return steptype.Reads{Fields: []string{"/note"}}
					}
					if s.Key == "lost" { // nobody can tell what it reads
						return steptype.Reads{Policy: &def.PolicyRef{EntityType: "gone", Name: "gone"}}
					}
					return steptype.Reads{}
				}
			}
		}
		return all
	}
	e := &runEnv{etEnv: newETEnvWith(t, append(extra, server.WithStepTypes(types))...), ids: map[uuid.UUID]map[string]uuid.UUID{}}
	e.addAuditor(t)
	e.addOutsideToken(t)
	body := strings.Replace(recTypeBody("case", "CASE"), `"group": {`, `"note": {"type": "string"}, "plan": {"type": "string"}, "group": {`, 1)
	for _, tok := range []string{"admin-a", "admin-b"} {
		if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", tok, "case-"+tok, body); rec.Code != http.StatusCreated {
			t.Fatalf("create case (%s) = %d: %s", tok, rec.Code, rec.Body)
		}
	}
	e.policy(t)
	r := e.newCase(t, e.a.lookalike.PrincipalID)
	e.record, e.number = r.ID, r.Number
	e.hidden = e.publish(t, "admin-a", "triage", runSteps)
	e.open = e.publish(t, "admin-a", "plain", openSteps)
	if err := e.super.QueryRow(t.Context(), "SELECT date_trunc('second', now()) - interval '1 day'").Scan(&e.at); err != nil {
		t.Fatal(err)
	}
	return e
}

func (e *runEnv) newCase(t *testing.T, requester uuid.UUID) recBody {
	t.Helper()
	return e.mustCreateRec(t, "user-a", "case", uuid.NewString(), fmt.Sprintf(`{"short_description": "Laptop won't start", "note": "x", "requester": %q}`, requester))
}

// policy lets tenant A's people read and write every case, and hides the fields
// from everyone but user-a.
func (e *runEnv) policy(t *testing.T, hidden ...string) {
	t.Helper()
	e.policyFor(t, []uuid.UUID{e.a.admin.PrincipalID, e.a.user.PrincipalID, e.a.lookalike.PrincipalID, e.tokens["auditor-a"].PrincipalID}, hidden...)
}

func (e *runEnv) policyFor(t *testing.T, people []uuid.UUID, hidden ...string) {
	t.Helper()
	e.policyOf(t, "case", people, hidden...)
}

func (e *runEnv) policyOf(t *testing.T, entity string, people []uuid.UUID, hidden ...string) {
	t.Helper()
	only := authz.Subject{Users: []uuid.UUID{e.a.user.PrincipalID}}
	masks := make([]authz.Mask, len(hidden))
	for i, f := range hidden {
		masks[i] = authz.Mask{Field: f, Read: only, Write: only}
	}
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) error {
		_, err := acltest.PublishPolicy(t.Context(), tx, entity, []authz.Rule{acltest.AllowUsers(people...)}, masks)
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func (e *runEnv) publish(t *testing.T, token, key, steps string) uuid.UUID {
	t.Helper()
	return e.publishBody(t, token, key, strings.Replace(stepsBody(steps), `"incident"`, `"case"`, 1))
}

func (e *runEnv) publishBody(t *testing.T, token, key, body string) uuid.UUID {
	t.Helper()
	id := mustPublishID(t, e.etEnv, token, key, body)
	var ids map[string]uuid.UUID
	if err := e.super.QueryRow(t.Context(), "SELECT step_ids FROM workflow_definition_versions WHERE id = $1", id).Scan(&ids); err != nil {
		t.Fatal(err)
	}
	e.ids[id] = ids
	return id
}

// logged is a row of a run's step log: the step it came from with the way out,
// "" for the first, then its steps.
type logged struct {
	from  string
	exit  workerguard.Exit
	steps []string
}

type runRow struct {
	version uuid.UUID // uuid.Nil: none was saved
	record  string    // default e.record
	step    string
	outcome string // closed with it; "none" closes without one
	failed  string
	code    string
	// starters are (version, step) pairs, topmost first; nil is none, and
	// unrecorded says that they are not known.
	starters   []starter
	unrecorded bool
	attention  bool
	retry      bool
	// of is the run this one retries (a random one if only retry is set), start
	// the step it began at and keyRun whose write key that step uses (default of).
	of     uuid.UUID
	start  string
	keyRun uuid.UUID
	walk   string // the step where the last saved walk began
	minute int    // created at e.at + minute
	log    []logged
}

type starter struct {
	version uuid.UUID
	step    string
}

func nilIf[T comparable](v T) any {
	var zero T
	if v == zero {
		return nil
	}
	return v
}

// run inserts a run of tenant A.
func (e *runEnv) run(t *testing.T, r runRow) uuid.UUID {
	t.Helper()
	id, step := uuid.New(), e.ids[r.version]
	if r.record == "" {
		r.record = e.record
	}
	started := e.at.Add(time.Duration(r.minute) * time.Minute)
	var closed, outcome any
	if r.outcome != "" {
		closed, outcome = started.Add(30*time.Minute), r.outcome
		if r.outcome == "none" {
			outcome = nil
		}
	}
	versions, steps := []uuid.UUID{}, []uuid.UUID{}
	for _, s := range r.starters {
		versions, steps = append(versions, s.version), append(steps, e.ids[s.version][s.step])
	}
	if r.unrecorded {
		versions, steps = nil, nil
	}
	var retry, keyRun, start any
	if r.retry || r.of != uuid.Nil {
		if r.of == uuid.Nil {
			r.of = uuid.New()
		}
		if r.keyRun == uuid.Nil {
			r.keyRun = r.of
		}
		retry, keyRun, start = r.of, r.keyRun, uuid.New()
		if r.start != "" {
			start = step[r.start]
		}
	}
	if _, err := e.super.Exec(t.Context(), `
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, definition_version_id, definition_id, step_id, closed_at, outcome,
    failed_step_id, failure_code, wait_until, needs_attention_at, starter_version_ids, starter_step_ids, retry_of, write_key_run_id, start_step_id, walk_step_id)
VALUES ($1, $2, $3, 'nava.interpreter', $4, $5::uuid, (SELECT definition_id FROM workflow_definition_versions WHERE id = $5::uuid), $6, $7, $8,
    $9, $10, $11, $12, $13, $14, $15, $16, $17, $18)`,
		e.a.id, id, r.record, started, nilIf(r.version), nilIf(step[r.step]), closed, outcome,
		nilIf(step[r.failed]), nilIf(r.code), started.Add(time.Hour), map[bool]any{true: started}[r.attention], versions, steps, retry, keyRun, start, nilIf(step[r.walk])); err != nil {
		t.Fatal(err)
	}
	for i, l := range r.log {
		var ids []uuid.UUID
		for _, k := range l.steps {
			ids = append(ids, step[k])
		}
		var from, exit any
		if l.from != "" {
			from, exit = step[l.from], workerguard.ExitID(l.exit)
		}
		if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, at, from_step_id, from_exit, steps)
VALUES ($1, $2, $3, $4, $5, $6, $7)`, e.a.id, id, ids[0], started.Add(time.Duration(i)*time.Minute), from, exit, ids); err != nil {
			t.Fatal(err)
		}
	}
	return id
}

type runItem struct {
	ID       uuid.UUID `json:"id"`
	Workflow struct {
		Key  string  `json:"key"`
		Name *string `json:"name"`
	} `json:"workflow"`
	State  string `json:"state"`
	Result *struct {
		Key   string  `json:"key"`
		Label *string `json:"label"`
	} `json:"result"`
	CanOpen   bool       `json:"can_open"`
	RetryOf   *uuid.UUID `json:"retry_of"`
	StartedAt *time.Time `json:"started_at"`
}

// runLink is retry_of and retried_by on a run's page.
type runLink struct {
	ID        uuid.UUID  `json:"id"`
	StartedAt *time.Time `json:"started_at"`
}

type runPage struct {
	runItem
	EndedAt *time.Time `json:"ended_at"`
	OnHold  bool       `json:"on_hold"`
	CanStop bool       `json:"can_stop"`
	Record  struct {
		Entity, ID, Number string
		Title              *string
	} `json:"record"`
	StartedBy string `json:"started_by"`
	Steps     []struct {
		Key          string     `json:"key"`
		Status       string     `json:"status"`
		At           time.Time  `json:"at"`
		Exit         *string    `json:"exit"`
		WaitingUntil *time.Time `json:"waiting_until"`
		AIRunID      *uuid.UUID `json:"ai_run_id"`
	} `json:"steps"`
	Missing bool `json:"earlier_steps_missing"`
	Hidden  bool `json:"further_steps_hidden"`
	Failure *struct {
		Code  string `json:"code"`
		Step  string `json:"step"`
		Exact bool   `json:"exact"`
	} `json:"failure"`
	Retry *struct {
		Allowed bool    `json:"allowed"`
		Reason  *string `json:"reason"`
	} `json:"retry"`
	RetryOf   *runLink `json:"retry_of"`
	RetriedBy *runLink `json:"retried_by"`
}

// retry says what the page's retry has: "null", "yes", "no", or "no <reason>".
func (p runPage) retry() string {
	switch {
	case p.Retry == nil:
		return "null"
	case p.Retry.Reason != nil:
		return map[bool]string{true: "yes ", false: "no "}[p.Retry.Allowed] + *p.Retry.Reason
	case p.Retry.Allowed:
		return "yes"
	}
	return "no"
}

func (p runPage) steps() string {
	var out []string
	for _, s := range p.Steps {
		exit := "-"
		if s.Exit != nil {
			exit = *s.Exit
		}
		out = append(out, s.Key+" "+s.Status+" "+exit)
	}
	return strings.Join(out, ", ")
}

func (e *runEnv) runsPath() string { return "/api/v1/records/case/" + e.record + "/runs" }

func (e *runEnv) list(t *testing.T, token, query string) (items []runItem, next string) {
	t.Helper()
	rec := e.do(t, http.MethodGet, e.runsPath()+query, token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("list (%s) = %d: %s", token, rec.Code, rec.Body)
	}
	var page struct {
		Items []runItem `json:"items"`
		Next  string    `json:"next_cursor"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil || page.Items == nil {
		t.Fatalf("list: %v: %s", err, rec.Body)
	}
	return page.Items, page.Next
}

func (e *runEnv) get(t *testing.T, token string, id uuid.UUID) runPage {
	t.Helper()
	rec := e.do(t, http.MethodGet, runPath+id.String(), token, "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("get (%s) = %d: %s", token, rec.Code, rec.Body)
	}
	var p runPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// same404 fails unless every answer is the same 404, byte for byte except the
// request id.
func same404(t *testing.T, answers map[string]*httptest.ResponseRecorder) {
	t.Helper()
	id := regexp.MustCompile(`urn:nava:request:[0-9a-zA-Z-]+`)
	first := ""
	for name, rec := range answers {
		wantProblem(t, rec, http.StatusNotFound, problem.NotFound)
		h := rec.Header().Clone()
		h.Del("X-Request-Id")
		got := id.ReplaceAllString(fmt.Sprint(h, rec.Body), "")
		if first == "" {
			first = got
		} else if got != first {
			t.Errorf("%s: another 404 than the rest:\n%s\n%s", name, got, first)
		}
	}
}

// covers: listRecordRuns 200
func TestRecordRunsStates(t *testing.T) {
	e := newRunEnv(t)
	for i, r := range []runRow{
		{version: e.open, step: "z", outcome: "completed"},
		{version: e.open, step: "b", outcome: "failed", failed: "b", code: "validation"},
		{version: e.open, step: "a", outcome: "stopped"},
		{version: e.open, step: "a", outcome: "none"},
		{version: e.open, step: "a", attention: true},
		{version: e.open},
		{version: e.open, step: "a"},
		{version: e.open, step: "b"},
		{version: e.hidden, step: "wait"},
		{version: e.hidden, step: "yes", outcome: "completed"},
		{}, // no version was ever saved: hidden
		{version: e.open, step: "a", unrecorded: true}, // from before this release: hidden
	} {
		r.minute = -i
		e.run(t, r)
	}
	say := func(token string) string {
		items, next := e.list(t, token, "")
		if next != "" {
			t.Errorf("%s: a cursor on the only page", token)
		}
		var out []string
		for _, i := range items {
			s := i.Workflow.Key + " " + i.State
			if i.Result != nil {
				s += " " + i.Result.Key
			}
			if !i.CanOpen {
				s += " closed"
			}
			out = append(out, s)
		}
		return strings.Join(out, "\n")
	}
	for token, want := range map[string]string{
		"admin-a": "plain finished approved\nplain failed\nplain stopped\nplain ended\nplain needs_attention\nplain unknown\nplain waiting\nplain running\n" +
			"triage waiting\ntriage finished approved",
		"user-a": "plain finished approved closed\nplain failed closed\nplain stopped closed\nplain ended closed\nplain unknown closed\nplain unknown closed\n" +
			"plain waiting closed\nplain running closed\ntriage waiting closed\ntriage finished approved closed",
	} {
		if got := say(token); got != want {
			t.Errorf("%s:\n%s\nwant\n%s", token, got, want)
		}
	}
	if a, b := say("auditor-a"), say("admin-a"); a != b {
		t.Errorf("an auditor's list:\n%s\nan admin's:\n%s", a, b)
	}
	// With note hidden, the wait shows as running, and the result as none.
	e.policy(t, "note")
	if got := say("admin-a"); !strings.HasSuffix(got, "triage running\ntriage finished") {
		t.Errorf("with a hidden choice:\n%s", got)
	}
	if got := say("user-a"); !strings.HasSuffix(got, "triage waiting closed\ntriage finished approved closed") {
		t.Errorf("user-a, who sees note:\n%s", got)
	}
}

// covers: listRecordRuns 400 401 403 404
func TestRecordRunsWhoGetsWhat(t *testing.T) {
	e := newRunEnv(t)
	run := e.run(t, runRow{version: e.open, step: "a"})
	get := func(token, path string) *httptest.ResponseRecorder {
		return e.do(t, http.MethodGet, path, token, "", "")
	}
	wantProblem(t, get("lookalike-a", e.runsPath()), http.StatusForbidden, problem.Forbidden)
	wantProblem(t, get("outside-a", e.runsPath()), http.StatusForbidden, problem.ExternalNotAllowed)
	wantProblem(t, get("", e.runsPath()), http.StatusUnauthorized, problem.InvalidToken)
	// A tenant admin or an auditor who raised the record does get the list.
	for _, token := range []string{"admin-a", "auditor-a"} {
		mine := e.newCase(t, e.tokens[token].PrincipalID)
		e.run(t, runRow{version: e.open, step: "a", record: mine.ID})
		rec := get(token, "/api/v1/records/case/"+mine.ID+"/runs")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"state":"waiting"`) {
			t.Errorf("%s, who raised it = %d: %s", token, rec.Code, rec.Body)
		}
	}
	answers := map[string]*httptest.ResponseRecorder{
		"unknown record":        get("admin-a", "/api/v1/records/case/"+uuid.NewString()+"/runs"),
		"not an id":             get("admin-a", "/api/v1/records/case/nope/runs"),
		"unknown type":          get("admin-a", "/api/v1/records/ghost/"+e.record+"/runs"),
		"another tenant's":      get("admin-b", e.runsPath()),
		"a run is not a record": get("admin-a", "/api/v1/records/case/"+run.String()+"/runs"),
	}
	e.policyFor(t, []uuid.UUID{e.a.user.PrincipalID})
	answers["unreadable, an admin"] = get("admin-a", e.runsPath())
	answers["unreadable, its requester"] = get("lookalike-a", e.runsPath())
	same404(t, answers)
}

// A page is full whatever is hidden, and a cursor means that a run follows that
// the reader may see.
// covers: listRecordRuns 200 400
func TestRecordRunsPaging(t *testing.T) {
	e := newRunEnv(t)
	var want []uuid.UUID
	for i := range 3 {
		want = append(want, e.run(t, runRow{version: e.open, step: "a", minute: -10 * i}))
		// More hidden runs than one read takes, between and after the visible ones.
		if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at)
SELECT $1, gen_random_uuid(), $2, 'nava.interpreter', $3 FROM generate_series(1, 130)`, e.a.id, e.record, e.at.Add(time.Duration(-10*i-5)*time.Minute)); err != nil {
			t.Fatal(err)
		}
	}
	// Another kind of workflow on the record is not listed.
	if _, err := e.super.Exec(t.Context(), `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, gen_random_uuid(), $2, 'nava.agent')`,
		e.a.id, e.record); err != nil {
		t.Fatal(err)
	}
	ids := func(items []runItem) (out []uuid.UUID) {
		for _, i := range items {
			out = append(out, i.ID)
		}
		return out
	}
	page, next := e.list(t, "admin-a", "?limit=2")
	if !slices.Equal(ids(page), want[:2]) || next == "" {
		t.Fatalf("page 1 = %v, cursor %q, want %v and a cursor", ids(page), next, want[:2])
	}
	last, end := e.list(t, "admin-a", "?limit=2&cursor="+url.QueryEscape(next))
	if !slices.Equal(ids(last), want[2:]) || end != "" {
		t.Errorf("page 2 = %v, cursor %q, want %v and none", ids(last), end, want[2:])
	}
	if all, end := e.list(t, "admin-a", "?limit=3"); len(all) != 3 || end != "" {
		t.Errorf("a full last page: %d runs, cursor %q: only hidden runs follow", len(all), end)
	}
	// Runs of one moment are neither skipped nor repeated.
	same := map[uuid.UUID]bool{}
	for range 5 {
		same[e.run(t, runRow{version: e.open, step: "a", minute: 5})] = true
	}
	next = ""
	for range 5 {
		query := "?limit=1"
		if next != "" {
			query += "&cursor=" + url.QueryEscape(next)
		}
		page, cursor := e.list(t, "admin-a", query)
		if len(page) != 1 || !same[page[0].ID] {
			t.Fatalf("page = %v, want one of the runs left, %v", ids(page), same)
		}
		delete(same, page[0].ID)
		next = cursor
	}

	other := e.newCase(t, e.a.user.PrincipalID)
	for name, path := range map[string]string{
		"not a cursor":      e.runsPath() + "?cursor=x",
		"another record's":  "/api/v1/records/case/" + other.ID + "/runs?cursor=" + url.QueryEscape(next),
		"another caller's":  "",
		"limit over 100":    e.runsPath() + "?limit=101",
		"limit less than 1": e.runsPath() + "?limit=0",
	} {
		token := "admin-a"
		if path == "" {
			token, path = "auditor-a", e.runsPath()+"?cursor="+url.QueryEscape(next)
		}
		if rec := e.do(t, http.MethodGet, path, token, "", ""); rec.Code != http.StatusBadRequest {
			t.Errorf("%s = %d, want 400: %s", name, rec.Code, rec.Body)
		}
	}
}

// covers: getWorkflowRun 200
func TestWorkflowRunPage(t *testing.T) {
	e := newRunEnv(t)
	first := logged{steps: []string{"a", "save"}}
	id := e.run(t, runRow{version: e.hidden, step: "wait", log: []logged{first, {"save", workerguard.ExitNext, []string{"wait"}}}})
	e.publish(t, "admin-a", "triage", openSteps) // the run stays on version 1
	ts := func(minute int) string {
		return e.at.Add(time.Duration(minute) * time.Minute).UTC().Format(time.RFC3339)
	}
	want := fmt.Sprintf(`{"id": %q, "workflow": {"key": "triage", "name": null, "version": 1, "current_version": 2},
"record": {"entity": "case", "id": %q, "number": %q, "title": "Laptop won't start"},
"state": "waiting", "result": null, "started_at": %q, "ended_at": null, "started_by": "record.created", "on_hold": false, "can_stop": true,
"steps": [
 {"key": "a", "label": null, "type": "condition", "status": "done", "at": %[4]q, "exit": "then", "exit_label": "If yes", "waiting_until": null, "ai_run_id": null},
 {"key": "save", "label": null, "type": "update_record", "status": "done", "at": %[4]q, "exit": "next", "exit_label": "Next", "waiting_until": null, "ai_run_id": null},
 {"key": "wait", "label": null, "type": "timer", "status": "current", "at": %[5]q, "exit": null, "exit_label": null, "waiting_until": %[6]q, "ai_run_id": null}],
"earlier_steps_missing": false, "further_steps_hidden": false, "failure": null,
"retry": null, "retry_of": null, "retried_by": null}`, id, e.record, e.number, ts(0), ts(1), ts(60))
	jsonIs := func(name, got, want string) {
		t.Helper()
		var g, w any
		if err := json.Unmarshal([]byte(got), &g); err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal([]byte(want), &w); err != nil {
			t.Fatal(err)
		}
		a, _ := json.Marshal(g)
		b, _ := json.Marshal(w)
		if string(a) != string(b) {
			t.Errorf("%s:\n%s\nwant\n%s", name, a, b)
		}
	}
	jsonIs("an admin", e.do(t, http.MethodGet, runPath+id.String(), "admin-a", "", "").Body.String(), want)
	// An auditor sees the same and can't stop it.
	jsonIs("an auditor", e.do(t, http.MethodGet, runPath+id.String(), "auditor-a", "", "").Body.String(),
		strings.Replace(want, `"can_stop": true`, `"can_stop": false`, 1))

	// While the organisation is suspended the run is on hold, and it is still open.
	execTenant(t, e.super, "update", e.a.id, "UPDATE tenants SET state = 'suspended' WHERE id = $1", e.a.id)
	if p := e.get(t, "admin-a", id); !p.OnHold || !p.CanStop || p.State != "waiting" {
		t.Errorf("suspended: %+v", p)
	}
	execTenant(t, e.super, "update", e.a.id, "UPDATE tenants SET state = 'active' WHERE id = $1", e.a.id)

	for name, c := range map[string]struct {
		run     runRow
		steps   string
		missing bool
		failure string
	}{
		"began before the log": {run: runRow{version: e.hidden, step: "wait", log: []logged{{"save", workerguard.ExitNext, []string{"wait"}}}},
			steps: "wait current -", missing: true},
		"a saved step, no log": {run: runRow{version: e.hidden, step: "wait"}, missing: true},
		"neither":              {run: runRow{version: e.hidden}},
		"a retry":              {run: runRow{version: e.hidden, step: "wait", retry: true, log: []logged{{steps: []string{"wait"}}}}, steps: "wait current -"},
		"stopped":              {run: runRow{version: e.hidden, step: "save", outcome: "stopped", log: []logged{first}}, steps: "a done then, save stopped -"},
		"failed at a step": {run: runRow{version: e.hidden, step: "save", outcome: "failed", failed: "save", code: "forbidden", log: []logged{first}},
			steps: "a done then, save failed -", failure: "save forbidden true"},
		"failed without a log row": {run: runRow{version: e.hidden, step: "save", outcome: "failed", failed: "wait", code: "step_invalid", log: []logged{first}},
			steps: "a done then, save done -, wait failed -", failure: "wait step_invalid false"},
		"failed, no step stored": {run: runRow{version: e.hidden, outcome: "failed"}, steps: "a failed -", failure: "a other false"},
	} {
		p := e.get(t, "admin-a", e.run(t, c.run))
		failure := ""
		if p.Failure != nil {
			failure = fmt.Sprintf("%s %s %v", p.Failure.Step, p.Failure.Code, p.Failure.Exact)
		}
		if p.steps() != c.steps || p.Missing != c.missing || failure != c.failure || p.Hidden {
			t.Errorf("%s: steps %q, missing %v, failure %q, hidden %v; want %q, %v, %q", name, p.steps(), p.Missing, failure, p.Hidden, c.steps, c.missing, c.failure)
		}
	}
	started := e.get(t, "admin-a", e.run(t, runRow{version: e.open, step: "a", starters: []starter{{e.open, "b"}}}))
	if started.StartedBy != "workflow" {
		t.Errorf("started by %q, want workflow", started.StartedBy)
	}
	// A hidden title is null.
	e.policy(t, "short_description")
	if p := e.get(t, "admin-a", id); p.Record.Title != nil || p.Record.Number != e.number {
		t.Errorf("a hidden title: %+v", p.Record)
	}
}

// covers: getWorkflowRun 401 403 404
func TestWorkflowRunNotFoundIsOneAnswer(t *testing.T) {
	e := newRunEnv(t)
	id := e.run(t, runRow{version: e.open, step: "a"})
	get := func(token, id string) *httptest.ResponseRecorder {
		return e.do(t, http.MethodGet, runPath+id, token, "", "")
	}
	wantProblem(t, get("outside-a", id.String()), http.StatusForbidden, problem.ExternalNotAllowed)
	wantProblem(t, get("", id.String()), http.StatusUnauthorized, problem.InvalidToken)
	answers := map[string]*httptest.ResponseRecorder{
		"staff":                     get("user-a", id.String()),
		"staff, an unknown run":     get("user-a", uuid.NewString()),
		"the person who raised it":  get("lookalike-a", id.String()),
		"unknown":                   get("admin-a", uuid.NewString()),
		"not an id":                 get("admin-a", "nope"),
		"another tenant's":          get("admin-b", id.String()),
		"hidden: no version":        get("admin-a", e.run(t, runRow{}).String()),
		"hidden: starters unknown":  get("auditor-a", e.run(t, runRow{version: e.open, step: "a", unrecorded: true}).String()),
		"hidden: a foreign starter": get("admin-a", e.run(t, runRow{version: e.open, step: "a", starters: []starter{{uuid.New(), "a"}}}).String()),
	}
	e.policyFor(t, []uuid.UUID{e.a.user.PrincipalID})
	answers["unreadable record"] = get("admin-a", id.String())
	same404(t, answers)
}

// CI-8, "Hidden choices" (ADR-012-A3 D8-a): a run started from a step that is
// hidden, or is itself a hidden choice, does not exist for the reader.
// covers: getWorkflowRun 404
// covers: stopWorkflowRun 404
func TestARunStartedAtAHiddenChoiceIsHidden(t *testing.T) {
	e := newRunEnv(t)
	oneWay := e.publish(t, "admin-a", "peeks", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "peek"},
		{"key": "peek", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	e.policy(t, "note")
	hidden := map[string]uuid.UUID{
		"a step with two ways out":       e.run(t, runRow{version: e.open, step: "a", starters: []starter{{e.hidden, "a"}}}),
		"a step with one way out":        e.run(t, runRow{version: e.open, step: "a", starters: []starter{{oneWay, "peek"}}}),
		"a step behind a hidden choice":  e.run(t, runRow{version: e.open, step: "a", starters: []starter{{e.hidden, "wait"}}}),
		"one level further up, two ways": e.run(t, runRow{version: e.open, step: "a", starters: []starter{{e.hidden, "a"}, {e.open, "b"}}}),
		"one level further up, one way":  e.run(t, runRow{version: e.open, step: "a", starters: []starter{{oneWay, "peek"}, {e.open, "b"}}}),
	}
	// Control: the starter's step reads nothing.
	shown := e.run(t, runRow{version: e.open, step: "a", starters: []starter{{oneWay, "a"}, {e.open, "b"}}})

	unknown := uuid.New()
	for _, token := range []string{"admin-a", "auditor-a"} {
		items, _ := e.list(t, token, "")
		if len(items) != 1 || items[0].ID != shown {
			t.Errorf("%s: the list has %d runs, want only the one shown", token, len(items))
		}
	}
	if items, _ := e.list(t, "user-a", ""); len(items) != 6 {
		t.Errorf("user-a, who sees note: %d runs, want 6", len(items))
	}
	e.get(t, "admin-a", shown)
	gets := map[string]*httptest.ResponseRecorder{"unknown": e.do(t, http.MethodGet, runPath+unknown.String(), "admin-a", "", "")}
	stops := map[string]*httptest.ResponseRecorder{"unknown": e.stop(t, "admin-a", unknown, uuid.NewString())}
	for name, id := range hidden {
		gets[name] = e.do(t, http.MethodGet, runPath+id.String(), "admin-a", "", "")
		stops[name] = e.stop(t, "admin-a", id, uuid.NewString())
		if e.closedRuns(t, id) != 0 {
			t.Errorf("%s: the stop closed it", name)
		}
	}
	same404(t, gets)
	same404(t, stops)
}

// D8-b: the page is the same while a run is at a hidden choice and after it
// left, and doesn't say why a run failed there.
// covers: getWorkflowRun 200
func TestWorkflowRunAtAHiddenChoice(t *testing.T) {
	e := newRunEnv(t)
	version := e.publish(t, "admin-a", "peeks", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "peek"},
		{"key": "peek", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end", "result": "approved"}`)
	at := []logged{{steps: []string{"a"}}, {"a", workerguard.ExitNext, []string{"peek"}}}
	past := append(slices.Clone(at), logged{"peek", workerguard.ExitNext, []string{"z"}})
	page := func(r runRow) string {
		t.Helper()
		r.version = version
		id := e.run(t, r)
		p := e.do(t, http.MethodGet, runPath+id.String(), "admin-a", "", "")
		if p.Code != http.StatusOK {
			t.Fatalf("get = %d: %s", p.Code, p.Body)
		}
		return strings.ReplaceAll(p.Body.String(), id.String(), "")
	}
	pairs := map[string][2]runRow{
		"open":     {{step: "peek", log: at}, {step: "z", log: past}},
		"stopped":  {{step: "peek", outcome: "stopped", log: at}, {step: "z", outcome: "stopped", log: past}},
		"failed":   {{step: "peek", outcome: "failed", failed: "peek", code: "forbidden", log: at}, {step: "z", outcome: "failed", failed: "z", code: "timeout", log: past}},
		"finished": {{step: "z", outcome: "completed", log: past}, {step: "z", outcome: "completed", log: past}},
	}
	for name, p := range pairs {
		if name != "finished" && page(p[0]) == page(p[1]) {
			t.Errorf("%s: control: with nothing hidden the two pages must differ", name)
		}
	}
	e.policy(t, "note")
	for name, p := range pairs {
		there, gone := page(p[0]), page(p[1])
		if there != gone {
			t.Errorf("%s:\nat the choice %s\npast it       %s", name, there, gone)
		}
		for _, no := range []string{"forbidden", "timeout", `"approved"`, `"key":"z"`} {
			if strings.Contains(there+gone, no) {
				t.Errorf("%s: the page has %s: %s", name, no, gone)
			}
		}
		// A failed run is cut before the walk to the choice (TICK-1963).
		if !strings.Contains(gone, `"further_steps_hidden":true`) || strings.Contains(gone, `"key":"peek"`) == (name == "failed") || !strings.Contains(gone, `"ended_at":null`) {
			t.Errorf("%s: %s", name, gone)
		}
	}

	// A condition is decided before anything is saved: a run that failed there
	// has no log row for it, one that got past has.
	e.policy(t)
	version = e.publish(t, "admin-a", "decides", `{"key": "a", "type": "timer", "duration": "PT1H", "next": "pick"},
		{"key": "pick", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "late", "else": "z"},
		{"key": "late", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	before := []logged{{steps: []string{"a"}}}
	after := append(slices.Clone(before), logged{"a", workerguard.ExitNext, []string{"pick", "late"}})
	fails := map[string]runRow{
		"deciding it":             {step: "a", outcome: "failed", failed: "pick", code: "step_invalid", log: before},
		"after it":                {step: "late", outcome: "failed", failed: "late", code: "timeout", log: after},
		"hourly check, before it": {step: "a", outcome: "failed", log: before},
		"hourly check, after it":  {step: "late", outcome: "failed", log: after},
		"loop stop, after it":     {step: "late", outcome: "failed", failed: "late", code: "loop_limit", log: after},
	}
	if page(fails["deciding it"]) == page(fails["after it"]) {
		t.Error("control: with nothing hidden the two failed pages must differ")
	}
	e.policy(t, "note")
	pages := map[string]string{}
	for name, r := range fails {
		pages[name] = page(r)
	}
	// Two of them can't be retried: a run closed by the hourly check, whichever
	// side of the choice it was on, and a loop stop. The page doesn't say which it
	// was, so both get one page. That a retry is refused stays a hint: if only one
	// way out can end in a loop stop, it may tell the way (ADR-024 R5, E4-8).
	want := pages["deciding it"]
	refused := strings.Replace(want, `"retry":{"allowed":true,"reason":null}`, `"retry":{"allowed":false,"reason":null}`, 1)
	if refused == want {
		t.Errorf("deciding it: the run can't be retried: %s", want)
	}
	for name, got := range pages {
		w := want
		if strings.HasPrefix(name, "hourly check") || strings.HasPrefix(name, "loop stop") {
			w = refused
		}
		if got != w {
			t.Errorf("failed %s:\n%s\nwant\n%s", name, got, w)
		}
	}
	if !strings.Contains(want, `"failure":null`) || !strings.Contains(want, `"further_steps_hidden":true`) ||
		!strings.Contains(want, `"key":"a"`) || strings.Contains(want, `"key":"pick"`) {
		t.Errorf("failed at a hidden condition: %s", want)
	}

	// A mask of a field the type doesn't have, as after the field was removed:
	// still a hidden choice.
	e.policy(t)
	gone := e.publish(t, "admin-a", "reads_gone", strings.ReplaceAll(runSteps, "/note", "/gone"))
	id := e.run(t, runRow{version: gone, step: "yes", outcome: "completed", log: []logged{{steps: []string{"a", "save"}}}})
	if p := e.get(t, "admin-a", id); p.Hidden || p.Result == nil {
		t.Errorf("control: without a mask of the field: %s, hidden %v", p.steps(), p.Hidden)
	}
	e.policy(t, "gone")
	if p := e.get(t, "admin-a", id); !p.Hidden || p.steps() != "a done -" || p.Result != nil {
		t.Errorf("a mask that outlived its field: %s, hidden %v, result %v", p.steps(), p.Hidden, p.Result)
	}
}

// AR-TICK-1881-01: a refused change shows only the way out, or the code
// validation, whatever refused it. The run keeps no cause: which errors take
// on_rejected and which end as validation is recordports' TestRefusedChange.
// covers: getWorkflowRun 200
func TestWorkflowRunRefusedChange(t *testing.T) {
	e := newRunEnv(t)
	plain := e.publish(t, "admin-a", "strict", `{"key": "a", "type": "update_record", "set": {"plan": "p"}, "next": "z"}, {"key": "z", "type": "end"}`)
	page := func(r runRow) string {
		id := e.run(t, r)
		return strings.ReplaceAll(e.do(t, http.MethodGet, runPath+id.String(), "admin-a", "", "").Body.String(), id.String(), "")
	}
	taken := runRow{version: e.hidden, step: "no", outcome: "completed",
		log: []logged{{steps: []string{"a", "save"}}, {"save", workerguard.ExitOnRejected, []string{"no"}}}}
	fails := runRow{version: plain, step: "a", outcome: "failed", failed: "a", code: "validation", log: []logged{{steps: []string{"a"}}}}
	for name, r := range map[string]runRow{"with on_rejected": taken, "without": fails} {
		// Two runs that recordports ended for a unique value and for another
		// validation error: their rows are the same but for ids and times.
		if a, b := page(r), page(r); a != b {
			t.Errorf("%s: %s\n%s", name, a, b)
		}
	}
	if p := page(taken); !strings.Contains(p, `"exit":"on_rejected"`) || strings.Contains(p, "plan") || strings.Contains(p, "validation") {
		t.Errorf("with on_rejected: %s", p)
	}
	if p := page(fails); !strings.Contains(p, `"failure":{"code":"validation","exact":true,"step":"a"}`) || strings.Contains(p, "plan") || strings.Contains(p, "unique") {
		t.Errorf("without on_rejected: %s", p)
	}
	// To a reader from whom any field is hidden, on_rejected is a hidden choice.
	e.policy(t, "assignee")
	if p := page(taken); strings.Contains(p, "on_rejected") || !strings.Contains(p, `"further_steps_hidden":true`) {
		t.Errorf("a reader who doesn't see every field: %s", p)
	}
}
