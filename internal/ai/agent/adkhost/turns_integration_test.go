//go:build integration

package adkhost

import (
	"bytes"
	"context"
	"encoding/json"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.temporal.io/googleadk"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// failure is why the run failed, from the log.
func (r *rig) failure() agent.Failure {
	m := regexp.MustCompile(`"failure":"([a-z_]*)"`).FindAllStringSubmatch(r.logs.String(), -1)
	if m == nil {
		return "not logged"
	}
	return agent.Failure(m[len(m)-1][1])
}

// same is a reading call that always has the same arguments.
func same(id string) fake.Step {
	return calls(fake.ToolCall{ID: id, Name: "get_subject", Arguments: json.RawMessage(`{"b":1, "a":2}`)})
}

func read(id string) fake.Step { return calls(call(id, "get_subject")) }

func fails(code model.ErrorCode) fake.Step { return fake.Step{Reply: fake.Reply{Error: code}} }

// tokens sets what the reply is billed for.
func tokens(s fake.Step, in, out int64) fake.Step {
	s.Reply.InputTokens, s.Reply.OutputTokens = in, out
	return s
}

// One micro-unit for each token.
const priced = "price_input_micros = 1000000, price_output_micros = 1000000"

// Every limit and every way a turn can fail (RFC-030 D34, D-13-22): what the
// model is asked, and the reason. An empty reason is a run that did not fail.
func TestLimitsAndFailures(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	length := says("cut off")
	length.Reply.Finish = model.FinishLength
	again := calls(fake.ToolCall{ID: "z", Name: "get_subject", Arguments: json.RawMessage(`{"a":2.0,"b":1}`)})
	for name, c := range map[string]struct {
		step
		script []fake.Step
		want   agent.Failure
	}{
		"turns, at the limit":        {step{budget: `{"max_turns":2}`}, []fake.Step{read("a"), says("ok")}, ""},
		"turns, over it":             {step{budget: `{"max_turns":2}`}, []fake.Step{read("a"), read("b")}, agent.FailMaxTurns},
		"tool calls, at the limit":   {step{budget: `{"max_tool_calls":2}`}, []fake.Step{read("a"), read("b"), says("ok")}, ""},
		"tool calls, over it":        {step{budget: `{"max_tool_calls":2}`}, []fake.Step{read("a"), read("b"), read("c")}, agent.FailMaxToolCalls},
		"tool calls of one reply":    {step{budget: `{"max_tool_calls":1}`}, []fake.Step{calls(call("a", "get_subject"), call("b", "get_subject"))}, agent.FailMaxToolCalls},
		"input tokens":               {step{budget: `{"max_input_tokens":3}`}, nil, agent.FailMaxInputTokens},
		"cost, at the limit":         {step{budget: `{"max_cost":200}`, config: priced}, []fake.Step{tokens(says("ok"), 100, 100)}, ""},
		"cost, over it":              {step{budget: `{"max_cost":200}`, config: priced}, []fake.Step{tokens(says("ok"), 100, 101)}, agent.FailMaxCost},
		"cost, over it with a turn":  {step{budget: `{"max_cost":200}`, config: priced}, []fake.Step{tokens(read("a"), 100, 99)}, agent.FailMaxCost},
		"free, and no cost allowed":  {step{budget: `{"max_cost":0}`, config: "price_input_micros = 0, price_output_micros = 0"}, []fake.Step{says("ok")}, ""},
		"unknown price, a max_cost":  {step{budget: `{"max_cost":200}`}, nil, agent.FailUnknownPrice},
		"unknown price, no max_cost": {step{}, []fake.Step{says("ok")}, ""},
		"timeouts reach max_cost":    {step{budget: `{"max_cost":5000}`, config: priced}, []fake.Step{fails(model.CodeTimeout), fails(model.CodeTimeout)}, agent.FailMaxCost},
		"504s reach max_cost":        {step{budget: `{"max_cost":5000}`, config: priced}, []fake.Step{fails(model.CodeUpstream), fails(model.CodeUpstream)}, agent.FailMaxCost},
		"three attempts":             {step{}, []fake.Step{fails(model.CodeUpstream), fails(model.CodeTimeout), fails(model.CodeUpstream)}, agent.FailModelUnavailable},
		"the third attempt answers":  {step{}, []fake.Step{fails(model.CodeUpstream), fails(model.CodeTimeout), says("ok")}, ""},
		"a 4xx isn't retried":        {step{}, []fake.Step{fails(model.CodeBadRequest)}, agent.FailModelRefused},
		"malformed isn't retried":    {step{}, []fake.Step{fails(model.CodeSchema)}, agent.FailSchema},
		"cut off":                    {step{}, []fake.Step{length}, agent.FailLength},
		"a third equal call":         {step{}, []fake.Step{same("x"), same("y"), again}, agent.FailRepeatedCall},
		"two equal calls":            {step{}, []fake.Step{same("x"), same("y"), says("ok")}, ""},
		"another call in between":    {step{}, []fake.Step{same("x"), same("y"), read("a"), again, says("ok")}, ""},
		"a call id twice":            {step{}, []fake.Step{read("a"), read("a")}, agent.FailSchema},
		"an empty answer":            {step{}, []fake.Step{{}}, agent.FailNoAnswer},
		"a tool in the final answer": {step{schema: `{"type":"object"}`}, []fake.Step{says("done"), read("a")}, agent.FailSchema},
		"no actions":                 {step{none: true}, nil, agent.FailNoActions},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, c.step, c.script...).start()
			want := workerguard.ExitNext
			if c.want != "" {
				want = workerguard.ExitOnError
			}
			r.ended(want, 0)
			if got := r.failure(); got != c.want {
				t.Errorf("failed with %q, want %q", got, c.want)
			}
			if n := r.wire.count(); n != len(c.script) {
				t.Errorf("%d requests, want %d", n, len(c.script))
			}
			r.chain()
		})
	}
}

