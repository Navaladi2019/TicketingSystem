-- TICK-1969 (ADR-024 "Storage"; SP-3, TICK-1654): the failed runs of one
-- definition, for the board's "Failed" and for failed_runs in the list of
-- workflows:
--   SELECT ... FROM workflow_ref
--   WHERE tenant_id = $1 AND definition_id = $2 AND outcome = 'failed'
--   ORDER BY outbox_id
-- Partial: only a run that failed writes an entry, once, when it closes.
--
-- CONCURRENTLY, which cannot run in a transaction. A failed build leaves an
-- INVALID index under the name, so the index is dropped first: a re-run
-- rebuilds it (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_failed;
CREATE INDEX CONCURRENTLY IF NOT EXISTS workflow_ref_failed ON workflow_ref (tenant_id, definition_id, outbox_id)
    WHERE outcome = 'failed';

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_failed;
