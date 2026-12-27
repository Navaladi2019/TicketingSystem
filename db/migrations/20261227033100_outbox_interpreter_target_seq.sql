-- TICK-1345 (ADR-021, "Saving workflow positions"): the database refuses a
-- repeated signal number for one interpreter run. The key is the run
-- (tenant_id, target_key) and its number. Partial: only rows aimed at a
-- nava.interpreter run, so every other row's insert writes no entry. Negative
-- numbers stay allowed: a move's restart row uses one.
--
-- The DO block first drops an INVALID index a failed build left behind, then
-- counts the numbers that repeat, in every tenant, and stops with that count.
-- It renumbers nothing: no customer data exists, so a development database
-- that holds repeats is reset. The count needs every tenant's rows, and FORCE
-- ROW LEVEL SECURITY binds the owner too, so it is lifted inside the block,
-- which is one transaction: no other session can see that, and the exception
-- rolls it back. outbox is locked for the length of the count; lock_timeout
-- bounds the wait for that lock.
--
-- A repeat that commits between the count and the build makes the build fail,
-- which is the right result.
--
-- Online: CREATE INDEX CONCURRENTLY, alone in a NO TRANSACTION file.

-- +goose NO TRANSACTION
-- +goose Up

-- +goose StatementBegin
DO $$
DECLARE
    repeated bigint;
BEGIN
    SET LOCAL lock_timeout = '5s';
    IF EXISTS (SELECT 1 FROM pg_index WHERE indexrelid = to_regclass('outbox_interpreter_target_seq') AND NOT indisvalid) THEN
        DROP INDEX outbox_interpreter_target_seq;
    END IF;
    ALTER TABLE outbox NO FORCE ROW LEVEL SECURITY;
    SELECT count(*) INTO repeated FROM (
        SELECT 1 FROM outbox WHERE target_key LIKE 'nava.interpreter:%'
        GROUP BY tenant_id, target_key, target_seq HAVING count(*) > 1) r;
    ALTER TABLE outbox FORCE ROW LEVEL SECURITY;
    IF repeated > 0 THEN
        RAISE EXCEPTION 'outbox holds % repeated signal numbers of interpreter runs', repeated
            USING ERRCODE = 'unique_violation',
                  HINT = 'Reset this development database; the migration does not renumber.';
    END IF;
END
$$;
-- +goose StatementEnd
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS outbox_interpreter_target_seq
    ON outbox (tenant_id, target_key, target_seq)
    WHERE target_key LIKE 'nava.interpreter:%';

-- +goose Down

DROP INDEX CONCURRENTLY IF EXISTS outbox_interpreter_target_seq;
