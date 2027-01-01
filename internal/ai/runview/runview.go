package runview

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/entityactions/actionstore"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

// ErrNotFound means that to the reader there is no such AI run.
var ErrNotFound = errors.New("runview: not found")

// Reader reads AI runs in one tenant transaction for one reader.
type Reader struct {
	Tx     pgx.Tx
	Tenant uuid.UUID
	// Runs judges the workflow runs for the same reader.
	Runs *workflowruns.Reader
	// Readable reports whether the reader may open the record, which has to be
	// of the type entity.
	Readable func(ctx context.Context, entity string, record uuid.UUID) (bool, error)

	readable map[string]bool
}

// Run is an AI run that the reader may see. At OutcomeHidden only the fields of
// Shown may be given to them.
type Run struct {
	Shown
	Level Level
	// The rest is for Full alone.
	Outcome Outcome

	record         uuid.UUID
	entity         string
	autonomy       string
	modelID        uuid.UUID
	modelVersion   int
	chainHead      []byte
	temporalID     string
	stepID         uuid.UUID
	version        *uuid.UUID
	retried        *bool // nil: not recorded
	chain          bool
	starterVersion []uuid.UUID
	starterStep    []uuid.UUID
}

// Shown is what both levels get.
type Shown struct {
	ID uuid.UUID
	// Workflow is the workflow run's id and Step the key of the AI step, as the
	// workflow run's page has them.
	Workflow     uuid.UUID
	Step         string
	AgentKey     string
	AgentVersion int
	CreatedAt    time.Time
}

// Outcome is what came of a run.
type Outcome struct {
	Status   string
	ClosedAt *time.Time
	Exit     *string
	// Applied is nil if it wasn't recorded, as for a stopped run.
	Applied *bool
	// CostMicros is nil if the cost is unknown.
	CostMicros *int64
}

// The judgement uses agent_run's own copies of the version, the starters and
// whether the run is a retry, never workflow_ref, whose row goes 30 days after its run closed (D-13-20).
const runSelect = `
SELECT id, workflow_id, step_id, subject_record_id, agent_key, agent_version, created_at,
       status, closed_at, exit, applied_count > 0, cost_micros,
       autonomy, model_config_id, model_config_version, chain_head,
       definition_version_id, starter_version_ids IS NOT NULL AND starter_step_ids IS NOT NULL, starter_version_ids, starter_step_ids, is_retry
FROM agent_run
WHERE tenant_id = $1`

func scanRun(row pgx.CollectableRow) (*Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.temporalID, &r.stepID, &r.record, &r.AgentKey, &r.AgentVersion, &r.CreatedAt,
		&r.Outcome.Status, &r.Outcome.ClosedAt, &r.Outcome.Exit, &r.Outcome.Applied, &r.Outcome.CostMicros,
		&r.autonomy, &r.modelID, &r.modelVersion, &r.chainHead,
		&r.version, &r.chain, &r.starterVersion, &r.starterStep, &r.retried)
	return &r, err
}

// runs returns the runs that cond, on $2, selects, oldest first, each with its
// level, the hidden ones included.
func (r *Reader) runs(ctx context.Context, cond string, arg any) ([]*Run, error) {
	rows, err := r.Tx.Query(ctx, runSelect+` AND `+cond+` ORDER BY created_at, id`, r.Tenant, arg)
	if err != nil {
		return nil, fmt.Errorf("runview: read runs: %w", err)
	}
	runs, err := pgx.CollectRows(rows, scanRun)
	if err != nil {
		return nil, fmt.Errorf("runview: read runs: %w", err)
	}
	for _, run := range runs {
		if err := r.judge(ctx, run); err != nil {
			return nil, err
		}
	}
	return runs, nil
}

// judge sets the run's level and, unless it is hidden, its Workflow and Step.
func (r *Reader) judge(ctx context.Context, run *Run) error {
	tenant, workflow, ok := workerguard.InterpreterRunOf(run.temporalID)
	if !ok || tenant != r.Tenant {
		return nil
	}
	version, seen, err := r.Runs.Judge(ctx, run.version, run.chain, run.starterVersion, run.starterStep)
	if err != nil || version == nil {
		return err
	}
	step, ok := version.StepKey(run.stepID)
	if !ok {
		return nil
	}
	mask, err := r.Runs.MaskOf(ctx, version.Entity)
	if err != nil {
		return err
	}
	readable, err := r.mayOpen(ctx, version.Entity, run.record)
	if err != nil {
		return err
	}
	if run.Level = LevelOf(seen, run.retried, step, mask, readable); run.Level != Hidden {
		run.Workflow, run.Step, run.entity = workflow, step, version.Entity
	}
	return nil
}

// mayOpen asks Readable once for each record.
func (r *Reader) mayOpen(ctx context.Context, entity string, record uuid.UUID) (bool, error) {
	key := entity + "/" + record.String()
	if ok, known := r.readable[key]; known {
		return ok, nil
	}
	ok, err := r.Readable(ctx, entity, record)
	if err != nil {
		return false, err
	}
	if r.readable == nil {
		r.readable = map[string]bool{}
	}
	r.readable[key] = ok
	return ok, nil
}

