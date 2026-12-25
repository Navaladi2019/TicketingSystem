-- SP-3: RFC-050 D6 and D7 on the seeded data, as the bootstrap superuser.
-- The columns are TICK-1589's position, D6's fence with the step the walk
-- began at (ruling 2 of 2026-12-25 on TICK-1563), and D7's outcome.
-- 03_index_*.sql adds the open-run index; the rest is the same in both.
\set ON_ERROR_STOP on
SET maintenance_work_mem = '512MB';
SET synchronous_commit = off;
DROP INDEX workflow_ref_record, workflow_ref_purge_closed, workflow_ref_waiting;
ALTER TABLE workflow_ref
    ADD COLUMN definition_id uuid, ADD COLUMN definition_version_id uuid,
    ADD COLUMN step_id uuid, ADD COLUMN cause uuid, ADD COLUMN wait_until timestamptz,
    ADD COLUMN signal_taken_seq bigint NOT NULL DEFAULT 0, ADD COLUMN position_tracked boolean NOT NULL DEFAULT true,
    ADD COLUMN walk_step_id uuid, ADD COLUMN walk_scheduled_at timestamptz, ADD COLUMN walk_attempt integer,
    ADD COLUMN outcome text, ADD COLUMN failed_step_id uuid, ADD COLUMN failed_code uuid,
    ADD CONSTRAINT workflow_ref_outcome_check CHECK (outcome IN ('completed', 'failed', 'stopped'));
ALTER TABLE workflow_ref SET (fillfactor = 80);

CREATE TABLE workflow_walk_log (
    tenant_id uuid NOT NULL, run_id uuid NOT NULL, walk_step_id uuid NOT NULL,
    at timestamptz NOT NULL DEFAULT now(), from_step_id uuid, from_exit uuid, steps uuid[] NOT NULL
);
ALTER TABLE workflow_walk_log OWNER TO nava_migrator;

-- Rebuild workflow_ref in time order at the new fill factor, as rows inserted
-- after the migration would lie.
CREATE TEMP TABLE old AS SELECT * FROM workflow_ref;
SET session_replication_role = replica;
TRUNCATE workflow_ref CASCADE;
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, closed_at, record_changed_signal_id,
    definition_id, definition_version_id, step_id, wait_until, walk_step_id, walk_scheduled_at, walk_attempt, outcome, failed_step_id, failed_code)
SELECT o.tenant_id, o.outbox_id, o.record_id, o.kind, o.created_at, o.closed_at, o.record_changed_signal_id,
       md5(w.k || '/wd/' || w.d)::uuid, md5(w.k || '/wdv/' || w.d || '/' || CASE w.d WHEN 1 THEN w.v ELSE 1 END)::uuid,
       md5(w.k || '/s/' || w.d || '/' || w.step)::uuid, CASE WHEN w.st = 'o' THEN now() + interval '2 days' END,
       md5(w.k || '/s/' || w.d || '/50')::uuid, o.created_at + interval '40 minutes', 1,
       CASE w.st WHEN 'f' THEN 'failed' WHEN 'c' THEN 'completed' END,
       CASE w.st WHEN 'f' THEN md5(w.k || '/s/' || w.d || '/' || w.step)::uuid END, CASE w.st WHEN 'f' THEN md5('code')::uuid END
FROM old o JOIN sp3_run w ON w.run = o.outbox_id
ORDER BY o.created_at, o.tenant_id;

-- Four walks a run, two steps each, from steps 47 to 50, 10 minutes apart. In
-- time order over all runs, so one run's rows do not sit together.
INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, at, from_step_id, from_exit, steps)
SELECT t.tid, w.run, md5(w.k || '/s/' || w.d || '/' || (46 + q))::uuid, w.ts + q * interval '10 minutes', CASE WHEN q > 1 THEN md5(w.k || '/s/' || w.d || '/' || (45 + q))::uuid END, CASE WHEN q > 1 THEN md5('next')::uuid END,
       ARRAY[md5(w.k || '/s/' || w.d || '/' || (46 + q))::uuid, CASE WHEN q = 4 THEN md5(w.k || '/s/' || w.d || '/' || (w.step))::uuid ELSE md5(w.k || '/s/' || w.d || '/' || (47 + q))::uuid END]
FROM sp3_run w JOIN sp3_tenant t USING (k), generate_series(1, 4) q
ORDER BY w.ts + q * interval '10 minutes', w.k;
RESET session_replication_role;

ALTER TABLE workflow_walk_log ADD CONSTRAINT workflow_walk_log_pkey PRIMARY KEY (tenant_id, run_id, walk_step_id);
ALTER TABLE workflow_walk_log ADD CONSTRAINT workflow_walk_log_run_fkey FOREIGN KEY (tenant_id, run_id)
    REFERENCES workflow_ref (tenant_id, outbox_id) ON DELETE CASCADE;
CREATE INDEX workflow_ref_record ON workflow_ref (tenant_id, record_id, kind, created_at DESC);
CREATE INDEX workflow_ref_purge_closed ON workflow_ref (closed_at) WHERE closed_at IS NOT NULL;
CREATE INDEX workflow_ref_waiting ON workflow_ref (tenant_id, record_id) WHERE closed_at IS NULL AND record_changed_signal_id IS NOT NULL;
-- The failed runs' own index (re-check of 2026-12-25), in both variants.
CREATE INDEX workflow_ref_failed ON workflow_ref (tenant_id, definition_id, outbox_id) WHERE outcome = 'failed';

ALTER TABLE workflow_walk_log ENABLE ROW LEVEL SECURITY;
ALTER TABLE workflow_walk_log FORCE ROW LEVEL SECURITY;
CREATE POLICY workflow_walk_log_select ON workflow_walk_log FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_walk_log_insert ON workflow_walk_log FOR INSERT TO nava_worker
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY workflow_walk_log_update ON workflow_walk_log FOR UPDATE TO nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
GRANT SELECT ON workflow_walk_log TO nava_app;
GRANT SELECT, INSERT, UPDATE (steps) ON workflow_walk_log TO nava_worker;
GRANT UPDATE (definition_id, step_id, wait_until, walk_step_id, walk_scheduled_at, walk_attempt, outcome, failed_step_id, failed_code)
    ON workflow_ref TO nava_worker;
