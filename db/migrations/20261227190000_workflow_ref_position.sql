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
-- The purge (ADR-021 "Keep signals until they are taken"): nava_purge deletes a
-- signal to an interpreter run 7 days after dispatch only if the run took it
-- (target_seq <= signal_taken_seq) or is closed. A signal whose run it does not
-- find, or whose target_key does not end in a uuid, is kept; the key's shape is
-- tested before the cast, so it raises no error. Every other row, and a dead
-- row, is deleted as before. To answer that, nava_purge sees every workflow_ref
-- row, in the columns db/grants.yaml lists; workflow_ref_purge still lets it
-- delete only what closed more than 30 days ago. The subqueries are scalar, not
-- EXISTS, so that each is one index lookup and never a hashed full scan.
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

ALTER POLICY workflow_ref_purge_select ON workflow_ref USING (true);
ALTER POLICY outbox_purge_select ON outbox
    USING (dead_at < now() - interval '30 days'
        OR (dispatched_at < now() - interval '7 days' AND CASE
            WHEN kind = 'nava.interpreter.signal' AND starts_with(target_key, 'nava.interpreter:') THEN
                COALESCE((SELECT w.closed_at IS NOT NULL OR outbox.target_seq <= w.signal_taken_seq
                          FROM workflow_ref w
                          WHERE w.tenant_id = outbox.tenant_id
                            AND w.outbox_id = CASE WHEN outbox.target_key ~ '^nava\.interpreter:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                                                   THEN substr(outbox.target_key, 18)::uuid END), false)
            ELSE true END));
ALTER POLICY outbox_purge ON outbox
    USING (dead_at < now() - interval '30 days'
        OR (dispatched_at < now() - interval '7 days' AND CASE
            WHEN kind = 'nava.interpreter.signal' AND starts_with(target_key, 'nava.interpreter:') THEN
                COALESCE((SELECT w.closed_at IS NOT NULL OR outbox.target_seq <= w.signal_taken_seq
                          FROM workflow_ref w
                          WHERE w.tenant_id = outbox.tenant_id
                            AND w.outbox_id = CASE WHEN outbox.target_key ~ '^nava\.interpreter:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                                                   THEN substr(outbox.target_key, 18)::uuid END), false)
            ELSE true END));

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER POLICY outbox_purge ON outbox
    USING (dispatched_at < now() - interval '7 days' OR dead_at < now() - interval '30 days');
ALTER POLICY outbox_purge_select ON outbox
    USING (dispatched_at < now() - interval '7 days' OR dead_at < now() - interval '30 days');
ALTER POLICY workflow_ref_purge_select ON workflow_ref
    USING (closed_at < now() - interval '30 days');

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