// Get returns the run, or ErrNotFound, whatever the reason.
func (r *Reader) Get(ctx context.Context, id uuid.UUID) (*Run, error) {
	runs, err := r.runs(ctx, `id = $2`, id)
	if err != nil {
		return nil, err
	}
	if len(runs) == 0 || runs[0].Level == Hidden {
		return nil, ErrNotFound
	}
	return runs[0], nil
}

// OfWorkflow returns the AI runs of a workflow run that the reader may see,
// oldest first.
func (r *Reader) OfWorkflow(ctx context.Context, workflow uuid.UUID) ([]*Run, error) {
	runs, err := r.runs(ctx, `workflow_id = $2`, workerguard.WorkflowID(r.Tenant, outbox.InterpreterKind, workflow))
	if err != nil {
		return nil, err
	}
	var out []*Run
	for _, run := range runs {
		if run.Level != Hidden {
			out = append(out, run)
		}
	}
	return out, nil
}

// OfRecord returns the ids of the record's AI runs that the reader may see in
// full, and whether those are all of its AI runs.
func (r *Reader) OfRecord(ctx context.Context, record uuid.UUID) (full []uuid.UUID, all bool, err error) {
	runs, err := r.runs(ctx, `subject_record_id = $2`, record)
	if err != nil {
		return nil, false, err
	}
	for _, run := range runs {
		if run.Level == Full {
			full = append(full, run.ID)
		}
	}
	return full, len(full) == len(runs), nil
}

// Detail is the rest of a run that the reader may see in full.
type Detail struct {
	Autonomy     string
	ModelVersion int
	// Model is the tenant's own model and InstallationModel the installation's
	// name for one of its own; one of them is nil.
	Model, InstallationModel *string
	InputTokens              int64
	OutputTokens             int64
	// TextExpired: the texts of the turns were purged.
	TextExpired   bool
	Turns         []Turn
	Actions       []Action
	Suggestions   []Suggestion
	ChainHead     *string // in hex
	ChainVerified bool
}

// Turn is one exchange with the model. Messages, Reply, Finish and Failure are
// nil once its text was purged.
type Turn struct {
	No         int       `json:"turn_no"`
	Role       string    `json:"role"`
	CreatedAt  time.Time `json:"created_at"`
	TokensIn   int64     `json:"tokens_in"`
	TokensOut  int64     `json:"tokens_out"`
	LatencyMS  int64     `json:"latency_ms"`
	CostMicros *int64    `json:"cost_micros"`
	Reported   bool      `json:"reported"`
	Messages   []Message `json:"messages"`
	Reply      *Message  `json:"reply"`
	Finish     *string   `json:"finish"`
	Failure    *string   `json:"failure"`
}

// Action is something the agent proposed or did.
type Action struct {
	CallNo    int       `json:"call_no"`
	Name      string    `json:"name"`
	Title     *string   `json:"title"`
	Status    string    `json:"status"`
	Policy    string    `json:"policy"`
	Gate      *string   `json:"gate"`
	CreatedAt time.Time `json:"created_at"`
}

// Suggestion is an action that waited for a person.
type Suggestion struct {
	ID        uuid.UUID  `json:"id"`
	CallNo    int        `json:"call_no"`
	Status    string     `json:"status"`
	ExpiresAt time.Time  `json:"expires_at"`
	DecidedAt *time.Time `json:"decided_at"`
	DecidedBy *Person    `json:"decided_by"`
}

// Person is who decided.
type Person struct {
	ID          uuid.UUID `json:"id"`
	DisplayName *string   `json:"display_name"`
}

// Detail reads the rest of run, which Get returned at Full. For any other level
// it is ErrNotFound.
func (r *Reader) Detail(ctx context.Context, run *Run) (*Detail, error) {
	if run.Level != Full {
		return nil, ErrNotFound
	}
	d := &Detail{Autonomy: run.autonomy, ModelVersion: run.modelVersion}
	err := r.Tx.QueryRow(ctx, `SELECT model, installation_model FROM ai_model_config WHERE tenant_id = $1 AND id = $2 AND version = $3`,
		r.Tenant, run.modelID, run.modelVersion).Scan(&d.Model, &d.InstallationModel)
	if err != nil {
		return nil, fmt.Errorf("runview: read the model: %w", err)
	}
	if err := r.turns(ctx, run, d); err != nil {
		return nil, err
	}
	if d.Actions, err = r.actions(ctx, run); err != nil {
		return nil, err
	}
	d.Suggestions, err = r.suggestions(ctx, run)
	return d, err
}

