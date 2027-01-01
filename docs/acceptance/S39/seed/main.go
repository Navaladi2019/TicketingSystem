// Command seed prints the SQL that gives the S39 kit its AI runs (TICK-1358).
// Nothing can start an AI step before S40, so the kit writes the rows that the
// engine will write. Like S85's, it is run by its file name, because docs/ isn't
// part of the Go module. It connects to nothing: scripts/acceptance/s39.sh pipes
// the SQL to psql.
//
//	seed -run RUN -tenant ID -admin ID -type-id ID -type KEY -at TIME -tickets ID,ID,ID,ID,ID
//
// RUN is the kit's run, 8 hex digits. Every id below starts with it, so that the
// Bruno folder S39-kit (docs/acceptance/guide/build/kits_s39.py) can build the
// same ids. The tickets are those of the runs, in the order of runs().
//
// Each transaction has the database role and the tenant that the platform's own
// write has, so the rows pass the same policies, grants and triggers. Only the
// purge of the expired run is done as the superuser: its 30 days aren't over.
package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/chain"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// The kinds of id: the last two digits are the kind and the run's number.
const (
	kindAIRun = iota + 1
	kindWorkflowRun
	kindSuggestion
	kindConfig // 1 the workflow, 2 its version, 3 the agent, 4 and 5 the models
)

// aiRun is one AI run, on a ticket of its own.
type aiRun struct {
	what     string
	rejected bool // by a person; else they accepted it and the action ran
	unpriced bool // its model has no price
	expired  bool // its texts are gone
}

func runs() []aiRun {
	return []aiRun{{what: "accepted"}, {what: "rejected", rejected: true}, {what: "expired", expired: true}, {what: "unpriced", unpriced: true}, {what: "tampered"}}
}

// contents are a run's two turns in the form of turnContent in
// internal/ai/agent. NEVER marks what nobody gets, S39-SALARY what only a reader
// from whom nothing is hidden gets.
func contents() []string {
	return []string{
		`{"messages": [{"role": "system", "text": "Suggest a plan."}, {"role": "user", "text": "Laptop broken. Salary: S39-SALARY"}],
 "reply": {"role": "assistant", "tool_calls": [{"id": "c1", "name": "set_plan", "arguments": {"text": "Replace the laptop"}, "provider_data": {"sig": "NEVER-PROVIDER"}}]},
 "finish": "tool_calls", "model_source": {"hash": "NEVER-HASH", "entered_by": "NEVER-WHO", "response_model": "NEVER-MODEL", "system_fingerprint": "NEVER-PRINT"}}`,
		`{"messages": [{"role": "tool", "text": "{\"ok\":true}", "tool_call_id": "c1"}],
 "reply": {"role": "assistant", "text": "I suggested a new laptop."}, "finish": "stop", "model_source": {"hash": "NEVER-HASH"}}`,
	}
}

type seed struct {
	run, typeKey          string
	tenant, admin, typeID uuid.UUID
	at                    time.Time
	tickets               []uuid.UUID
	steps                 map[string]uuid.UUID
	out                   bytes.Buffer
}

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	fs := flag.NewFlagSet("seed", flag.ContinueOnError)
	s := &seed{}
	fs.StringVar(&s.run, "run", "", "the kit's run, 8 hex digits")
	fs.StringVar(&s.typeKey, "type", "", "key of the tickets' type")
	fs.TextVar(&s.tenant, "tenant", uuid.Nil, "tenant id")
	fs.TextVar(&s.admin, "admin", uuid.Nil, "id of the person who decides")
	fs.TextVar(&s.typeID, "type-id", uuid.Nil, "id of the tickets' type")
	fs.TextVar(&s.at, "at", time.Time{}, "when the runs started")
	tickets := fs.String("tickets", "", "ticket ids, separated by commas")
	if err := fs.Parse(args); err != nil {
		return err
	}
	for id := range strings.SplitSeq(*tickets, ",") {
		t, err := uuid.Parse(id)
		if err != nil {
			return fmt.Errorf("-tickets: %w", err)
		}
		s.tickets = append(s.tickets, t)
	}
	if !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(s.run) || s.tenant == uuid.Nil || s.admin == uuid.Nil || s.typeID == uuid.Nil ||
		s.at.IsZero() || s.typeKey == "" || len(s.tickets) != len(runs()) {
		return errors.New("every flag is needed, and one ticket for each run")
	}
	if err := s.config(); err != nil {
		return err
	}
	for i, r := range runs() {
		if err := s.aiRun(i+1, r); err != nil {
			return fmt.Errorf("%s: %w", r.what, err)
		}
	}
	_, err := s.out.WriteTo(os.Stdout)
	return err
}

