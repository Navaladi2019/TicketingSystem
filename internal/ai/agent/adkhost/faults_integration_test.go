//go:build integration

package adkhost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/converter"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// faults breaks the connection at the statement with the number at, counted
// from 1. BEGIN and COMMIT count too.
type faults struct {
	mu    sync.Mutex
	at, n int
}

func (f *faults) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.n++
	if f.n != f.at {
		return ctx
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	return ctx
}

func (*faults) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

// each runs op with its first statement failing, then its second, and so on,
// until none is left to fail. Each time op must report the error without the
// model's text, and at the end it must succeed.
func (f *faults) each(t *testing.T, name string, op func() error) {
	t.Helper()
	for at := 1; ; at++ {
		f.mu.Lock()
		f.at, f.n = at, 0
		f.mu.Unlock()
		err := op()
		f.mu.Lock()
		hit := f.n >= at
		f.mu.Unlock()
		switch {
		case !hit && err != nil:
			t.Fatalf("%s, after %d broken attempts: %v", name, at-1, err)
		case !hit && at < 4:
			t.Fatalf("%s ran %d statements: nothing was tested", name, at-1)
		case !hit:
			return
		case err == nil:
			t.Errorf("%s, statement %d broken: no error", name, at)
		case strings.Contains(err.Error(), "Smith"):
			t.Errorf("%s, statement %d broken: the error holds the text", name, at)
		}
	}
}

// answering is a model that always gives the same answer, however often it is
// asked again.
type answering struct{ resp model.ChatResponse }

func (a *answering) Chat(context.Context, model.ChatRequest) (model.ChatResponse, error) {
	return a.resp, nil
}

