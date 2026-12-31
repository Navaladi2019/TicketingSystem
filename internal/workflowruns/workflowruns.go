// Package workflowruns reads workflow runs for the API and stops them (ADR-024
// D7, D8, D11). What a reader may see is decided by
// internal/workflow/visibility; this package asks it and leaves the rest out.
package workflowruns

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/authz"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/visibility"
)

// batch is how many runs one read of a record's runs takes.
const batch = 100

var (
	// ErrNotFound means no such run in this tenant.
	ErrNotFound = errors.New("workflowruns: not found")
	// ErrClosed means the run has already ended.
	ErrClosed = errors.New("workflowruns: the run is closed")
)

// The statements of Stop, in their order. The agents are locked in a statement
// after the parent's, so an agent whose creation the stop waited for is seen.
const (
	lockOpenRunSQL = `SELECT FROM workflow_ref
WHERE tenant_id = $1 AND outbox_id = $2 AND kind = '` + outbox.InterpreterKind + `' AND closed_at IS NULL
FOR UPDATE`
	lockAgentRefsSQL = `SELECT outbox_id FROM workflow_ref
WHERE tenant_id = $1 AND kind = '` + outbox.AgentKind + `' AND closed_at IS NULL
  AND outbox_id IN (SELECT id FROM agent_run WHERE tenant_id = $1 AND workflow_id = $2 AND closed_at IS NULL)
ORDER BY outbox_id
FOR UPDATE`
	lockAgentRunsSQL = `SELECT id FROM agent_run
WHERE tenant_id = $1 AND workflow_id = $2 AND closed_at IS NULL
ORDER BY id
FOR UPDATE`
	stopRefsSQL = `UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped'
WHERE tenant_id = $1 AND outbox_id = ANY($2::uuid[]) AND closed_at IS NULL`
	stopAgentRunsSQL = `UPDATE agent_run SET closed_at = now(), status = 'cancelled'
WHERE tenant_id = $1 AND id = ANY($2::uuid[]) AND closed_at IS NULL`
)

// Run is one run as stored. It is not filtered: only what View and the State
// and Result of a Visible return may be shown.
type Run struct {
	ID, RecordID uuid.UUID
	StartedAt    time.Time

	version        *uuid.UUID
	step           *uuid.UUID
	closedAt       *time.Time
	outcome        *string
	failedStep     *uuid.UUID
	failureCode    *string
	waitUntil      *time.Time
	retryOf        *uuid.UUID
	startStep      *uuid.UUID // of a run with retryOf
	needsAttention bool
	// chain says that the starters were recorded; the lists are then of one
	// length, topmost first.
	chain           bool
	starterVersions []uuid.UUID
	starterSteps    []uuid.UUID
}

// Open reports whether the run hasn't ended.
func (r *Run) Open() bool { return r.closedAt == nil }

// Version is the definition version a run follows, with what the builder shows
// of it.
type Version struct {
	visibility.Version
	Key, Entity     string
	Name            *string
	Number, Current int
	labels          map[string]string
	resultLabels    map[string]string
}

// Walk is one row of a run's step log (workflow_walk_log).
type Walk struct {
	// Start is the step the walk began at.
	Start uuid.UUID
	At    time.Time
	// From and Exit are the step the run came from and its way out, nil for the
	// run's first walk.
	From, Exit *uuid.UUID
	Steps      []uuid.UUID
}

// Visible is a run the reader may see.
type Visible struct {
	*Run
	Version *Version
	seen    visibility.Result
}

// Reader reads runs in one tenant transaction for one reader.
type Reader struct {
	Tx     pgx.Tx
	Tenant uuid.UUID
	Types  visibility.StepTypes
	// Mask is the reader's mask of a record type; the zero Mask, which hides
	// everything, for a type they may not read.
	Mask func(ctx context.Context, entity string) (visibility.Mask, error)
	// Read and NothingMasked are for the board alone. Read is the reader's read
	// rule of a record type, over the records row aliased r, with its
	// placeholders after argBase. NothingMasked reports whether no mask hides
	// anything from them in any record type of the tenant.
	Read          func(ctx context.Context, entity string, argBase int) (authz.ListRead, error)
	NothingMasked func(ctx context.Context) (bool, error)

	versions map[uuid.UUID]*Version
	masks    map[string]visibility.Mask
}

