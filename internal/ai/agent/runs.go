package agent

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// Runs is what an agent's run does to its own rows: it is created, it waits for
// a person and it ends (ADR-012-A3 P9; ADR-012-E4, E5; ADR-024-E1).
//
// Every method takes the tenant that the activity guard verified, and refuses a
// run of another tenant. Each is one transaction and locks in one order: the
// parent's workflow_ref row, the agent's own, agent_run, then ai_suggestion. A
// run that has ended gets workerguard.RunClosed.
type Runs struct {
	Pool *pgxpool.Pool
	// Models are the installation's. Create and Turns need them.
	Models *settings.Installation
	// Pin names the host's versions, for agent_run.loop_pin.
	Pin string
}

// ErrUnfinished is the refusal to end a run that still has an open suggestion,
// or an accepted action that hasn't run. The host settles that first.
var ErrUnfinished = errors.New("agent: the run has an open suggestion or an action still to run")

// maxWait is the longest that a step waits for people, over all its
// suggestions (ADR-012-A3 P8).
const maxWait = "30 days"

func (r Runs) tx(ctx context.Context, tenant uuid.UUID, fn func(pgx.Tx) error) error {
	if t, ok := workerguard.TenantFromContext(ctx); !ok || t != tenant {
		return workerguard.NotThisRun()
	}
	return workerguard.InTenantTx(ctx, r.Pool, fn)
}

// NewRun is what the parent starts an agent with.
type NewRun struct {
	// ParentID is the workflow id of the interpreter run, from the activity.
	ParentID string
	Step     uuid.UUID
	Agent    def.AgentRef
	Autonomy def.Autonomy
}

const (
	// FOR SHARE: a stop waits for this transaction, or this one finds the
	// parent closed (ADR-012-E4 E4-3, ADR-024-E1 E1-3).
	lockParentSQL = `SELECT closed_at IS NOT NULL FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2 FOR SHARE`

	insertRunSQL = `INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
    model_config_id, model_config_version, autonomy, definition_version_id, starter_version_ids, starter_step_ids, loop_pin, is_retry)
SELECT p.tenant_id, $3, $4, $5, $6, p.record_id, $7, $8, $9, $10, $11, p.definition_version_id, p.starter_version_ids, p.starter_step_ids, $12, p.retry_of IS NOT NULL
FROM workflow_ref p WHERE p.tenant_id = $1 AND p.outbox_id = $2
ON CONFLICT (tenant_id, run_key) DO NOTHING`

	specSQL = `SELECT spec FROM agent_version WHERE tenant_id = $1 AND agent_key = $2 AND version = $3`

	runByKeySQL = `SELECT id, closed_at IS NOT NULL FROM agent_run WHERE tenant_id = $1 AND run_key = $2`

	insertKeySQL = `INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES ($1, $2, $3) ON CONFLICT (tenant_id, run_id) DO NOTHING`

	insertAgentRefSQL = `INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind)
SELECT tenant_id, id, subject_record_id, $3 FROM agent_run WHERE tenant_id = $1 AND id = $2
ON CONFLICT (tenant_id, outbox_id) DO NOTHING`
)

// Create makes the rows of the agent that the AI step n.Step of the run
// n.ParentID starts, or finds them, and returns the agent's run (E4-3, E6-1). A
// repeat returns the same run and changes nothing.
//
// The run keeps the model that does the agent's job now (D-13-21). It returns a
// *CantStart if there is none, or the agent's version can't be used.
//
// It returns RunClosed if the parent isn't open or the agent has ended. The
// parent then asks Outcome which of the two it is.
func (r Runs) Create(ctx context.Context, n NewRun) (RunRef, error) {
	tenant, parent, ok := workerguard.InterpreterRunOf(n.ParentID)
	if !ok {
		return RunRef{}, workerguard.NoRow()
	}
	key := make([]byte, 32)
	defer clear(key)
	if _, err := rand.Read(key); err != nil {
		return RunRef{}, fmt.Errorf("agent: make the run's key: %w", err)
	}
	run := RunRef{Tenant: tenant}
	err := r.tx(ctx, tenant, func(tx pgx.Tx) error {
		if err := open(ctx, tx, lockParentSQL, tenant, parent); err != nil {
			return err
		}
		runKey := workerguard.AgentRunKey(n.ParentID, n.Step)
		// First: a repeat must find the run whatever became of its model.
		found, ended, err := runByKey(ctx, tx, &run, runKey)
		if err != nil {
			return err
		}
		if !found {
			if err := r.insert(ctx, tx, n, parent, run.Tenant, runKey); err != nil {
				return err
			}
			// Another attempt may have inserted it.
			if found, ended, err = runByKey(ctx, tx, &run, runKey); err != nil {
				return err
			}
			if !found {
				return errors.New("agent: the run was not stored")
			}
		}
		// Before the key: an ended run must not get a new one (E6-4).
		if ended {
			return workerguard.RunClosed()
		}
		if _, err := tx.Exec(ctx, insertKeySQL, tenant, run.ID, key); err != nil {
			return fmt.Errorf("agent: insert the run's key: %w", withoutDetail(err))
		}
		if _, err := tx.Exec(ctx, insertAgentRefSQL, tenant, run.ID, workerguard.AgentWorkflowType); err != nil {
			return fmt.Errorf("agent: insert the run's workflow_ref: %w", err)
		}
		return nil
	})
	if err != nil {
		return RunRef{}, err
	}
	return run, nil
}

