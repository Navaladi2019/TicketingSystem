CREATE ROLE nava_migrator NOLOGIN NOSUPERUSER; CREATE ROLE nava_app LOGIN; CREATE ROLE nava_worker LOGIN; CREATE ROLE nava_inbound LOGIN; CREATE ROLE nava_rekey LOGIN;
GRANT CREATE, USAGE ON SCHEMA public TO nava_migrator; GRANT USAGE ON SCHEMA public TO nava_app,nava_worker,nava_inbound,nava_rekey;
SET ROLE nava_migrator;
CREATE TABLE tenant_secret (
  tenant_id uuid NOT NULL, id uuid NOT NULL, kind text NOT NULL CHECK (kind IN ('inbound_hmac','ai_model_key')),
  version int NOT NULL DEFAULT 1 CHECK (version >= 1), ciphertext bytea NOT NULL CHECK (octet_length(ciphertext) BETWEEN 29 AND 16412),
  created_at timestamptz NOT NULL DEFAULT now(), replaced_at timestamptz,
  PRIMARY KEY (tenant_id,id), UNIQUE (tenant_id,id,version));
CREATE TABLE tenant_secret_key (
  tenant_id uuid NOT NULL, secret_id uuid NOT NULL, secret_version int NOT NULL, kek_id text NOT NULL CHECK (kek_id ~ '^(inbound|outbound):[a-z0-9]+:s[0-9]+:[0-9a-f]{32}$'), wrapped_dek bytea NOT NULL,
  PRIMARY KEY (tenant_id,secret_id,kek_id),
  FOREIGN KEY (tenant_id,secret_id,secret_version) REFERENCES tenant_secret (tenant_id,id,version));
CREATE TABLE consumer (tenant_id uuid, id int, credential_ref uuid, PRIMARY KEY(tenant_id,id), FOREIGN KEY (tenant_id,credential_ref) REFERENCES tenant_secret(tenant_id,id));
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['tenant_secret','tenant_secret_key','consumer'] LOOP
 EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY',t); EXECUTE format('ALTER TABLE %I FORCE ROW LEVEL SECURITY',t); END LOOP; END $$;
\set tp '(tenant_id = NULLIF(current_setting(''app.tenant_id'', true), '''')::uuid)'
CREATE POLICY s_sel ON tenant_secret FOR SELECT TO nava_app USING :tp;
CREATE POLICY s_sel_out ON tenant_secret FOR SELECT TO nava_worker USING (:tp AND kind = 'ai_model_key');
CREATE POLICY s_rk_sel ON tenant_secret FOR SELECT TO nava_rekey USING (true);
CREATE POLICY s_sel_in ON tenant_secret FOR SELECT TO nava_inbound USING (:tp AND kind = 'inbound_hmac');
CREATE POLICY s_ins ON tenant_secret FOR INSERT TO nava_app WITH CHECK :tp;
CREATE POLICY s_upd ON tenant_secret FOR UPDATE TO nava_app USING :tp WITH CHECK :tp;
CREATE POLICY s_del ON tenant_secret FOR DELETE TO nava_app USING :tp;
CREATE POLICY k_sel ON tenant_secret_key FOR SELECT TO nava_app USING :tp;
CREATE POLICY k_sel_in ON tenant_secret_key FOR SELECT TO nava_inbound USING (:tp AND starts_with(kek_id,'inbound:'));
CREATE POLICY k_sel_out ON tenant_secret_key FOR SELECT TO nava_worker USING (:tp AND starts_with(kek_id,'outbound:'));
CREATE POLICY k_ins ON tenant_secret_key FOR INSERT TO nava_app WITH CHECK :tp;
CREATE POLICY k_del ON tenant_secret_key FOR DELETE TO nava_app USING :tp;
CREATE POLICY k_rk_sel ON tenant_secret_key FOR SELECT TO nava_rekey USING (true);
CREATE POLICY k_rk_ins ON tenant_secret_key FOR INSERT TO nava_rekey WITH CHECK (true);
CREATE POLICY k_rk_del ON tenant_secret_key FOR DELETE TO nava_rekey USING (true);
CREATE POLICY c_all ON consumer FOR ALL TO nava_app USING :tp WITH CHECK :tp;
GRANT SELECT (tenant_id,id,kind,version,created_at,replaced_at), INSERT, DELETE, UPDATE (ciphertext,version,replaced_at) ON tenant_secret TO nava_app;
GRANT SELECT ON tenant_secret TO nava_worker, nava_inbound;
GRANT SELECT (tenant_id,secret_id,secret_version,kek_id), INSERT, DELETE ON tenant_secret_key TO nava_app;
GRANT SELECT ON tenant_secret_key TO nava_worker, nava_inbound;
GRANT SELECT, INSERT, DELETE ON tenant_secret_key TO nava_rekey;
GRANT SELECT, INSERT, DELETE ON consumer TO nava_app;
GRANT SELECT (tenant_id,id,kind,version) ON tenant_secret TO nava_rekey;
