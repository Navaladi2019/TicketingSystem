package runcheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// attentionAttempt is the workflow task attempt from which a run needs
// attention (D-24-7): five tries failed, so Temporal is on the sixth. Only the
// workflow task counts, never an activity's attempts.
const attentionAttempt = 6

const (
	// defaultPage is how many runs one page reads.
	defaultPage = 500
	// maxSilent is after how many calls in a row that Temporal did not answer
	// at all a check stops: the next one tries again.
	maxSilent = 3
)

// checkedKinds are the runs a check asks about: the interpreter's and those of
// its AI agents.
const checkedKinds = `('` + outbox.InterpreterKind + `', '` + outbox.AgentKind + `')`

// candidatesSQL is a page of the open runs to ask about (ADR-024 D7,
// ADR-024-E2 E2-4): a flagged run, always, and one that stands still: its wait
// ended, or its last walk or its creation was, over an interval ($3, seconds)
// ago. waiting: its start is still in the outbox to be sent, so Temporal cannot
// know the run yet. An agent has no outbox row.
const candidatesSQL = `SELECT r.outbox_id, r.kind, (o.id IS NOT NULL AND o.dispatched_at IS NULL AND o.dead_at IS NULL) AS waiting
FROM workflow_ref r
LEFT JOIN outbox o ON o.tenant_id = r.tenant_id AND o.id = r.outbox_id
WHERE r.tenant_id = $1 AND r.kind IN ` + checkedKinds + ` AND r.closed_at IS NULL
  AND (r.needs_attention_at IS NOT NULL
    OR COALESCE(r.wait_until, r.walk_scheduled_at, r.created_at) < now() - make_interval(secs => $3::bigint))
  AND r.outbox_id > $2
ORDER BY r.outbox_id
LIMIT $4`

// Every write names an open run, so the first close wins. closeSQL never
// matches an agent's row, which closes with its agent_run (agent.go).
const (
	openRun = ` WHERE tenant_id = $1 AND outbox_id = $2 AND kind IN ` + checkedKinds + ` AND closed_at IS NULL`

	flagSQL   = `UPDATE workflow_ref SET needs_attention_at = now()` + openRun + ` AND needs_attention_at IS NULL`
	unflagSQL = `UPDATE workflow_ref SET needs_attention_at = NULL` + openRun + ` AND needs_attention_at IS NOT NULL`
	// closeSQL closes without a step or a code: nobody told us either.
	closeSQL = `UPDATE workflow_ref SET closed_at = now(), outcome = $3` + openRun + ` AND kind = '` + outbox.InterpreterKind + `'`
	// savedStepSQL locks the run and reads its saved step and its own version.
	savedStepSQL = `SELECT r.step_id, v.body::text, v.step_ids
FROM workflow_ref r
LEFT JOIN workflow_definition_versions v ON v.tenant_id = r.tenant_id AND v.id = r.definition_version_id
WHERE r.tenant_id = $1 AND r.outbox_id = $2 AND r.kind = '` + outbox.InterpreterKind + `' AND r.closed_at IS NULL
FOR UPDATE OF r`
	flaggedSQL = `SELECT count(*) FROM workflow_ref
WHERE tenant_id = $1 AND kind IN ` + checkedKinds + ` AND closed_at IS NULL AND needs_attention_at IS NOT NULL`
)

// The outcomes a check writes (workflow_ref.outcome). notRecorded is NULL.
const (
	completed   = "completed"
	failed      = "failed"
	stopped     = "stopped"
	notRecorded = "not_recorded" // the metric's word for NULL
)

// Checker runs one check of the guard's tenant.
type Checker struct {
	Pool     *pgxpool.Pool
	Runs     Runs
	Interval time.Duration
	Metrics  *Metrics
	Log      *slog.Logger
	// Heartbeat, if set, is called before each run is asked about.
	Heartbeat func()

	page int
}

// Result is what a check did, in numbers.
type Result struct {
	Asked, Closed, Flagged, Cleared, NoAnswer int
	// NeedAttention is how many open runs are flagged after it.
	NeedAttention int
}

type candidate struct {
	run     uuid.UUID
	kind    string
	waiting bool
}

// Check asks about every candidate and settles each in a transaction of its
// own. The page, with whether a start is still waiting, is read before Temporal
// is asked: in the other order, a start sent in between would look like a run
// Temporal has forgotten.
func (c *Checker) Check(ctx context.Context) (Result, error) {
	var res Result
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return res, tenancy.ErrNoTenant
	}
	page := c.page
	if page <= 0 {
		page = defaultPage
	}
	silent := 0
	for after, more := uuid.Nil, true; more; {
		runs, err := c.candidates(ctx, tenant, after, page)
		if err != nil {
			return res, err
		}
		for _, r := range runs {
			if err := ctx.Err(); err != nil {
				return res, err
			}
			if c.Heartbeat != nil {
				c.Heartbeat()
			}
			a, err := c.Runs.Status(ctx, r.run)
			if errors.Is(err, ErrRunNotFound) {
				continue // it was purged since the page was read
			}
			if err != nil {
				return res, fmt.Errorf("runcheck: ask about a run: %w", err)
			}
			res.Asked++
			if err := c.settle(ctx, tenant, r, a, &res); err != nil {
				return res, err
			}
			if silent++; !a.Silent {
				silent = 0
			}
			if silent == maxSilent {
				return c.finish(ctx, tenant, res)
			}
		}
		if more = len(runs) == page; more {
			after = runs[len(runs)-1].run
		}
	}
	return c.finish(ctx, tenant, res)
}

