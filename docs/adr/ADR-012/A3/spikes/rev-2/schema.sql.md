# schema.sql

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~sql
-- RFC-062 rev 2, simplified tables. Row security on. PostgreSQL 16.10.
CREATE ROLE nava_app; CREATE ROLE nava_worker;
CREATE FUNCTION t() RETURNS uuid STABLE LANGUAGE sql AS $$ SELECT NULLIF(current_setting('app.tenant_id',true),'')::uuid $$;
CREATE TABLE workflow_ref(tenant_id uuid, id int, closed_at timestamptz, outcome text, signal_seq int NOT NULL DEFAULT 0, PRIMARY KEY(tenant_id,id));
CREATE TABLE agent_run(tenant_id uuid, id int, status text NOT NULL DEFAULT 'running', exit text, applied_count smallint,
  created_at timestamptz NOT NULL DEFAULT now(), closed_at timestamptz, PRIMARY KEY(tenant_id,id),
  CONSTRAINT agent_run_closed CHECK ((closed_at IS NOT NULL) = (status IN ('succeeded','failed','cancelled'))),
  CONSTRAINT agent_run_exit CHECK (CASE status
    WHEN 'succeeded' THEN exit IS NOT NULL AND exit IN ('next','on_rejected','on_timeout')
    WHEN 'failed' THEN exit IS NOT NULL AND exit='on_error' ELSE exit IS NULL END),
  CONSTRAINT agent_run_applied CHECK ((applied_count IS NULL) = (exit IS NULL) AND applied_count >= 0 AND (exit <> 'on_rejected' OR applied_count = 0)));
CREATE FUNCTION agent_run_final() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
  IF OLD.closed_at IS NOT NULL AND (NEW.status,NEW.exit,NEW.applied_count,NEW.closed_at) IS DISTINCT FROM (OLD.status,OLD.exit,OLD.applied_count,OLD.closed_at)
  THEN RAISE 'agent_run is closed'; END IF; RETURN NEW; END $$;
CREATE TRIGGER agent_run_final BEFORE UPDATE ON agent_run FOR EACH ROW EXECUTE FUNCTION agent_run_final();
CREATE TABLE agent_action(tenant_id uuid, run_id int, call_no int, status text NOT NULL DEFAULT 'staged', PRIMARY KEY(tenant_id,run_id,call_no));
CREATE TABLE ai_suggestion(tenant_id uuid, id serial, run_id int, call_no int, status text NOT NULL DEFAULT 'pending', expires_at timestamptz NOT NULL,
  decided_by uuid, decided_at timestamptz, PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,run_id,call_no));