// Whichever statement of an activity breaks, the next attempt goes on as if
// nothing had happened: every row is written once.
func TestEveryStatementBreaks(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	f := &faults{}
	traced := func(c *pgxpool.Config) { c.ConnConfig.Tracer = f }
	r := newRig(t, db, step{autonomy: def.AutonomyAct, proposals: 5})
	runs := r.runs
	runs.Pool = db.Pool("nava_worker", traced)
	app := db.Pool("nava_app", traced)
	ctx, run := r.as(), r.run

	var parent string
	if err := r.Super.QueryRow(ctx, "SELECT workflow_id FROM agent_run WHERE id = $1", run.ID).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	other := agent.NewRun{ParentID: parent, Step: uuid.New(), Agent: def.AgentRef{Key: "triage", Version: def.Whole(agentVersions)}, Autonomy: def.AutonomySuggest}
	f.each(t, "Create", func() error { _, err := runs.Create(ctx, other); return err })
	if n := r.Count(`SELECT count(*) FROM agent_run a JOIN agent_run_key k ON k.run_id = a.id JOIN workflow_ref w ON w.outbox_id = a.id WHERE a.step_id = $1`, other.Step); n != 1 {
		t.Errorf("Create left %d whole runs, want 1", n)
	}

	c := agent.Calls{Runs: runs, Gate: r.tools, Tools: r.tools}
	f.each(t, "Prepare", func() error { _, err := c.Prepare(ctx, run); return err })

	ai := &answering{model.ChatResponse{Finish: model.FinishToolCalls, Message: model.Message{Role: model.RoleAssistant, ToolCalls: []model.ToolCall{
		{ID: "a", Name: "get_subject", Arguments: json.RawMessage(`{"note":"Smith"}`)},
		{ID: "b", Name: "propose_triage", Arguments: json.RawMessage(`{"note":"Smith"}`)},
	}}}}
	turns := agent.Turns{Runs: runs, Provider: ai, Tools: r.tools}
	ask := func(no int) func() error {
		return func() error {
			reply, err := turns.Ask(ctx, run, agent.Question{No: no, Results: map[string]string{"a": "{}", "b": "{}"}})
			if err == nil && reply.Failure != "" {
				t.Errorf("turn %d failed with %q", no, reply.Failure)
			}
			return err
		}
	}
	f.each(t, "Ask", ask(0))
	f.each(t, "Read", func() error { _, _, err := c.Read(ctx, run, 0, "a"); return err })

	propose := func(no int, d agent.Decision, want agent.ProposalState) {
		r.tools.Decision = d
		f.each(t, "Propose, "+string(d), func() error {
			got, err := c.Propose(ctx, run, no, "b")
			if err == nil && got != want {
				t.Errorf("the proposal %s, want %s", got, want)
			}
			return err
		})
	}
	propose(1, agent.DecisionRefuse, agent.ProposalRefused)
	propose(2, agent.DecisionRun, agent.ProposalRuns)
	propose(3, agent.DecisionSuggest, agent.ProposalWaits)
	f.each(t, "Expire", func() error { _, err := c.Expire(ctx, run); return err })
	var open []agent.Suggestion
	f.each(t, "Decisions", func() (err error) { open, err = c.Decisions(ctx, run); return err })
	if len(open) != 1 || open[0].CallNo != 3 || open[0].Status != agent.SuggestionPending {
		t.Fatalf("suggestions %+v, want the open one of call 3", open)
	}
	// The last statement is COMMIT. Had it been done and its answer lost, the
	// repeat would be too late, which is what RunClosed says.
	f.each(t, "Decide", func() error {
		return tenancy.InTenantTx(ctx, app, run.Tenant, func(tx pgx.Tx) error {
			return agent.Decide(ctx, tx, run, open[0].ID, true, run.Tenant)
		})
	})
	var left agent.Left
	f.each(t, "Left", func() (err error) { left, err = c.Left(ctx, run); return err })
	if !left.Found || left.Waits || left.CallNo != 2 {
		t.Errorf("left %+v, want call 2, which may run", left)
	}
	for _, no := range []int{2, 3} {
		f.each(t, "Apply", func() error {
			_, failure, err := c.Apply(ctx, run, no)
			if failure != "" {
				t.Errorf("call %d failed with %q", no, failure)
			}
			return err
		})
	}
	ai.resp = model.ChatResponse{Finish: model.FinishStop, Message: model.Message{Role: model.RoleAssistant, Text: "Smith"}}
	f.each(t, "Ask again", ask(1))
	r.chain()
	f.each(t, "Answer", func() error {
		failure, err := c.Answer(ctx, run)
		if failure != "" {
			t.Errorf("the answer failed with %q", failure)
		}
		return err
	})
	f.each(t, "Finish", func() error {
		exit, err := c.Finish(ctx, run, false)
		if err == nil && exit != workerguard.ExitNext {
			t.Errorf("left by %q", exit)
		}
		return err
	})
	f.each(t, "Outcome", func() error {
		exit, err := runs.Outcome(ctx, parent, r.step)
		if err == nil && exit != workerguard.ExitNext {
			t.Errorf("the parent reads %q", exit)
		}
		return err
	})
	for sql, want := range map[string]int{
		"SELECT count(*) FROM agent_turn WHERE run_id = $1":                                               2,
		"SELECT count(*) FROM agent_action WHERE run_id = $1":                                             3,
		"SELECT count(*) FROM ai_suggestion WHERE run_id = $1":                                            1,
		"SELECT applied_count FROM agent_run WHERE id = $1":                                               2,
		"SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NOT NULL":                1,
		"SELECT count(*) FROM agent_run WHERE id = $1 AND closed_at IS NOT NULL AND status = 'succeeded'": 1,
	} {
		if n := r.Count(sql, run.ID); n != want {
			t.Errorf("%s: %d, want %d", sql, n, want)
		}
	}
}

// An error of the gate or of a tool is a fault of ours: the activity is
// repeated, and its text goes nowhere.
func TestGateAndToolsFailOnce(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, read("a"), propose("b"))
	r.tools.flaky = true
	r.start().decide(true)
	r.ended(workerguard.ExitNext, 1)
	r = newRig(t, db, step{}, says("ok"))
	r.tools.flaky = true
	r.start().ended(workerguard.ExitNext, 0)
}

// twice is a model during whose answer another attempt of the turn is stored.
type twice struct {
	model.Provider
	first func()
}

func (m *twice) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	if first := m.first; first != nil {
		m.first = nil
		first()
	}
	return m.Provider.Chat(ctx, req)
}

// Two attempts of a turn at once: the first stored answer counts, for both, and
// what each of them cost is counted.
func TestTwoAttemptsOfATurn(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{config: priced}, tokens(read("a"), 3, 4), tokens(says("too late"), 10, 20))
	m := &twice{Provider: r.wire}
	turns := agent.Turns{Runs: r.runs, Provider: m, Tools: r.tools}
	ask := func() agent.Reply {
		reply, err := turns.Ask(r.as(), r.run, agent.Question{})
		if err != nil {
			t.Fatal(err)
		}
		return reply
	}
	m.first = func() { ask() }
	if reply := ask(); len(reply.Calls) != 1 || reply.Calls[0].ID != "a" {
		t.Errorf("the slower attempt got %+v, want the stored call", reply)
	}
	if n := r.Count("SELECT count(*) FROM agent_turn WHERE run_id = $1", r.run.ID); n != 1 {
		t.Errorf("%d turns stored, want 1", n)
	}
	if n := r.Count("SELECT (usage ->> 'input_tokens')::int + (usage ->> 'output_tokens')::int FROM agent_run WHERE id = $1", r.run.ID); n != 37 {
		t.Errorf("%d tokens counted, want 37", n)
	}
	r.chain()
}