const runSelect = `
SELECT outbox_id, record_id, created_at, definition_version_id, step_id, closed_at, outcome, failed_step_id, failure_code,
       wait_until, retry_of, needs_attention_at IS NOT NULL,
       starter_version_ids IS NOT NULL AND starter_step_ids IS NOT NULL, starter_version_ids, starter_step_ids, start_step_id
FROM workflow_ref
WHERE tenant_id = $1 AND kind = '` + outbox.InterpreterKind + `'`

func scanRun(row pgx.CollectableRow) (*Run, error) {
	var r Run
	err := row.Scan(&r.ID, &r.RecordID, &r.StartedAt, &r.version, &r.step, &r.closedAt, &r.outcome, &r.failedStep, &r.failureCode,
		&r.waitUntil, &r.retryOf, &r.needsAttention, &r.chain, &r.starterVersions, &r.starterSteps, &r.startStep)
	return &r, err
}

// Get returns the run, or ErrNotFound. It doesn't say whether the reader may
// see it: ask See.
func (r *Reader) Get(ctx context.Context, id uuid.UUID) (*Run, error) {
	rows, err := r.Tx.Query(ctx, runSelect+` AND outbox_id = $2`, r.Tenant, id)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read run: %w", err)
	}
	run, err := pgx.CollectExactlyOneRow(rows, scanRun)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read run: %w", err)
	}
	return run, nil
}

// See returns the run as its reader may see it, nil if it is hidden from them.
func (r *Reader) See(ctx context.Context, run *Run) (*Visible, error) {
	if err := r.load(ctx, []*Run{run}); err != nil {
		return nil, err
	}
	return r.see(ctx, run)
}

// List returns up to limit runs of the record that the reader may see, newest
// first, after the run at (at, id) if id is set. It reads on until the page is
// full or there are no more runs, so that a short page never shows that some
// are hidden.
func (r *Reader) List(ctx context.Context, record uuid.UUID, at time.Time, id uuid.UUID, limit int) ([]*Visible, error) {
	var out []*Visible
	for {
		sql, args := runSelect+` AND record_id = $2`, []any{r.Tenant, record}
		if id != uuid.Nil {
			sql, args = sql+` AND (created_at, outbox_id) < ($3, $4)`, append(args, at, id)
		}
		rows, err := r.Tx.Query(ctx, sql+fmt.Sprintf(` ORDER BY created_at DESC, outbox_id DESC LIMIT %d`, batch), args...)
		if err != nil {
			return nil, fmt.Errorf("workflowruns: list runs: %w", err)
		}
		runs, err := pgx.CollectRows(rows, scanRun)
		if err != nil {
			return nil, fmt.Errorf("workflowruns: list runs: %w", err)
		}
		if err := r.load(ctx, runs); err != nil {
			return nil, err
		}
		for _, run := range runs {
			v, err := r.see(ctx, run)
			if err != nil {
				return nil, err
			}
			if v == nil {
				continue
			}
			if out = append(out, v); len(out) == limit {
				return out, nil
			}
		}
		if len(runs) < batch {
			return out, nil
		}
		last := runs[len(runs)-1]
		at, id = last.StartedAt, last.ID
	}
}

// Walks returns the run's step log, oldest first.
func (r *Reader) Walks(ctx context.Context, run uuid.UUID) ([]Walk, error) {
	rows, err := r.Tx.Query(ctx, `
SELECT walk_step_id, at, from_step_id, from_exit, steps FROM workflow_walk_log
WHERE tenant_id = $1 AND run_id = $2 ORDER BY at, from_step_id IS NOT NULL, walk_step_id`, r.Tenant, run)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read step log: %w", err)
	}
	walks, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (w Walk, err error) {
		err = row.Scan(&w.Start, &w.At, &w.From, &w.Exit, &w.Steps)
		return w, err
	})
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read step log: %w", err)
	}
	return walks, nil
}

