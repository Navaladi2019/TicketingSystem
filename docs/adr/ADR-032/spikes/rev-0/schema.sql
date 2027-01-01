-- Stand-ins for records, workflow_ref, audit-free. Same lock statements as the product code.
CREATE ROLE nava_app LOGIN;
CREATE TABLE records(tenant_id uuid, id uuid, state text NOT NULL, amount int, assignee text, version bigint NOT NULL DEFAULT 1, PRIMARY KEY(tenant_id,id));
CREATE TABLE workflow_ref(tenant_id uuid, outbox_id uuid, record_id uuid, closed_at timestamptz, signal_seq bigint NOT NULL DEFAULT 0, PRIMARY KEY(tenant_id,outbox_id));
CREATE TABLE approval_request(
 tenant_id uuid, id uuid, record_id uuid NOT NULL, from_state text NOT NULL, to_state text NOT NULL,
 need int NOT NULL, content bytea NOT NULL, opened_by text, workflow_ref_id uuid,
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','refused','withdrawn','replaced','expired')),
 expires_at timestamptz NOT NULL DEFAULT now()+interval '7 days', applied_version bigint,
 PRIMARY KEY(tenant_id,id), FOREIGN KEY(tenant_id,record_id) REFERENCES records,
 CHECK ((applied_version IS NOT NULL) = (state='approved')));
CREATE UNIQUE INDEX one_pending ON approval_request(tenant_id,record_id) WHERE state='pending';
CREATE TABLE approval_decision(tenant_id uuid, request_id uuid, principal_id text, stage int, decision text,
 PRIMARY KEY(tenant_id,request_id,principal_id), FOREIGN KEY(tenant_id,request_id) REFERENCES approval_request);
CREATE FUNCTION once() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF OLD.state<>'pending' THEN RAISE EXCEPTION 'closed request' USING ERRCODE='42501'; END IF; RETURN NEW; END$$;
CREATE TRIGGER once BEFORE UPDATE ON approval_request FOR EACH ROW EXECUTE FUNCTION once();
CREATE FUNCTION content(amount int) RETURNS bytea LANGUAGE sql IMMUTABLE AS $$SELECT sha256(convert_to(coalesce(amount::text,'-'),'UTF8'))$$;
DO $$DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['records','workflow_ref','approval_request','approval_decision'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
 EXECUTE format($p$CREATE POLICY p ON %I TO nava_app USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid) WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid)$p$,t);
END LOOP; END$$;
GRANT SELECT,INSERT,UPDATE ON records,workflow_ref,approval_request TO nava_app;
GRANT SELECT,INSERT ON approval_decision TO nava_app;

-- The save gate: what pipeline.update would ask for a guarded move (here: -> 'approved').
CREATE FUNCTION save(rec uuid, expect bigint, new_state text, new_amount int, approval uuid) RETURNS text LANGUAGE plpgsql AS $$
DECLARE r records; BEGIN
 SELECT * INTO r FROM records WHERE id=rec;
 IF r.version<>expect THEN RETURN 'version_conflict'; END IF;
 IF new_state<>r.state AND new_state='approved' AND NOT EXISTS(SELECT 1 FROM approval_request a WHERE a.id=approval AND a.record_id=rec
   AND a.state='approved' AND a.applied_version=expect+1 AND a.from_state=r.state AND a.to_state=new_state)
 THEN RETURN 'approval_required'; END IF;
 UPDATE records SET state=new_state, amount=new_amount, version=version+1 WHERE id=rec AND version=expect;
 RETURN CASE WHEN FOUND THEN 'saved' ELSE 'version_conflict' END; END$$;

-- The decision, in the RFC's lock order: record, run, request.
CREATE FUNCTION decide(req uuid, who text, what text, pause float DEFAULT 0) RETURNS text LANGUAGE plpgsql AS $$
DECLARE q approval_request; r records; n int; s text; BEGIN
 SELECT * INTO q FROM approval_request WHERE id=req; IF NOT FOUND THEN RETURN 'not_found'; END IF;
 PERFORM 1 FROM records WHERE id=q.record_id FOR NO KEY UPDATE;
 IF q.workflow_ref_id IS NOT NULL THEN
   PERFORM 1 FROM workflow_ref WHERE outbox_id=q.workflow_ref_id AND closed_at IS NULL FOR NO KEY UPDATE;
   IF NOT FOUND THEN RETURN 'run_ended'; END IF; END IF;
 SELECT * INTO q FROM approval_request WHERE id=req FOR UPDATE;
 SELECT * INTO r FROM records WHERE id=q.record_id;
 PERFORM pg_sleep(pause);
 IF q.state<>'pending' THEN RETURN 'request_closed'; END IF;
 IF q.expires_at<=clock_timestamp() THEN RETURN 'request_expired'; END IF;
 IF r.state<>q.from_state OR content(r.amount)<>q.content THEN RETURN 'request_outdated'; END IF;
 INSERT INTO approval_decision VALUES(q.tenant_id,req,who,1,what) ON CONFLICT DO NOTHING; IF NOT FOUND THEN RETURN 'already_decided'; END IF;
 IF what='refuse' THEN UPDATE approval_request SET state='refused' WHERE id=req; RETURN 'refused'; END IF;
 SELECT count(*) INTO n FROM approval_decision WHERE request_id=req AND decision='approve';
 IF n<q.need THEN RETURN 'recorded'; END IF;
 UPDATE approval_request SET state='approved', applied_version=r.version+1 WHERE id=req;
 s:=save(q.record_id, r.version, q.to_state, r.amount, req);
 IF s<>'saved' THEN RAISE EXCEPTION 'move failed: %',s; END IF;
 UPDATE workflow_ref SET signal_seq=signal_seq+1 WHERE outbox_id=q.workflow_ref_id;
 RETURN 'moved'; END$$;