// The third equal proposal is stopped also if the runs before it were other
// runs of the workflow.
func TestRepeatedProposalAcrossContinueAsNew(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	p := func(id string) fake.Step {
		return calls(fake.ToolCall{ID: id, Name: "propose_triage", Arguments: json.RawMessage(`{"a":1}`)})
	}
	r := newRig(t, db, step{proposals: 5, history: 12}, p("a"), p("b"), p("c")).start()
	r.decide(false)
	r.decide(false)
	r.ended(workerguard.ExitOnError, 0)
	if r.failure() != agent.FailRepeatedCall || len(r.histories()) < 2 {
		t.Errorf("failed with %q after %d runs", r.failure(), len(r.histories()))
	}
	if n := r.Count("SELECT count(*) FROM agent_action WHERE run_id = $1", r.run.ID); n != 2 {
		t.Errorf("%d actions stored, want 2", n)
	}
}

// chain checks the run's hash chain as a reader without the key does
// (ADR-012-E6 E6-3).
func (r *rig) chain() {
	r.T.Helper()
	rows, err := r.Super.Query(context.Background(), `SELECT turn_no, role, content_hash, prev_hash, hash, tokens_in, tokens_out, latency_ms, cost_micros, reported, created_at
		FROM agent_turn WHERE run_id = $1 ORDER BY turn_no`, r.run.ID)
	if err != nil {
		r.T.Fatal(err)
	}
	type stored struct {
		row                 agent.TurnRow
		content, prev, hash []byte
	}
	turns, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (s stored, err error) {
		s.row.Tenant, s.row.Run = r.run.Tenant, r.run.ID
		err = row.Scan(&s.row.No, &s.row.Role, &s.content, &s.prev, &s.hash, &s.row.TokensIn, &s.row.TokensOut, &s.row.LatencyMS, &s.row.CostMicros, &s.row.Reported, &s.row.CreatedAt)
		copy(s.row.ContentHash[:], s.content)
		return s, err
	})
	if err != nil {
		r.T.Fatal(err)
	}
	var prev agent.Hash
	for _, s := range turns {
		hash, err := s.row.Hash(prev)
		if err != nil {
			r.T.Fatal(err)
		}
		if !bytes.Equal(s.prev, prev[:]) || !bytes.Equal(s.hash, hash[:]) {
			r.T.Errorf("the chain breaks at turn %d", s.row.No)
		}
		prev = hash
	}
	var head []byte
	if err := r.Super.QueryRow(context.Background(), "SELECT chain_head FROM agent_run WHERE id = $1", r.run.ID).Scan(&head); err != nil {
		r.T.Fatal(err)
	}
	if len(turns) > 0 && !bytes.Equal(head, prev[:]) {
		r.T.Error("chain_head is not the last turn's hash")
	}
}