func (s *seed) id(kind, n int) uuid.UUID {
	return uuid.MustParse(fmt.Sprintf("%s-0039-4000-8000-0000000000%d%d", s.run, kind, n))
}

// tx is one transaction as the role, in the tenant.
func (s *seed) tx(role string, statements ...string) {
	fmt.Fprintf(&s.out, "BEGIN;\nSET LOCAL ROLE %s;\nSET LOCAL app.tenant_id = %s;\n%s;\nCOMMIT;\n", role, lit(s.tenant), strings.Join(statements, ";\n"))
}

// insert is an INSERT of one row. The values are SQL.
func insert(table string, columns ...[2]string) string {
	names, values := make([]string, len(columns)), make([]string, len(columns))
	for i, c := range columns {
		names[i], values[i] = c[0], c[1]
	}
	return "INSERT INTO " + table + " (" + strings.Join(names, ", ") + ")\nVALUES (" + strings.Join(values, ", ") + ")"
}

// lit is a value as an SQL literal.
func lit(v any) string {
	switch v := v.(type) {
	case nil:
		return "NULL"
	case []byte:
		return `'\x` + hex.EncodeToString(v) + `'::bytea`
	case agent.Hash:
		return lit(v[:])
	case time.Time:
		return lit(v.UTC().Format(time.RFC3339Nano))
	case *int64:
		if v == nil {
			return "NULL"
		}
		return fmt.Sprint(*v)
	case int, int64, bool:
		return fmt.Sprint(v)
	}
	return "'" + strings.ReplaceAll(fmt.Sprint(v), "'", "''") + "'"
}

// config is the workflow with an AI step, the agent and the two models, as
// nava_app publishes them, each with its audit entry. Publish itself refuses an
// AI step before S40. The models are superseded: no job uses them, and a run
// keeps the version it was pinned to.
func (s *seed) config() error {
	body := fmt.Sprintf(`{"format": "nava.workflow/v1",
 "trigger": {"on": "record.created", "entity": %q, "when": {"field": {"path": "/flow", "op": "eq", "value": "ai"}}},
 "start": "think", "steps": [
  {"key": "think", "type": "agent", "agent": {"key": %q, "version": 3}, "autonomy": "apply", "apply": {"actions": ["set_plan"]},
   "approval_timeout": "P5D", "next": "done", "on_rejected": "done", "on_timeout": "done", "on_error": "done"},
  {"key": "done", "type": "end"}]}`, s.typeKey, s.agentKey())
	parsed, err := def.Parse([]byte(body))
	if err != nil {
		return err
	}
	if s.steps, err = def.AssignStepIDs(parsed, nil); err != nil {
		return err
	}
	stepIDs, err := json.Marshal(s.steps)
	if err != nil {
		return err
	}
	workflow, sum := s.id(kindConfig, 1), sha256.Sum256([]byte(body))
	statements := []string{
		insert("workflow_definitions", [2]string{"tenant_id", lit(s.tenant)}, [2]string{"id", lit(workflow)}, [2]string{"key", lit("s39k_assist_" + s.run)},
			[2]string{"entity_definition_id", lit(s.typeID)}, [2]string{"current_version", "1"}, [2]string{"created_by", lit(s.admin)}),
		insert("workflow_definition_versions", [2]string{"tenant_id", lit(s.tenant)}, [2]string{"id", lit(s.id(kindConfig, 2))}, [2]string{"definition_id", lit(workflow)},
			[2]string{"version", "1"}, [2]string{"body", lit(body)}, [2]string{"body_sha256", lit(sum[:])}, [2]string{"step_ids", lit(string(stepIDs))},
			[2]string{"trigger_on", "'record.created'"}, [2]string{"trigger_entity_definition_id", lit(s.typeID)}, [2]string{"published_by", lit(s.admin)}),
		s.configEntry(subjects.WorkflowDefinition, workflow, sum),
		insert("agent_version", [2]string{"tenant_id", lit(s.tenant)}, [2]string{"agent_key", lit(s.agentKey())}, [2]string{"version", "3"},
			[2]string{"id", lit(s.id(kindConfig, 3))}, [2]string{"source", "'tenant'"}, [2]string{"spec", "'{}'"}),
		s.configEntry(subjects.AgentVersion, s.id(kindConfig, 3), sha256.Sum256([]byte("{}"))),
	}
	for n, price := range map[int]string{4: "2000000", 5: "NULL"} {
		statements = append(statements,
			insert("ai_model_config", [2]string{"tenant_id", lit(s.tenant)}, [2]string{"id", lit(s.id(kindConfig, n))}, [2]string{"version", "2"},
				[2]string{"role", lit(fmt.Sprintf("s39k_%d_%s", n, s.run))}, [2]string{"adapter", "'ai.openai_compatible'"},
				[2]string{"base_url", "'https://models.example.test/v1'"}, [2]string{"model", "'kit-model'"},
				[2]string{"price_input_micros", price}, [2]string{"price_output_micros", price},
				[2]string{"state", "'superseded'"}, [2]string{"created_by", lit(s.admin)}),
			s.configEntry(subjects.AIModelConfig, s.id(kindConfig, n), sha256.Sum256([]byte(price))))
	}
	s.tx("nava_app", statements...)
	return nil
}

