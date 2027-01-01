-- TICK-1357 (S39 P13-19):
--   SELECT ... FROM agent_run WHERE tenant_id = $1 AND subject_record_id = $2
-- for the AI runs of one record, which the list decisions asks for on every read.
-- agent_run is never purged, so a full read gets slower for good.
--
-- CONCURRENTLY, which cannot run in a transaction. A failed build leaves an
-- INVALID index under the name, so the index is dropped first: a re-run
-- rebuilds it (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

DROP INDEX CONCURRENTLY IF EXISTS agent_run_record;
CREATE INDEX CONCURRENTLY IF NOT EXISTS agent_run_record ON agent_run (tenant_id, subject_record_id);

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS agent_run_record;
