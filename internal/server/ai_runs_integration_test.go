//go:build integration

// TICK-1357 (S39 P13-19, ADR-012-A3 P11): what an AI agent said and did,
// against a real PostgreSQL, through the real handler. The rows are inserted as
// the engine will write them (TICK-1354).

package server_test

import (
	"bytes"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

const aiRuns = "/api/v1/ai/runs"

// aiStepJSON is an AI step that goes on to next, whatever happens.
func aiStepJSON(key, next string) string {
	return fmt.Sprintf(`{"key": %q, "type": "agent", "agent": {"key": "triage", "version": 3}, "autonomy": "apply", "apply": {"actions": ["set_plan"]},
		"approval_timeout": "P5D", "next": %q, "on_rejected": %q, "on_timeout": %q, "on_error": %q}`, key, next, next, next, next)
}

type aiRunEnv struct {
	*runEnv
	// ai is a version whose AI step comes first, late one whose AI step comes
	// after a choice that reads note.
	ai, late uuid.UUID
	// own and standard are tenant A's models: its own and one of the installation.
	own, standard uuid.UUID
}

// newAIRunEnv: "full-a" is a tenant admin with user-a's masks, so none, and
// admin-a one from whom e.policy can hide a field.
func newAIRunEnv(t *testing.T) *aiRunEnv {
	t.Helper()
	e := &aiRunEnv{runEnv: newRunEnv(t, server.WithAI(aiInstallationOf(t, aiConfig))), own: uuid.New(), standard: uuid.New()}
	full := e.a.user
	full.Groups = []uuid.UUID{e.a.adminGroup}
	e.tokens["full-a"] = full
	e.ai = e.publish(t, "admin-a", "assisted", aiStepJSON("a", "after")+`,
		{"key": "after", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end", "result": "approved"}`)
	e.late = e.publish(t, "admin-a", "late", `{"key": "a", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "think", "else": "z"}, `+
		aiStepJSON("think", "z")+`, {"key": "z", "type": "end"}`)
	e.noTriggers(t, func() {
		for _, tn := range []etTenant{e.a, e.b} {
			e.superExec(t, `INSERT INTO agent_version (tenant_id, agent_key, version, id, source, spec) VALUES ($1, 'triage', 3, $2, 'tenant', '{}')`, tn.id, uuid.New())
		}
		const model = `INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, installation_model, created_by)
			VALUES ($1, $2, 2, $3, 'ai.openai_compatible', $4, $5, $6, $7)`
		e.superExec(t, model, e.a.id, e.own, "triage", "https://models.example.test/v1", "gpt-x", nil, e.a.admin.PrincipalID)
		e.superExec(t, model, e.a.id, e.standard, "other", nil, nil, "standard", e.a.admin.PrincipalID)
	})
	return e
}

// aiRow is an AI run. Its zero values are a waiting run of tenant A at step a of
// e.ai, on e.record, with its own model and an unknown cost, which no workflow
// started.
type aiRow struct {
	workflow   uuid.UUID // the workflow run; default a new id
	version    uuid.UUID
	step       string
	record     string
	temporalID string
	model      uuid.UUID
	status     string
	exit       string
	applied    int
	cost       *int64
	starters   []starter
	minute     int
	retry      bool
	// noVersion, unrecorded and noRetry: that copy is empty.
	noVersion, unrecorded, noRetry bool
}

func (e *aiRunEnv) aiRun(t *testing.T, r aiRow) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if r.workflow == uuid.Nil {
		r.workflow = uuid.New()
	}
	if r.version == uuid.Nil {
		r.version = e.ai
	}
	if r.step == "" {
		r.step = "a"
	}
	if r.record == "" {
		r.record = e.record
	}
	if r.temporalID == "" {
		r.temporalID = workerguard.WorkflowID(e.a.id, outbox.InterpreterKind, r.workflow)
	}
	if r.model == uuid.Nil {
		r.model = e.own
	}
	if r.status == "" {
		r.status = "waiting"
	}
	created := e.at.Add(time.Duration(r.minute) * time.Minute)
	var closed, applied any
	if slices.Contains([]string{"succeeded", "failed", "cancelled"}, r.status) {
		closed = created.Add(time.Minute)
	}
	if r.exit != "" {
		applied = r.applied
	}
	versions, steps := []uuid.UUID{}, []uuid.UUID{}
	for _, s := range r.starters {
		versions, steps = append(versions, s.version), append(steps, e.ids[s.version][s.step])
	}
	if r.unrecorded {
		versions, steps = nil, nil
	}
	version, step := any(r.version), e.ids[r.version][r.step]
	if step == uuid.Nil {
		step = uuid.New() // a step the version doesn't have
	}
	if r.noVersion {
		version = nil
	}
	retry := any(r.retry)
	if r.noRetry {
		retry = nil
	}
	e.superExec(t, `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version, model_config_id,
			model_config_version, status, autonomy, exit, applied_count, usage, cost_micros, definition_version_id, starter_version_ids, starter_step_ids, created_at, closed_at, is_retry)
		VALUES ($1, $2, $3, $4, $5, $6, 'triage', 3, $7, 2, $8, 'apply', $9, $10, '{"note": "ENGINE-COUNTERS"}', $11, $12, $13, $14, $15, $16, $17)`,
		e.a.id, id, "wf:"+id.String(), r.temporalID, step, r.record, r.model, r.status, nilIf(r.exit), applied, r.cost, version, versions, steps, created, closed, retry)
	return id
}

type aiTurnRow struct {
	role    string
	content string
	cost    *int64
}