// Rows that don't fit the question are an error, never a guess.
func TestRowsThatDontFit(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, calls(call("a", "get_subject"), call("b", "propose_triage")))
	turns := agent.Turns{Runs: r.runs, Provider: r.wire, Tools: r.tools}
	c := agent.Calls{Runs: r.runs, Gate: r.tools, Tools: r.tools}
	ask := func(no int) error { _, err := turns.Ask(r.as(), r.run, agent.Question{No: no}); return err }
	answer := func(run agent.RunRef) error { _, err := c.Answer(r.as(), run); return err }
	if ask(1) == nil {
		t.Error("a turn was asked before the one in front of it")
	}
	if answer(r.run) == nil {
		t.Error("a run without a turn has an answer")
	}
	if err := ask(0); err != nil {
		t.Fatal(err)
	}
	if _, _, err := c.Read(r.as(), r.run, 0, "b"); err == nil {
		t.Error("a proposal ran as a reading call")
	}
	if _, err := r.runs.Outcome(r.as(), r.id(), r.step); !workerguard.IsNoRow(err) {
		t.Errorf("the outcome for a parent that is an agent: %v", err)
	}
	parent := workerguard.WorkflowID(aitest.TenantA, outbox.InterpreterKind, uuid.New())
	if _, err := r.runs.Outcome(r.as(), parent, r.step); !workerguard.IsNoRow(err) {
		t.Errorf("the outcome of an agent that doesn't exist: %v", err)
	}
	if err := answer(agent.RunRef{Tenant: aitest.TenantA, ID: uuid.New()}); !workerguard.IsNoRow(err) {
		t.Errorf("the answer of a run that doesn't exist: %v", err)
	}
	r.Unchecked("UPDATE agent_turn SET content = NULL WHERE run_id = $1", r.run.ID)
	if ask(1) == nil || answer(r.run) == nil {
		t.Error("a purged conversation went on")
	}
}

// --- a run that can't start or go on ------------------------------------------

func TestCreateCantStart(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{})
	var parent string
	if err := r.Super.QueryRow(t.Context(), "SELECT workflow_id FROM agent_run WHERE id = $1", r.run.ID).Scan(&parent); err != nil {
		t.Fatal(err)
	}
	r.Unchecked("INSERT INTO agent_version (tenant_id, agent_key, version, source, spec) VALUES ($1, 'triage', 1000, 'platform', '{}')", aitest.TenantA)
	// In this order: each change stays for the next case.
	for _, c := range []struct {
		name, sql string
		version   int
		want      agent.Failure
	}{
		{"no such version", "", 999, agent.FailBadDefinition},
		{"a bad spec", "", 1000, agent.FailBadDefinition},
		{"no model", "UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = $1", agentVersions, agent.FailNoModel},
		{"AI switched off", "UPDATE tenant_ai_settings SET opt_in = false WHERE tenant_id = $1", agentVersions, agent.FailNotOptedIn},
	} {
		if c.sql != "" {
			r.Unchecked(c.sql, aitest.TenantA)
		}
		n := agent.NewRun{ParentID: parent, Step: uuid.New(), Agent: def.AgentRef{Key: "triage", Version: def.Whole(c.version)}, Autonomy: def.AutonomySuggest}
		_, err := r.runs.Create(r.as(), n)
		got, ok := errors.AsType[*agent.CantStart](err)
		if !ok || got.Failure != c.want {
			t.Errorf("%s: %v, want %s", c.name, err, c.want)
		}
		if rows := r.Count("SELECT count(*) FROM agent_run WHERE step_id = $1", n.Step); rows != 0 {
			t.Errorf("%s: %d rows written", c.name, rows)
		}
	}
}