func runByKey(ctx context.Context, tx pgx.Tx, run *RunRef, key string) (found, ended bool, err error) {
	switch err := tx.QueryRow(ctx, runByKeySQL, run.Tenant, key).Scan(&run.ID, &ended); {
	case errors.Is(err, pgx.ErrNoRows):
		return false, false, nil
	case err != nil:
		return false, false, fmt.Errorf("agent: read the run: %w", err)
	}
	return true, ended, nil
}

// insert adds the run's row unless another attempt has.
func (r Runs) insert(ctx context.Context, tx pgx.Tx, n NewRun, parent, tenant uuid.UUID, key string) error {
	var raw []byte
	switch err := tx.QueryRow(ctx, specSQL, tenant, n.Agent.Key, int64(n.Agent.Version)).Scan(&raw); {
	case errors.Is(err, pgx.ErrNoRows):
		return &CantStart{FailBadDefinition}
	case err != nil:
		return fmt.Errorf("agent: read the agent's version: %w", err)
	}
	spec, err := ParseSpec(raw)
	if err != nil {
		return &CantStart{FailBadDefinition}
	}
	_, version, err := r.Models.Resolve(ctx, tx, spec.ModelRole)
	if err != nil {
		return cantStart(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return fmt.Errorf("agent: make the run's id: %w", err)
	}
	if _, err := tx.Exec(ctx, insertRunSQL, tenant, parent, id, key, n.ParentID, n.Step,
		n.Agent.Key, int64(n.Agent.Version), version.ID, version.Number, string(n.Autonomy), r.Pin); err != nil {
		return fmt.Errorf("agent: insert the run: %w", err)
	}
	return nil
}

const beginSQL = `UPDATE agent_run SET status = 'running' WHERE tenant_id = $1 AND id = $2 AND status = 'starting'`

// Begin marks the run as running: the child's first activity.
func (r Runs) Begin(ctx context.Context, run RunRef) error {
	return r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		if err := lockRun(ctx, tx, run); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, beginSQL, run.Tenant, run.ID); err != nil {
			return fmt.Errorf("agent: begin: %w", err)
		}
		return nil
	})
}

// Offer is which of the step's actions a run may propose.
type Offer struct {
	Actions []string
	// LeftOut: the step lists more, so it only suggests.
	LeftOut bool
}

const (
	readOfferSQL = `SELECT offered_actions, actions_left_out FROM agent_run
WHERE tenant_id = $1 AND id = $2 AND offered_actions IS NOT NULL`
	saveOfferSQL = `UPDATE agent_run SET offered_actions = $3, actions_left_out = $4
WHERE tenant_id = $1 AND id = $2 AND offered_actions IS NULL`
)

// Offer asks tools once per run which actions the model may propose, stores the
// answer and returns the stored one, so a repeat gets the same.
func (r Runs) Offer(ctx context.Context, run RunRef, tools Executor) (Offer, error) {
	o, found, err := r.offer(ctx, run, nil)
	if err != nil || found {
		return o, err
	}
	// Outside a transaction: tools reads the database itself.
	actions, leftOut, err := tools.Offered(ctx, run)
	if err != nil {
		return Offer{}, err
	}
	o, _, err = r.offer(ctx, run, &Offer{Actions: actions, LeftOut: leftOut})
	return o, err
}