// turns writes the run's turns and its chain as the agent does.
func (e *aiRunEnv) turns(t *testing.T, run uuid.UUID, turns ...aiTurnRow) (head string) {
	t.Helper()
	key, err := secret.NewValue(bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	var prev agent.Hash
	for i, turn := range turns {
		content, err := agent.ContentHash(key, i, []byte(turn.content))
		if err != nil {
			t.Fatal(err)
		}
		row := agent.TurnRow{Tenant: e.a.id, Run: run, No: i, Role: turn.role, ContentHash: content, TokensIn: int64(100 + i), TokensOut: 10, LatencyMS: 1500,
			CostMicros: turn.cost, Reported: true, CreatedAt: e.at.Add(time.Duration(i)*time.Second + 5*time.Microsecond)}
		hash, err := row.Hash(prev)
		if err != nil {
			t.Fatal(err)
		}
		e.superExec(t, `INSERT INTO agent_turn (tenant_id, run_id, turn_no, role, content, content_hash, prev_hash, hash, tokens_in, tokens_out, latency_ms, cost_micros, reported, created_at)
			VALUES ($1, $2, $3, $4, $5::text::jsonb, $6, $7, $8, $9, $10, $11, $12, $13, $14)`, row.Tenant, row.Run, row.No, row.Role, turn.content,
			content[:], prev[:], hash[:], row.TokensIn, row.TokensOut, row.LatencyMS, row.CostMicros, row.Reported, row.CreatedAt)
		prev = hash
	}
	e.superExec(t, "UPDATE agent_run SET chain_head = $2 WHERE id = $1", run, prev[:])
	return hex.EncodeToString(prev[:])
}

// aiContent is a turn's content with a marker in everything nobody gets.
const aiContent = `{"messages": [{"role": "system", "text": "Be brief."}, {"role": "user", "text": "Laptop <b>"}],
	"reply": {"role": "assistant", "tool_calls": [{"id": "c1", "name": "set_plan", "arguments": {"plan": "p", "n": 1.50}, "provider_data": {"sig": "NEVER-PROVIDER"}}]},
	"finish": "tool_calls", "model_source": {"hash": "NEVER-HASH", "entered_by": "NEVER-WHO", "response_model": "NEVER-MODEL", "system_fingerprint": "NEVER-PRINT"},
	"added_later": "NEVER-LATER"}`

func (e *aiRunEnv) action(t *testing.T, run uuid.UUID, callNo int, kind, status string) {
	t.Helper()
	e.superExec(t, `INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, gate, status, idempotency_key, created_at)
		VALUES ($1, $2, $3, $4, '{"x": "NEVER-TARGET"}', 'needs_approval', 'person', $5, $6, $7)`, e.a.id, run, callNo, kind, status, fmt.Sprintf("NEVER-KEY:%s:%d", run, callNo), e.at)
}

func (e *aiRunEnv) suggestion(t *testing.T, run uuid.UUID, callNo int, status string, by any) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var at any
	if by != nil {
		at = e.at.Add(time.Hour)
	}
	e.superExec(t, `INSERT INTO ai_suggestion (tenant_id, id, run_id, call_no, payload, status, decided_by, decided_at, expires_at)
		VALUES ($1, $2, $3, $4, '{"reason": "NEVER-PAYLOAD"}', $5, $6, $7, $8)`, e.a.id, id, run, callNo, status, by, at, e.at.Add(5*24*time.Hour))
	return id
}

func (e *aiRunEnv) getAI(t *testing.T, token, id string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodGet, aiRuns+"/"+id, token, "", "")
}

func (e *aiRunEnv) listAI(t *testing.T, token, query string) *httptest.ResponseRecorder {
	t.Helper()
	return e.do(t, http.MethodGet, aiRuns+query, token, "", "")
}

// wantJSON wants a 200 with exactly this JSON, and NEVER nowhere in it.
func wantJSON(t *testing.T, what string, w *httptest.ResponseRecorder, want string) {
	t.Helper()
	var g, x any
	if err := json.Unmarshal([]byte(want), &x); err != nil {
		t.Fatalf("%s: %v in %s", what, err, want)
	}
	if err := json.Unmarshal(w.Body.Bytes(), &g); err != nil || w.Code != http.StatusOK || !reflect.DeepEqual(g, x) {
		t.Errorf("%s = %d\n%s\nwant 200\n%s", what, w.Code, w.Body, want)
	}
	if strings.Contains(w.Body.String(), "NEVER") || strings.Contains(w.Body.String(), "SECRETMARK") || strings.Contains(w.Body.String(), "ENGINE") {
		t.Errorf("%s has something nobody gets: %s", what, w.Body)
	}
}

type aiRunAnswer struct {
	ID         uuid.UUID `json:"id"`
	WorkflowID uuid.UUID `json:"workflow_id"`
	StepID     string    `json:"step_id"`
	Hidden     bool      `json:"outcome_hidden"`
	Applied    *bool     `json:"applied"`
	Exit       *string   `json:"exit"`
	Expired    bool      `json:"text_expired"`
	Head       *string   `json:"chain_head"`
	Verified   bool      `json:"chain_verified"`
	Model      *string   `json:"model"`
	Installed  *string   `json:"installation_model"`
	CostMicros *int64    `json:"cost_micros"`
	Turns      []struct {
		CostMicros *int64          `json:"cost_micros"`
		Messages   json.RawMessage `json:"messages"`
		Reply      json.RawMessage `json:"reply"`
		Finish     *string         `json:"finish"`
		Failure    *string         `json:"failure"`
	} `json:"turns"`
	Actions []struct {
		Status string  `json:"status"`
		Title  *string `json:"title"`
	} `json:"actions"`
}

