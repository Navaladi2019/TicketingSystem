// Package purge deletes expired rows from idempotency_keys, outbox,
// workflow_ref, record_counters and the outside users' sign-in tables
// (external_challenge, external_bot_proof, external_session,
// external_login_state), and the texts and secret keys of AI agents' runs
// (agent.go), connected as
// nava_purge (ADR-001 A.3, D28; ADR-005 §4.3; ADR-017-E2 E2-1; ADR-012-E6 E6-5). The role can
// select only the key and expiry columns and delete only the rows its paired
// *_purge policies match, so the windows here can narrow what is deleted but
// never widen it.
package purge

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

// interpreterKey starts the target_key of every row addressed to an
// interpreter run; the run's own id follows.
const interpreterKey = outbox.InterpreterKind + ":"

// MaxBatch is the most rows one DELETE statement removes.
const MaxBatch = 1000

// Tables, in the order a run purges them. The names are the only attribute
// value of the deleted-rows metric.
const (
	TableIdempotencyKeys   = "idempotency_keys"
	TableOutbox            = "outbox"
	TableWorkflowRef       = "workflow_ref"
	TableRecordCounters    = "record_counters"
	TableExternalChallenge = "external_challenge"
	TableExternalBotProof  = "external_bot_proof"
	TableExternalSession   = "external_session"
	TableExternalLogin     = "external_login_state"
	TableAgentPayload      = "agent_payload"
	TableAgentTurn         = "agent_turn"
	TableAISuggestion      = "ai_suggestion"
	TableAgentAction       = "agent_action"
	TableAgentRunKey       = "agent_run_key"
)

// Beginner starts the transaction of one batch. *pgxpool.Pool and *pgx.Conn
// satisfy it.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// Windows are the retention windows (see config.Purge).
type Windows struct {
	OutboxDispatched time.Duration
	OutboxDead       time.Duration
	WorkflowRef      time.Duration
}

// DefaultWindows are the ADR-001 A.3 windows.
func DefaultWindows() Windows {
	return Windows{
		OutboxDispatched: config.MinOutboxDispatchedRetention,
		OutboxDead:       config.MinOutboxDeadRetention,
		WorkflowRef:      config.MinWorkflowRefRetention,
	}
}

// Options tune a Purger. Zero fields take the defaults.
type Options struct {
	Windows   Windows
	BatchSize int // at most MaxBatch; default MaxBatch
	Interval  time.Duration
}

// Result is what one run did to one table.
type Result struct {
	Table string
	// Deleted counts the rows deleted or, in agent_turn, ai_suggestion and
	// agent_action, emptied of their text.
	Deleted int64
	// Skipped is true when another purger held the table's advisory lock, so
	// this run stopped without deleting more.
	Skipped bool
	Err     error
}

// Purger runs the purge. Build it with New.
type Purger struct {
	db      Beginner
	log     *slog.Logger
	opts    Options
	deleted metric.Int64Counter
	targets []target
}

// target is one table: the statement deletes up to $1 rows and takes the
// window seconds as $2 (and $3).
type target struct {
	table string
	sql   string
	args  func(batch int, w Windows) []any
}

func secs(d time.Duration) float64 { return d.Seconds() }

// New registers the deleted-rows counter on mp.
func New(db Beginner, mp metric.MeterProvider, log *slog.Logger, opts Options) (*Purger, error) {
	if opts.BatchSize <= 0 || opts.BatchSize > MaxBatch {
		opts.BatchSize = MaxBatch
	}
	if opts.Interval <= 0 {
		opts.Interval = time.Hour
	}
	if opts.Windows == (Windows{}) {
		opts.Windows = DefaultWindows()
	}
	c, err := mp.Meter("nava-purge").Int64Counter("nava.purge.deleted_rows",
		metric.WithDescription("Rows nava-purge deleted, or emptied of an AI text, by table."), metric.WithUnit("{row}"))
	if err != nil {
		return nil, fmt.Errorf("purge: %w", err)
	}
	return &Purger{db: db, log: log, opts: opts, deleted: c, targets: targetList()}, nil
}