// offer stores answer, if there is one and the run has none, and reads what is
// stored.
func (r Runs) offer(ctx context.Context, run RunRef, answer *Offer) (o Offer, found bool, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		if err := lockRun(ctx, tx, run); err != nil {
			return err
		}
		if answer != nil {
			// An empty list is an answer, and NULL isn't.
			if _, err := tx.Exec(ctx, saveOfferSQL, run.Tenant, run.ID, append([]string{}, answer.Actions...), answer.LeftOut); err != nil {
				return fmt.Errorf("agent: store the offered actions: %w", err)
			}
		}
		switch err := tx.QueryRow(ctx, readOfferSQL, run.Tenant, run.ID).Scan(&o.Actions, &o.LeftOut); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return fmt.Errorf("agent: read the offered actions: %w", err)
		default:
			found = true
		}
		return nil
	})
	return o, found, err
}

const (
	lockAgentRefSQL = `SELECT closed_at IS NOT NULL FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2 AND kind = '` +
		workerguard.AgentWorkflowType + `' FOR UPDATE`
	lockRunSQL = `SELECT closed_at IS NOT NULL FROM agent_run WHERE tenant_id = $1 AND id = $2 FOR UPDATE`
)

// lockRun locks agent_run for a transaction that changes that row alone.
func lockRun(ctx context.Context, tx pgx.Tx, run RunRef) error {
	return open(ctx, tx, lockRunSQL, run.Tenant, run.ID)
}

// lockBoth locks the agent's workflow_ref row and then its agent_run row, which
// everything that decides on a suggestion or ends the run does first. What it
// guards must be read in a later statement: this one may have waited.
func lockBoth(ctx context.Context, tx pgx.Tx, run RunRef) error {
	if err := open(ctx, tx, lockAgentRefSQL, run.Tenant, run.ID); err != nil {
		return err
	}
	return lockRun(ctx, tx, run)
}

// open runs a query that says whether a row is closed: RunClosed if it is, and
// an error that isn't retried if there is no row.
func open(ctx context.Context, tx pgx.Tx, sql string, args ...any) error {
	var closed bool
	switch err := tx.QueryRow(ctx, sql, args...).Scan(&closed); {
	case errors.Is(err, pgx.ErrNoRows):
		return workerguard.NoRow()
	case err != nil:
		return fmt.Errorf("agent: lock the run: %w", err)
	case closed:
		return workerguard.RunClosed()
	}
	return nil
}

// withoutDetail is err without PostgreSQL's text, which can quote what was
// inserted: the run's key, or the model's text.
func withoutDetail(err error) error {
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		return errors.New("SQLSTATE " + pg.Code)
	}
	return err
}

// SuggestionStatus is ai_suggestion.status.
type SuggestionStatus string

// The statuses of a suggestion.
const (
	SuggestionPending  SuggestionStatus = "pending"
	SuggestionAccepted SuggestionStatus = "accepted"
	SuggestionRejected SuggestionStatus = "rejected"
	SuggestionTimedOut SuggestionStatus = "timed_out"
)

// Suggestion is one stored suggestion without its text.
type Suggestion struct {
	ID     uuid.UUID
	CallNo int
	Status SuggestionStatus
	// ExpiresAt is when the wait ends, by the database's clock.
	ExpiresAt time.Time
}

// Staged is a proposal that waits for a person.
type Staged struct {
	CallNo int
	// Action is the action's name, Target the call as agent_action keeps it and
	// Payload what the person sees. The last two are JSON and hold the model's
	// text.
	Action          string
	Target, Payload json.RawMessage
	Gate            string
	// Wait is the step's approval_timeout in seconds.
	Wait int32
}

const (
	insertActionSQL = `INSERT INTO agent_action (tenant_id, run_id, call_no, kind, target, policy, gate, idempotency_key)
VALUES ($1, $2, $3, $4, $5, 'needs_approval', NULLIF($6, ''), $7) ON CONFLICT (tenant_id, run_id, call_no) DO NOTHING`

	// The columns are named: a second open suggestion of the run must fail, and
	// without them it would be dropped (ADR-012-A3).
	insertSuggestionSQL = `INSERT INTO ai_suggestion (tenant_id, run_id, call_no, payload, expires_at)
SELECT r.tenant_id, r.id, a.call_no, $4, least(now() + make_interval(secs => $5), r.created_at + interval '` + maxWait + `')
FROM agent_run r JOIN agent_action a ON a.tenant_id = r.tenant_id AND a.run_id = r.id
WHERE r.tenant_id = $1 AND r.id = $2 AND a.call_no = $3 AND a.status = 'staged' AND a.policy = 'needs_approval'
ON CONFLICT (tenant_id, run_id, call_no) DO NOTHING`

	suggestionsSQL = `SELECT id, call_no, status, expires_at FROM ai_suggestion
WHERE tenant_id = $1 AND run_id = $2 ORDER BY call_no`

	holdRunSQL = `SELECT closed_at IS NOT NULL FROM agent_run WHERE tenant_id = $1 AND id = $2 FOR SHARE`
)