// covers: getAIRun 200
func TestAIRunInFull(t *testing.T) {
	e := newAIRunEnv(t)
	ar := &arEnv{etEnv: e.etEnv}
	ar.actions(t, e.a.id, "case", `{"format": "nava.actions/v1", "actions": {"set_plan": {"title": "Set the plan"}}}`)
	workflow := uuid.New()
	id := e.aiRun(t, aiRow{workflow: workflow, status: "succeeded", exit: "next", applied: 1, cost: new(int64(70))})
	head := e.turns(t, id,
		aiTurnRow{"assistant", aiContent, new(int64(30))},
		aiTurnRow{"assistant", `{"messages": [{"role": "tool", "text": "{}", "tool_call_id": "c1"}], "reply": {"role": "assistant", "text": "Done."}, "finish": "stop", "failure": "said by a provider", "model_source": {}}`, new(int64(40))})
	e.action(t, id, 1, "set_plan", "applied")
	e.action(t, id, 2, "gone", "void")
	done := e.suggestion(t, id, 1, "accepted", e.a.user.PrincipalID)
	late := e.suggestion(t, id, 2, "timed_out", nil)
	e.superExec(t, "UPDATE principals SET display_name = 'Uma' WHERE id = $1", e.a.user.PrincipalID)

	at := func(d time.Duration) string { return e.at.Add(d).UTC().Format(time.RFC3339Nano) }
	shown := fmt.Sprintf(`"id": %q, "workflow_id": %q, "step_id": "a", "agent": {"key": "triage", "version": 3}, "created_at": %q, "outcome_hidden": false,
		"status": "succeeded", "closed_at": %q, "exit": "next", "applied": true, "cost_micros": 70, "currency": "EUR"`, id, workflow, at(0), at(time.Minute))
	want := fmt.Sprintf(`{%s, "autonomy": "apply", "model_version": 2, "model": "gpt-x", "installation_model": null,
		"usage": {"input_tokens": 201, "output_tokens": 20}, "text_expired": false,
		"turns": [
			{"turn_no": 0, "role": "assistant", "created_at": %q, "tokens_in": 100, "tokens_out": 10, "latency_ms": 1500, "cost_micros": 30, "reported": true,
			 "messages": [{"role": "system", "text": "Be brief.", "tool_call_id": null, "tool_calls": []}, {"role": "user", "text": "Laptop <b>", "tool_call_id": null, "tool_calls": []}],
			 "reply": {"role": "assistant", "text": null, "tool_call_id": null, "tool_calls": [{"id": "c1", "name": "set_plan", "arguments": {"plan": "p", "n": 1.50}}]},
			 "finish": "tool_calls", "failure": null},
			{"turn_no": 1, "role": "assistant", "created_at": %q, "tokens_in": 101, "tokens_out": 10, "latency_ms": 1500, "cost_micros": 40, "reported": true,
			 "messages": [{"role": "tool", "text": "{}", "tool_call_id": "c1", "tool_calls": []}],
			 "reply": {"role": "assistant", "text": "Done.", "tool_call_id": null, "tool_calls": []}, "finish": "stop", "failure": "other"}],
		"actions": [
			{"call_no": 1, "name": "set_plan", "title": "Set the plan", "status": "applied", "policy": "needs_approval", "gate": "person", "created_at": %q},
			{"call_no": 2, "name": "gone", "title": null, "status": "void", "policy": "needs_approval", "gate": "person", "created_at": %q}],
		"suggestions": [
			{"id": %q, "call_no": 1, "status": "accepted", "expires_at": %q, "decided_at": %q, "decided_by": {"id": %q, "display_name": "Uma"}},
			{"id": %q, "call_no": 2, "status": "timed_out", "expires_at": %q, "decided_at": null, "decided_by": null}],
		"chain_head": %q, "chain_verified": true}`, shown, at(5*time.Microsecond), at(time.Second+5*time.Microsecond), at(0), at(0),
		done, at(5*24*time.Hour), at(time.Hour), e.a.user.PrincipalID, late, at(5*24*time.Hour), head)
	for _, token := range []string{"admin-a", "full-a"} {
		wantJSON(t, token, e.getAI(t, token, id.String()), want)
	}
	wantJSON(t, "the list", e.listAI(t, "admin-a", "?workflow_id="+workflow.String()), `{"items": [{`+shown+`}]}`)

	// A model of the installation has only the installation's name for it. A run
	// that was just created has nothing yet, and its chain is whole.
	fresh := aiDecode[map[string]any](t, e.getAI(t, "admin-a", e.aiRun(t, aiRow{model: e.standard, status: "starting"}).String()), http.StatusOK)
	for member, want := range map[string]any{
		"model": nil, "installation_model": "standard", "status": "starting", "closed_at": nil, "exit": nil, "applied": nil, "cost_micros": nil, "currency": "EUR",
		"turns": []any{}, "actions": []any{}, "suggestions": []any{}, "chain_head": nil, "chain_verified": true, "text_expired": false,
		"usage": map[string]any{"input_tokens": 0.0, "output_tokens": 0.0},
	} {
		if got, ok := fresh[member]; !ok || !reflect.DeepEqual(got, want) {
			t.Errorf("a new run: %s = %v, want %v", member, got, want)
		}
	}
}

