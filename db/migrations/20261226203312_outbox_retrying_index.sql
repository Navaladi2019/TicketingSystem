-- TICK-1803 (ADR-027 D6): the relay's outbox_relay_oldest_retrying_seconds
-- gauge reads the oldest unsent row that failed at least once, every 60 s:
--   SELECT tenant_id, id, ... FROM outbox
--   WHERE dispatched_at IS NULL AND dead_at IS NULL AND attempts >= 2
--   ORDER BY created_at LIMIT 1
-- Partial: a row enters at its second attempt and leaves when it is sent or
-- dead, so in normal running the index is almost empty and a first attempt
-- never writes to it. It doesn't lead with tenant_id because nava_relay reads
-- every tenant. Evidence: docs/adr/ADR-027/spikes/postgres/round-1/.
--
-- outbox holds rows, so CONCURRENTLY, which cannot run in a transaction. A
-- failed build leaves an INVALID index under the name, so the index is
-- dropped first: a re-run rebuilds it (TestNoTransactionMigrationsAreIdempotent).

-- +goose NO TRANSACTION
-- +goose Up

DROP INDEX CONCURRENTLY IF EXISTS outbox_retrying_created;
CREATE INDEX CONCURRENTLY IF NOT EXISTS outbox_retrying_created ON outbox (created_at)
    WHERE dispatched_at IS NULL AND dead_at IS NULL AND attempts >= 2;

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS outbox_retrying_created;
