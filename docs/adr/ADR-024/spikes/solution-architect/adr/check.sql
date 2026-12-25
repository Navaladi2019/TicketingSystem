-- ADR-024 functional check (not a benchmark): database rights for stop and retry (D11, D9) and the fence (D6).
\pset pager off
\set ON_ERROR_STOP off
SET client_min_messages = warning;
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN;
CREATE TABLE records (tenant_id uuid, id uuid, version int DEFAULT 1, PRIMARY KEY (tenant_id, id));
CREATE TABLE workflow_ref (tenant_id uuid, outbox_id uuid, record_id uuid, closed_at timestamptz, outcome text, retry_of uuid,
  step_id uuid, walk_step_id uuid, walk_scheduled_at timestamptz, walk_attempt int, PRIMARY KEY (tenant_id, outbox_id));
CREATE UNIQUE INDEX workflow_ref_retry_of ON workflow_ref (tenant_id, retry_of) WHERE retry_of IS NOT NULL;
ALTER TABLE records ENABLE ROW LEVEL SECURITY; ALTER TABLE records FORCE ROW LEVEL SECURITY;
ALTER TABLE workflow_ref ENABLE ROW LEVEL SECURITY; ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
CREATE POLICY r ON records TO nava_app, nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY s ON workflow_ref FOR SELECT TO nava_app, nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY i ON workflow_ref FOR INSERT TO nava_app, nava_worker WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY uw ON workflow_ref FOR UPDATE TO nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- the new policy
CREATE POLICY workflow_ref_app_stop ON workflow_ref FOR UPDATE TO nava_app
  USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND closed_at IS NULL)
  WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid 
    AND ((closed_at IS NULL AND outcome IS NULL) OR (closed_at IS NOT NULL AND outcome = 'stopped')));
GRANT SELECT, INSERT ON workflow_ref, records TO nava_app, nava_worker;
GRANT UPDATE (version) ON records TO nava_app, nava_worker;
GRANT UPDATE (closed_at, outcome) ON workflow_ref TO nava_app;
GRANT UPDATE ON workflow_ref TO nava_worker;
\set A '''aaaaaaaa-0000-0000-0000-000000000000'''
\set B '''bbbbbbbb-0000-0000-0000-000000000000'''
INSERT INTO records VALUES (:A, '00000000-0000-0000-0000-000000000001'), (:B, '00000000-0000-0000-0000-000000000001');
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, closed_at, outcome) VALUES
 (:A, '00000000-0000-0000-0000-0000000000a1', '00000000-0000-0000-0000-000000000001', NULL, NULL),
 (:A, '00000000-0000-0000-0000-0000000000a2', '00000000-0000-0000-0000-000000000001', now(), 'failed'),
 (:A, '00000000-0000-0000-0000-0000000000a3', '00000000-0000-0000-0000-000000000001', NULL, NULL),
 (:B, '00000000-0000-0000-0000-0000000000b1', '00000000-0000-0000-0000-000000000001', NULL, NULL),
 (:B, '00000000-0000-0000-0000-0000000000b2', '00000000-0000-0000-0000-000000000001', now(), 'failed');
\echo ==== 1 rights, as nava_app in tenant A
SET ROLE nava_app; SELECT set_config('app.tenant_id', :A, false) \g /dev/null
\echo 1a stop an open run: expect UPDATE 1
UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id::text LIKE '%a1';
\echo 1b stop it again: expect UPDATE 0
UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id::text LIKE '%a1';
\echo 1c reopen or change the failed run: expect UPDATE 0
UPDATE workflow_ref SET closed_at = NULL, outcome = NULL WHERE outbox_id::text LIKE '%a2';
\echo 1d close an open run as completed: expect a policy error
UPDATE workflow_ref SET closed_at = now(), outcome = 'completed' WHERE outbox_id::text LIKE '%a3';
\echo 1d2 set an outcome on a run that stays open: expect two policy errors
UPDATE workflow_ref SET outcome = 'failed' WHERE outbox_id::text LIKE '%a3';
UPDATE workflow_ref SET outcome = 'stopped' WHERE outbox_id::text LIKE '%a3';
\echo 1d3 close an open run without an outcome: expect a policy error
UPDATE workflow_ref SET closed_at = now() WHERE outbox_id::text LIKE '%a3';
\echo 1e write the position: expect permission denied
UPDATE workflow_ref SET step_id = NULL WHERE outbox_id::text LIKE '%a3';
\echo 1f stop, lock and read a run of tenant B: expect UPDATE 0, 0 rows, 0 rows
UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id::text LIKE '%b1';
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%b1' FOR UPDATE;
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%b2';
\echo 1g row lock on a CLOSED run of tenant A: expect 0 rows, so retry must not use one
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2' FOR UPDATE;
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2' FOR SHARE;
\echo 1h plain read of the same run: expect failed
SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2';
RESET ROLE;
\echo ==== 2 the fence. saved = step the run is on; walk = step the last accepted walk began at
CREATE FUNCTION fence(saved text, walk text, ws int, wa int, n_from text, n_walk text, s int, a int) RETURNS boolean LANGUAGE sql AS $$
 SELECT saved IS NULL
   OR (saved = coalesce(n_from, n_walk) AND NOT (walk = n_walk AND ws = s AND wa > a))
   OR (walk = n_walk AND (ws, wa) <= (s, a)) $$;
SELECT n, what, coalesce(fence(sv, w, ws, wa, f, nw, s, a), false) AS accepted, want, coalesce(fence(sv, w, ws, wa, f, nw, s, a), false) = want AS ok
FROM (VALUES
 (1,'first walk, nothing saved',                              NULL,NULL,NULL,NULL, NULL,'S',10,1,true),
 (2,'next walk, later clock',                                 'P','S',10,1,        'P','Q',20,1,true),
 (3,'next walk, clock went backwards',                        'P','S',10,1,        'P','Q', 5,1,true),
 (4,'continue-as-new, clock went backwards',                  'P','S',10,1,        NULL,'P',5,1,true),
 (5,'repeat of the same walk, higher attempt',                'R','Q',20,1,        'P','Q',20,2,true),
 (6,'same walk scheduled again after a suspension',           'R','Q',20,3,        'P','Q',90,1,true),
 (7,'late attempt 1 after attempt 2 of the same walk',        'R','Q',20,2,        'P','Q',20,1,false),
 (8,'late attempt after the next walk',                       'T','R2',30,1,       'P','Q',20,1,false),
 (9,'late attempt after the next walk, clock went backwards', 'T','R2', 5,1,       'P','Q',20,1,false),
 (10,'late attempt from before the suspension',               'R','Q',90,1,        'P','Q',20,3,false),
 (11,'late attempt 1 of a walk that ends where it began',     'S','S',10,2,        NULL,'S',10,1,false)
) t(n,what,sv,w,ws,wa,f,nw,s,a,want) ORDER BY n;