// D-13-22: an unknown cost is null and never 0.
//
// covers: getAIRun 200
func TestAIRunCost(t *testing.T) {
	e := newAIRunEnv(t)
	for name, cost := range map[string]*int64{"a cost": new(int64(12)), "free": new(int64(0)), "unknown": nil} {
		id := e.aiRun(t, aiRow{status: "succeeded", exit: "next", cost: cost})
		e.turns(t, id, aiTurnRow{"assistant", `{"messages": [], "reply": null}`, cost})
		got := aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", id.String()), http.StatusOK)
		if !reflect.DeepEqual(got.CostMicros, cost) || len(got.Turns) != 1 || !reflect.DeepEqual(got.Turns[0].CostMicros, cost) || !got.Verified {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

// 012-A3 CI-9: a reader with a mask gets the same of a rejected, an accepted and
// a waiting run, except the ids and the time, on every page.
//
// covers: getAIRun 200
// covers: listAIRuns 200
// covers: getWorkflowRun 200
// covers: listRecordDecisions 200
// covers: listRecordRuns 200
func TestAIRunWithItsOutcomeHidden(t *testing.T) {
	e := newAIRunEnv(t)
	first := ""
	for i, c := range []struct {
		name   string
		row    aiRow
		action string
	}{
		{"rejected", aiRow{status: "succeeded", exit: "on_rejected", cost: new(int64(5))}, "void"},
		{"accepted", aiRow{status: "succeeded", exit: "next", applied: 1}, "applied"},
		{"waiting", aiRow{}, "staged"},
	} {
		e.policy(t)
		rec := e.newCase(t, e.a.lookalike.PrincipalID)
		e.noTriggers(t, func() { e.superExec(t, "DELETE FROM workflow_ref WHERE record_id = $1", rec.ID) }) // the ones it started
		row := runRow{version: e.ai, record: rec.ID, step: "a", minute: i, log: []logged{{steps: []string{"a"}}}}
		if c.row.status != "" { // it went on
			row.step = "after"
			row.log = append(row.log, logged{"a", workerguard.ExitNext, []string{"after"}})
		}
		c.row.workflow, c.row.record, c.row.minute = e.run(t, row), rec.ID, i
		id := e.aiRun(t, c.row)
		e.turns(t, id, aiTurnRow{"assistant", aiContent, nil})
		e.action(t, id, 1, "set_plan", c.action)
		if c.action == "applied" {
			// The action started another workflow.
			e.run(t, runRow{version: e.open, record: rec.ID, step: "a", minute: i, starters: []starter{{e.ai, "a"}}})
			e.entry(t, rec.ID, audit.SourceUser, id.String(), false)
		}
		e.policy(t, "note")

		want := fmt.Sprintf(`{"id": %q, "workflow_id": %q, "step_id": "a", "agent": {"key": "triage", "version": 3}, "created_at": %q, "outcome_hidden": true}`,
			id, c.row.workflow, e.at.Add(time.Duration(i)*time.Minute).UTC().Format(time.RFC3339Nano))
		got, list := e.getAI(t, "admin-a", id.String()), e.listAI(t, "admin-a", "?workflow_id="+c.row.workflow.String())
		wantJSON(t, c.name, got, want)
		wantJSON(t, c.name+": the list", list, `{"items": [`+want+`]}`)
		answers := got.Body.String() + list.Body.String()
		for _, path := range []string{runPath + c.row.workflow.String(), "/api/v1/records/case/" + rec.ID + "/runs", "/api/v1/records/case/" + rec.ID + "/decisions"} {
			w := e.do(t, http.MethodGet, path, "admin-a", "", "")
			if w.Code != http.StatusOK {
				t.Fatalf("%s: %s = %d %s", c.name, path, w.Code, w.Body)
			}
			answers += w.Body.String()
		}
		// The names come from the run's page: the id opens it, and the step is there.
		p := e.get(t, "admin-a", c.row.workflow)
		if p.steps() != "a current -" || p.Steps[0].AIRunID == nil || *p.Steps[0].AIRunID != id {
			t.Errorf("%s: the run's page %s %+v, want step a with the AI run", c.name, p.steps(), p.Steps)
		}
		at := func(minute time.Duration) string {
			return e.at.Add(time.Duration(i)*time.Minute + minute).UTC().Format(time.RFC3339)
		}
		same := strings.NewReplacer(id.String(), "ID", c.row.workflow.String(), "RUN", rec.ID, "RECORD", rec.Number, "NUMBER", at(0), "AT", at(time.Hour), "AT1").Replace(answers)
		if first == "" {
			first = same
		} else if same != first {
			t.Errorf("%s differs:\n%s\nfrom\n%s", c.name, same, first)
		}
		// Control: without the mask there is more.
		if full := aiDecode[aiRunAnswer](t, e.getAI(t, "full-a", id.String()), http.StatusOK); full.Hidden || len(full.Turns) != 1 || len(full.Actions) != 1 {
			t.Errorf("%s: full-a gets %+v", c.name, full)
		}
	}
}

// ADR-012-E9 E9-T2: that the workflow failed, and where, doesn't show in the AI
// run of a run that isn't a retry.
//
// covers: getAIRun 200
// covers: listAIRuns 200
func TestAIRunOfAFailedRun(t *testing.T) {
	e := newAIRunEnv(t)
	e.policy(t, "note")
	log := []logged{{steps: []string{"a"}}, {"a", workerguard.ExitNext, []string{"after"}}}
	first := ""
	for _, c := range []struct {
		what string
		run  runRow
		ai   aiRow
	}{
		{"open", runRow{step: "a", log: log[:1]}, aiRow{}},
		{"failed on leaving the AI step", runRow{step: "a", outcome: "failed", failed: "a", code: "validation", log: log[:1]}, aiRow{status: "succeeded", exit: "next"}},
		{"failed later", runRow{step: "after", outcome: "failed", failed: "after", code: "validation", log: log}, aiRow{status: "succeeded", exit: "next", applied: 1}},
	} {
		c.run.version = e.ai
		c.ai.workflow = e.run(t, c.run)
		id := e.aiRun(t, c.ai)
		e.action(t, id, 1, "set_plan", "applied")
		got, list := e.getAI(t, "admin-a", id.String()), e.listAI(t, "admin-a", "?workflow_id="+c.ai.workflow.String())
		if a := aiDecode[aiRunAnswer](t, got, http.StatusOK); !a.Hidden {
			t.Errorf("%s: %+v, want the outcome hidden", c.what, a)
		}
		same := strings.NewReplacer(id.String(), "ID", c.ai.workflow.String(), "RUN").Replace(got.Body.String() + list.Body.String())
		if first == "" {
			first = same
		} else if same != first {
			t.Errorf("%s differs:\n%s\nfrom\n%s", c.what, same, first)
		}
	}
}

// ADR-012-E9 E9-T1: a reader from whom any choice is hidden gets no AI run of a
// retried run, wherever it started and however it ended.
//
// covers: getAIRun 200 404
// covers: listAIRuns 200
func TestAIRunOfARetriedRun(t *testing.T) {
	e := newAIRunEnv(t)
	again := e.publish(t, "admin-a", "again", `{"key": "a", "type": "update_record", "set": {"plan": "s"}, "next": "think"}, `+aiStepJSON("think", "pick")+`,
		{"key": "pick", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "wait", "else": "z"},
		{"key": "wait", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	e.policy(t, "note")
	level := func(token string, workflow, id uuid.UUID) string {
		t.Helper()
		w := e.getAI(t, token, id.String())
		items := aiDecode[struct{ Items []aiRunAnswer }](t, e.listAI(t, token, "?workflow_id="+workflow.String()), http.StatusOK).Items
		if w.Code == http.StatusNotFound && len(items) == 0 {
			return "hidden"
		}
		got := aiDecode[aiRunAnswer](t, w, http.StatusOK)
		if len(items) != 1 || items[0].ID != id || items[0].Hidden != got.Hidden {
			t.Fatalf("%s: the list %+v, the run %+v", token, items, got)
		}
		return map[bool]string{true: "outcome hidden", false: "full"}[got.Hidden]
	}
	answers := map[string]*httptest.ResponseRecorder{"unknown": e.getAI(t, "admin-a", uuid.NewString())}
	for _, start := range []string{"a", "think"} {
		for state, c := range map[string]struct{ step, outcome, failed, code, ai, exit string }{
			"open":     {step: "think"},
			"failed":   {step: "think", outcome: "failed", failed: "think", code: "validation", ai: "succeeded", exit: "next"},
			"stopped":  {step: "think", outcome: "stopped", ai: "cancelled"},
			"finished": {step: "z", outcome: "completed", ai: "succeeded", exit: "next"},
		} {
			above := uuid.Nil // of the first retry: some failed run
			for _, what := range []string{"a retry", "a retry of a retry"} {
				what += " from " + start + ", " + state
				workflow := e.run(t, runRow{version: again, step: c.step, outcome: c.outcome, failed: c.failed, code: c.code, retry: true, of: above, start: start})
				above = workflow
				id := e.aiRun(t, aiRow{workflow: workflow, version: again, step: "think", status: c.ai, exit: c.exit, retry: true})
				if got := level("admin-a", workflow, id); got != "hidden" {
					t.Errorf("%s: %s, want hidden", what, got)
				}
				answers[what] = e.getAI(t, "admin-a", id.String())
				if got := level("full-a", workflow, id); got != "full" {
					t.Errorf("%s, nothing is hidden: %s, want full", what, got)
				}
			}
		}
	}
	same404(t, answers)

	// A workflow that the retried run started at a visible step is no retry.
	workflow := uuid.New()
	child := e.aiRun(t, aiRow{workflow: workflow, starters: []starter{{again, "a"}}})
	if got := level("admin-a", workflow, child); got != "outcome hidden" {
		t.Errorf("started by a retried run: %s, want outcome hidden", got)
	}
	if got := level("full-a", workflow, child); got != "full" {
		t.Errorf("started by a retried run, nothing is hidden: %s, want full", got)
	}
}

// ADR-012-E9 E9-T5: a choice can be hidden from a reader without a mask, as one
// that our code can't resolve. They get no entry of a retried run's AI run.
//
// covers: listRecordDecisions 200
// covers: getAIRun 200 404
func TestDecisionsOfARetriedRunsAIRun(t *testing.T) {
	e := newAIRunEnv(t)
	lost := e.publish(t, "admin-a", "lost", aiStepJSON("a", "lost")+`, {"key": "lost", "type": "timer", "duration": "PT1H", "next": "z"}, {"key": "z", "type": "end"}`)
	first := e.aiRun(t, aiRow{version: lost})
	e.entry(t, e.record, audit.SourceAI, first.String(), false)
	e.entry(t, e.record, audit.SourceWorkflow, "", false)
	e.entry(t, e.record, audit.SourceUser, "", true)
	if got, want := e.walk(t, "admin-a"), "user! workflow ai"; got != want {
		t.Errorf("the first run: %q, want %q", got, want)
	}
	retried := e.aiRun(t, aiRow{version: lost, retry: true})
	e.entry(t, e.record, audit.SourceAI, retried.String(), false)
	e.entry(t, e.record, audit.SourceUser, retried.String(), false) // a person accepted it
	if got, want := e.walk(t, "admin-a"), "workflow ai"; got != want {
		t.Errorf("a retried run: %q, want %q", got, want)
	}
	wantProblem(t, e.getAI(t, "admin-a", retried.String()), http.StatusNotFound, problem.NotFound)
	if got := aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", first.String()), http.StatusOK); got.Hidden {
		t.Error("the first run's AI run: the outcome is hidden, want all of it")
	}
}

// covers: getAIRun 200 404
// covers: listAIRuns 200
func TestAIRunWithAMaskOfARemovedField(t *testing.T) {
	e := newAIRunEnv(t)
	id := e.aiRun(t, aiRow{})
	e.policy(t, "note")
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE entity_definition_versions v SET schema = n.schema::json, schema_sha256 = sha256(convert_to(n.schema, 'UTF8'))
			FROM (SELECT x.id, (x.schema::jsonb #- '{properties,note}')::text AS schema FROM entity_definition_versions x
				JOIN entity_definitions d ON d.id = x.definition_id WHERE d.tenant_id = $1 AND d.key = 'case') n WHERE v.id = n.id`, e.a.id)
	})
	if got := aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", id.String()), http.StatusOK); !got.Hidden {
		t.Errorf("the mask's field is gone from the type: %+v, want the outcome hidden", got)
	}
}

