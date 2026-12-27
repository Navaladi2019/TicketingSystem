-- TICK-1676 (ADR-024 D7): how a run ended, on its workflow_ref row.
--
--   outcome         completed, failed or stopped; only on a closed row. A
--                   closed row without one means "result not recorded": the
--                   runs closed before this migration, and those the hourly
--                   check cannot tell.
--   failed_step_id  the step the run failed at (a workflow_definition_versions
--                   step_ids UUID, which no table holds as a key).
--   failure_code    a fixed word for why, never error text.
--
-- A failed run may lack both: a run whose start input was bad has no step, and
-- the hourly check knows no code. The words are not listed here: they are one
-- table in internal/workerguard/runclose.go, and a new word must not need a
-- migration.
--
-- Locks: three ADD COLUMN with no default and two CHECKs NOT VALID are
-- catalogue changes under a short ACCESS EXCLUSIVE lock: no rewrite, no scan.
-- The next migration validates the CHECKs. lock_timeout makes a blocked run
-- fail and be tried again.
--
-- nava_worker gets UPDATE on the three columns (db/grants.yaml), for its own
-- tenant's rows (workflow_ref_update). nava_app gets no UPDATE on
-- them; its SELECT and INSERT come with its table-wide grant.

-- +goose Up

SET LOCAL lock_timeout = '5s';

-- IS NOT DISTINCT FROM: outcome = 'failed' is NULL without an outcome, and a
-- CHECK passes on NULL.
ALTER TABLE workflow_ref
    ADD COLUMN outcome text,
    ADD COLUMN failed_step_id uuid,
    ADD COLUMN failure_code text,
    ADD CONSTRAINT workflow_ref_outcome_check CHECK (
        outcome IS NULL OR (closed_at IS NOT NULL AND outcome IN ('completed', 'failed', 'stopped'))) NOT VALID,
    ADD CONSTRAINT workflow_ref_failure_check CHECK (
        (failed_step_id IS NULL AND failure_code IS NULL) OR outcome IS NOT DISTINCT FROM 'failed') NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref
    DROP CONSTRAINT workflow_ref_failure_check,
    DROP CONSTRAINT workflow_ref_outcome_check,
    DROP COLUMN failure_code,
    DROP COLUMN failed_step_id,
    DROP COLUMN outcome;