// A definition that can't be read any more ends the run by on_error, before the
// first turn or after it.
func TestDefinitionGone(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	gone := func(r *rig) {
		r.Unchecked("DELETE FROM workflow_definition_versions v USING agent_run a WHERE a.id = $1 AND v.id = a.definition_version_id", r.run.ID)
	}
	const change = "UPDATE workflow_definition_versions v SET %s FROM agent_run a WHERE a.id = $1 AND v.id = a.definition_version_id"
	for name, damage := range map[string]func(*rig){
		"at the start":               gone,
		"a body that can't be read":  func(r *rig) { r.Unchecked(fmt.Sprintf(change, "body = '{}', body_sha256 = sha256('{}')"), r.run.ID) },
		"a body without the AI step": func(r *rig) { r.Unchecked(fmt.Sprintf(change, "step_ids = '{}'"), r.run.ID) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, step{})
			damage(r)
			r.start().ended(workerguard.ExitOnError, 0)
			if r.failure() != agent.FailBadDefinition {
				t.Errorf("failed with %q", r.failure())
			}
		})
	}
	t.Run("between two turns", func(t *testing.T) {
		r := newRig(t, db, step{}, read("a"))
		r.tools.reading = func() { gone(r) }
		r.start().ended(workerguard.ExitOnError, 0)
		if r.failure() != agent.FailBadDefinition || r.wire.count() != 1 {
			t.Errorf("failed with %q after %d requests", r.failure(), r.wire.count())
		}
	})
}

// An accepted action that can't run any more ends the step by on_error.
func TestActionCantRun(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, propose("a"))
	r.start().f.AwaitTimer()
	r.Exec("UPDATE agent_action SET status = 'void' WHERE run_id = $1", r.run.ID)
	r.decide(true)
	r.ended(workerguard.ExitOnError, 0)
	if r.failure() != agent.FailActionFailed {
		t.Errorf("failed with %q", r.failure())
	}
}

// The suggestion's row is gone while the run waits for it: on_error, and never
// as if somebody had decided.
func TestSuggestionGone(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, propose("a"))
	r.start().f.AwaitTimer()
	r.Exec("DELETE FROM ai_suggestion WHERE run_id = $1", r.run.ID)
	r.wake()
	r.ended(workerguard.ExitOnError, 0)
	if r.failure() != agent.FailUnavailable {
		t.Errorf("failed with %q", r.failure())
	}
}

// A tool that doesn't exist: the model is told so and goes on.
func TestUnknownTool(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, calls(call("a", "delete_everything")), says("ok")).start()
	r.ended(workerguard.ExitNext, 0)
	if len(r.tools.Calls()) != 0 || len(r.toolsInTurn()) != 0 {
		t.Error("something ran")
	}
}

// Only a Finish that keeps failing fails the workflow. The rows stay open then,
// and the hourly check closes them. It is the last case on its database: the
// worker's rights are gone afterwards.
func TestFinishKeepsFailing(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, says("ok"))
	r.Exec("REVOKE UPDATE ON workflow_ref FROM nava_worker")
	r.start()
	if last := r.f.AwaitClose(); last.GetEventType() != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_FAILED {
		t.Errorf("ended with %s", last.GetEventType())
	}
	if n := r.Count("SELECT count(*) FROM agent_run a JOIN workflow_ref w ON w.outbox_id = a.id WHERE a.id = $1 AND a.closed_at IS NULL AND w.closed_at IS NULL", r.run.ID); n != 1 {
		t.Error("one of the two rows was closed without the other")
	}
	if strings.Contains(fmt.Sprint(r.histories()), "Smith") || strings.Contains(r.logs.String(), "Smith") {
		t.Error("the text got out")
	}
}

// Every other workflow on the same worker runs as before, without the checks and
// the storage of an agent's.
func TestOtherWorkflowsAreLeftAlone(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{})
	r.f.Start(workerguard.WorkflowID(aitest.TenantA, otherWorkflow, uuid.New()), otherWorkflow, aitest.TenantA.String())
	last := r.f.AwaitClose()
	if last.GetEventType() != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED || strings.Contains(r.logs.String(), `"alert":true`) {
		t.Errorf("ended with %s\n%s", last.GetEventType(), r.logs)
	}
	if n := r.Count("SELECT count(*) FROM agent_payload"); n != 0 {
		t.Errorf("%d values went to agent_payload", n)
	}
}

// --- a run that was stopped -----------------------------------------------------

