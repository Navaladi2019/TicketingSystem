-- TICK-1882 (ADR-024 D9, point 3): one retry for each failed run, even if a
-- later change forgets the record's lock. Partial: only a retry writes an
-- entry.
--
-- CONCURRENTLY, because workflow_ref holds rows; it cannot run in a
-- transaction. A failed build leaves an INVALID index, which the DO block
-- drops on the re-run; a valid one is kept, so the rule is never off
-- (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('workflow_ref_retry_of') AND NOT indisvalid) THEN
        DROP INDEX workflow_ref_retry_of;
    END IF;
END
$$;
-- +goose StatementEnd
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS workflow_ref_retry_of ON workflow_ref (tenant_id, retry_of)
    WHERE retry_of IS NOT NULL;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_retry_of;