func (s *seed) agentKey() string { return "s39k_" + s.run }

// aiRun writes one AI run from its start to its end: a workflow run at its AI
// step, two turns, one proposed action, a person's decision, and the end.
func (s *seed) aiRun(n int, r aiRun) error {
	var (
		id, workflow, version = s.id(kindAIRun, n), s.id(kindWorkflowRun, n), s.id(kindConfig, 2)
		ticket                = s.tickets[n-1]
		think, done           = s.steps["think"], s.steps["done"]
		tenant                = [2]string{"tenant_id", lit(s.tenant)}
		model                 = s.id(kindConfig, 4)
	)
	if r.unpriced {
		model = s.id(kindConfig, 5)
	}
	s.tx("nava_app", insert("workflow_ref", tenant, [2]string{"outbox_id", lit(workflow)}, [2]string{"record_id", lit(ticket)},
		[2]string{"kind", lit(outbox.InterpreterKind)}, [2]string{"created_at", lit(s.at)}, [2]string{"definition_version_id", lit(version)},
		[2]string{"definition_id", lit(s.id(kindConfig, 1))}, [2]string{"step_id", lit(think)},
		[2]string{"starter_version_ids", "'{}'"}, [2]string{"starter_step_ids", "'{}'"}))

	secretKey := make([]byte, 32)
	if _, err := rand.Read(secretKey); err != nil {
		return err
	}
	key, err := secret.NewValue(secretKey)
	if err != nil {
		return err
	}
	statements := []string{
		insert("workflow_walk_log", tenant, [2]string{"run_id", lit(workflow)}, [2]string{"walk_step_id", lit(think)}, [2]string{"at", lit(s.at)},
			[2]string{"steps", lit("{" + think.String() + "}")}),
		insert("agent_run", tenant, [2]string{"id", lit(id)}, [2]string{"run_key", lit("s39k:" + id.String())},
			[2]string{"workflow_id", lit(workerguard.WorkflowID(s.tenant, outbox.InterpreterKind, workflow))}, [2]string{"step_id", lit(think)},
			[2]string{"subject_record_id", lit(ticket)}, [2]string{"agent_key", lit(s.agentKey())}, [2]string{"agent_version", "3"},
			[2]string{"model_config_id", lit(model)}, [2]string{"model_config_version", "2"}, [2]string{"status", "'starting'"},
			[2]string{"autonomy", "'apply'"}, [2]string{"usage", `'{"note": "NEVER-COUNTERS"}'`}, [2]string{"definition_version_id", lit(version)},
			[2]string{"starter_version_ids", "'{}'"}, [2]string{"starter_step_ids", "'{}'"}, [2]string{"is_retry", "false"}, [2]string{"created_at", lit(s.at)}),
		insert("agent_run_key", tenant, [2]string{"run_id", lit(id)}, [2]string{"key", lit(secretKey)}),
	}
	var (
		prev  agent.Hash
		total int64
	)
	for i, content := range contents() {
		contentHash, err := agent.ContentHash(key, i, []byte(content))
		if err != nil {
			return err
		}
		row := agent.TurnRow{Tenant: s.tenant, Run: id, No: i, Role: "assistant", ContentHash: contentHash, TokensIn: int64(100 + i), TokensOut: 10,
			LatencyMS: 1500, Reported: true, CreatedAt: s.at.Add(time.Duration(i)*time.Second + 5*time.Microsecond)}
		if !r.unpriced { // 2 per token, as the model's price says
			cost := 2 * (row.TokensIn + row.TokensOut)
			row.CostMicros = &cost
			total += cost
		}
		hash, err := row.Hash(prev)
		if err != nil {
			return err
		}
		statements = append(statements, insert("agent_turn", tenant, [2]string{"run_id", lit(id)}, [2]string{"turn_no", lit(i)}, [2]string{"role", lit(row.Role)},
			[2]string{"content", lit(content)}, [2]string{"content_hash", lit(contentHash)}, [2]string{"prev_hash", lit(prev)}, [2]string{"hash", lit(hash)},
			[2]string{"tokens_in", lit(row.TokensIn)}, [2]string{"tokens_out", lit(row.TokensOut)}, [2]string{"latency_ms", lit(row.LatencyMS)},
			[2]string{"cost_micros", lit(row.CostMicros)}, [2]string{"reported", lit(row.Reported)}, [2]string{"created_at", lit(row.CreatedAt)}))
		prev = hash
	}
	statements = append(statements,
		insert("agent_action", tenant, [2]string{"run_id", lit(id)}, [2]string{"call_no", "1"}, [2]string{"kind", "'set_plan'"},
			[2]string{"target", `'{"x": "NEVER-TARGET"}'`}, [2]string{"policy", "'needs_approval'"}, [2]string{"gate", "'person'"},
			[2]string{"idempotency_key", lit("NEVER-KEY:" + id.String())}, [2]string{"created_at", lit(s.at.Add(2 * time.Second))}),
		insert("ai_suggestion", tenant, [2]string{"id", lit(s.id(kindSuggestion, n))}, [2]string{"run_id", lit(id)}, [2]string{"call_no", "1"},
			[2]string{"payload", `'{"reason": "NEVER-PAYLOAD"}'`}, [2]string{"expires_at", "now() + interval '5 days'"}),
		fmt.Sprintf("UPDATE agent_run SET status = 'waiting', chain_head = %s WHERE id = %s", lit(prev), lit(id)))
	s.tx("nava_worker", statements...)

	decision, action, exit, applied := "accepted", "applied", workerguard.ExitNext, 1
	if r.rejected {
		decision, action, exit, applied = "rejected", "void", workerguard.ExitOnRejected, 0
	}
	s.tx("nava_app", fmt.Sprintf("UPDATE ai_suggestion SET status = %s, decided_by = %s, decided_at = now() WHERE id = %s",
		lit(decision), lit(s.admin), lit(s.id(kindSuggestion, n))))
	cost := "NULL"
	if !r.unpriced {
		cost = lit(total)
	}
	s.tx("nava_worker",
		fmt.Sprintf("UPDATE agent_action SET status = %s WHERE run_id = %s", lit(action), lit(id)),
		fmt.Sprintf("UPDATE agent_run SET status = 'succeeded', exit = %s, applied_count = %d, cost_micros = %s, closed_at = now() WHERE id = %s",
			lit(exit), applied, cost, lit(id)),
		insert("workflow_walk_log", tenant, [2]string{"run_id", lit(workflow)}, [2]string{"walk_step_id", lit(done)}, [2]string{"at", lit(s.at.Add(time.Minute))},
			[2]string{"from_step_id", lit(think)}, [2]string{"from_exit", lit(workerguard.ExitID(exit))}, [2]string{"steps", lit("{" + done.String() + "}")}),
		fmt.Sprintf("UPDATE workflow_ref SET step_id = %s, closed_at = now(), outcome = 'completed' WHERE outbox_id = %s", lit(done), lit(workflow)))

	// Every ticket has an action that a person ran. An accepted one has two
	// more: what the person accepted, which has that person as its source, and
	// one that the AI ran itself.
	if err := s.actionEntry(ticket, audit.SourceUser, ""); err != nil {
		return err
	}
	if !r.rejected {
		for _, source := range []audit.Source{audit.SourceUser, audit.SourceAI} {
			if err := s.actionEntry(ticket, source, id.String()); err != nil {
				return err
			}
		}
	}
	if r.expired { // what nava_purge does once the retention is over
		fmt.Fprintf(&s.out, `BEGIN;
UPDATE agent_turn SET content = NULL WHERE tenant_id = %[1]s AND run_id = %[2]s;
UPDATE agent_action SET target = NULL WHERE tenant_id = %[1]s AND run_id = %[2]s;
UPDATE ai_suggestion SET payload = NULL WHERE tenant_id = %[1]s AND run_id = %[2]s;
DELETE FROM agent_run_key WHERE tenant_id = %[1]s AND run_id = %[2]s;
COMMIT;
`, lit(s.tenant), lit(id))
	}
	return nil
}