// 012-A3 CI-9 and P16: a stopped run doesn't say whether an action ran, its
// actions do.
//
// covers: getAIRun 200
func TestAIRunStoppedAfterAnAction(t *testing.T) {
	e := newAIRunEnv(t)
	id := e.aiRun(t, aiRow{status: "cancelled"})
	e.action(t, id, 1, "set_plan", "applied")
	got := aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", id.String()), http.StatusOK)
	if got.Applied != nil || got.Exit != nil || len(got.Actions) != 1 || got.Actions[0].Status != "applied" || got.Actions[0].Title != nil {
		t.Errorf("a stopped run: %+v, want applied null and the action", got)
	}
	none := aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", e.aiRun(t, aiRow{status: "succeeded", exit: "next"}).String()), http.StatusOK)
	if none.Applied == nil || *none.Applied {
		t.Errorf("no action ran: applied %v, want false", none.Applied)
	}
}

// 012-A3 CI-10: one 404 whatever the reason, and the list leaves the run out.
//
// covers: getAIRun 401 403 404
// covers: listAIRuns 200 400 401 403
func TestAIRunNotFoundIsOneAnswer(t *testing.T) {
	e := newAIRunEnv(t)
	shown := e.aiRun(t, aiRow{})
	triggered := e.publishBody(t, "admin-a", "triggered", `{"format": "nava.workflow/v1", "trigger": {"on": "record.created", "entity": "case",
		"when": {"field": {"path": "/note", "op": "eq", "value": "x"}}}, "start": "a", "steps": [`+aiStepJSON("a", "z")+`, {"key": "z", "type": "end"}]}`)
	e.policy(t, "note")

	for token, want := range map[string]struct {
		status int
		code   problem.Code
	}{
		"": {http.StatusUnauthorized, problem.InvalidToken}, "outside-a": {http.StatusForbidden, problem.ExternalNotAllowed},
		"user-a": {http.StatusForbidden, problem.Forbidden}, "auditor-a": {http.StatusForbidden, problem.Forbidden},
	} {
		for _, id := range []string{shown.String(), uuid.NewString(), "nope"} { // before the run is looked up
			wantProblem(t, e.getAI(t, token, id), want.status, want.code)
		}
		wantProblem(t, e.listAI(t, token, "?workflow_id="+uuid.NewString()), want.status, want.code)
	}
	for _, query := range []string{"", "?workflow_id=", "?workflow_id=nope"} {
		wantProblem(t, e.listAI(t, "admin-a", query), http.StatusBadRequest, problem.ValidationFailed)
	}

	hidden := map[string]aiRow{
		"a hidden trigger":                    {version: triggered},
		"after a hidden choice":               {version: e.late, step: "think"},
		"started behind a hidden choice":      {starters: []starter{{e.hidden, "save"}}},
		"no version":                          {noVersion: true},
		"no starters":                         {unrecorded: true},
		"not known whether it is a retry":     {noRetry: true},
		"a version that is gone":              {version: uuid.New()},
		"a step the version doesn't have":     {step: "gone"},
		"another tenant's workflow id":        {temporalID: workerguard.WorkflowID(e.b.id, outbox.InterpreterKind, uuid.New())},
		"a workflow id that isn't of its own": {temporalID: "nope"},
	}
	answers := map[string]*httptest.ResponseRecorder{
		"unknown": e.getAI(t, "admin-a", uuid.NewString()), "not an id": e.getAI(t, "admin-a", "nope"),
		"another tenant's administrator": e.getAI(t, "admin-b", shown.String()),
	}
	for name, row := range hidden {
		row.workflow = uuid.New()
		id := e.aiRun(t, row)
		answers[name] = e.getAI(t, "admin-a", id.String())
		wantJSON(t, name+": the list", e.listAI(t, "admin-a", "?workflow_id="+row.workflow.String()), `{"items": []}`)
		// Hidden by the mask alone: whoever has none gets it. The rest nobody gets.
		byMask := row.version == triggered || row.version == e.late || row.starters != nil
		if w := e.getAI(t, "full-a", id.String()); (w.Code == http.StatusOK) != byMask {
			t.Errorf("%s: without a mask = %d %s", name, w.Code, w.Body)
		}
	}
	e.policyFor(t, []uuid.UUID{e.a.user.PrincipalID})
	answers["a record that can't be opened"] = e.getAI(t, "admin-a", shown.String())
	same404(t, answers)
	if w := e.getAI(t, "full-a", shown.String()); w.Code != http.StatusOK {
		t.Errorf("control: %d %s", w.Code, w.Body)
	}
}