// ADR-012-E6 tests 1 and 13: the chain holds after the text is gone, and two
// equal turns have different content hashes. An unknown cost stays unknown.
func TestTurnsAreStored(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, same("x"), same("y"), says("ok")).start()
	r.ended(workerguard.ExitNext, 0)
	if n := r.Count("SELECT count(DISTINCT content_hash) FROM agent_turn WHERE run_id = $1", r.run.ID); n != 3 {
		t.Errorf("%d different content hashes, want 3", n)
	}
	if n := r.Count(`SELECT count(*) FROM agent_turn t JOIN agent_run r ON r.id = t.run_id WHERE r.id = $1 AND (t.cost_micros IS NOT NULL OR r.cost_micros IS NOT NULL)`, r.run.ID); n != 0 {
		t.Error("an unknown cost was stored as a number")
	}
	r.Unchecked("UPDATE agent_turn SET content = NULL WHERE run_id = $1", r.run.ID)
	r.chain()

	r = newRig(t, db, step{config: priced}, tokens(read("a"), 10, 5), fails(model.CodeUpstream), tokens(says("ok"), 20, 5)).start()
	r.ended(workerguard.ExitNext, 0)
	if n := r.Count("SELECT cost_micros::int FROM agent_run WHERE id = $1", r.run.ID); n != 40 {
		t.Errorf("the run cost %d, want 40", n)
	}
	if n := r.Count("SELECT (usage ->> 'attempts')::int FROM agent_run WHERE id = $1", r.run.ID); n != 3 {
		t.Errorf("%d attempts counted, want 3", n)
	}
	r.chain()
}

// Tools and an output schema are never in one request (TICK-1342): the text
// answer is asked for once more, as a turn of its own.
func TestFinalAnswer(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	const schema = `{"type":"object","properties":{"note":{"type":"string"}},"required":["note"],"additionalProperties":false}`
	final := fake.Step{Expect: fake.Expect{LastRole: model.RoleUser, Tools: []string{}}, Reply: fake.Reply{Text: `{"note":"` + secretText + `"}`}}
	r := newRig(t, db, step{schema: schema}, read("a"), says("done"), final).start()
	r.ended(workerguard.ExitNext, 0)
	last := r.wire.sent[2]
	if last.OutputSchema == nil || len(last.Tools) != 0 || len(last.Messages) != 6 {
		t.Errorf("the last request has a schema: %v, %d tools and %d messages", last.OutputSchema != nil, len(last.Tools), len(last.Messages))
	}
	if out := r.tools.Outputs(); len(out) != 1 || string(out[0].Answer) != final.Reply.Text {
		t.Errorf("the gate got %d outputs", len(out))
	}
	if last.MaxOutputTokens != def.MaxOutputTokens {
		t.Errorf("at most %d output tokens", last.MaxOutputTokens)
	}

	// It counts as a turn.
	r = newRig(t, db, step{schema: schema, budget: `{"max_turns":1,"max_output_tokens":77}`}, says("done")).start()
	r.ended(workerguard.ExitOnError, 0)
	if r.failure() != agent.FailMaxTurns || r.wire.sent[0].MaxOutputTokens != 77 {
		t.Errorf("failed with %q, at most %d output tokens", r.failure(), r.wire.sent[0].MaxOutputTokens)
	}

	// Without a schema the text itself is the answer.
	r = newRig(t, db, step{}, says("done")).start()
	r.ended(workerguard.ExitNext, 0)
	if out := r.tools.Outputs(); len(out) != 1 || string(out[0].Answer) != toJSON(t, "done "+secretText) {
		t.Errorf("the gate got %v", len(out))
	}
	r = newRig(t, db, step{decision: agent.DecisionRefuse}, says("done")).start()
	r.ended(workerguard.ExitOnError, 0)
	if r.failure() != agent.FailGateRefused {
		t.Errorf("failed with %q", r.failure())
	}
}

