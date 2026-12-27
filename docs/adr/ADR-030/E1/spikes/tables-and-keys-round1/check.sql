CREATE ROLE notify_owner LOGIN; CREATE ROLE notify_api LOGIN; CREATE ROLE notify_rekey LOGIN;
GRANT CREATE ON SCHEMA public TO notify_owner;
SET ROLE notify_owner;
CREATE FUNCTION app() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.app_id')::bigint $$;
CREATE TABLE application(id bigint PRIMARY KEY);
-- E1-2: tables of the application, written only when no tenant is set
CREATE TABLE topic(app_id bigint REFERENCES application, key text, delay int, PRIMARY KEY(app_id,key));
CREATE TABLE topic_template(app_id bigint, topic text, version int, lang text, body text, PRIMARY KEY(app_id,topic,version,lang), FOREIGN KEY(app_id,topic) REFERENCES topic);
-- E1-3
CREATE FUNCTION canonical_scopes(s text[]) RETURNS text[] LANGUAGE sql IMMUTABLE AS
  $$ SELECT coalesce(array_agg(x ORDER BY x COLLATE "C"),'{}') FROM (SELECT DISTINCT unnest(s) AS x) u $$;
CREATE TABLE api_key(app_id bigint REFERENCES application, id bigint, scopes text[] NOT NULL, tenant_id bigint, slot smallint NOT NULL CHECK (slot IN (1,2)), revoked_at timestamptz,
  PRIMARY KEY(app_id,id), CHECK (cardinality(scopes) > 0 AND scopes = canonical_scopes(scopes)));
CREATE UNIQUE INDEX api_key_two_live ON api_key(app_id,scopes,tenant_id,slot) NULLS NOT DISTINCT WHERE revoked_at IS NULL;
-- E1-4
CREATE TABLE encryption_key(id bigint PRIMARY KEY, app_id bigint, check_value bytea NOT NULL);
CREATE TABLE encryption_key_used(id bigint PRIMARY KEY);
CREATE FUNCTION mark_used() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN INSERT INTO encryption_key_used VALUES(NEW.id); RETURN NULL; END $$;
CREATE TRIGGER mark_used AFTER INSERT ON encryption_key FOR EACH ROW EXECUTE FUNCTION mark_used();
-- E1-6
CREATE TABLE send_count(app_id bigint PRIMARY KEY REFERENCES application, minute timestamptz NOT NULL DEFAULT '-infinity', sent int NOT NULL DEFAULT 0);
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['application','topic','topic_template','api_key','encryption_key','encryption_key_used','send_count'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY',t,t); END LOOP; END $$;
CREATE POLICY p ON application USING (id=app());
CREATE POLICY p ON topic USING (app_id=app());
CREATE POLICY p ON topic_template USING (app_id=app());
CREATE POLICY p ON api_key USING (app_id=app());
CREATE POLICY p ON send_count USING (app_id=app());
DO $$ DECLARE t text; c text; BEGIN FOREACH t IN ARRAY ARRAY['topic','topic_template'] LOOP FOREACH c IN ARRAY ARRAY['INSERT','UPDATE'] LOOP
  EXECUTE format('CREATE POLICY no_tenant_%s ON %I AS RESTRICTIVE FOR %s WITH CHECK (coalesce(current_setting(''notify.tenant_id'',true),'''')='''')',lower(c),t,c); END LOOP; END LOOP; END $$;
CREATE POLICY k ON encryption_key TO notify_rekey USING (true);
CREATE POLICY k ON encryption_key_used FOR INSERT TO notify_rekey WITH CHECK (true);
GRANT SELECT ON application TO notify_api;
GRANT SELECT,INSERT,UPDATE ON topic,topic_template TO notify_api;
GRANT SELECT,INSERT,DELETE ON encryption_key TO notify_rekey; GRANT INSERT ON encryption_key_used TO notify_rekey;
GRANT UPDATE(minute,sent) ON send_count TO notify_api;