// covers: listAIRuns 200
func TestAIRunsOfAWorkflowRun(t *testing.T) {
	e := newAIRunEnv(t)
	twice := e.publish(t, "admin-a", "twice", aiStepJSON("a", "pick")+`,
		{"key": "pick", "type": "condition", "field": "/note", "op": "eq", "value": "x", "then": "b", "else": "z"}, `+aiStepJSON("b", "z")+`, {"key": "z", "type": "end"}`)
	workflow := uuid.New()
	second := e.aiRun(t, aiRow{workflow: workflow, version: twice, step: "b", minute: 1})
	first := e.aiRun(t, aiRow{workflow: workflow, version: twice, step: "a"})
	e.aiRun(t, aiRow{}) // of another workflow run
	ids := func(token string) string {
		t.Helper()
		var out []string
		for _, it := range aiDecode[struct{ Items []aiRunAnswer }](t, e.listAI(t, token, "?workflow_id="+workflow.String()), http.StatusOK).Items {
			if it.WorkflowID != workflow || it.Turns != nil {
				t.Errorf("%s: %+v", token, it)
			}
			out = append(out, fmt.Sprintf("%s %s %t", it.ID, it.StepID, it.Hidden))
		}
		return strings.Join(out, ", ")
	}
	both := fmt.Sprintf("%s a false, %s b false", first, second)
	if got := ids("admin-a"); got != both {
		t.Errorf("no mask: %s, want %s", got, both)
	}
	e.policy(t, "note")
	if got, want := ids("admin-a"), fmt.Sprintf("%s a true", first); got != want {
		t.Errorf("a mask: %s, want %s", got, want)
	}
	if got := ids("full-a"); got != both {
		t.Errorf("full-a: %s, want %s", got, both)
	}
	unknown := e.listAI(t, "admin-a", "?workflow_id="+uuid.NewString())
	for what, w := range map[string]*httptest.ResponseRecorder{"unknown": unknown, "another tenant's": e.listAI(t, "admin-b", "?workflow_id="+workflow.String())} {
		if w.Code != http.StatusOK || strings.TrimSpace(w.Body.String()) != `{"items":[]}` {
			t.Errorf("%s = %d %s, want an empty list", what, w.Code, w.Body)
		}
	}
}

// ADR-012-E6 test 13: the chain is checked without the key, also after the texts
// are gone.
//
// covers: getAIRun 200
func TestAIRunChain(t *testing.T) {
	e := newAIRunEnv(t)
	get := func(id uuid.UUID) aiRunAnswer {
		t.Helper()
		return aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", id.String()), http.StatusOK)
	}
	written := func() uuid.UUID {
		t.Helper()
		id := e.aiRun(t, aiRow{status: "failed", exit: "on_error"})
		e.turns(t, id, aiTurnRow{"assistant", aiContent, nil}, aiTurnRow{"assistant", aiContent, new(int64(3))},
			aiTurnRow{"assistant", `{"messages": [], "reply": null, "failure": "max_turns"}`, nil})
		return id
	}
	id := written()
	before := get(id)
	if !before.Verified || before.Expired || before.Turns[2].Failure == nil || *before.Turns[2].Failure != "max_turns" {
		t.Fatalf("as written: %+v", before)
	}
	e.superExec(t, "UPDATE agent_turn SET content = NULL WHERE run_id = $1", id)
	after := get(id)
	if !after.Verified || !after.Expired || *after.Head != *before.Head || len(after.Turns) != 3 {
		t.Errorf("after the purge: %+v", after)
	}
	for i, turn := range after.Turns {
		if string(turn.Messages) != "null" || string(turn.Reply) != "null" || turn.Finish != nil || turn.Failure != nil {
			t.Errorf("turn %d after the purge: %+v, want no text", i, turn)
		}
	}
	// AR-TICK-1348-02: a change of a text alone can't be seen here.
	e.superExec(t, `UPDATE agent_turn SET content = '{"messages": []}' WHERE run_id = $1`, id)
	if !get(id).Verified {
		t.Error("only a text changed: the chain is over its hash")
	}
	for _, change := range []string{
		"role = 'user'", "content_hash = sha256('x')", "prev_hash = sha256('x')", "hash = sha256('x')", "tokens_in = tokens_in + 1", "tokens_out = 0", "latency_ms = 0",
		"cost_micros = 0", "reported = false", "created_at = created_at + interval '1 microsecond'", "turn_no = 7",
	} {
		id := written()
		e.superExec(t, "UPDATE agent_turn SET "+change+" WHERE run_id = $1 AND turn_no = 2", id)
		if get(id).Verified {
			t.Errorf("%s: the chain is still verified", change)
		}
	}
	for what, sql := range map[string]string{
		"a turn is gone": "DELETE FROM agent_turn WHERE run_id = $1 AND turn_no = 1", "another head": "UPDATE agent_run SET chain_head = sha256('x') WHERE id = $1",
		"no head": "UPDATE agent_run SET chain_head = NULL WHERE id = $1", "no turns": "DELETE FROM agent_turn WHERE run_id = $1",
	} {
		id := written()
		e.superExec(t, sql, id)
		if get(id).Verified {
			t.Errorf("%s: the chain is still verified", what)
		}
	}
}

// covers: getWorkflowRun 200
func TestWorkflowRunNamesItsAIRuns(t *testing.T) {
	e := newAIRunEnv(t)
	log := []logged{{steps: []string{"a"}}, {"a", workerguard.ExitNext, []string{"after"}}}
	workflow := e.run(t, runRow{version: e.ai, step: "after", log: log})
	id := e.aiRun(t, aiRow{workflow: workflow, status: "succeeded", exit: "next"})
	late := e.run(t, runRow{version: e.late, step: "think", log: []logged{{steps: []string{"a", "think"}}}})
	lateAI := e.aiRun(t, aiRow{workflow: late, version: e.late, step: "think"})
	without := e.run(t, runRow{version: e.ai, step: "a", log: log[:1]})
	retry := e.run(t, runRow{version: e.ai, step: "after", retry: true, start: "a", log: log})
	retryAI := e.aiRun(t, aiRow{workflow: retry, retry: true})

	// steps is each step with whether it names ai; any other id fails.
	steps := func(token string, run, ai uuid.UUID) string {
		t.Helper()
		var out []string
		for _, s := range e.get(t, token, run).Steps {
			switch {
			case s.AIRunID == nil:
				out = append(out, s.Key)
			case *s.AIRunID == ai:
				out = append(out, s.Key+"+")
			default:
				t.Errorf("%s: step %s has the AI run %s", token, s.Key, *s.AIRunID)
			}
		}
		return strings.Join(out, " ")
	}
	for _, c := range []struct {
		what, token string
		run, ai     uuid.UUID
		want        string
	}{
		{"an admin", "admin-a", workflow, id, "a+ after"},
		{"an auditor, without the permission", "auditor-a", workflow, id, "a after"},
		{"an AI step without a run", "admin-a", without, id, "a"},
		{"an AI step after a choice", "admin-a", late, lateAI, "a think+"},
		{"a retry", "admin-a", retry, retryAI, "a+ after"},
	} {
		if got := steps(c.token, c.run, c.ai); got != c.want {
			t.Errorf("%s: %q, want %q", c.what, got, c.want)
		}
	}
	e.policy(t, "note")
	if got := steps("admin-a", workflow, id); got != "a+" {
		t.Errorf("a mask: %q, want %q", got, "a+")
	}
	for run, ai := range map[uuid.UUID]uuid.UUID{late: lateAI, retry: retryAI} {
		w := e.do(t, http.MethodGet, runPath+run.String(), "admin-a", "", "")
		if w.Code != http.StatusOK || strings.Contains(w.Body.String(), ai.String()) {
			t.Errorf("a hidden AI step: %d %s, want no AI run's id", w.Code, w.Body)
		}
	}
}

