-- Simplified tables; the lock statements are the product's or the ones RFC-066 rev 1 proposes.
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN;
CREATE TABLE records(tenant_id uuid, id uuid, def uuid NOT NULL DEFAULT '00000000-0000-0000-0000-0000000000d1', state text NOT NULL, data jsonb NOT NULL, version bigint NOT NULL DEFAULT 1, PRIMARY KEY(tenant_id,id));
CREATE TABLE workflow_ref(tenant_id uuid, outbox_id uuid, record_id uuid, step text, closed_at timestamptz, signal_seq bigint NOT NULL DEFAULT 0, PRIMARY KEY(tenant_id,outbox_id));
CREATE TABLE approval_guard(tenant_id uuid, entity_definition_id uuid, state text, PRIMARY KEY(tenant_id,entity_definition_id,state));
CREATE TABLE approval_request(tenant_id uuid, id uuid, record_id uuid NOT NULL, from_state text NOT NULL, to_state text NOT NULL, run uuid, signal_id uuid,
 state text NOT NULL DEFAULT 'pending', expires_at timestamptz NOT NULL DEFAULT now()+interval '7 days', closed_at timestamptz, applied_version bigint, content bytea, fields text[],
 PRIMARY KEY(tenant_id,id), FOREIGN KEY(tenant_id,record_id) REFERENCES records, CHECK ((applied_version IS NOT NULL)=(state='approved')));
CREATE UNIQUE INDEX one_pending ON approval_request(tenant_id,record_id) WHERE state='pending';
CREATE INDEX by_ticket ON approval_request(tenant_id,record_id,id DESC);
DO $$DECLARE t text; c text:=$c$tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid$c$; BEGIN
 FOREACH t IN ARRAY ARRAY['records','workflow_ref','approval_guard','approval_request'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t);
  EXECUTE format('CREATE POLICY s ON %I FOR SELECT TO nava_app,nava_worker USING (%s)',t,c);
  IF t<>'approval_request' THEN EXECUTE format('CREATE POLICY i ON %I FOR INSERT TO nava_app,nava_worker WITH CHECK (%s)',t,c);
   EXECUTE format('CREATE POLICY u ON %I FOR UPDATE TO nava_app,nava_worker USING (%s) WITH CHECK (%s)',t,c,c); END IF; END LOOP;
 EXECUTE format($p$CREATE POLICY i ON approval_request FOR INSERT TO nava_app,nava_worker WITH CHECK (%s AND state='pending')$p$,c);
 EXECUTE format($p$CREATE POLICY ua ON approval_request FOR UPDATE TO nava_app USING (%s) WITH CHECK (%s)$p$,c,c);
 EXECUTE format($p$CREATE POLICY uw ON approval_request FOR UPDATE TO nava_worker USING (%s) WITH CHECK (%s AND state NOT IN ('approved','refused'))$p$,c,c);
END$$;
GRANT SELECT,INSERT,UPDATE ON records,workflow_ref,approval_request TO nava_app,nava_worker; GRANT SELECT ON approval_guard TO nava_worker; GRANT SELECT,INSERT ON approval_guard TO nava_app;
-- F1: the trigger. Its proof is the request row itself; no session setting. SECURITY INVOKER.
CREATE FUNCTION approval_guard_check() RETURNS trigger LANGUAGE plpgsql AS $$BEGIN
 IF EXISTS(SELECT 1 FROM approval_guard g WHERE g.tenant_id=NEW.tenant_id AND g.entity_definition_id=NEW.def AND g.state=NEW.state)
  AND NOT EXISTS(SELECT 1 FROM approval_request a WHERE a.tenant_id=NEW.tenant_id AND a.record_id=NEW.id AND a.state='approved'
    AND a.from_state=OLD.state AND a.to_state=NEW.state AND a.applied_version=NEW.version AND a.closed_at=now())
 THEN RAISE EXCEPTION 'approval_required' USING ERRCODE='NV001'; END IF; RETURN NEW; END$$;
CREATE TRIGGER guard BEFORE UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION approval_guard_check();
-- PG-B3: a field that is new since asking and holds the current default is left out. $3 = current defaults.
CREATE FUNCTION content(data jsonb, known text[], defaults jsonb) RETURNS bytea LANGUAGE sql STABLE AS $$
 SELECT sha256(convert_to(coalesce((SELECT jsonb_object_agg(key,value) FROM jsonb_each(data) WHERE key<>'assignee' AND (key=ANY(known) OR NOT (defaults ? key AND defaults->key=value))),'{}')::text,'UTF8'))$$;