// Link is another run that this one is linked to. StartedAt is nil once that run
// was purged.
type Link struct {
	ID        uuid.UUID
	StartedAt *time.Time
}

// RetryOf is the failed run that this one retries, nil if it retries none.
func (r *Run) RetryOf() *uuid.UUID { return r.retryOf }

// Links returns the failed run that run retries and the run that retries run,
// nil for none.
func (r *Reader) Links(ctx context.Context, run *Run) (retryOf, retriedBy *Link, err error) {
	rows, err := r.Tx.Query(ctx, `
SELECT outbox_id, created_at FROM workflow_ref
WHERE tenant_id = $1 AND kind = '`+outbox.InterpreterKind+`' AND (retry_of = $2 OR outbox_id = $3::uuid)`, r.Tenant, run.ID, run.retryOf)
	if err != nil {
		return nil, nil, fmt.Errorf("workflowruns: read linked runs: %w", err)
	}
	links, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (l Link, err error) {
		err = row.Scan(&l.ID, &l.StartedAt)
		return l, err
	})
	if err != nil {
		return nil, nil, fmt.Errorf("workflowruns: read linked runs: %w", err)
	}
	if run.retryOf != nil {
		retryOf = &Link{ID: *run.retryOf}
	}
	for _, l := range links {
		if retryOf != nil && l.ID == retryOf.ID {
			retryOf = &l
		} else {
			retriedBy = &l
		}
	}
	return retryOf, retriedBy, nil
}

// Stop closes an open run and the runs of its AI agents as stopped, or returns
// ErrClosed. From its commit on the run writes nothing: ApplyStep refuses a
// closed run. An agent's workflow ends by itself when it next wakes (ADR-024-E1
// E1-6).
//
// It locks the run's row, then its agents' workflow_ref rows, then their
// agent_run rows (E1-3, E1-4); whoever ends a run takes them in that order. So of
// a stop and a run's own end only the first counts. closed_at has to be the
// transaction's now(): the policies of nava_app accept nothing else.
func Stop(ctx context.Context, tx pgx.Tx, tenant, run uuid.UUID) error {
	tag, err := tx.Exec(ctx, lockOpenRunSQL, tenant, run)
	if err != nil {
		return fmt.Errorf("workflowruns: stop: lock the run: %w", err)
	}
	if tag.RowsAffected() != 1 {
		return ErrClosed
	}
	workflow := workerguard.WorkflowID(tenant, outbox.InterpreterKind, run)
	refs, err := lockIDs(ctx, tx, lockAgentRefsSQL, tenant, workflow)
	if err != nil {
		return err
	}
	agents, err := lockIDs(ctx, tx, lockAgentRunsSQL, tenant, workflow)
	if err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, stopRefsSQL, tenant, authz.UUIDTexts(append(refs, run))); err != nil {
		return fmt.Errorf("workflowruns: stop: close the runs: %w", err)
	}
	if len(agents) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, stopAgentRunsSQL, tenant, authz.UUIDTexts(agents)); err != nil {
		return fmt.Errorf("workflowruns: stop: cancel the agents: %w", err)
	}
	return nil
}

// lockIDs runs one of Stop's locking statements on the agents of a workflow.
func lockIDs(ctx context.Context, tx pgx.Tx, sql string, tenant uuid.UUID, workflow string) ([]uuid.UUID, error) {
	rows, err := tx.Query(ctx, sql, tenant, workflow)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: stop: lock the agents: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[uuid.UUID])
	if err != nil {
		return nil, fmt.Errorf("workflowruns: stop: lock the agents: %w", err)
	}
	return ids, nil
}

// load reads the versions the runs and their starters follow.
func (r *Reader) load(ctx context.Context, runs []*Run) error {
	var ids []uuid.UUID
	for _, run := range runs {
		if run.version != nil {
			ids = append(ids, *run.version)
		}
		ids = append(ids, run.starterVersions...)
	}
	return r.loadVersions(ctx, ids...)
}

