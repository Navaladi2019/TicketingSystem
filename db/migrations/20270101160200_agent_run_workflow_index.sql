-- TICK-1357 (S39 P13-19):
--   SELECT ... FROM agent_run WHERE tenant_id = $1 AND workflow_id = $2
--   ORDER BY created_at, id
-- for the AI runs of one workflow run. agent_run_open covers open runs only.
-- agent_run is never purged, so a full read gets slower for good.
--
-- CONCURRENTLY, which cannot run in a transaction. A failed build leaves an
-- INVALID index under the name, so the index is dropped first: a re-run
-- rebuilds it (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

DROP INDEX CONCURRENTLY IF EXISTS agent_run_workflow;
CREATE INDEX CONCURRENTLY IF NOT EXISTS agent_run_workflow ON agent_run (tenant_id, workflow_id, created_at);

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS agent_run_workflow;
