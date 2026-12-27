-- TICK-1589 (ADR-021 "Saving workflow positions", ADR-021-E1, ADR-024 D6): the
-- saved position of every open run, on its workflow_ref row.
--
--   step_id                 the step of the last Directive NextStep returned
--   cause                   StepRef.Cause of that call
--   wait_until              when the timer or signal wait ends
--   definition_version_id   the run's definition version
--   definition_id           the workflow definition; set at the start, or by the
--                           next NextStep of a run that was open already
--   walk_step_id, walk_scheduled_at, walk_attempt
--                           the NextStep call that wrote the position: the step
--                           it began at, and its activity's scheduled time and
--                           attempt. The fence against a late attempt reads them
--   signal_taken_seq        outbox.target_seq of the last signal the run took,
--                           used or dropped
--   position_tracked        the run was started by a producer of this release,
--                           so every signal it took is recorded. Never updated
--
-- What writes them: internal/workerguard/cause.go. No foreign key: what the ids
-- name can be purged first.
--
-- Locks: ADD COLUMN with no default or a constant one is a catalogue change
-- under a short ACCESS EXCLUSIVE lock: no rewrite, no scan. lock_timeout makes
-- a blocked run fail and be tried again. fillfactor 80 leaves room on a page
-- for a HOT update of the position; it applies to pages written from now on.
--
-- nava_worker gets UPDATE on every column but position_tracked, and SELECT on
-- outbox.target_key and target_seq (db/grants.yaml). Its tenant policies cover
-- both tables.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref
    ADD COLUMN step_id uuid,
    ADD COLUMN cause uuid,
    ADD COLUMN wait_until timestamptz,
    ADD COLUMN definition_version_id uuid,
    ADD COLUMN definition_id uuid,
    ADD COLUMN walk_step_id uuid,
    ADD COLUMN walk_scheduled_at timestamptz,
    ADD COLUMN walk_attempt integer,
    ADD COLUMN signal_taken_seq bigint NOT NULL DEFAULT 0,
    ADD COLUMN position_tracked boolean NOT NULL DEFAULT false,
    SET (fillfactor = 80);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref
    RESET (fillfactor),
    DROP COLUMN position_tracked,
    DROP COLUMN signal_taken_seq,
    DROP COLUMN walk_attempt,
    DROP COLUMN walk_scheduled_at,
    DROP COLUMN walk_step_id,
    DROP COLUMN definition_id,
    DROP COLUMN definition_version_id,
    DROP COLUMN wait_until,
    DROP COLUMN cause,
    DROP COLUMN step_id;