func targetList() []target {
	return []target{
		{
			table: TableIdempotencyKeys,
			sql: `DELETE FROM idempotency_keys WHERE (tenant_id, principal_id, key) IN (
			        SELECT tenant_id, principal_id, key FROM idempotency_keys
			        WHERE expires_at < now() LIMIT $1)`,
			args: func(batch int, _ Windows) []any { return []any{batch} },
		},
		{
			table: TableOutbox,
			// A signal to an interpreter run goes only once the run took it
			// or closed (TICK-1589). The rule is the outbox_purge policies'
			// (20261227190100), repeated here so that the statement asks for
			// no more than they allow.
			sql: `DELETE FROM outbox WHERE (tenant_id, id) IN (
			        SELECT o.tenant_id, o.id FROM outbox o
			        WHERE o.dead_at < now() - make_interval(secs => $3)
			           OR (o.dispatched_at < now() - make_interval(secs => $2) AND CASE
			               WHEN o.kind = '` + outbox.InterpreterSignalKind + `' AND starts_with(o.target_key, '` + interpreterKey + `') THEN
			                 COALESCE((SELECT w.closed_at IS NOT NULL OR o.target_seq <= w.signal_taken_seq
			                           FROM workflow_ref w
			                           WHERE w.tenant_id = o.tenant_id
			                             AND w.outbox_id = CASE WHEN o.target_key ~ '^nava\.interpreter:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
			                                                    THEN substr(o.target_key, 18)::uuid END), false)
			               ELSE true END)
			        LIMIT $1)`,
			args: func(batch int, w Windows) []any {
				return []any{batch, secs(w.OutboxDispatched), secs(w.OutboxDead)}
			},
		},
		{
			table: TableWorkflowRef,
			// A run with a signal the outbox purge can still see stays until
			// that is gone: without its run a signal is never deleted
			// (TICK-1589). The LIKE is the predicate of the partial index
			// outbox_interpreter_target_seq.
			sql: `DELETE FROM workflow_ref WHERE (tenant_id, outbox_id) IN (
			        SELECT w.tenant_id, w.outbox_id FROM workflow_ref w
			        WHERE w.closed_at < now() - make_interval(secs => $2)
			          AND (SELECT true FROM outbox o
			               WHERE o.tenant_id = w.tenant_id AND o.target_key = '` + interpreterKey + `' || w.outbox_id::text
			                 AND o.target_key LIKE '` + interpreterKey + `%' AND o.kind = '` + outbox.InterpreterSignalKind + `'
			               LIMIT 1) IS NULL
			        LIMIT $1)`,
			args: func(batch int, w Windows) []any { return []any{batch, secs(w.WorkflowRef)} },
		},
		{
			// P6-10 (TICK-675, ADR-005 §4.3): period counters more than 2
			// days past period_end, through the partial index
			// record_counters_period_end. The 2-day grace exceeds the widest
			// UTC-offset span (26 h) and is fixed, as the record_counters_purge
			// policies are, so it takes no window. Field-only and default-scope
			// rows (period_end NULL) never match.
			table: TableRecordCounters,
			sql: `DELETE FROM record_counters WHERE (tenant_id, entity_definition_id, scope_key) IN (
			        SELECT tenant_id, entity_definition_id, scope_key FROM record_counters
			        WHERE period_end < now() - interval '2 days' LIMIT $1)`,
			args: func(batch int, _ Windows) []any { return []any{batch} },
		},
		{
			// TICK-1534 (ADR-017-E2 E2-1): a challenge counts against the
			// daily code limits for 24 hours, whenever its code expired. This
			// window and the three below are fixed, as their policies are.
			table: TableExternalChallenge,
			sql: `DELETE FROM external_challenge WHERE (tenant_id, id) IN (
			        SELECT tenant_id, id FROM external_challenge
			        WHERE created_at < now() - interval '24 hours' LIMIT $1)`,
			args: func(batch int, _ Windows) []any { return []any{batch} },
		},
		{
			table: TableExternalBotProof,
			sql: `DELETE FROM external_bot_proof WHERE (tenant_id, proof_hash) IN (
			        SELECT tenant_id, proof_hash FROM external_bot_proof
			        WHERE expires_at < now() LIMIT $1)`,
			args: func(batch int, _ Windows) []any { return []any{batch} },
		},
		{
			table: TableExternalSession,
			sql: `DELETE FROM external_session WHERE (tenant_id, token_hash) IN (
			        SELECT tenant_id, token_hash FROM external_session
			        WHERE expires_at < now() LIMIT $1)`,
			args: func(batch int, _ Windows) []any { return []any{batch} },
		},
		{
			table: TableExternalLogin, // TICK-1639
			sql: `DELETE FROM external_login_state WHERE (tenant_id, state_hash) IN (
			        SELECT tenant_id, state_hash FROM external_login_state
			        WHERE expires_at < now() LIMIT $1)`,
			args: func(batch int, _ Windows) []any { return []any{batch} },
		},
		agentPayloadTarget(),
		emptyTarget(TableAgentTurn, "content", "run_id", "turn_no"),
		emptyTarget(TableAISuggestion, "payload", "id"),
		emptyTarget(TableAgentAction, "target", "run_id", "call_no"),
	}
}

