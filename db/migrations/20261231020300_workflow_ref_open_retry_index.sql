-- TICK-1969 (ADR-024-E4 E4-7): the open retried runs of one definition. For a
-- reader with a hidden choice the board lists them under "hidden step",
-- whatever step they are at, so workflow_ref_open can't find them in order:
--   SELECT ... FROM workflow_ref
--   WHERE tenant_id = $1 AND definition_id = $2 AND closed_at IS NULL
--     AND retry_of IS NOT NULL ORDER BY outbox_id
-- Partial: only a retry writes an entry, and it leaves when it closes.
--
-- CONCURRENTLY, which cannot run in a transaction. A failed build leaves an
-- INVALID index under the name, so the index is dropped first: a re-run
-- rebuilds it (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_open_retry;
CREATE INDEX CONCURRENTLY IF NOT EXISTS workflow_ref_open_retry ON workflow_ref (tenant_id, definition_id, outbox_id)
    WHERE closed_at IS NULL AND retry_of IS NOT NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_open_retry;
