//go:build integration

package adkhost

import (
	"context"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/model/fake"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// ADR-012-E8: whether AI is on, and its region, are checked before every model
// call. The numbers are those of the erratum's table of tests; 11 is navalint's
// modelcall.

// What an administrator saves while an agent works.
const (
	aiOff     = "UPDATE tenant_ai_settings SET opt_in = false WHERE tenant_id = $1"
	aiOn      = "UPDATE tenant_ai_settings SET opt_in = true WHERE tenant_id = $1"
	aiUnset   = "DELETE FROM tenant_ai_settings WHERE tenant_id = $1"
	aiOnlyUS  = "UPDATE tenant_ai_settings SET residency = 'us' WHERE tenant_id = $1"
	aiOnlyEU  = "UPDATE tenant_ai_settings SET residency = 'eu' WHERE tenant_id = $1"
	anyRegion = "UPDATE tenant_ai_settings SET residency = NULL WHERE tenant_id = $1"
)

func (r *rig) save(tenant uuid.UUID, sql string) { r.Unchecked(sql, tenant) }

// aiRig is a rig of a tenant with AI on in any region, and so is tenant B.
func aiRig(t *testing.T, db *aitest.Database, s step, script ...fake.Step) *rig {
	t.Helper()
	db.T = t
	for _, id := range []uuid.UUID{aitest.TenantA, aitest.TenantB} {
		db.Unchecked(aiUnset, id)
		db.Unchecked("INSERT INTO tenant_ai_settings (tenant_id, opt_in) VALUES ($1, true)", id)
	}
	return newRig(t, db, s, script...)
}

// inRegion are a customer's own model and one of the installation, in region.
func inRegion(t *testing.T, region string) map[string]step {
	t.Helper()
	own, offered := step{}, step{models: installation(t, region), config: "base_url = NULL, model = NULL, installation_model = 'small'"}
	if region != "" {
		own.config = "region = '" + region + "'"
		offered.config += ", " + own.config
	}
	return map[string]step{"own model": own, "installation model": offered}
}

// wantEnd: the run failed for this reason after so many requests.
func (r *rig) wantEnd(failure agent.Failure, requests int) {
	r.T.Helper()
	if got := r.failure(); got != failure {
		r.T.Errorf("failed with %q, want %q", got, failure)
	}
	if n := r.wire.count(); n != requests {
		r.T.Errorf("%d requests, want %d", n, requests)
	}
}

// Tests 1 and 2.
func TestE8SettingsBetweenTwoTurns(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		region       string // of the model
		before, save string
		want         agent.Failure
	}{
		"off":                            {"eu", "", aiOff, agent.FailNotOptedIn},
		"no settings":                    {"eu", "", aiUnset, agent.FailNotOptedIn},
		"another region":                 {"eu", aiOnlyEU, aiOnlyUS, agent.FailNoModel},
		"a region, the model has none":   {"", "", aiOnlyEU, agent.FailNoModel},
		"the model's region":             {"eu", "", aiOnlyEU, ""},
		"any region again":               {"eu", aiOnlyEU, anyRegion, ""},
		"any region, the model has none": {"", "", anyRegion, ""},
	} {
		for kind, s := range inRegion(t, c.region) {
			t.Run(name+"/"+kind, func(t *testing.T) {
				script := []fake.Step{read("a")}
				if c.want == "" {
					script = append(script, says("ok"))
				}
				r := aiRig(t, db, s, script...)
				if c.before != "" {
					r.save(aitest.TenantA, c.before)
				}
				r.tools.reading = func() { r.save(aitest.TenantA, c.save) }
				r.start()
				if c.want == "" {
					r.ended(workerguard.ExitNext, 0)
					r.wantEnd("", 2)
					return
				}
				r.ended(workerguard.ExitOnError, 0)
				r.wantEnd(c.want, 1)
				r.chain()
			})
		}
	}
}

// Test 3: each retry of a request is checked again.
func TestE8OffBeforeARetry(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := aiRig(t, db, step{}, fails(model.CodeUpstream))
	r.wire.Provider = &stoppingModel{r.wire.Provider, func() { r.save(aitest.TenantA, aiOff) }}
	r.start().ended(workerguard.ExitOnError, 0)
	r.wantEnd(agent.FailNotOptedIn, 1)
}

// silent doesn't answer the first call, which ends only with its context.
type silent struct {
	model.Provider
	asked func()
	again bool
}

func (m *silent) Chat(ctx context.Context, req model.ChatRequest) (model.ChatResponse, error) {
	if m.again {
		return m.Provider.Chat(ctx, req)
	}
	m.again = true
	m.asked()
	<-ctx.Done()
	return model.ChatResponse{}, ctx.Err()
}

// Test 3b: the worker dies while the model is silent, so nothing of the call is
// recorded. The next attempt is refused, and the lost one counts as sent.
func TestE8OffDuringASilentCall(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := aiRig(t, db, step{config: priced})
	gone, cancel := context.WithCancel(r.as())
	r.wire.Provider = &silent{Provider: r.wire.Provider, asked: func() { r.save(aitest.TenantA, aiOff); cancel() }}
	turns := agent.Turns{Runs: r.runs, Provider: r.wire, Tools: r.tools}
	// As if the worker had died with the call: its record is undone.
	before := r.usage()
	if _, err := turns.Ask(gone, r.run, agent.Question{}); err == nil {
		t.Fatal("a silent model answered")
	}
	r.Unchecked("UPDATE agent_run SET usage = $2::text::jsonb || '{\"open_micros\": 7}' WHERE id = $1", r.run.ID, before)
	r.start().ended(workerguard.ExitOnError, 0)
	r.wantEnd(agent.FailNotOptedIn, 1)
	if n := r.Count("SELECT (usage ->> 'limit_micros')::int FROM agent_run WHERE id = $1", r.run.ID); n != 7 {
		t.Errorf("the lost call counts %d towards the cost, want 7", n)
	}
}