// Statement is one table's batch statement with its arguments.
type Statement struct {
	Table string
	SQL   string
	Args  []any
}

// Statements are the batch statements a run executes, in order, for EXPLAIN in
// tests (TICK-146: each must be able to use its purge index). For the runs' keys
// it is the one that finds them.
func Statements(batch int, w Windows) []Statement {
	ts := targetList()
	out := make([]Statement, 0, len(ts))
	for _, t := range ts {
		out = append(out, Statement{Table: t.table, SQL: t.sql, Args: t.args(batch, w)})
	}
	return append(out, Statement{Table: TableAgentRunKey, SQL: keysSQL, Args: []any{keyBatch, uuid.Nil, uuid.Nil}})
}

// LockName is the text whose hash is the advisory lock key of table's batches.
func LockName(table string) string { return "nava-purge:" + table }

// Once purges every table, batch by batch, and returns one Result per table.
// A failing table does not stop the others; its error is in its Result.
func (p *Purger) Once(ctx context.Context) []Result {
	out := make([]Result, 0, len(p.targets)+1)
	for _, t := range p.targets {
		out = append(out, p.report(ctx, p.purgeTable(ctx, t)))
	}
	// Last: a run's key goes only after its texts (ADR-012-E6 E6-5).
	return append(out, p.report(ctx, p.purgeKeys(ctx)))
}

// report counts and logs r, and returns it.
func (p *Purger) report(ctx context.Context, r Result) Result {
	p.deleted.Add(ctx, r.Deleted, metric.WithAttributes(attribute.String("table", r.Table)))
	switch {
	case r.Err != nil:
		p.log.ErrorContext(ctx, "purge failed", slog.String("table", r.Table),
			slog.Int64("deleted", r.Deleted), slog.Any("error", r.Err))
	case r.Skipped:
		p.log.InfoContext(ctx, "purge skipped: another purger holds the table",
			slog.String("table", r.Table), slog.Int64("deleted", r.Deleted))
	default:
		p.log.InfoContext(ctx, "purged", slog.String("table", r.Table), slog.Int64("deleted", r.Deleted))
	}
	return r
}

func (p *Purger) purgeTable(ctx context.Context, t target) Result {
	r := Result{Table: t.table}
	for ctx.Err() == nil {
		n, locked, err := p.batch(ctx, t)
		if err != nil {
			r.Err = err
			return r
		}
		if !locked {
			r.Skipped = true
			return r
		}
		r.Deleted += n
		if n < int64(p.opts.BatchSize) {
			return r
		}
	}
	r.Err = ctx.Err()
	return r
}

// batch deletes up to BatchSize rows in one transaction that holds the table's
// advisory lock. locked is false when another transaction holds it.
func (p *Purger) batch(ctx context.Context, t target) (n int64, locked bool, err error) {
	tx, locked, err := p.begin(ctx, t.table)
	if err != nil || !locked {
		return 0, false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	tag, err := tx.Exec(ctx, t.sql, t.args(p.opts.BatchSize, p.opts.Windows)...)
	if err != nil {
		return 0, true, fmt.Errorf("delete: %w", err)
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, true, fmt.Errorf("commit: %w", err)
	}
	return tag.RowsAffected(), true, nil
}

// begin starts a transaction that holds table's advisory lock. The caller ends
// it, unless locked is false.
func (p *Purger) begin(ctx context.Context, table string) (tx pgx.Tx, locked bool, err error) {
	tx, err = p.db.Begin(ctx)
	if err != nil {
		return nil, false, fmt.Errorf("begin: %w", err)
	}
	err = tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended($1, 0))`, LockName(table)).Scan(&locked)
	if err != nil || !locked {
		_ = tx.Rollback(context.WithoutCancel(ctx))
	}
	if err != nil {
		return nil, false, fmt.Errorf("advisory lock: %w", err)
	}
	return tx, locked, nil
}

// Run purges once at once, then every Interval, until ctx is cancelled.
func (p *Purger) Run(ctx context.Context) error {
	t := time.NewTicker(p.opts.Interval)
	defer t.Stop()
	for {
		p.Once(ctx)
		select {
		case <-ctx.Done():
			return nil
		case <-t.C:
		}
	}
}