func (r *Reader) turns(ctx context.Context, run *Run, d *Detail) error {
	rows, err := r.Tx.Query(ctx, `
SELECT turn_no, role, created_at, tokens_in, tokens_out, latency_ms, cost_micros, reported, content::text, content_hash, prev_hash, hash
FROM agent_turn WHERE tenant_id = $1 AND run_id = $2 ORDER BY turn_no`, r.Tenant, run.ID)
	if err != nil {
		return fmt.Errorf("runview: read turns: %w", err)
	}
	defer rows.Close()
	d.Turns = []Turn{}
	var links []link
	for rows.Next() {
		var (
			t                         Turn
			content                   *string
			contentHash, prev, stored []byte
		)
		if err := rows.Scan(&t.No, &t.Role, &t.CreatedAt, &t.TokensIn, &t.TokensOut, &t.LatencyMS, &t.CostMicros, &t.Reported,
			&content, &contentHash, &prev, &stored); err != nil {
			return fmt.Errorf("runview: read turns: %w", err)
		}
		t.CreatedAt = t.CreatedAt.UTC()
		if content == nil {
			d.TextExpired = true
		} else if err := t.read([]byte(*content)); err != nil {
			return fmt.Errorf("%w: turn %d of run %s", err, t.No, run.ID)
		}
		d.InputTokens += t.TokensIn
		d.OutputTokens += t.TokensOut
		d.Turns = append(d.Turns, t)
		// The table checks that each hash has 32 bytes.
		links = append(links, link{
			row: agent.TurnRow{
				Tenant: r.Tenant, Run: run.ID, No: t.No, Role: t.Role, ContentHash: agent.Hash(contentHash), TokensIn: t.TokensIn,
				TokensOut: t.TokensOut, LatencyMS: t.LatencyMS, CostMicros: t.CostMicros, Reported: t.Reported, CreatedAt: t.CreatedAt,
			},
			prev: agent.Hash(prev), hash: agent.Hash(stored),
		})
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("runview: read turns: %w", err)
	}
	if run.chainHead != nil {
		head := hex.EncodeToString(run.chainHead)
		d.ChainHead = &head
	}
	if d.ChainVerified, err = verify(links, run.chainHead); err != nil {
		return fmt.Errorf("runview: check the turns of run %s: %w", run.ID, err)
	}
	return nil
}

func (r *Reader) actions(ctx context.Context, run *Run) ([]Action, error) {
	rows, err := r.Tx.Query(ctx, `
SELECT call_no, kind, status, policy, gate, created_at
FROM agent_action WHERE tenant_id = $1 AND run_id = $2 ORDER BY call_no`, r.Tenant, run.ID)
	if err != nil {
		return nil, fmt.Errorf("runview: read actions: %w", err)
	}
	out, err := pgx.AppendRows([]Action{}, rows, func(row pgx.CollectableRow) (a Action, err error) {
		err = row.Scan(&a.CallNo, &a.Name, &a.Status, &a.Policy, &a.Gate, &a.CreatedAt)
		a.CreatedAt = a.CreatedAt.UTC()
		return a, err
	})
	if err != nil {
		return nil, fmt.Errorf("runview: read actions: %w", err)
	}
	if len(out) == 0 {
		return out, nil
	}
	titles, err := r.titles(ctx, run.entity)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if t := titles[out[i].Name]; t != "" {
			out[i].Title = &t
		}
	}
	return out, nil
}

// titles are the titles of the actions the record type has now, by action key.
func (r *Reader) titles(ctx context.Context, entity string) (map[string]string, error) {
	v, err := actionstore.Store{}.Newest(ctx, r.Tx, entity)
	if errors.Is(err, actionstore.ErrNotFound) {
		return nil, nil //nolint:nilnil // the type has no actions, so no titles
	}
	if err != nil {
		return nil, fmt.Errorf("runview: read the titles of actions: %w", err)
	}
	var doc struct {
		Actions map[string]struct {
			Title string `json:"title"`
		} `json:"actions"`
	}
	if err := json.Unmarshal(v.Document, &doc); err != nil {
		return nil, fmt.Errorf("runview: read the titles of actions: %w", err)
	}
	out := make(map[string]string, len(doc.Actions))
	for key, a := range doc.Actions {
		out[key] = a.Title
	}
	return out, nil
}

func (r *Reader) suggestions(ctx context.Context, run *Run) ([]Suggestion, error) {
	rows, err := r.Tx.Query(ctx, `
SELECT s.id, s.call_no, s.status, s.expires_at, s.decided_at, s.decided_by, p.display_name
FROM ai_suggestion s LEFT JOIN principals p ON p.tenant_id = s.tenant_id AND p.id = s.decided_by
WHERE s.tenant_id = $1 AND s.run_id = $2 ORDER BY s.call_no`, r.Tenant, run.ID)
	if err != nil {
		return nil, fmt.Errorf("runview: read suggestions: %w", err)
	}
	out, err := pgx.AppendRows([]Suggestion{}, rows, func(row pgx.CollectableRow) (s Suggestion, err error) {
		var (
			by   *uuid.UUID
			name *string
		)
		err = row.Scan(&s.ID, &s.CallNo, &s.Status, &s.ExpiresAt, &s.DecidedAt, &by, &name)
		s.ExpiresAt = s.ExpiresAt.UTC()
		if s.DecidedAt != nil {
			at := s.DecidedAt.UTC()
			s.DecidedAt = &at
		}
		if by != nil {
			s.DecidedBy = &Person{ID: *by, DisplayName: name}
		}
		return s, err
	})
	if err != nil {
		return nil, fmt.Errorf("runview: read suggestions: %w", err)
	}
	return out, nil
}