const offered = `currency: EUR
regions: [eu, us]
installation_models:
  - {name: small, region: %s, address: "https://one.example.test/v1", model: m1}
`

func installation(t *testing.T, region string) *settings.Installation {
	t.Helper()
	in, err := settings.ParseInstallation([]byte(strings.Replace(offered, "%s", region, 1)))
	if err != nil {
		t.Fatal(err)
	}
	return in
}

// A run asks the model it started with, or none (D-13-21).
func TestPinnedModel(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	const row = "base_url = NULL, model = NULL, installation_model = 'small', region = 'eu', price_input_micros = NULL, price_output_micros = NULL"
	for name, after := range map[string]*settings.Installation{"moved": installation(t, "us"), "removed": {}, "unchanged": installation(t, "eu")} {
		t.Run(name, func(t *testing.T) {
			in := installation(t, "eu")
			script := []fake.Step{read("a")}
			if name == "unchanged" {
				script = append(script, says("ok"))
			}
			r := newRig(t, db, step{models: in, config: row}, script...)
			r.tools.reading = func() { *in = *after }
			r.start()
			if name == "unchanged" {
				r.ended(workerguard.ExitNext, 0)
				return
			}
			r.ended(workerguard.ExitOnError, 0)
			if r.failure() != agent.FailModelGone || r.wire.count() != 1 {
				t.Errorf("failed with %q after %d requests", r.failure(), r.wire.count())
			}
		})
	}
	t.Run("the job gets another model", func(t *testing.T) {
		r := newRig(t, db, step{}, read("a"), says("ok"))
		r.tools.reading = func() {
			r.Unchecked("UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = $1", aitest.TenantA)
			r.Unchecked(`INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by)
				VALUES ($1, $1, 2, 'triage', 'ai.openai_compatible', 'https://other.example.test/v1', 'other', $1)`, aitest.TenantA)
		}
		r.start().ended(workerguard.ExitNext, 0)
		for i, req := range r.wire.sent {
			if req.Model.Name != "m" || req.Model.BaseURL != "https://models.example.test/v1" {
				t.Errorf("request %d went to %s", i, req.Model.BaseURL)
			}
		}
	})
}

// The span of a turn names the model by its config's id and version: a tenant
// types its model's name, so the name is never there.
func TestTurnSpanNamesTheModelConfig(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, says("ok"))
	r.create()
	ended := tracetest.NewSpanRecorder()
	ctx, span := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(ended)).Tracer("test").Start(r.as(), "RunActivity:turn")
	turns := agent.Turns{Runs: r.runs, Provider: r.wire, Tools: r.tools}
	if _, err := turns.Ask(ctx, r.run, agent.Question{}); err != nil {
		t.Fatal(err)
	}
	span.End()
	want := []attribute.KeyValue{telemetry.ModelConfigIDKey.String(aitest.TenantA.String()), telemetry.ModelConfigVersionKey.Int(1)}
	if got := ended.Ended()[0].Attributes(); !slices.Equal(got, want) {
		t.Errorf("the turn's span has %v, want %v", got, want)
	}
}