func (c *Checker) finish(ctx context.Context, tenant uuid.UUID, res Result) (Result, error) {
	err := workerguard.InTenantTx(ctx, c.Pool, func(tx pgx.Tx) error {
		return tx.QueryRow(ctx, flaggedSQL, tenant).Scan(&res.NeedAttention)
	})
	if err != nil {
		return res, fmt.Errorf("runcheck: count the runs that need attention: %w", err)
	}
	return res, nil
}

func (c *Checker) candidates(ctx context.Context, tenant, after uuid.UUID, page int) ([]candidate, error) {
	interval := c.Interval
	if interval <= 0 {
		interval = DefaultInterval
	}
	var out []candidate
	err := workerguard.InTenantTx(ctx, c.Pool, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, candidatesSQL, tenant, after, int64(interval/time.Second), page)
		if err != nil {
			return err
		}
		out, err = pgx.CollectRows(rows, func(r pgx.CollectableRow) (candidate, error) {
			var x candidate
			return x, r.Scan(&x.run, &x.kind, &x.waiting)
		})
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("runcheck: find the runs to ask about: %w", err)
	}
	return out, nil
}

// settle writes what a says about r: the table of ADR-024 D7, with E1-8, and for
// an agent's run closeAgent's.
func (c *Checker) settle(ctx context.Context, tenant uuid.UUID, r candidate, a Answer, res *Result) error {
	log := c.logger().With(slog.String("tenant_id", tenant.String()), slog.String("outbox_id", r.run.String()))
	if r.kind == outbox.AgentKind && a.Status != Running && a.Status != NoAnswer {
		return c.closeAgent(ctx, tenant, r.run, a, log, res)
	}
	switch a.Status {
	case Running:
		return c.attention(ctx, tenant, r.run, a.WorkflowTaskAttempt >= attentionAttempt, log, res)
	case Completed:
		return c.close(ctx, tenant, r.run, notRecorded, a, log, res)
	case Failed, TimedOut:
		return c.close(ctx, tenant, r.run, failed, a, log, res)
	case Stopped:
		return c.close(ctx, tenant, r.run, stopped, a, log, res)
	case Unknown:
		if r.waiting {
			return nil
		}
		return c.close(ctx, tenant, r.run, notRecorded, a, log, res)
	default:
		res.NoAnswer++
		c.Metrics.noAnswer(ctx)
		log.WarnContext(ctx, "run check: no answer from Temporal, the run is left as it is", slog.String("reason", a.Reason))
		return nil
	}
}

// attention sets or clears the run's flag. Only this writes it (ADR-024-E2 D5).
func (c *Checker) attention(ctx context.Context, tenant, run uuid.UUID, needed bool, log *slog.Logger, res *Result) error {
	sql := unflagSQL
	if needed {
		sql = flagSQL
	}
	changed, err := c.write(ctx, sql, tenant, run)
	if err != nil || !changed {
		return err
	}
	if needed {
		res.Flagged++
		log.ErrorContext(ctx, "run check: Temporal keeps failing to continue this workflow run; it needs attention")
		return nil
	}
	res.Cleared++
	log.InfoContext(ctx, "run check: the workflow run goes on again; it needs no attention any more")
	return nil
}

// close closes the run with outcome. A run that failed in Temporal while it
// stood at an end step of its own version had done all its steps: only its
// closing failed, so it completed (E1-8).
func (c *Checker) close(ctx context.Context, tenant, run uuid.UUID, outcome string, a Answer, log *slog.Logger, res *Result) error {
	closed := false
	err := workerguard.InTenantTx(ctx, c.Pool, func(tx pgx.Tx) error {
		if outcome == failed {
			var (
				step *uuid.UUID
				body *string
				ids  []byte
			)
			switch err := tx.QueryRow(ctx, savedStepSQL, tenant, run).Scan(&step, &body, &ids); {
			case errors.Is(err, pgx.ErrNoRows):
				return nil // closed meanwhile
			case err != nil:
				return err
			}
			if atEnd(step, body, ids) {
				outcome = completed
			}
		}
		var value *string
		if outcome != notRecorded {
			value = &outcome
		}
		tag, err := tx.Exec(ctx, closeSQL, tenant, run, value)
		closed = err == nil && tag.RowsAffected() == 1
		return err
	})
	if err != nil {
		return fmt.Errorf("runcheck: close a run: %w", err)
	}
	if closed {
		res.Closed++
		c.Metrics.closed(ctx, outcome)
		log.WarnContext(ctx, "run check: closed a workflow run that had ended without closing itself",
			slog.String("temporal_status", a.Status.String()), slog.String("outcome", outcome))
	}
	return nil
}

// atEnd reports whether step is an end step of the version with this body and
// these step ids. A version that is missing or cannot be read says no.
func atEnd(step *uuid.UUID, body *string, ids []byte) bool {
	if step == nil || body == nil {
		return false
	}
	var byKey map[string]uuid.UUID
	if json.Unmarshal(ids, &byKey) != nil {
		return false
	}
	d, err := def.Parse([]byte(*body))
	if err != nil {
		return false
	}
	for key, id := range byKey {
		if id == *step {
			s, ok := d.Step(key)
			return ok && s.Type == def.TypeEnd
		}
	}
	return false
}

// write runs one statement about one run and reports whether it changed it.
func (c *Checker) write(ctx context.Context, sql string, tenant, run uuid.UUID) (bool, error) {
	changed := false
	err := workerguard.InTenantTx(ctx, c.Pool, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, sql, tenant, run)
		changed = err == nil && tag.RowsAffected() == 1
		return err
	})
	if err != nil {
		return false, fmt.Errorf("runcheck: flag a run: %w", err)
	}
	return changed, nil
}

func (c *Checker) logger() *slog.Logger {
	if c.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return c.Log
}