// Hold is the check before every write for an agent (ADR-024-E1 E1-6): it locks
// the run's row FOR SHARE in tx and returns RunClosed unless the run is open.
// Call it after the record's lock and any workflow_ref lock. A stop then waits
// for tx, or tx writes nothing.
func Hold(ctx context.Context, tx pgx.Tx, run RunRef) error {
	return open(ctx, tx, holdRunSQL, run.Tenant, run.ID)
}

// Stage stores a proposal and the suggestion that waits for a person, or finds
// them. A repeat keeps the first ExpiresAt (ADR-012-E5 E5-1). A call that is
// already stored as refused, or as one that needs nobody, gets no suggestion:
// that is an error.
func (r Runs) Stage(ctx context.Context, run RunRef, step uuid.UUID, s Staged) (Suggestion, error) {
	var out Suggestion
	err := r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		if err := Hold(ctx, tx, run); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, insertActionSQL, run.Tenant, run.ID, s.CallNo, s.Action, s.Target, s.Gate, WriteKey(run, step, s.CallNo)); err != nil {
			return fmt.Errorf("agent: store the action: %w", withoutDetail(err))
		}
		if _, err := tx.Exec(ctx, insertSuggestionSQL, run.Tenant, run.ID, s.CallNo, s.Payload, s.Wait); err != nil {
			return fmt.Errorf("agent: store the suggestion: %w", withoutDetail(err))
		}
		all, err := suggestions(ctx, tx, run)
		if err != nil {
			return err
		}
		for _, got := range all {
			if got.CallNo == s.CallNo {
				out = got
				return nil
			}
		}
		return errors.New("agent: the suggestion was not stored")
	})
	return out, err
}

// WriteKey is the idempotency key of the run's tool call callNo.
func WriteKey(run RunRef, step uuid.UUID, callNo int) string {
	return fmt.Sprintf("wf:%s:%s:%d", workerguard.WorkflowID(run.Tenant, workerguard.AgentWorkflowType, run.ID), step, callNo)
}

// Decisions reads what people have decided on the run's suggestions so far.
func (r Runs) Decisions(ctx context.Context, run RunRef) (out []Suggestion, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		out, err = suggestions(ctx, tx, run)
		return err
	})
	return out, err
}

func suggestions(ctx context.Context, tx pgx.Tx, run RunRef) ([]Suggestion, error) {
	rows, err := tx.Query(ctx, suggestionsSQL, run.Tenant, run.ID)
	if err != nil {
		return nil, fmt.Errorf("agent: read the suggestions: %w", err)
	}
	out, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Suggestion])
	if err != nil {
		return nil, fmt.Errorf("agent: read the suggestions: %w", err)
	}
	return out, nil
}

const (
	suggestionRunSQL = `SELECT run_id FROM ai_suggestion WHERE tenant_id = $1 AND id = $2`
	decideSQL        = `UPDATE ai_suggestion SET status = $4, decided_by = $5, decided_at = now()
WHERE tenant_id = $1 AND run_id = $2 AND id = $3 AND status = 'pending' AND expires_at > now()`
	expireSQL = `UPDATE ai_suggestion SET status = 'timed_out', decided_at = now()
WHERE tenant_id = $1 AND run_id = $2 AND status = 'pending' AND expires_at <= now()`
)