// What jsonb can't hold never reaches PostgreSQL, whose error would quote it.
func TestAnswerThatCantBeStored(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, bad := range map[string]string{
		"NUL":            `{"x":"` + secretText + `\u0000"}`,
		"half surrogate": `{"x":"` + secretText + `\ud800"}`,
		"a key twice":    `{"` + secretText + `":1,"` + secretText + `":2}`,
		"a huge number":  `{"` + secretText + `":1e400}`,
	} {
		for _, field := range []string{"arguments", "provider data"} {
			t.Run(name+" in "+field, func(t *testing.T) {
				c := fake.ToolCall{ID: "a", Name: "get_subject", Arguments: json.RawMessage(`{}`)}
				if field == "arguments" {
					c.Arguments = json.RawMessage(bad)
				} else {
					c.ProviderData = json.RawMessage(bad)
				}
				r := newRig(t, db, step{config: priced}, tokens(calls(c), 7, 7)).start()
				r.ended(workerguard.ExitOnError, 0)
				if r.failure() != agent.FailSchema || r.wire.count() != 1 {
					t.Errorf("failed with %q after %d requests", r.failure(), r.wire.count())
				}
				if n := r.Count("SELECT cost_micros::int FROM agent_run WHERE id = $1", r.run.ID); n != 14 {
					t.Errorf("the run cost %d, want 14", n)
				}
				r.chain()
			})
		}
	}
}

// ADR-012-A4 CI-7: we write which model answered, and the model can't.
func TestModelSource(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	source := func(s step, answer fake.Step) (hash, by string, named, print *string) {
		r := newRig(t, db, s, answer).start()
		r.ended(workerguard.ExitNext, 0)
		if err := r.Super.QueryRow(t.Context(), `SELECT content #>> '{model_source,hash}', content #>> '{model_source,entered_by}',
			content #>> '{model_source,response_model}', content #>> '{model_source,system_fingerprint}' FROM agent_turn WHERE run_id = $1`, r.run.ID).
			Scan(&hash, &by, &named, &print); err != nil {
			t.Fatal(err)
		}
		return hash, by, named, print
	}
	forged := fake.Step{Reply: fake.Reply{Text: `{"model_source":{"hash":"forged"}}`, Model: "m-2027", SystemFingerprint: "fp"}}
	at := func(url, name string) step { return step{config: "base_url = '" + url + "', model = '" + name + "'"} }
	hash, by, named, print := source(at("https://models.example.test/v1", "m"), forged)
	if len(hash) != 64 || by != "tenant" || named == nil || *named != "m-2027" || print == nil || *print != "fp" {
		t.Errorf("stored %s, %s, %s, %s", hash, by, show(named), show(print))
	}
	long := says("ok")
	long.Reply.Model, long.Reply.SystemFingerprint = strings.Repeat("m", 201), "a\x00b"
	if got, _, named, print := source(at("HTTPS://Models.Example.test:443/v1/", "m"), long); got != hash || named != nil || print != nil {
		t.Errorf("another spelling of the address: %s, %s, %s", got, show(named), show(print))
	}
	seen := []string{hash}
	for name, s := range map[string]step{
		"address":  at("https://models.example.test/v2", "m"),
		"model":    at("https://models.example.test/v1", "m2"),
		"operator": {models: installation(t, "eu"), config: "base_url = NULL, model = NULL, installation_model = 'small', region = 'eu'"},
	} {
		got, by, _, _ := source(s, says("ok"))
		if slices.Contains(seen, got) || (by == "operator") != (name == "operator") {
			t.Errorf("another %s: the same hash, or entered by %s", name, by)
		}
		seen = append(seen, got)
	}
}

// --- decisions ----------------------------------------------------------------

