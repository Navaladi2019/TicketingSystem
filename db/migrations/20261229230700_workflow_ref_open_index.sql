-- TICK-1882 (ADR-024 "Storage"; SP-3, TICK-1654): the open runs of one
-- definition, for draft:check's count, and by step for the board:
--   SELECT count(*) FROM workflow_ref
--   WHERE tenant_id = $1 AND definition_id = $2 AND closed_at IS NULL
-- Partial: a run leaves the index when it closes. step_id is in the key, so a
-- walk that moves a run to another step writes every index of the table
-- instead of a HOT update; SP-3 measured that cost and chose this shape.
--
-- CONCURRENTLY, which cannot run in a transaction. A failed build leaves an
-- INVALID index under the name, so the index is dropped first: a re-run
-- rebuilds it (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_open;
CREATE INDEX CONCURRENTLY IF NOT EXISTS workflow_ref_open ON workflow_ref (tenant_id, definition_id, step_id, outbox_id)
    WHERE closed_at IS NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_open;
