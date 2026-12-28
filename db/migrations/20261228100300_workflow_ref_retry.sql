-- TICK-1882 (ADR-024 D9, "Stop and retry"): what a retry of a failed run
-- needs, on the new run's workflow_ref row. S88 writes them; nothing does yet.
--
--   retry_of          the failed run. No foreign key: that run is purged first.
--   write_key_run_id  the run whose write key this run's first step uses, so a
--                     change the failed run did save is not saved twice.
--   start_step_id     the step this run starts at.
--
-- All three are set or none is. 20261228100500 validates the CHECK, and
-- 20261228100600 lets one failed run have one retry.
--
-- nava_app may already insert every column. No role may update these three.
--
-- Locks: ACCESS EXCLUSIVE on workflow_ref for a catalogue change: no rewrite,
-- no scan.
--
-- Down refuses while a retry exists: without start_step_id it would begin at
-- the workflow's first step and repeat what the failed run did.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref
    ADD COLUMN retry_of uuid,
    ADD COLUMN write_key_run_id uuid,
    ADD COLUMN start_step_id uuid,
    ADD CONSTRAINT workflow_ref_retry_check
        CHECK (num_nulls(retry_of, write_key_run_id, start_step_id) IN (0, 3)) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_ref WHERE retry_of IS NOT NULL) THEN
        RAISE EXCEPTION 'workflow_ref has retries: without their start step they would repeat what the failed run did'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Wait until they are purged, 30 days after they close, or fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;

ALTER TABLE workflow_ref
    DROP CONSTRAINT workflow_ref_retry_check,
    DROP COLUMN start_step_id,
    DROP COLUMN write_key_run_id,
    DROP COLUMN retry_of;
