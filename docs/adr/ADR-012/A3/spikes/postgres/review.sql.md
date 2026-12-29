# review.sql

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~sql
CREATE ROLE nava_app; CREATE ROLE nava_worker;
CREATE TABLE workflow_ref(tenant_id uuid, id bigint, closed_at timestamptz, signal_seq bigint DEFAULT 0, PRIMARY KEY(tenant_id,id));
CREATE TABLE agent_run(tenant_id uuid, id bigint, status text NOT NULL DEFAULT 'waiting', exit text, closed_at timestamptz, PRIMARY KEY(tenant_id,id),
 CONSTRAINT agent_run_closed CHECK((closed_at IS NOT NULL)=(status IN('succeeded','failed','cancelled'))),
 CONSTRAINT agent_run_exit CHECK (CASE status WHEN 'succeeded' THEN exit IS NOT NULL AND exit IN('next','on_rejected','on_timeout') WHEN 'failed' THEN exit IS NOT NULL AND exit='on_error' ELSE exit IS NULL END));
-- C1's rule: refuses leaving a terminal status
CREATE FUNCTION cas() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN IF OLD.closed_at IS NOT NULL AND NEW.status<>OLD.status THEN RAISE 'terminal'; END IF; RETURN NEW; END$$;
CREATE TRIGGER cas BEFORE UPDATE ON agent_run FOR EACH ROW EXECUTE FUNCTION cas();
CREATE TABLE agent_action(tenant_id uuid, run_id bigint, call_no int, status text, PRIMARY KEY(tenant_id,run_id,call_no));
CREATE TABLE ai_suggestion(tenant_id uuid, id bigint, run_id bigint, call_no int, payload jsonb, status text NOT NULL, expires_at timestamptz NOT NULL, PRIMARY KEY(tenant_id,id));
CREATE UNIQUE INDEX ai_suggestion_one_open ON ai_suggestion(tenant_id,run_id) WHERE status='pending';
DO $$DECLARE t text; BEGIN FOREACH t IN ARRAY '{workflow_ref,agent_run,agent_action,ai_suggestion}'::text[] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY; CREATE POLICY w ON %I TO nava_worker USING(tenant_id=current_setting(''app.tenant_id'')::uuid); GRANT SELECT,INSERT,UPDATE ON %I TO nava_worker',t,t,t,t); END LOOP; END$$;
-- 200k runs: one tenant has half, 100 share the rest; 1% pending
CREATE TEMP TABLE g AS SELECT n, lpad(CASE WHEN n%2=0 THEN 0 ELSE 1+(n/2)%100 END::text,32,'0')::uuid t FROM generate_series(1,200000) n;
INSERT INTO workflow_ref SELECT t,n FROM g;
INSERT INTO agent_run SELECT t,n,CASE WHEN n%100=0 THEN 'waiting' ELSE 'succeeded' END,CASE WHEN n%100=0 THEN NULL ELSE 'next' END,CASE WHEN n%100=0 THEN NULL ELSE now() END FROM g;
INSERT INTO agent_action SELECT t,n,1,'staged' FROM g;
INSERT INTO ai_suggestion SELECT t,n,n,1,jsonb_build_object('x',repeat('a',300)),CASE WHEN n%100=0 THEN 'pending' ELSE (ARRAY['accepted','rejected','timed_out'])[1+n%3] END,now()+interval '1 hour' FROM g;
VACUUM ANALYZE;
SELECT version();
\set z '''00000000-0000-0000-0000-000000000000'''
SET ROLE nava_worker; SET app.tenant_id='00000000-0000-0000-0000-000000000000';
\echo == P1 finish reads all suggestions of a run, RFC index only
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF) SELECT status FROM ai_suggestion WHERE tenant_id=:z AND run_id=100002;
\echo == P2 open suggestion of a run
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF) SELECT id FROM ai_suggestion WHERE tenant_id=:z AND run_id=100000 AND status='pending';
RESET ROLE; CREATE UNIQUE INDEX ai_suggestion_call ON ai_suggestion(tenant_id,run_id,call_no); ANALYZE ai_suggestion; SET ROLE nava_worker;
\echo == P3 as P1, with UNIQUE (tenant_id,run_id,call_no)
EXPLAIN (ANALYZE,BUFFERS,COSTS OFF) SELECT status FROM ai_suggestion WHERE tenant_id=:z AND run_id=100002;
RESET ROLE; SELECT relname,pg_size_pretty(pg_relation_size(oid)) FROM pg_class WHERE relname LIKE 'ai_suggestion%'; SET ROLE nava_worker;
\echo == W exit changed on a closed run, same status
UPDATE agent_run SET exit='on_rejected' WHERE tenant_id=:z AND id=100002 AND status='succeeded' RETURNING status,exit;
\echo == S run stopped, then expire without looking at the run
BEGIN; UPDATE agent_run SET status='cancelled',closed_at=now() WHERE tenant_id=:z AND id=200; UPDATE ai_suggestion SET expires_at=now()-interval '1 s' WHERE tenant_id=:z AND id=200;
UPDATE ai_suggestion SET status='timed_out' WHERE tenant_id=:z AND run_id=200 AND status='pending' AND expires_at<=now() RETURNING status; COMMIT;
\set z '''00000000-0000-0000-0000-000000000000'''
DROP INDEX ai_suggestion_call;
\echo == K1 RFC indexes only: call 1 of run 100002 is already decided; the insert is repeated
SELECT id,call_no,status FROM ai_suggestion WHERE tenant_id=:z AND run_id=100002;
INSERT INTO ai_suggestion VALUES(:z,900001,100002,1,'{}','pending',now()+interval '1 h') ON CONFLICT DO NOTHING;
SELECT id,call_no,status FROM ai_suggestion WHERE tenant_id=:z AND run_id=100002;
DELETE FROM ai_suggestion WHERE id=900001;
CREATE UNIQUE INDEX ai_suggestion_call ON ai_suggestion(tenant_id,run_id,call_no);
\echo == K2 with the key: repeat of a decided call, repeat of a pending call, second open call
INSERT INTO ai_suggestion VALUES(:z,900001,100002,1,'{}','pending',now()+interval '1 h') ON CONFLICT (tenant_id,run_id,call_no) DO NOTHING;
INSERT INTO ai_suggestion VALUES(:z,900002,100000,1,'{}','pending',now()+interval '1 h') ON CONFLICT (tenant_id,run_id,call_no) DO NOTHING;
INSERT INTO ai_suggestion VALUES(:z,900003,100000,2,'{}','pending',now()+interval '1 h') ON CONFLICT (tenant_id,run_id,call_no) DO NOTHING;
\echo == K3 second open call, conflict target not named
INSERT INTO ai_suggestion VALUES(:z,900003,100000,2,'{}','pending',now()+interval '1 h') ON CONFLICT DO NOTHING;
\echo == R nava_app decides; policy limits status and time
ALTER TABLE ai_suggestion ADD decided_by uuid, ADD decided_at timestamptz;
GRANT SELECT ON workflow_ref,agent_run,ai_suggestion TO nava_app;
GRANT UPDATE(status,closed_at) ON agent_run TO nava_app; GRANT UPDATE(status,decided_by,decided_at) ON ai_suggestion TO nava_app;
CREATE POLICY r1 ON agent_run FOR SELECT TO nava_app USING(tenant_id=current_setting('app.tenant_id')::uuid);
CREATE POLICY r2 ON ai_suggestion FOR SELECT TO nava_app USING(tenant_id=current_setting('app.tenant_id')::uuid);
CREATE POLICY agent_run_app_stop ON agent_run FOR UPDATE TO nava_app USING(tenant_id=current_setting('app.tenant_id')::uuid AND closed_at IS NULL) WITH CHECK(tenant_id=current_setting('app.tenant_id')::uuid AND status='cancelled' AND closed_at=now());
CREATE POLICY ai_suggestion_app_decide ON ai_suggestion FOR UPDATE TO nava_app USING(tenant_id=current_setting('app.tenant_id')::uuid AND status='pending' AND expires_at>now()) WITH CHECK(tenant_id=current_setting('app.tenant_id')::uuid AND status IN('accepted','rejected') AND decided_at=now());
SET ROLE nava_app; SET app.tenant_id='00000000-0000-0000-0000-000000000000';
SELECT 'open run locked' FROM agent_run WHERE tenant_id=:z AND id=300 FOR SHARE;
SELECT 'closed run locked' FROM agent_run WHERE tenant_id=:z AND id=302 FOR SHARE;
UPDATE ai_suggestion SET status='timed_out',decided_at=now() WHERE tenant_id=:z AND run_id=300;
UPDATE ai_suggestion SET status='accepted',decided_at=now() WHERE tenant_id=:z AND run_id=300 RETURNING status;
UPDATE ai_suggestion SET status='rejected',decided_at=now() WHERE tenant_id=:z AND run_id=300 RETURNING status;
UPDATE agent_run SET exit='next' WHERE tenant_id=:z AND id=500;
\echo == N stop leaves exit empty
UPDATE agent_run SET status='cancelled',closed_at=now() WHERE tenant_id=:z AND id=500 RETURNING status,exit;
~~~~