CREATE UNIQUE INDEX ai_suggestion_one_open ON ai_suggestion(tenant_id,run_id) WHERE status='pending';
CREATE TABLE outbox(tenant_id uuid, run_id int);
DO $$ DECLARE x text; BEGIN FOREACH x IN ARRAY '{workflow_ref,agent_run,agent_action,ai_suggestion,outbox}'::text[] LOOP
  EXECUTE format('ALTER TABLE %1$I ENABLE ROW LEVEL SECURITY; ALTER TABLE %1$I FORCE ROW LEVEL SECURITY;
   CREATE POLICY w ON %1$I TO nava_worker USING(tenant_id=t()) WITH CHECK(tenant_id=t()); GRANT SELECT,INSERT,UPDATE ON %1$I TO nava_worker;
   CREATE POLICY r ON %1$I FOR SELECT TO nava_app USING(tenant_id=t()); GRANT SELECT ON %1$I TO nava_app',x); END LOOP; END $$;
GRANT USAGE ON SEQUENCE ai_suggestion_id_seq TO nava_worker;
GRANT INSERT ON outbox TO nava_app; CREATE POLICY i ON outbox FOR INSERT TO nava_app WITH CHECK(tenant_id=t());
GRANT UPDATE(closed_at,outcome,signal_seq) ON workflow_ref TO nava_app;
CREATE POLICY workflow_ref_app_update ON workflow_ref FOR UPDATE TO nava_app USING(tenant_id=t() AND closed_at IS NULL)
  WITH CHECK(tenant_id=t() AND ((closed_at IS NULL AND outcome IS NULL) OR (closed_at=now() AND outcome='stopped')));
GRANT UPDATE(status,closed_at) ON agent_run TO nava_app;
CREATE POLICY agent_run_app_stop ON agent_run FOR UPDATE TO nava_app USING(tenant_id=t() AND closed_at IS NULL)
  WITH CHECK(tenant_id=t() AND status='cancelled' AND closed_at=now());
GRANT UPDATE(status,decided_by,decided_at) ON ai_suggestion TO nava_app;
CREATE POLICY ai_suggestion_app_decide ON ai_suggestion FOR UPDATE TO nava_app
  USING(tenant_id=t() AND status='pending' AND expires_at>now())
  WITH CHECK(tenant_id=t() AND status IN('accepted','rejected') AND decided_by IS NOT NULL AND decided_at=now());

CREATE FUNCTION finish(r int, p_failed bool) RETURNS text LANGUAGE plpgsql AS $$ DECLARE x text; n int; rec record; BEGIN
  PERFORM 1 FROM workflow_ref WHERE tenant_id=t() AND id=r FOR UPDATE;
  SELECT * INTO rec FROM agent_run WHERE tenant_id=t() AND id=r FOR UPDATE;
  IF rec.closed_at IS NOT NULL THEN RETURN COALESCE(rec.exit||' '||rec.applied_count,'no path'); END IF;
  SELECT count(*) INTO n FROM agent_action WHERE tenant_id=t() AND run_id=r AND status='applied';
  SELECT CASE WHEN p_failed THEN 'on_error'
    WHEN bool_or(s.status='timed_out') THEN 'on_timeout'
    WHEN bool_or(s.status='pending') OR bool_or(s.status='accepted' AND a.status<>'applied') THEN NULL
    WHEN n>0 THEN 'next' WHEN bool_or(s.status='rejected') THEN 'on_rejected' ELSE 'next' END INTO x
  FROM ai_suggestion s LEFT JOIN agent_action a USING(tenant_id,run_id,call_no) WHERE s.tenant_id=t() AND s.run_id=r;
  IF x IS NULL THEN RETURN 'refused'; END IF;
  UPDATE workflow_ref SET closed_at=now(), outcome=CASE WHEN p_failed THEN 'failed' ELSE 'completed' END WHERE tenant_id=t() AND id=r;
  UPDATE agent_run SET closed_at=now(), status=CASE WHEN p_failed THEN 'failed' ELSE 'succeeded' END, exit=x, applied_count=n WHERE tenant_id=t() AND id=r;
  RETURN x||' '||n; END $$;
CREATE FUNCTION decide(r int, c int, d text) RETURNS text LANGUAGE plpgsql AS $$ DECLARE n int; BEGIN
  PERFORM 1 FROM workflow_ref WHERE tenant_id=t() AND id=r AND closed_at IS NULL FOR UPDATE; IF NOT FOUND THEN RETURN '409'; END IF;
  PERFORM 1 FROM agent_run WHERE tenant_id=t() AND id=r AND closed_at IS NULL FOR SHARE; IF NOT FOUND THEN RETURN '409'; END IF;
  UPDATE ai_suggestion SET status=d,decided_by=t(),decided_at=now() WHERE tenant_id=t() AND run_id=r AND call_no=c AND status='pending' AND expires_at>now();
  GET DIAGNOSTICS n=ROW_COUNT; IF n=0 THEN RETURN '409'; END IF;
  UPDATE workflow_ref SET signal_seq=signal_seq+1 WHERE tenant_id=t() AND id=r; INSERT INTO outbox VALUES(t(),r); RETURN '200'; END $$;
CREATE FUNCTION expire(r int) RETURNS text LANGUAGE plpgsql AS $$ DECLARE n int; BEGIN
  PERFORM 1 FROM workflow_ref WHERE tenant_id=t() AND id=r AND closed_at IS NULL FOR UPDATE; IF NOT FOUND THEN RETURN 'closed'; END IF;
  PERFORM 1 FROM agent_run WHERE tenant_id=t() AND id=r AND closed_at IS NULL FOR SHARE; IF NOT FOUND THEN RETURN 'closed'; END IF;
  UPDATE ai_suggestion SET status='timed_out' WHERE tenant_id=t() AND run_id=r AND status='pending' AND expires_at<=now();
  GET DIAGNOSTICS n=ROW_COUNT; RETURN n; END $$;
~~~~
