package purge

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// The AI's texts and the runs' secret keys (TICK-1348, ADR-012-E6 E6-5,
// D-13-19). Which runs are due, ended and with their tenant's retention over, is
// decided by the policies alone (agent_run_purge_select): the statements name no
// condition, and could only narrow it. Each finds its rows by the state of their
// run, never through another table's text or key.

// keyBatch is the most keys one transaction deletes. Each takes a savepoint, and
// PostgreSQL caches at most 64 of those per session before every other session's
// snapshots get slower.
const keyBatch = 50

// foreignKeyViolation is the SQLSTATE of a key that a text still needs.
const foreignKeyViolation = "23503"

func agentPayloadTarget() target {
	return target{
		table: TableAgentPayload,
		sql: `DELETE FROM agent_payload WHERE (tenant_id, run_id, mac) IN (
		        SELECT tenant_id, run_id, mac FROM agent_payload LIMIT $1)`,
		args: func(batch int, _ Windows) []any { return []any{batch} },
	}
}

// emptyTarget sets column to NULL and keeps the row, whose key is tenant_id and
// key. nava_purge can't read column, so the statement can't ask whether it is
// already empty. FOR NO KEY UPDATE makes PostgreSQL apply the UPDATE policy to
// the inner SELECT, and that policy shows only rows that still hold a text.
func emptyTarget(table, column string, key ...string) target {
	same := make([]string, len(key))
	for i, k := range key {
		same[i] = " AND t." + k + " = due." + k
	}
	return target{
		table: table,
		sql: `WITH due AS MATERIALIZED (
		        SELECT tenant_id, ` + strings.Join(key, ", ") + ` FROM ` + table + ` LIMIT $1 FOR NO KEY UPDATE)
		      UPDATE ` + table + ` t SET ` + column + ` = NULL FROM due
		      WHERE t.tenant_id = due.tenant_id` + strings.Join(same, ""),
		args: func(batch int, _ Windows) []any { return []any{batch} },
	}
}

// keysSQL finds the next $1 keys after ($2, $3) of runs that are due and have no
// text left. nava_purge sees the texts of exactly the runs whose keys it sees.
const keysSQL = `SELECT k.tenant_id, k.run_id FROM agent_run_key k
	WHERE (k.tenant_id, k.run_id) > ($2, $3)
	  AND (SELECT true FROM agent_payload p WHERE p.tenant_id = k.tenant_id AND p.run_id = k.run_id LIMIT 1) IS NULL
	ORDER BY k.tenant_id, k.run_id LIMIT $1`

type runID struct{ Tenant, Run uuid.UUID }

// purgeKeys deletes the keys of the runs that are due and have no text left.
func (p *Purger) purgeKeys(ctx context.Context) Result {
	r := Result{Table: TableAgentRunKey}
	var after runID
	for ctx.Err() == nil {
		found, deleted, last, locked, err := p.keys(ctx, after)
		if err != nil {
			r.Err = err
			return r
		}
		if !locked {
			r.Skipped = true
			return r
		}
		r.Deleted += deleted
		if found < keyBatch {
			return r
		}
		after = last
	}
	r.Err = ctx.Err()
	return r
}

// keys deletes one batch of keys after the run after, in one transaction, and
// returns how many it found and the last of them.
func (p *Purger) keys(ctx context.Context, after runID) (found int, deleted int64, last runID, locked bool, err error) {
	tx, locked, err := p.begin(ctx, TableAgentRunKey)
	if err != nil || !locked {
		return 0, 0, after, false, err
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	rows, err := tx.Query(ctx, keysSQL, keyBatch, after.Tenant, after.Run)
	if err != nil {
		return 0, 0, after, true, fmt.Errorf("find keys: %w", err)
	}
	runs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[runID])
	if err != nil {
		return 0, 0, after, true, fmt.Errorf("find keys: %w", err)
	}
	for _, run := range runs {
		n, err := deleteKey(ctx, tx, run)
		if err != nil {
			return 0, 0, after, true, fmt.Errorf("delete: %w", err)
		}
		if n == 0 {
			p.log.InfoContext(ctx, "purge left a key: a text of its run was stored meanwhile",
				slog.String("table", TableAgentRunKey))
		}
		deleted += n
		last = run
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, after, true, fmt.Errorf("commit: %w", err)
	}
	return len(runs), deleted, last, true, nil
}

// deleteKey deletes one run's key under a savepoint. A text stored at that
// moment refuses it (23503); that costs only this run, whose text and key the
// next pass deletes.
func deleteKey(ctx context.Context, tx pgx.Tx, run runID) (int64, error) {
	sp, err := tx.Begin(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := sp.Exec(ctx, "DELETE FROM agent_run_key WHERE tenant_id = $1 AND run_id = $2", run.Tenant, run.Run)
	if pgErr, ok := errors.AsType[*pgconn.PgError](err); ok && pgErr.Code == foreignKeyViolation {
		return 0, sp.Rollback(ctx)
	}
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), sp.Commit(ctx)
}