// Decide writes a person's decision in the caller's tenant transaction, as
// nava_app, after the caller has checked that by may decide. It returns
// RunClosed if it is too late: the run has ended, or the suggestion is decided
// or expired (ADR-012-A3 P10). It never says which.
//
// The run is the one that the suggestion's row names, so a caller can't name
// another. In the same transaction Decide sends that run its wake signal.
func Decide(ctx context.Context, tx pgx.Tx, suggestion uuid.UUID, accept bool, by uuid.UUID) error {
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return fmt.Errorf("agent: decide: %w", err)
	}
	run := RunRef{Tenant: tenant}
	switch err := tx.QueryRow(ctx, suggestionRunSQL, tenant, suggestion).Scan(&run.ID); {
	case errors.Is(err, pgx.ErrNoRows):
		return workerguard.RunClosed()
	case err != nil:
		return fmt.Errorf("agent: read the suggestion: %w", err)
	}
	switch err := lockBoth(ctx, tx, run); {
	case workerguard.IsNoRow(err): // row security hides a closed row from nava_app
		return workerguard.RunClosed()
	case err != nil:
		return err
	}
	status := SuggestionRejected
	if accept {
		status = SuggestionAccepted
	}
	tag, err := tx.Exec(ctx, decideSQL, run.Tenant, run.ID, suggestion, string(status), by)
	switch {
	case err != nil:
		return fmt.Errorf("agent: decide: %w", err)
	case tag.RowsAffected() == 0:
		return workerguard.RunClosed()
	}
	if _, err := outbox.EnqueueAgentWake(ctx, tx, run.ID, suggestion); err != nil {
		return fmt.Errorf("agent: wake the run: %w", err)
	}
	return nil
}

// Expire times the run's open suggestion out if the database says that it is
// due, and returns the suggestions as they are then. A timer that fires early
// finds nothing due: the caller waits again (ADR-012-E5 E5-1).
func (r Runs) Expire(ctx context.Context, run RunRef) (out []Suggestion, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		if err := lockBoth(ctx, tx, run); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, expireSQL, run.Tenant, run.ID); err != nil {
			return fmt.Errorf("agent: expire: %w", err)
		}
		out, err = suggestions(ctx, tx, run)
		return err
	})
	return out, err
}

const (
	// An action that may run and hasn't is still staged.
	outcomeSQL = `SELECT count(*) FILTER (WHERE a.status = 'applied'),
       coalesce(bool_or(s.status = 'rejected'), false),
       coalesce(bool_or(s.status = 'timed_out'), false),
       coalesce(bool_or(s.status = 'pending' OR (a.status = 'staged' AND (s.status = 'accepted' OR a.policy = 'auto'))), false)
FROM agent_action a
LEFT JOIN ai_suggestion s ON s.tenant_id = a.tenant_id AND s.run_id = a.run_id AND s.call_no = a.call_no
WHERE a.tenant_id = $1 AND a.run_id = $2`

	closeRefSQL = `UPDATE workflow_ref SET closed_at = now(), outcome = $3
WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NULL`
	closeRunSQL = `UPDATE agent_run SET status = $3, exit = $4, applied_count = $5, closed_at = now()
WHERE tenant_id = $1 AND id = $2 AND closed_at IS NULL`
)

