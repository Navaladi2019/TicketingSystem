\set ON_ERROR_STOP 1
-- RFC-059 rev 1 section 6, on top of the 180 real migrations.
SET ROLE nava_migrator;
ALTER TABLE records ADD COLUMN shared_customer_id uuid,
  ADD CONSTRAINT records_shared_customer_fkey FOREIGN KEY (tenant_id, shared_customer_id) REFERENCES external_customer (tenant_id, id);
CREATE INDEX records_list_shared_customer ON records (tenant_id, entity_definition_id, shared_customer_id, updated_at DESC, id DESC) WHERE shared_customer_id IS NOT NULL;
CREATE INDEX records_list_shared_customer_state ON records (tenant_id, entity_definition_id, shared_customer_id, state DESC, updated_at DESC, id DESC) WHERE shared_customer_id IS NOT NULL;
CREATE UNIQUE INDEX external_identity_person ON external_identity (tenant_id, principal_id);
CREATE UNIQUE INDEX external_identity_person_customer ON external_identity (tenant_id, principal_id, customer_id);
DROP INDEX external_identity_principal;
CREATE TABLE external_unshare (tenant_id uuid, customer_id uuid, principal_id uuid, requested_by uuid, created_at timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY (tenant_id, customer_id, principal_id));
ALTER TABLE external_unshare ENABLE ROW LEVEL SECURITY; ALTER TABLE external_unshare FORCE ROW LEVEL SECURITY;
CREATE POLICY u ON external_unshare TO nava_app, nava_worker USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE FUNCTION records_stamp_check() RETURNS trigger LANGUAGE plpgsql VOLATILE AS $$
DECLARE c uuid;
BEGIN
  IF TG_OP = 'UPDATE' AND NEW.shared_customer_id IS DISTINCT FROM OLD.shared_customer_id THEN
    RAISE EXCEPTION 'stamp can only be cleared' USING ERRCODE = 'check_violation';
  END IF;
  PERFORM pg_advisory_xact_lock_shared(hashtextextended('external_sharing:' || NEW.tenant_id::text, 0));
  SELECT customer_id INTO c FROM external_identity WHERE tenant_id = NEW.tenant_id AND principal_id = NEW.requester_id;
  IF TG_OP = 'INSERT' THEN
    IF NEW.created_by IS DISTINCT FROM NEW.requester_id OR c IS DISTINCT FROM NEW.shared_customer_id THEN
      RAISE EXCEPTION 'stamp is not the requester''s company' USING ERRCODE = 'check_violation';
    END IF;
  ELSIF c IS DISTINCT FROM NEW.shared_customer_id THEN
    NEW.shared_customer_id := NULL;
  END IF;
  RETURN NEW;
END $$;
CREATE TRIGGER records_stamp_insert BEFORE INSERT ON records FOR EACH ROW WHEN (NEW.shared_customer_id IS NOT NULL) EXECUTE FUNCTION records_stamp_check();
CREATE TRIGGER records_stamp_update BEFORE UPDATE ON records FOR EACH ROW
  WHEN (NEW.shared_customer_id IS NOT NULL AND (NEW.shared_customer_id IS DISTINCT FROM OLD.shared_customer_id OR NEW.requester_id IS DISTINCT FROM OLD.requester_id))
  EXECUTE FUNCTION records_stamp_check();
RESET ROLE;
-- test scaffolding: broad grants (RLS stays forced), audit commit checks off
GRANT USAGE ON SCHEMA public TO nava_app, nava_worker;
GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO nava_app, nava_worker;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO nava_app, nava_worker;
ALTER POLICY external_identity_select ON external_identity TO nava_app, nava_portal, nava_erasure, nava_onboard, nava_worker;
DO $$ DECLARE r record; BEGIN FOR r IN SELECT tgrelid::regclass t, tgname FROM pg_trigger WHERE tgname LIKE '%commit_check%' AND tgparentid = 0
 LOOP EXECUTE format('ALTER TABLE %s DISABLE TRIGGER %I', r.t, r.tgname); END LOOP; END $$;
-- seed: tenant ..a1; staff ..01; Bob ..b0, Carol ..c0, Dan ..d0; Acme ..ac, Globex ..eb; type ..e1
INSERT INTO tenants (id, state) VALUES ('00000000-0000-4000-8000-0000000000a1','active');
INSERT INTO principals (tenant_id,id,enabled,synced_at,kind,keycloak_user_id,email) VALUES
 ('00000000-0000-4000-8000-0000000000a1','00000000-0000-4000-8000-000000000001',true,now(),'user',gen_random_uuid(),'s@x.test');
INSERT INTO principals (tenant_id,id,enabled,synced_at,kind,email) SELECT '00000000-0000-4000-8000-0000000000a1', ('00000000-0000-4000-8000-0000000000'||x)::uuid,true,now(),'external',x||'@acme.test' FROM unnest(array['b0','c0','d0']) x;
INSERT INTO external_customer (tenant_id,id,name) VALUES ('00000000-0000-4000-8000-0000000000a1','00000000-0000-4000-8000-0000000000ac','Acme'),('00000000-0000-4000-8000-0000000000a1','00000000-0000-4000-8000-0000000000eb','Globex');
INSERT INTO external_identity (tenant_id,id,principal_id,method,subject,customer_id,email_domain,state)
 SELECT '00000000-0000-4000-8000-0000000000a1', gen_random_uuid(), id, 'email', email, '00000000-0000-4000-8000-0000000000ac','acme.test','active' FROM principals WHERE kind='external';
INSERT INTO entity_definitions (tenant_id,id,key,name,number_prefix,current_version) VALUES ('00000000-0000-4000-8000-0000000000a1','00000000-0000-4000-8000-0000000000e1','incident','Incident','INC',1);
