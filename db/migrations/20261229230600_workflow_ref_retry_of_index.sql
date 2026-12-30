-- TICK-1882 (ADR-024 D9, point 3): one retry for each failed run, even if a
-- later change forgets the record's lock. Partial: only a retry writes an
-- entry.
--
-- CONCURRENTLY, because workflow_ref holds rows; it cannot run in a
-- transaction. A failed build leaves an INVALID index, which the DO block
-- drops on the re-run; a valid one is kept, so the rule is never off
-- (TestNoTransactionMigrationsAreIdempotent).
--
-- Down refuses while a retry exists, as 20261229230300 does, but before the
-- index is dropped: a refused Down must not leave the rule off. The check is
-- one DO block, so a refusal also undoes NO FORCE. 20261229230300 checks again,
-- for a retry written in between.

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

-- +goose StatementBegin
DO $$
BEGIN
    PERFORM set_config('lock_timeout', '5s', true);
    ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;
    IF EXISTS (SELECT 1 FROM workflow_ref WHERE retry_of IS NOT NULL) THEN
        RAISE EXCEPTION 'workflow_ref has retries: without their start step they would repeat what the failed run did'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Wait until they are purged, 30 days after they close, or fix forward with a new migration.';
    END IF;
    ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
END
$$;
-- +goose StatementEnd
DROP INDEX CONCURRENTLY IF EXISTS workflow_ref_retry_of;