func TestGateRefusal(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{decision: agent.DecisionRefuse, proposals: 3}, propose("a"))
	r.tools.Gate = "out_of_scope"
	r.start().ended(workerguard.ExitOnError, 0)
	if n := r.Count("SELECT count(*) FROM agent_action WHERE run_id = $1 AND status = 'void' AND gate = 'out_of_scope'", r.run.ID); n != 1 || r.failure() != agent.FailGateRefused {
		t.Errorf("%d refused actions stored, failed with %q", n, r.failure())
	}
	if len(r.tools.Calls()) != 0 {
		t.Error("the action ran")
	}
}

// ADR-012-A3 T14: an action runs without a person only if the step may act and
// none of its actions is missing here.
func TestActsAlone(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		step
		asks bool
	}{
		"act":                     {step{autonomy: def.AutonomyAct, decision: agent.DecisionRun}, false},
		"act, an action left out": {step{autonomy: def.AutonomyAct, decision: agent.DecisionRun, leftOut: true}, true},
		"suggest":                 {step{autonomy: def.AutonomySuggest, decision: agent.DecisionRun}, true},
		"act, the gate suggests":  {step{autonomy: def.AutonomyAct, decision: agent.DecisionSuggest}, true},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, c.step, propose("a")).start()
			if c.asks {
				r.decide(true)
			}
			r.ended(workerguard.ExitNext, 1)
			if n := r.Count("SELECT count(*) FROM ai_suggestion WHERE run_id = $1", r.run.ID); (n == 1) != c.asks {
				t.Errorf("%d suggestions", n)
			}
		})
	}
}

// ADR-012-E5: a timer only wakes. The database says when the wait is over.
func TestApprovalTimeout(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	// With 12 a run has reached the limit when its timer fires. It must expire
	// the suggestion then: if it continued as new first, every run would.
	for name, history := range map[string]int{"one run": 0, "continued as new": 12} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, step{proposals: 3, timeout: "P1D", history: history}, propose("a")).start()
			r.f.AwaitTimer()
			r.f.FireTimers() // early
			r.f.AwaitTimer()
			r.wake() // for nothing
			r.f.AwaitTimer()
			if n := r.Count("SELECT count(*) FROM ai_suggestion WHERE run_id = $1 AND status = 'pending' AND expires_at - now() BETWEEN interval '23 hours' AND interval '25 hours'", r.run.ID); n != 1 {
				t.Fatal("the suggestion doesn't wait for a day")
			}
			r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
			r.f.FireTimers()
			r.ended(workerguard.ExitOnTimeout, 0)
		})
	}
}

// A wake that finds the time already over expires the suggestion at once: the
// shortest timer would make it a second late.
func TestWakeAfterTheTimeout(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, history := range map[string]int{"one run": 0, "continued as new": 12} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, step{history: history}, propose("a")).start()
			r.f.AwaitTimer()
			r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
			r.wake()
			r.ended(workerguard.ExitOnTimeout, 0) // and no timer fired
		})
	}
}

// The database decides when the time is over. While its clock is behind, each
// attempt to expire waits for a timer, so there is no tight loop.
func TestTimeoutWhileTheDatabasesClockIsBehind(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, propose("a")).start()
	r.f.AwaitTimer()
	r.Unchecked("UPDATE ai_suggestion SET expires_at = now() + interval '1 hour' WHERE run_id = $1", r.run.ID)
	r.f.LockIdle()
	r.f.Ahead = 2 * time.Hour
	r.f.Mu.Unlock()
	r.wake()
	for n := 1; n <= 3; n++ {
		r.f.AwaitTimer()
		h := r.f.History()
		if d := h[len(h)-1].GetTimerStartedEventAttributes().GetStartToFireTimeout().AsDuration(); d != minTimer {
			t.Fatalf("waits %s after attempt %d, want %s", d, n, minTimer)
		}
		if got := r.scheduled(ExpireActivity); got != n {
			t.Fatalf("%d attempts to expire before timer %d, want %d", got, n, n)
		}
		if n == 3 {
			r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
		}
		r.f.FireTimers()
	}
	r.ended(workerguard.ExitOnTimeout, 0)
}