// entry writes an action_run entry of the record as the writers of S81 and S40
// will. aiRun is the ai_run_id, "" for none.
func (e *runEnv) entry(t *testing.T, record string, source audit.Source, aiRun string, erased bool) uuid.UUID {
	t.Helper()
	run := map[string]any{"action": "set_plan", "document_version": 1, "outcome": "ran", "started": []string{}, "refused": []string{}, "inputs": map[string]any{}}
	if aiRun != "" {
		run["ai_run_id"] = aiRun
	}
	diff, err := json.Marshal([]map[string]any{{"op": "add", "path": "/action_run", "value": run}})
	if err != nil {
		t.Fatal(err)
	}
	entry := audit.Entry{Domain: audit.DomainRecord, Action: audit.ActionRun, SubjectType: subjects.ActionRun, SubjectID: uuid.MustParse(record),
		VersionBefore: new(int64(1)), VersionAfter: new(int64(2)), Source: source, Diff: diff}
	switch source {
	case audit.SourceUser:
		entry.Actor.PrincipalID = &e.a.user.PrincipalID
	case audit.SourceAI:
		entry.Actor.System, entry.SourceRef = new("ai"), new(uuid.NewString())
	default:
		entry.Actor.System = new(string(source))
	}
	var id uuid.UUID
	if err := tenancy.InTenantTx(t.Context(), e.pool, e.a.id, func(tx pgx.Tx) (err error) {
		id, err = audit.Append(t.Context(), tx, entry)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if erased {
		e.noTriggers(t, func() {
			e.superExec(t, "UPDATE audit_log SET diff = NULL, diff_salt = NULL, erased_at = now(), erasure_ref = gen_random_uuid() WHERE id = $1", id)
		})
	}
	return id
}

// walk is the sources of the record's decisions, newest first, read in pages of
// two; "!" marks an erased one. Every page but the last has to be full.
func (e *aiRunEnv) walk(t *testing.T, token string) string {
	t.Helper()
	ar := &arEnv{etEnv: e.etEnv}
	var out []string
	query := "?limit=2"
	for range 20 {
		p, body := ar.decisions(t, token, "case", e.record, query)
		for _, it := range p.Items {
			s := it.Source
			if it.Action == nil {
				s += "!"
			}
			out = append(out, s)
		}
		if p.Next == "" {
			return strings.Join(out, " ")
		}
		if len(p.Items) != 2 {
			t.Fatalf("%s: a short page with a cursor: %s", token, body)
		}
		query = "?limit=2&cursor=" + url.QueryEscape(p.Next)
	}
	t.Fatal("the walk does not end")
	return ""
}

// One filter for the entries of AI agents and of workflows (ADR-012-A3,
// ADR-019-E3 E3-4). decisions doesn't need ai.runs.read.
//
// covers: listRecordDecisions 200
func TestDecisionsOfWorkflowsAndAI(t *testing.T) {
	e := newAIRunEnv(t)
	id := e.aiRun(t, aiRow{}).String()
	e.entry(t, e.record, audit.SourceUser, "", false)
	e.entry(t, e.record, audit.SourceAI, id, false)
	e.entry(t, e.record, audit.SourceAI, "", false) // its id is missing: nobody gets it
	e.entry(t, e.record, audit.SourceWorkflow, "", false)
	e.entry(t, e.record, audit.SourceUser, id, false) // a person accepted it
	e.entry(t, e.record, audit.SourceUser, uuid.NewString(), false)
	e.entry(t, e.record, audit.SourceUser, "", true)
	e.entry(t, e.record, audit.SourceAI, id, true)
	e.entry(t, e.record, audit.SourceUser, "", false)
	want := func(what, token, want string) {
		t.Helper()
		if got := e.walk(t, token); got != want {
			t.Errorf("%s: %s sees %q, want %q", what, token, got, want)
		}
	}
	const all = "user ai! user! user workflow ai user"
	want("no mask", "admin-a", all)
	want("no mask", "user-a", all)
	e.policy(t, "note")
	want("a mask", "user-a", all)
	for _, token := range []string{"admin-a", "auditor-a", "lookalike-a"} {
		want("a mask", token, "user user")
	}
	// Workflow entries are left out before diff is read, which can be 64 KB each:
	// PostgreSQL fails if it reads this one.
	e.entry(t, e.record, audit.SourceWorkflow, "", false)
	e.noTriggers(t, func() {
		e.superExec(t, `UPDATE audit_log SET diff = replace(diff::text, '"ran"', '"\u0000"')::json
			WHERE id = (SELECT id FROM audit_log WHERE subject_id = $1 AND subject_type = 'action_run' AND source = 'workflow' ORDER BY occurred_at DESC, id DESC LIMIT 1)`, e.record)
	})
	want("a workflow entry that can't be read", "admin-a", "user user")
	e.noTriggers(t, func() {
		e.superExec(t, `DELETE FROM audit_log WHERE subject_id = $1 AND subject_type = 'action_run' AND diff::text LIKE '%\u0000%'`, e.record)
	})

	// A run that nobody may see takes the erased entries with it, for its own
	// ticket only.
	e.policy(t)
	e.aiRun(t, aiRow{unrecorded: true, record: e.newCase(t, e.a.user.PrincipalID).ID})
	want("a hidden AI run of another ticket", "admin-a", all)
	e.aiRun(t, aiRow{unrecorded: true})
	want("a hidden AI run", "admin-a", "user user workflow ai user")
}

// Another type's mask hides an AI run through what started it.
//
// covers: listRecordDecisions 200
// covers: getAIRun 404
func TestDecisionsOfAnAIRunStartedFromAnotherType(t *testing.T) {
	e := newAIRunEnv(t)
	body := strings.Replace(recTypeBody("asset", "AST"), `"group": {`, `"price": {"type": "string"}, "group": {`, 1)
	if rec := e.do(t, http.MethodPost, "/api/v1/entity-types", "admin-a", "asset", body); rec.Code != http.StatusCreated {
		t.Fatalf("create asset = %d: %s", rec.Code, rec.Body)
	}
	people := []uuid.UUID{e.a.admin.PrincipalID, e.a.user.PrincipalID}
	e.policyOf(t, "asset", people)
	above := e.publishBody(t, "admin-a", "above", strings.Replace(stepsBody(`
		{"key": "a", "type": "condition", "field": "/price", "op": "eq", "value": "x", "then": "b", "else": "z"},
		{"key": "b", "type": "update_record", "set": {"short_description": "s"}, "next": "z"}, {"key": "z", "type": "end"}`), `"incident"`, `"asset"`, 1))
	from := e.aiRun(t, aiRow{starters: []starter{{above, "b"}}})
	plain := e.aiRun(t, aiRow{})
	e.entry(t, e.record, audit.SourceAI, from.String(), false)
	e.entry(t, e.record, audit.SourceAI, plain.String(), false)
	e.entry(t, e.record, audit.SourceUser, from.String(), false)
	e.entry(t, e.record, audit.SourceWorkflow, "", false)
	e.entry(t, e.record, audit.SourceUser, "", true)
	const all = "user! workflow user ai ai"
	if got := e.walk(t, "admin-a"); got != all {
		t.Errorf("no mask: %q, want %q", got, all)
	}
	e.policyOf(t, "asset", people, "price")
	if got := e.walk(t, "admin-a"); got != "workflow ai" {
		t.Errorf("a mask of the other type: %q, want %q", got, "workflow ai")
	}
	if got := e.walk(t, "full-a"); got != all {
		t.Errorf("full-a: %q, want %q", got, all)
	}
	wantProblem(t, e.getAI(t, "admin-a", from.String()), http.StatusNotFound, problem.NotFound)
	if got := aiDecode[aiRunAnswer](t, e.getAI(t, "admin-a", plain.String()), http.StatusOK); got.Hidden {
		t.Error("the other AI run: its own type hides nothing")
	}
}

// D-13-20: workflow_ref loses a run's row 30 days after its end. No answer
// changes, at any level.
//
// covers: getAIRun 200 404
// covers: listAIRuns 200
// covers: listRecordDecisions 200
func TestAIRunsOutliveTheirWorkflowRun(t *testing.T) {
	e := newAIRunEnv(t)
	workflow := e.run(t, runRow{version: e.ai, step: "z", outcome: "completed"})
	behind := e.run(t, runRow{version: e.late, step: "z", outcome: "completed"})
	shown := e.aiRun(t, aiRow{workflow: workflow, status: "succeeded", exit: "next", applied: 1})
	hidden := e.aiRun(t, aiRow{workflow: behind, version: e.late, step: "think", status: "succeeded", exit: "next"})
	again := e.run(t, runRow{version: e.ai, step: "z", outcome: "completed", retry: true, start: "a"}) // E9-T4
	retried := e.aiRun(t, aiRow{workflow: again, status: "succeeded", exit: "next", retry: true})
	e.turns(t, shown, aiTurnRow{"assistant", aiContent, nil})
	e.entry(t, e.record, audit.SourceAI, shown.String(), false)
	e.entry(t, e.record, audit.SourceAI, retried.String(), false)
	e.entry(t, e.record, audit.SourceUser, hidden.String(), false)
	e.policy(t, "note")
	answers := func() string {
		t.Helper()
		var b strings.Builder
		for _, token := range []string{"full-a", "admin-a"} {
			for _, path := range []string{aiRuns + "/" + shown.String(), aiRuns + "/" + hidden.String(), aiRuns + "?workflow_id=" + workflow.String(),
				aiRuns + "/" + retried.String(), aiRuns + "?workflow_id=" + again.String(), aiRuns + "?workflow_id=" + behind.String(), "/api/v1/records/case/" + e.record + "/decisions"} {
				w := e.do(t, http.MethodGet, path, token, "", "")
				body := w.Body.String()
				if w.Code == http.StatusNotFound {
					body = "" // it has the request's id
				}
				fmt.Fprintln(&b, token, path, w.Code, body)
			}
		}
		return b.String()
	}
	before := answers()
	if strings.Count(before, " 404 ") != 2 || strings.Count(before, `"outcome_hidden":true`) != 2 {
		t.Fatalf("control: the three levels: %s", before)
	}
	e.noTriggers(t, func() {
		e.superExec(t, "DELETE FROM workflow_ref WHERE outbox_id = ANY($1)", []uuid.UUID{workflow, behind, again})
	})
	if after := answers(); after != before {
		t.Errorf("after 30 days:\n%s\nbefore:\n%s", after, before)
	}
	wantProblem(t, e.do(t, http.MethodGet, runPath+workflow.String(), "admin-a", "", ""), http.StatusNotFound, problem.NotFound)
}

// A failed read fails the whole answer: it never leaves a run out.
//
// covers: getAIRun 500
// covers: listAIRuns 500
// covers: listRecordDecisions 500
// covers: getWorkflowRun 500
func TestAIRunsWithAFailedRead(t *testing.T) {
	e := newAIRunEnv(t)
	workflow := e.run(t, runRow{version: e.ai, step: "a", log: []logged{{steps: []string{"a"}}}})
	id := e.aiRun(t, aiRow{workflow: workflow})
	fails := func(what string, paths ...string) {
		t.Helper()
		for _, path := range paths {
			w := e.do(t, http.MethodGet, path, "admin-a", "", "")
			if w.Code != http.StatusInternalServerError || strings.Contains(w.Body.String(), id.String()) || strings.Contains(w.Body.String(), "NEVER") {
				t.Errorf("%s: %s = %d %s, want 500", what, path, w.Code, w.Body)
			}
		}
	}
	e.turns(t, id, aiTurnRow{"assistant", `{"messages": "NEVER"}`, nil})
	fails("content of another form", aiRuns+"/"+id.String())
	if strings.Contains(e.logs.String(), "NEVER") {
		t.Error("the log quotes a turn's content")
	}
	e.superExec(t, "REVOKE SELECT ON agent_run FROM nava_app")
	fails("no right to read AI runs", aiRuns+"/"+id.String(), aiRuns+"?workflow_id="+workflow.String(), runPath+workflow.String(), "/api/v1/records/case/"+e.record+"/decisions")
}