// Finish ends the run and returns the path by which the workflow leaves the
// step. failed says that the run could not go on; everything else is read from
// the rows. It closes the agent's workflow_ref row and agent_run together
// (ADR-024-E1 E1-1).
//
// A repeat finds the run ended and returns the stored path. A run that was
// stopped has none: RunClosed. Unless the run failed, it refuses with
// ErrUnfinished while a suggestion is open or an accepted action hasn't run.
func (r Runs) Finish(ctx context.Context, run RunRef, failed bool) (exit workerguard.Exit, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		switch err := lockBoth(ctx, tx, run); {
		case workerguard.IsRunClosed(err):
			exit, err = storedExit(ctx, tx, exitByIDSQL, run.Tenant, run.ID)
			return err
		case err != nil:
			return err
		}
		o := Outcome{Failed: failed}
		var unfinished bool
		if err := tx.QueryRow(ctx, outcomeSQL, run.Tenant, run.ID).Scan(&o.Applied, &o.Rejected, &o.TimedOut, &unfinished); err != nil {
			return fmt.Errorf("agent: read what the run did: %w", err)
		}
		if unfinished && !failed {
			return ErrUnfinished
		}
		exit = o.Exit()
		status, outcome := "succeeded", "completed"
		if failed {
			status, outcome = "failed", "failed"
		}
		for _, c := range []struct {
			sql  string
			args []any
		}{
			{closeRefSQL, []any{run.Tenant, run.ID, outcome}},
			{closeRunSQL, []any{run.Tenant, run.ID, status, string(exit), o.Applied}},
		} {
			tag, err := tx.Exec(ctx, c.sql, c.args...)
			if err != nil {
				return fmt.Errorf("agent: end the run: %w", err)
			}
			if tag.RowsAffected() != 1 { // both are locked and open
				return errors.New("agent: a locked run was not closed")
			}
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return exit, nil
}

// Left is what Finish refuses to end a run with.
type Left struct {
	// CallNo is the proposal's, and Found is false if there is none.
	CallNo int
	Found  bool
	// Waits: nobody has decided on it yet. Otherwise the action may run and
	// hasn't.
	Waits bool
}

const leftSQL = `SELECT a.call_no, coalesce(s.status = 'pending', false)
FROM agent_action a
LEFT JOIN ai_suggestion s ON s.tenant_id = a.tenant_id AND s.run_id = a.run_id AND s.call_no = a.call_no
WHERE a.tenant_id = $1 AND a.run_id = $2
  AND (s.status = 'pending' OR (a.status = 'staged' AND (s.status = 'accepted' OR a.policy = 'auto')))
ORDER BY a.call_no LIMIT 1`

// Left reads the first proposal that Finish refuses to end the run with.
func (r Runs) Left(ctx context.Context, run RunRef) (l Left, err error) {
	err = r.tx(ctx, run.Tenant, func(tx pgx.Tx) error {
		switch err := tx.QueryRow(ctx, leftSQL, run.Tenant, run.ID).Scan(&l.CallNo, &l.Waits); {
		case errors.Is(err, pgx.ErrNoRows):
		case err != nil:
			return fmt.Errorf("agent: read what is left to do: %w", err)
		default:
			l.Found = true
		}
		return nil
	})
	return l, err
}

const (
	exitByIDSQL  = `SELECT exit, closed_at IS NOT NULL FROM agent_run WHERE tenant_id = $1 AND id = $2`
	exitByKeySQL = `SELECT exit, closed_at IS NOT NULL FROM agent_run WHERE tenant_id = $1 AND run_key = $2`
)

// ErrOpen is Outcome's answer while the agent works.
var ErrOpen = errors.New("agent: the run has not ended")

// Outcome reads the path of the agent that the step of the interpreter run
// parentID started. It finds the agent by its run key, so a parent that has
// continued as new needs no id (TICK-1331, correction 2). It returns ErrOpen
// while the agent works, and RunClosed if it was stopped, which means that the
// parent was stopped too.
func (r Runs) Outcome(ctx context.Context, parentID string, step uuid.UUID) (exit workerguard.Exit, err error) {
	tenant, _, ok := workerguard.InterpreterRunOf(parentID)
	if !ok {
		return "", workerguard.NoRow()
	}
	err = r.tx(ctx, tenant, func(tx pgx.Tx) error {
		exit, err = storedExit(ctx, tx, exitByKeySQL, tenant, workerguard.AgentRunKey(parentID, step))
		return err
	})
	return exit, err
}

// End ends the agent that the step of the interpreter run parentID started as
// failed, unless it has ended, and returns its path. The parent calls it once
// the agent's workflow has ended or could not start (ADR-012-A3 P9).
func (r Runs) End(ctx context.Context, parentID string, step uuid.UUID) (workerguard.Exit, error) {
	tenant, _, ok := workerguard.InterpreterRunOf(parentID)
	if !ok {
		return "", workerguard.NoRow()
	}
	run := RunRef{Tenant: tenant}
	if err := r.tx(ctx, tenant, func(tx pgx.Tx) error {
		found, _, err := runByKey(ctx, tx, &run, workerguard.AgentRunKey(parentID, step))
		if err == nil && !found {
			err = workerguard.NoRow()
		}
		return err
	}); err != nil {
		return "", err
	}
	return r.Finish(ctx, run, true)
}

func storedExit(ctx context.Context, tx pgx.Tx, sql string, args ...any) (workerguard.Exit, error) {
	var (
		exit  *string
		ended bool
	)
	switch err := tx.QueryRow(ctx, sql, args...).Scan(&exit, &ended); {
	case errors.Is(err, pgx.ErrNoRows):
		return "", workerguard.NoRow()
	case err != nil:
		return "", fmt.Errorf("agent: read the path: %w", err)
	case !ended:
		return "", ErrOpen
	case exit == nil:
		return "", workerguard.RunClosed()
	}
	return workerguard.Exit(*exit), nil
}