// stop is ADR-024-E1 E1-3 for one agent, as the API does it.
func (r *rig) stop() {
	r.T.Helper()
	if err := tenancy.InTenantTx(context.Background(), r.app, r.run.Tenant, func(tx pgx.Tx) error {
		for _, sql := range []string{
			"SELECT 1 FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NULL FOR UPDATE",
			"SELECT 1 FROM agent_run WHERE id = $1 AND closed_at IS NULL FOR UPDATE",
			"UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1 AND closed_at IS NULL",
			"UPDATE agent_run SET closed_at = now(), status = 'cancelled' WHERE id = $1 AND closed_at IS NULL",
		} {
			if _, err := tx.Exec(context.Background(), sql, r.run.ID); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		r.T.Error(err)
	}
}

// stoppingModel stops the run while it is asked.
type stoppingModel struct {
	model.Provider
	stop func()
}

func (m *stoppingModel) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	m.stop()
	return m.Provider.Chat(ctx, req)
}

// ADR-024-E1 E1-6: wherever the run is stopped, its workflow completes without
// a failed task or an alert, and it writes, asks and applies nothing more.
func TestStoppedRunEndsQuietly(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		script []fake.Step
		play   func(*rig)
		turns  int // stored
		asked  int
	}{
		"before it starts": {nil, func(r *rig) { r.stop(); r.start() }, 0, 0},
		"while it reads":   {[]fake.Step{read("a")}, func(r *rig) { r.tools.reading = r.stop; r.start() }, 1, 1},
		"while the model answers": {[]fake.Step{read("a")}, func(r *rig) {
			r.wire.Provider = &stoppingModel{r.wire.Provider, r.stop}
			r.start()
		}, 0, 1},
		"while it waits, then a wake": {[]fake.Step{propose("a")}, func(r *rig) {
			r.start().f.AwaitTimer()
			r.stop()
			r.wake()
		}, 1, 1},
		"while it waits, then the timer": {[]fake.Step{propose("a")}, func(r *rig) {
			r.start().f.AwaitTimer()
			r.stop()
			r.f.FireTimers()
		}, 1, 1},
		"while it waits, and its key is gone": {[]fake.Step{propose("a")}, func(r *rig) {
			r.start().f.AwaitTimer()
			r.stop()
			r.Exec("DELETE FROM agent_payload WHERE run_id = $1", r.run.ID) // as the purge does
			r.Exec("DELETE FROM agent_run_key WHERE run_id = $1", r.run.ID)
			r.wake()
		}, 1, 1},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, step{}, c.script...)
			c.play(r)
			last := r.f.AwaitClose()
			if last.GetEventType() != enumspb.EVENT_TYPE_WORKFLOW_EXECUTION_COMPLETED || r.f.FailedTasks() != 0 {
				t.Errorf("ended with %s and %d failed tasks\n%s", last.GetEventType(), r.f.FailedTasks(), r.logs)
			}
			if strings.Contains(r.logs.String(), `"alert":true`) {
				t.Errorf("an alert:\n%s", r.logs)
			}
			for sql, want := range map[string]int{
				"SELECT count(*) FROM agent_turn WHERE run_id = $1":                                      c.turns,
				"SELECT count(*) FROM agent_action WHERE run_id = $1 AND status = 'applied'":             0,
				"SELECT count(*) FROM agent_run WHERE id = $1 AND status = 'cancelled' AND exit IS NULL": 1,
			} {
				if n := r.Count(sql, r.run.ID); n != want {
					t.Errorf("%s: %d, want %d", sql, n, want)
				}
			}
			if n := r.wire.count(); n != c.asked {
				t.Errorf("%d requests, want %d", n, c.asked)
			}
		})
	}
}

// A workflow that was started for another run than its own id says does nothing
// (ADR-012-E4). The converter refuses the foreign id, with the alert, before
// the host's own check sees it.
func TestStartedForAnotherRun(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{})
	p, err := converter.GetDefaultDataConverter().ToPayload(workerguard.AgentInput{RunID: aitest.TenantB})
	if err != nil {
		t.Fatal(err)
	}
	r.f.Start(r.id(), workerguard.AgentWorkflowType, r.run.Tenant.String(), p)
	r.f.AwaitTaskFailures(1)
	if !strings.Contains(r.logs.String(), `"alert":true`) {
		t.Error("no alert")
	}
	if n := r.scheduled(PrepareActivity); n != 0 || r.Count("SELECT count(*) FROM agent_run WHERE id = $1 AND status = 'starting'", r.run.ID) != 1 {
		t.Errorf("%d activities ran, or the run changed", n)
	}
}
