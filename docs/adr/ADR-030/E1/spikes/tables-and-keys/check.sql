CREATE ROLE notify_owner LOGIN; CREATE ROLE notify_api LOGIN; CREATE ROLE notify_worker LOGIN; CREATE ROLE notify_rekey LOGIN;
GRANT CREATE ON SCHEMA public TO notify_owner;
SET ROLE notify_owner;
-- a missing setting is an error: no "missing_ok", and '' doesn't cast to a number
CREATE FUNCTION app() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.app_id')::bigint $$;
CREATE FUNCTION ten() RETURNS bigint LANGUAGE sql STABLE AS $$ SELECT current_setting('notify.tenant_id')::bigint $$;
CREATE TABLE application(id bigint PRIMARY KEY);
CREATE TABLE tenant(app_id bigint REFERENCES application, id bigint, PRIMARY KEY(app_id,id));
-- the plan's first text: one table, optional tenant, policy on the application only
CREATE TABLE one_table(app_id bigint, tenant_id bigint, topic text, body text);
-- E1-2
CREATE TABLE topic_template(app_id bigint, topic text, version int, lang text, body text, PRIMARY KEY(app_id,topic,version,lang));
CREATE TABLE tenant_topic_template(app_id bigint, tenant_id bigint, topic text, version int, lang text, body text,
  PRIMARY KEY(app_id,tenant_id,topic,version,lang), FOREIGN KEY(app_id,tenant_id) REFERENCES tenant);
-- E1-3
CREATE TABLE api_key(app_id bigint REFERENCES application, id bigint, scopes text[] NOT NULL, tenant_id bigint, revoked_at timestamptz, PRIMARY KEY(app_id,id));
CREATE FUNCTION two_live_keys() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN
  IF current_setting('spike.lock') = 'on' THEN PERFORM 1 FROM application WHERE id=NEW.app_id FOR UPDATE; END IF;
  IF (SELECT count(*) FROM api_key WHERE app_id=NEW.app_id AND scopes=NEW.scopes
      AND tenant_id IS NOT DISTINCT FROM NEW.tenant_id AND revoked_at IS NULL) > 2 THEN RAISE 'two live keys already'; END IF;
  RETURN NULL; END $$;
CREATE TRIGGER two_live_keys AFTER INSERT OR UPDATE ON api_key FOR EACH ROW WHEN (NEW.revoked_at IS NULL) EXECUTE FUNCTION two_live_keys();
-- E1-4
CREATE TABLE encryption_key(id bigint PRIMARY KEY, app_id bigint, check_value bytea NOT NULL);
CREATE TABLE encryption_key_retired(id bigint PRIMARY KEY);
CREATE FUNCTION retire() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN INSERT INTO encryption_key_retired VALUES(OLD.id); RETURN NULL; END $$;
CREATE FUNCTION refuse_retired() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN
  IF EXISTS(SELECT 1 FROM encryption_key_retired WHERE id=NEW.id) THEN RAISE 'key id is retired'; END IF; RETURN NEW; END $$;
CREATE TRIGGER retire AFTER DELETE ON encryption_key FOR EACH ROW EXECUTE FUNCTION retire();
-- E1-6: one row per application
CREATE TABLE send_count(app_id bigint PRIMARY KEY REFERENCES application, minute timestamptz NOT NULL, sent int NOT NULL);
CREATE TABLE handover(app_id bigint, tenant_id bigint, id int, PRIMARY KEY(app_id,tenant_id,id));
CREATE FUNCTION add_sends(n int, m timestamptz) RETURNS text LANGUAGE plpgsql SECURITY INVOKER AS $$ DECLARE s int; BEGIN
  INSERT INTO send_count AS c VALUES(app(),m,n) ON CONFLICT (app_id) DO UPDATE
    SET sent = CASE WHEN c.minute < EXCLUDED.minute THEN n ELSE c.sent+n END, minute = greatest(c.minute,EXCLUDED.minute) RETURNING sent INTO s;
  IF s > 100 THEN RAISE '429: cap of 100'; END IF; RETURN '   accepted, count '||s; END $$;
DO $$ DECLARE t text; BEGIN FOREACH t IN ARRAY ARRAY['application','tenant','one_table','topic_template','tenant_topic_template','api_key','encryption_key','encryption_key_retired','send_count','handover'] LOOP
  EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY; ALTER TABLE %I FORCE ROW LEVEL SECURITY',t,t); END LOOP; END $$;
CREATE POLICY p ON application USING (id=app());
CREATE POLICY p ON tenant USING (app_id=app());
CREATE POLICY p ON api_key USING (app_id=app());
CREATE POLICY p ON one_table USING (app_id=app());
CREATE POLICY p ON topic_template USING (app_id=app());
CREATE POLICY p ON tenant_topic_template USING (app_id=app() AND tenant_id=ten());
CREATE POLICY p ON send_count USING (app_id=app());
CREATE POLICY p ON handover USING (app_id=app() AND tenant_id=ten());
CREATE POLICY r ON encryption_key FOR SELECT TO notify_api,notify_worker USING (true);
CREATE POLICY k ON encryption_key TO notify_rekey USING (true);
CREATE POLICY k ON encryption_key_retired TO notify_rekey USING (true);
GRANT SELECT,INSERT ON one_table,topic_template,tenant_topic_template TO notify_api;
GRANT SELECT ON topic_template,tenant_topic_template TO notify_worker;
GRANT SELECT ON tenant TO notify_api;
GRANT SELECT ON encryption_key TO notify_api,notify_worker;
GRANT SELECT,INSERT,DELETE ON encryption_key TO notify_rekey;
GRANT SELECT,INSERT ON encryption_key_retired TO notify_rekey;
GRANT SELECT,INSERT,UPDATE ON send_count TO notify_api; GRANT SELECT,INSERT ON handover TO notify_api;