func (s *seed) configEntry(subject subjects.Type, id uuid.UUID, content [32]byte) string {
	return insert("audit_log", [2]string{"tenant_id", lit(s.tenant)}, [2]string{"id", lit(uuid.New())}, [2]string{"domain", lit(audit.DomainConfig)},
		[2]string{"action", lit(audit.ActionPublish)}, [2]string{"subject_type", lit(subject)}, [2]string{"subject_id", lit(id)}, [2]string{"version_after", "1"},
		[2]string{"actor_principal_id", lit(s.admin)}, [2]string{"source", lit(audit.SourceUser)}, [2]string{"content_sha256", lit(content[:])},
		[2]string{"envelope_version", lit(int(chain.EnvelopeV2))})
}

// actionEntry is the audit entry of one action on the ticket. aiRun is its
// ai_run_id, "" for none (the contract with TICK-1360).
func (s *seed) actionEntry(ticket uuid.UUID, source audit.Source, aiRun string) error {
	value := map[string]any{"action": "set_plan", "document_version": 1, "outcome": "ran", "started": []string{}, "refused": []string{}, "inputs": map[string]any{}}
	if aiRun != "" {
		value["ai_run_id"] = aiRun
	}
	diff, err := json.Marshal([]map[string]any{{"op": "add", "path": "/action_run", "value": value}})
	if err != nil {
		return err
	}
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return err
	}
	sum := chain.DiffSHA256(salt, diff)
	actor := [2]string{"actor_principal_id", lit(s.admin)}
	ref := "NULL"
	if source == audit.SourceAI {
		actor, ref = [2]string{"actor_system", "'ai'"}, lit(uuid.New())
	}
	s.tx("nava_app", insert("audit_log", [2]string{"tenant_id", lit(s.tenant)}, [2]string{"id", lit(uuid.New())}, [2]string{"domain", lit(audit.DomainRecord)},
		[2]string{"action", lit(audit.ActionRun)}, [2]string{"subject_type", lit(subjects.ActionRun)}, [2]string{"subject_id", lit(ticket)},
		[2]string{"version_before", "1"}, [2]string{"version_after", "2"}, actor, [2]string{"source", lit(source)}, [2]string{"source_ref", ref},
		[2]string{"diff_sha256", lit(sum[:])}, [2]string{"diff", lit(string(diff))}, [2]string{"diff_salt", lit(salt[:])},
		[2]string{"envelope_version", lit(int(chain.EnvelopeV2))}))
	return nil
}
