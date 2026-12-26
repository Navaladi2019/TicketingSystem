-- ADR-024-E1 functional check (not a benchmark): rights and table check for ending agent_run.
\pset pager off
\pset footer off
\set ON_ERROR_STOP off
\set tn 'NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid'
SET client_min_messages = warning;
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN;
CREATE TABLE workflow_ref (tenant_id uuid, outbox_id uuid, kind text NOT NULL, closed_at timestamptz, outcome text, PRIMARY KEY (tenant_id, outbox_id));
CREATE TABLE agent_run (tenant_id uuid, id uuid, workflow_id text NOT NULL, status text NOT NULL DEFAULT 'starting'
    CHECK (status IN ('starting','running','waiting','succeeded','failed','cancelled')), closed_at timestamptz, cost_micros bigint DEFAULT 0,
  PRIMARY KEY (tenant_id, id),
  CONSTRAINT agent_run_closed CHECK ((closed_at IS NOT NULL) = (status IN ('succeeded','failed','cancelled'))));
CREATE INDEX agent_run_open ON agent_run (tenant_id, workflow_id) WHERE closed_at IS NULL;
ALTER TABLE workflow_ref ENABLE ROW LEVEL SECURITY; ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
ALTER TABLE agent_run ENABLE ROW LEVEL SECURITY; ALTER TABLE agent_run FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON workflow_ref FOR SELECT TO nava_app, nava_worker USING (tenant_id = :tn);
CREATE POLICY i ON workflow_ref FOR INSERT TO nava_worker WITH CHECK (tenant_id = :tn);
CREATE POLICY w ON workflow_ref FOR UPDATE TO nava_worker USING (tenant_id = :tn);
CREATE POLICY workflow_ref_app_update ON workflow_ref FOR UPDATE TO nava_app
  USING (tenant_id = :tn AND closed_at IS NULL)
  WITH CHECK (tenant_id = :tn AND ((closed_at IS NULL AND outcome IS NULL) OR (closed_at = now() AND outcome = 'stopped')));
CREATE POLICY s ON agent_run FOR SELECT TO nava_app, nava_worker USING (tenant_id = :tn);
CREATE POLICY i ON agent_run FOR INSERT TO nava_worker WITH CHECK (tenant_id = :tn);
CREATE POLICY w ON agent_run FOR UPDATE TO nava_worker USING (tenant_id = :tn);
-- the new policy
CREATE POLICY agent_run_app_stop ON agent_run FOR UPDATE TO nava_app
  USING (tenant_id = :tn AND closed_at IS NULL)
  WITH CHECK (tenant_id = :tn AND status = 'cancelled' AND closed_at = now());
GRANT SELECT ON workflow_ref, agent_run TO nava_app, nava_worker;
GRANT INSERT, UPDATE ON workflow_ref, agent_run TO nava_worker;
GRANT UPDATE (closed_at, outcome) ON workflow_ref TO nava_app;
GRANT UPDATE (status, closed_at) ON agent_run TO nava_app;
\set A '''aaaaaaaa-0000-0000-0000-000000000000'''
\set B '''bbbbbbbb-0000-0000-0000-000000000000'''
INSERT INTO agent_run (tenant_id, id, workflow_id, status, closed_at) VALUES
 (:A, '00000000-0000-0000-0000-0000000000a1', 'p', 'waiting', NULL),
 (:A, '00000000-0000-0000-0000-0000000000a2', 'p', 'succeeded', now()),
 (:A, '00000000-0000-0000-0000-0000000000a3', 'p', 'starting', NULL),
 (:B, '00000000-0000-0000-0000-0000000000b1', 'p', 'waiting', NULL);
\echo ==== 1 table check, as superuser: expect two check violations
INSERT INTO agent_run (tenant_id, id, workflow_id, status, closed_at) VALUES (:A, gen_random_uuid(), 'x', 'failed', NULL);
INSERT INTO agent_run (tenant_id, id, workflow_id, status, closed_at) VALUES (:A, gen_random_uuid(), 'x', 'waiting', now());
\echo ==== 2 rights, as nava_app in tenant A
SET ROLE nava_app; SELECT set_config('app.tenant_id', :A, false) \g /dev/null
\echo 2a set failed, set succeeded, close without a status: expect three errors
UPDATE agent_run SET status = 'failed', closed_at = now() WHERE id::text LIKE '%a1';
UPDATE agent_run SET status = 'succeeded', closed_at = now() WHERE id::text LIKE '%a1';
UPDATE agent_run SET closed_at = now() WHERE id::text LIKE '%a1';
\echo 2b set running on an open run: expect a policy error
UPDATE agent_run SET status = 'running' WHERE id::text LIKE '%a1';
\echo 2c write another column: expect permission denied
UPDATE agent_run SET cost_micros = 1 WHERE id::text LIKE '%a1';
\echo 2d reopen or cancel a run that succeeded: expect UPDATE 0 twice
UPDATE agent_run SET status = 'running', closed_at = NULL WHERE id::text LIKE '%a2';
UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE id::text LIKE '%a2';
\echo 2e cancel, lock and read a run of tenant B: expect UPDATE 0, then no rows twice
UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE id::text LIKE '%b1';
SELECT status FROM agent_run WHERE id::text LIKE '%b1' FOR UPDATE;
SELECT status FROM agent_run WHERE id::text LIKE '%b1';
\echo 2f no tenant set: expect UPDATE 0
SELECT set_config('app.tenant_id', '', false) \g /dev/null
UPDATE agent_run SET status = 'cancelled', closed_at = now();
SELECT set_config('app.tenant_id', :A, false) \g /dev/null
\echo 2i cancel a run with a chosen time: expect two errors
UPDATE agent_run SET status = 'cancelled', closed_at = '1970-01-01' WHERE id::text LIKE '%a1';
UPDATE agent_run SET status = 'cancelled', closed_at = 'infinity' WHERE id::text LIKE '%a1';
\echo 2g cancel a waiting and a starting run: expect UPDATE 2, then UPDATE 0
UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE workflow_id = 'p' AND closed_at IS NULL;
UPDATE agent_run SET status = 'cancelled', closed_at = now() WHERE workflow_id = 'p' AND closed_at IS NULL;
RESET ROLE;
\echo 2j close a workflow_ref row with a chosen time: expect two errors, then UPDATE 1
RESET ROLE; INSERT INTO workflow_ref VALUES (:A, '00000000-0000-0000-0000-0000000000a9', 'nava.interpreter'); SET ROLE nava_app;
UPDATE workflow_ref SET outcome = 'stopped', closed_at = '1970-01-01' WHERE outbox_id::text LIKE '%a9';
UPDATE workflow_ref SET outcome = 'stopped', closed_at = 'infinity' WHERE outbox_id::text LIKE '%a9';
UPDATE workflow_ref SET outcome = 'stopped', closed_at = now() WHERE outbox_id::text LIKE '%a9';
RESET ROLE;
\echo 2h afterwards: expect cancelled, succeeded, cancelled, and tenant B still waiting
SELECT right(id::text, 2) AS run, status, closed_at IS NOT NULL AS closed FROM agent_run ORDER BY 1;
TRUNCATE agent_run;