// loadVersions reads those of the versions that weren't read before.
func (r *Reader) loadVersions(ctx context.Context, ids ...uuid.UUID) error {
	if r.versions == nil {
		r.versions, r.masks = map[uuid.UUID]*Version{}, map[string]visibility.Mask{}
	}
	var missing []uuid.UUID
	for _, id := range ids {
		if _, ok := r.versions[id]; !ok {
			r.versions[id] = nil
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	_, err := r.readVersions(ctx, "v.id = ANY($2::uuid[])", authz.UUIDTexts(missing))
	return err
}

// readVersions reads the versions that cond, on $2, selects and returns their
// ids. loadVersions was called before.
func (r *Reader) readVersions(ctx context.Context, cond string, arg any) (read []uuid.UUID, err error) {
	rows, err := r.Tx.Query(ctx, `
SELECT v.id, d.key, e.key, v.name, v.version, d.current_version, v.body::text, v.step_ids, coalesce(v.labels, '{}'), coalesce(v.result_labels, '{}')
FROM workflow_definition_versions v
JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id
JOIN entity_definitions e ON e.tenant_id = d.tenant_id AND e.id = d.entity_definition_id
WHERE v.tenant_id = $1 AND `+cond, r.Tenant, arg)
	if err != nil {
		return nil, fmt.Errorf("workflowruns: read versions: %w", err)
	}
	var (
		id   uuid.UUID
		body string
	)
	for rows.Next() {
		var v Version
		if err := rows.Scan(&id, &v.Key, &v.Entity, &v.Name, &v.Number, &v.Current, &body, &v.StepIDs, &v.labels, &v.resultLabels); err != nil {
			rows.Close()
			return nil, fmt.Errorf("workflowruns: read versions: %w", err)
		}
		// A body that doesn't parse leaves no Definition, which hides the run.
		if d, err := def.Parse(json.RawMessage(body)); err == nil {
			v.Definition = d
		}
		r.versions[id] = &v
		read = append(read, id)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("workflowruns: read versions: %w", err)
	}
	return read, nil
}

// see judges a run whose versions are loaded.
func (r *Reader) see(ctx context.Context, run *Run) (*Visible, error) {
	if run.version == nil || r.versions[*run.version] == nil {
		return nil, nil //nolint:nilnil // hidden, as See says
	}
	v := r.versions[*run.version]
	mask, err := r.mask(ctx, v.Entity)
	if err != nil {
		return nil, err
	}
	chain := visibility.Chain{Recorded: run.chain && len(run.starterVersions) == len(run.starterSteps)}
	if chain.Recorded {
		for i, id := range run.starterVersions {
			s := visibility.Starter{Step: run.starterSteps[i]}
			if sv := r.versions[id]; sv != nil {
				s.Version = &sv.Version
				if s.Mask, err = r.mask(ctx, sv.Entity); err != nil {
					return nil, err
				}
			}
			chain.Starters = append(chain.Starters, s)
		}
	}
	seen := visibility.Of(r.Types, &v.Version, mask, chain)
	if seen.RunHidden {
		return nil, nil //nolint:nilnil // hidden, as See says
	}
	return &Visible{Run: run, Version: v, seen: seen}, nil
}

func (r *Reader) mask(ctx context.Context, entity string) (visibility.Mask, error) {
	if m, ok := r.masks[entity]; ok {
		return m, nil
	}
	m, err := r.Mask(ctx, entity)
	if err != nil {
		return visibility.Mask{}, err
	}
	r.masks[entity] = m
	return m, nil
}

// key is the key of the step with this id.
func (v *Version) key(id uuid.UUID) (string, bool) {
	for i := range v.Definition.Steps {
		if k := v.Definition.Steps[i].Key; v.StepIDs[k] == id {
			return k, true
		}
	}
	return "", false
}

func (v *Version) stepType(key string) def.StepType {
	if s, ok := v.Definition.Step(key); ok {
		return s.Type
	}
	return ""
}

// waits reports whether a run at the step waits there.
func (v *Version) waits(key string) bool {
	return slices.Contains([]def.StepType{def.TypeTimer, def.TypeWaitSignal}, v.stepType(key))
}

func labelOf(labels map[string]string, key string) *string {
	if l, ok := labels[key]; ok && l != "" {
		return &l
	}
	return nil
}
