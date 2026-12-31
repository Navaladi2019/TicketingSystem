-- TICK-1957 (ADR-024 D6, "Storage"): workflow_walk_log, how a run got to where
-- it is. One row per walk, which is one NextStep call.
--
--   walk_step_id             the step the walk began at. With the run it is the
--                            key, so a repeat of a walk finds its own row.
--   at                       when the walk was first saved; never updated.
--   from_step_id, from_exit  the step the run came from and its way out. Both
--                            empty for a run's first walk.
--   steps                    the steps the walk passed and the one it reached.
--
-- It holds ids and times, never a field value. Its rows go with their run: the
-- purge deletes the workflow_ref row, and the foreign key cascades past row
-- security and without a right for nava_purge. The primary key begins with
-- (tenant_id, run_id), so it serves the cascade and the read of one run's log;
-- there is no other index.
--
-- Rights (db/grants.yaml): nava_worker reads, inserts and updates steps;
-- nava_app reads. Not audited (db/audited-tables.yaml).
--
-- Locks: SHARE ROW EXCLUSIVE on workflow_ref for the foreign key, for a
-- catalogue change: writes of runs wait, reads go on. A file of its own, so
-- that 20261230020000's ACCESS EXCLUSIVE lock is not held for it.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE workflow_walk_log (
    tenant_id    uuid        NOT NULL,
    run_id       uuid        NOT NULL,
    walk_step_id uuid        NOT NULL,
    at           timestamptz NOT NULL DEFAULT now(),
    from_step_id uuid,
    from_exit    uuid,
    steps        uuid[]      NOT NULL,
    CONSTRAINT workflow_walk_log_pkey PRIMARY KEY (tenant_id, run_id, walk_step_id),
    CONSTRAINT workflow_walk_log_run_fkey FOREIGN KEY (tenant_id, run_id)
        REFERENCES workflow_ref (tenant_id, outbox_id) ON DELETE CASCADE,
    CONSTRAINT workflow_walk_log_from_check CHECK (num_nulls(from_step_id, from_exit) IN (0, 2)),
    CONSTRAINT workflow_walk_log_steps_check
        CHECK (cardinality(steps) >= 1 AND array_ndims(steps) = 1 AND num_nulls(VARIADIC steps) = 0)
);
ALTER TABLE workflow_walk_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_walk_log FORCE ROW LEVEL SECURITY;

CREATE POLICY workflow_walk_log_select ON workflow_walk_log FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_walk_log_insert ON workflow_walk_log FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_walk_log_update ON workflow_walk_log FOR UPDATE TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Takes ACCESS EXCLUSIVE on workflow_ref too, to drop the foreign key.
DROP TABLE workflow_walk_log;