func (r *rig) usage() (raw string) {
	r.T.Helper()
	if err := r.Super.QueryRow(context.Background(), "SELECT usage::text FROM agent_run WHERE id = $1", r.run.ID).Scan(&raw); err != nil {
		r.T.Fatal(err)
	}
	return raw
}

// Tests 4 and 5: a reply that was on its way is stored and used.
func TestE8OffDuringACall(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, reply := range map[string]fake.Step{"a suggestion": propose("a"), "the final answer": says("ok")} {
		t.Run(name, func(t *testing.T) {
			r := aiRig(t, db, step{config: priced}, tokens(reply, 3, 4))
			r.wire.Provider = &stoppingModel{r.wire.Provider, func() { r.save(aitest.TenantA, aiOff) }}
			r.start()
			applied := 0
			if name == "a suggestion" {
				r.decide(true)
				applied = 1
			}
			r.ended(workerguard.ExitNext, applied)
			r.wantEnd("", 1)
			if n := r.Count("SELECT count(*) FROM agent_turn WHERE run_id = $1 AND cost_micros = 7", r.run.ID); n != 1 {
				t.Errorf("%d turns stored with their cost, want 1", n)
			}
			r.chain()
		})
	}
}

// Test 6: a person decides while AI is off.
func TestE8DecisionWhileOff(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		proposals int
		earlier   bool // an action ran before, with AI on
		accept    bool
		exit      workerguard.Exit
		applied   int
		failure   agent.Failure
	}{
		"none left, accepted":                          {1, false, true, workerguard.ExitNext, 1, ""},
		"none left, rejected":                          {1, false, false, workerguard.ExitOnRejected, 0, ""},
		"none left, rejected after an action that ran": {2, true, false, workerguard.ExitNext, 1, ""},
		"may suggest again, accepted":                  {2, false, true, workerguard.ExitOnError, 1, agent.FailNotOptedIn},
		"may suggest again, rejected":                  {2, false, false, workerguard.ExitOnError, 0, agent.FailNotOptedIn},
	} {
		t.Run(name, func(t *testing.T) {
			script := []fake.Step{propose("a")}
			if c.earlier {
				script = append(script, propose("b"))
			}
			r := aiRig(t, db, step{proposals: c.proposals}, script...).start()
			if c.earlier {
				r.decide(true)
			}
			r.f.AwaitTimer()
			r.save(aitest.TenantA, aiOff)
			r.decide(c.accept)
			r.ended(c.exit, c.applied)
			r.wantEnd(c.failure, len(script))
			ran := 0
			for _, got := range r.tools.Calls() {
				if strings.HasPrefix(got.Name, agent.ProposePrefix) {
					ran++
				}
			}
			if ran != c.applied {
				t.Errorf("the actions ran %d times, want %d", ran, c.applied)
			}
		})
	}
}

// Test 7: only the value at the moment of a call counts.
func TestE8OffAndOnAgain(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := aiRig(t, db, step{proposals: 2}, propose("a"), after(`"rejected"`, propose("b"))).start()
	r.f.AwaitTimer()
	r.save(aitest.TenantA, aiOff)
	r.save(aitest.TenantA, aiOn)
	r.decide(false)
	r.decide(true)
	r.ended(workerguard.ExitNext, 1)
	r.wantEnd("", 2)
}

// Tests 8 and 9: the settings are the run's tenant's.
func TestE8SettingsOfTheOtherTenant(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	for name, c := range map[string]struct {
		tenant uuid.UUID
		save   string
		want   agent.Failure
	}{
		"B is off":          {aitest.TenantB, aiOff, ""},
		"B has no settings": {aitest.TenantB, aiUnset, ""},
		"B's region":        {aitest.TenantB, aiOnlyUS, ""},
		"A is off":          {aitest.TenantA, aiOff, agent.FailNotOptedIn},
		"A has no settings": {aitest.TenantA, aiUnset, agent.FailNotOptedIn},
	} {
		t.Run(name, func(t *testing.T) {
			var script []fake.Step
			if c.want == "" {
				script = append(script, says("ok"))
			}
			r := aiRig(t, db, step{}, script...)
			r.save(c.tenant, c.save)
			r.start()
			if c.want == "" {
				r.ended(workerguard.ExitNext, 0)
				r.wantEnd("", 1)
				return
			}
			r.ended(workerguard.ExitOnError, 0)
			r.wantEnd(c.want, 0)
		})
	}
}

// Test 10: the run never moves to another model, and is judged by its own.
func TestE8AnotherModelInTheNewRegion(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)
	r := aiRig(t, db, step{config: "region = 'eu'"}, read("a"))
	r.tools.reading = func() {
		r.Unchecked("UPDATE ai_model_config SET state = 'superseded' WHERE tenant_id = $1", aitest.TenantA)
		r.Unchecked(`INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, region, created_by)
			VALUES ($1, $1, 2, 'triage', 'ai.openai_compatible', 'https://us.example.test/v1', 'other', 'us', $1)`, aitest.TenantA)
		r.save(aitest.TenantA, aiOnlyUS)
	}
	r.start().ended(workerguard.ExitOnError, 0)
	r.wantEnd(agent.FailNoModel, 1)
}