// N wakes that wait together cost one read of the rows.
func TestManyWakesOneRead(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, propose("a")).start()
	r.f.AwaitTimer()
	before := r.scheduled(DecisionsActivity)
	r.wakes(5)
	r.f.AwaitTimer()
	if n := r.scheduled(DecisionsActivity) - before; n != 1 {
		t.Errorf("5 wakes read the rows %d times, want once", n)
	}
	r.decide(true)
	r.ended(workerguard.ExitNext, 1)
}

// A repeated proposal gets the stored answer, whatever the gate says now
// (review of #1664): the first attempt's result is lost, and the gate changes
// its answer in between.
func TestProposalKeepsItsFirstAnswer(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		first, then agent.Decision
		autonomy    def.Autonomy
		asks        bool
		want        workerguard.Exit
		failure     agent.Failure
	}{
		"suggest, then refuse": {agent.DecisionSuggest, agent.DecisionRefuse, "", true, workerguard.ExitNext, ""},
		"refuse, then suggest": {agent.DecisionRefuse, agent.DecisionSuggest, "", false, workerguard.ExitOnError, agent.FailGateRefused},
		"refuse, then run":     {agent.DecisionRefuse, agent.DecisionRun, def.AutonomyAct, false, workerguard.ExitOnError, agent.FailGateRefused},
		"run, then suggest":    {agent.DecisionRun, agent.DecisionSuggest, def.AutonomyAct, false, workerguard.ExitNext, ""},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t, db, step{decision: c.first, autonomy: c.autonomy}, propose("a"))
			r.f.Lose = func(name string, attempt int32) bool {
				if name != ProposeActivity || attempt > 1 {
					return false
				}
				r.tools.Decision = c.then
				return true
			}
			r.start()
			if c.asks {
				r.decide(true)
			}
			applied, suggestions := 1, 0
			if c.want != workerguard.ExitNext {
				applied = 0
			}
			if c.asks {
				suggestions = 1
			}
			r.ended(c.want, applied)
			if r.failure() != c.failure {
				t.Errorf("failed with %q, want %q", r.failure(), c.failure)
			}
			if n := r.Count("SELECT count(*) FROM ai_suggestion WHERE run_id = $1", r.run.ID); n != suggestions {
				t.Errorf("%d suggestions, want %d", n, suggestions)
			}
			if n := len(r.tools.Outputs()); n != 1 {
				t.Errorf("the gate was asked %d times, want once", n)
			}
		})
	}
}

// A refused or finished action never gets a suggestion that a person could
// accept, also if two attempts race past the first look.
func TestStageKeepsARefusal(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{})
	r.Unchecked(`INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, idempotency_key, status)
		VALUES ($1, $2, 0, 'triage', '{}', 'needs_approval', 'k0', 'void'), ($1, $2, 1, 'triage', '{}', 'auto', 'k1', 'staged')`, r.run.Tenant, r.run.ID)
	for no := range 2 {
		if _, err := r.runs.Stage(r.as(), r.run, r.step, agent.Staged{CallNo: no, Action: "triage", Target: json.RawMessage(`{}`), Payload: json.RawMessage(`{}`), Wait: 60}); err == nil {
			t.Errorf("call %d was staged for a person", no)
		}
	}
	if n := r.Count("SELECT count(*) FROM ai_suggestion WHERE run_id = $1", r.run.ID); n != 0 {
		t.Errorf("%d suggestions", n)
	}
}

// A reading tool that failed, or says something unknown, ends the step. One
// that refuses the call tells the model why.
func TestReadStatus(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for status, fails := range map[agent.ToolStatus]bool{agent.ToolFailed: true, "new_status": true, agent.ToolApplied: true, agent.ToolRefused: false} {
		t.Run(string(status), func(t *testing.T) {
			script, want, failure := []fake.Step{read("a")}, workerguard.ExitOnError, agent.FailToolFailed
			if !fails {
				script, want, failure = append(script, after("why", says("ok"))), workerguard.ExitNext, ""
			}
			r := newRig(t, db, step{}, script...)
			r.tools.read = status
			r.start().ended(want, 0)
			if r.failure() != failure || r.wire.count() != len(script) {
				t.Errorf("failed with %q after %d requests", r.failure(), r.wire.count())
			}
		})
	}
}

// The reply has ended the run with its first call: the second isn't run.
func TestFailedCallEndsTheReply(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{}, calls(call("a", "get_subject"), call("b", "get_subject")))
	r.tools.read = agent.ToolFailed
	r.start().ended(workerguard.ExitOnError, 0)
	if got := r.toolsInTurn(); !slices.Equal(got, []string{ReadActivity}) {
		t.Errorf("tools ran as %v, want one read", got)
	}
}

// Whatever breaks in the workflow itself, the run's rows are closed, and the
// parent goes on by on_error. Here ADK refuses a tool that it gets twice.
func TestBrokenLoopEndsTheRun(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := newRig(t, db, step{})
	r.tools.Reads = []string{"get_subject", "get_subject"}
	r.start().ended(workerguard.ExitOnError, 0)
	if r.failure() != agent.FailUnavailable || !strings.Contains(r.logs.String(), "the agent's loop broke") {
		t.Errorf("failed with %q\n%s", r.failure(), r.logs)
	}
}

// --- crashes ------------------------------------------------------------------

// SP-3's crash matrix: whichever activity's answer is lost, the run ends the
// same way, the action runs once and the model is asked no more than needed.
func TestCrashEveryActivity(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	all := []string{PrepareActivity, googleadk.InvokeModelActivityName, ReadActivity, ProposeActivity, DecisionsActivity, ApplyActivity, FinishActivity}
	run := func(t *testing.T, lost ...string) {
		withData := call("b", "propose_triage")
		withData.ProviderData = json.RawMessage(`{"signature":"s"}`)
		first := call("a", "get_subject")
		first.ProviderData = json.RawMessage(`{"signature":"r"}`)
		r := newRig(t, db, step{proposals: 2, history: 30}, calls(first), calls(withData), after(`"rejected"`, propose("c")))
		r.f.Lose = func(name string, attempt int32) bool { return attempt == 1 && slices.Contains(lost, name) }
		r.start().decide(false)
		r.decide(true)
		r.ended(workerguard.ExitNext, 1)
		r.chain()
		if n := r.wire.count(); n != 3 {
			t.Errorf("%d requests, want 3", n)
		}
		if n := r.Count("SELECT count(*) FROM agent_turn WHERE run_id = $1", r.run.ID); n != 3 {
			t.Errorf("%d turns, want 3", n)
		}
		if n := r.Count("SELECT count(*) FROM agent_action WHERE run_id = $1", r.run.ID); n != 2 {
			t.Errorf("%d actions, want 2", n)
		}
	}
	for _, name := range all {
		t.Run(name, func(t *testing.T) { run(t, name) })
	}
	t.Run("all", func(t *testing.T) { run(t, all...) })
	t.Run(AnswerActivity, func(t *testing.T) {
		r := newRig(t, db, step{}, says("ok"))
		r.f.Lose = func(_ string, attempt int32) bool { return attempt == 1 }
		r.start().ended(workerguard.ExitNext, 0)
	})
	t.Run(ExpireActivity, func(t *testing.T) {
		r := newRig(t, db, step{}, propose("a"))
		r.f.Lose = func(_ string, attempt int32) bool { return attempt == 1 }
		r.start().f.AwaitTimer()
		r.Unchecked("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1", r.run.ID)
		time.Sleep(10 * time.Millisecond)
		r.f.FireTimers()
		r.ended(workerguard.ExitOnTimeout, 0)
	})
}
