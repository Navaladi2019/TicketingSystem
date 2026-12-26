\set VERBOSITY terse
\set ON_ERROR_STOP 0
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_onboard LOGIN;
CREATE FUNCTION t() RETURNS uuid LANGUAGE sql STABLE AS $$SELECT NULLIF(current_setting('app.tenant_id',true),'')::uuid$$;
CREATE TABLE tenants(id uuid PRIMARY KEY, state text NOT NULL); GRANT SELECT ON tenants TO nava_app,nava_onboard;
CREATE TABLE support_grant(tenant_id uuid REFERENCES tenants, id uuid, operator_sub text NOT NULL, scopes text[] NOT NULL,
 window_minutes int NOT NULL CHECK (window_minutes IN (60,240,480,1440)), created_at timestamptz NOT NULL DEFAULT now(), version int NOT NULL DEFAULT 1,
 state text NOT NULL DEFAULT 'pending' CHECK (state IN ('pending','approved','rejected','withdrawn','ended')),
 decided_by uuid, decided_at timestamptz, approved_minutes int, entity_definition_ids uuid[], expires_at timestamptz,
 ended_by uuid, ended_by_operator text, ended_at timestamptz, PRIMARY KEY(tenant_id,id),
 CONSTRAINT decision CHECK (CASE state
  WHEN 'pending' THEN num_nonnulls(decided_by,decided_at,approved_minutes,entity_definition_ids,expires_at,ended_by,ended_by_operator,ended_at)=0
  WHEN 'withdrawn' THEN num_nonnulls(decided_by,decided_at,approved_minutes,entity_definition_ids,expires_at,ended_by)=0 AND num_nonnulls(ended_by_operator,ended_at)=2
  WHEN 'rejected' THEN num_nonnulls(decided_by,decided_at)=2 AND num_nonnulls(approved_minutes,entity_definition_ids,expires_at,ended_by,ended_by_operator,ended_at)=0
  WHEN 'approved' THEN num_nonnulls(decided_by,decided_at,approved_minutes,expires_at)=4 AND num_nonnulls(ended_by,ended_by_operator,ended_at)=0
  ELSE num_nonnulls(decided_by,decided_at,approved_minutes,expires_at,ended_at)=5 AND num_nonnulls(ended_by,ended_by_operator)=1 END),
 CONSTRAINT window_cap CHECK (approved_minutes BETWEEN 15 AND window_minutes),
 CONSTRAINT types_chosen CHECK (state NOT IN ('approved','ended') OR ('records:read'=ANY(scopes)) = (coalesce(cardinality(entity_definition_ids),0)>0)));
CREATE FUNCTION support_grant_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE free text[] := '{state,version,decided_by,decided_at,approved_minutes,entity_definition_ids,expires_at,ended_by,ended_by_operator,ended_at}';
BEGIN
 IF NOT (CASE current_user
  WHEN 'nava_onboard' THEN (OLD.state,NEW.state) IN (('pending','withdrawn'),('approved','ended'))
  WHEN 'nava_app' THEN (OLD.state,NEW.state) IN (('pending','approved'),('pending','rejected'),('approved','ended'))
  ELSE false END) THEN RAISE EXCEPTION '% may not move % to %',current_user,OLD.state,NEW.state USING ERRCODE='42501'; END IF;
 IF (to_jsonb(NEW)-free) IS DISTINCT FROM (to_jsonb(OLD)-free) THEN RAISE EXCEPTION 'request is immutable' USING ERRCODE='42501'; END IF;
 IF OLD.state='approved' AND (NEW.decided_by,NEW.approved_minutes,NEW.entity_definition_ids) IS DISTINCT FROM (OLD.decided_by,OLD.approved_minutes,OLD.entity_definition_ids)
  THEN RAISE EXCEPTION 'decision is final' USING ERRCODE='42501'; END IF;
 NEW.version := OLD.version+1; NEW.decided_at := OLD.decided_at; NEW.expires_at := OLD.expires_at; NEW.ended_at := NULL;
 IF NEW.state IN ('approved','rejected') THEN
  IF OLD.created_at < clock_timestamp()-interval '72 hours' THEN RAISE EXCEPTION 'request expired' USING ERRCODE='42501'; END IF;
  NEW.decided_at := clock_timestamp();
  IF NEW.state='approved' THEN NEW.expires_at := NEW.decided_at + make_interval(mins=>NEW.approved_minutes); END IF;
 ELSE NEW.ended_at := clock_timestamp(); END IF;
 RETURN NEW; END $$;
CREATE TRIGGER support_grant_guard BEFORE UPDATE ON support_grant FOR EACH ROW EXECUTE FUNCTION support_grant_guard();
CREATE TABLE support_session(tenant_id uuid, id uuid, grant_id uuid NOT NULL, operator_sub text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(), expires_at timestamptz NOT NULL,
 code_hash bytea NOT NULL, key_hash bytea, redeemed_at timestamptz, ended_at timestamptz, state text NOT NULL DEFAULT 'issued' CHECK (state IN ('issued','live','ended')),
 PRIMARY KEY(tenant_id,id), UNIQUE(tenant_id,code_hash), UNIQUE(tenant_id,key_hash), FOREIGN KEY(tenant_id,grant_id) REFERENCES support_grant,
 CONSTRAINT session_cap CHECK (expires_at <= created_at+interval '60 minutes'), CONSTRAINT key_state CHECK ((state='issued') = (key_hash IS NULL)));
CREATE FUNCTION support_session_guard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
 IF current_user<>'nava_app' OR (OLD.state,NEW.state) NOT IN (('issued','live'),('live','ended')) THEN RAISE EXCEPTION 'session: % may not move % to %',current_user,OLD.state,NEW.state USING ERRCODE='42501'; END IF;
 IF OLD.key_hash IS NOT NULL AND NEW.key_hash IS DISTINCT FROM OLD.key_hash THEN RAISE EXCEPTION 'key is write-once' USING ERRCODE='42501'; END IF;
 IF NEW.state='live' THEN
  IF OLD.created_at < clock_timestamp()-interval '60 seconds' THEN RAISE EXCEPTION 'code expired' USING ERRCODE='42501'; END IF;
  NEW.redeemed_at := clock_timestamp();
 ELSE NEW.ended_at := clock_timestamp(); END IF; RETURN NEW; END $$;
CREATE TRIGGER support_session_guard BEFORE UPDATE ON support_session FOR EACH ROW EXECUTE FUNCTION support_session_guard();
ALTER TABLE support_grant ENABLE ROW LEVEL SECURITY; ALTER TABLE support_grant FORCE ROW LEVEL SECURITY;
ALTER TABLE support_session ENABLE ROW LEVEL SECURITY; ALTER TABLE support_session FORCE ROW LEVEL SECURITY;
CREATE POLICY g_app_s ON support_grant FOR SELECT TO nava_app USING (tenant_id=t());
CREATE POLICY g_app_u ON support_grant FOR UPDATE TO nava_app USING (tenant_id=t()) WITH CHECK (tenant_id=t());
CREATE POLICY g_on_s ON support_grant FOR SELECT TO nava_onboard USING (tenant_id=t() AND EXISTS(SELECT 1 FROM tenants x WHERE x.id=t() AND x.state IN ('provisioning','active','suspended')));
CREATE POLICY g_on_i ON support_grant FOR INSERT TO nava_onboard WITH CHECK (tenant_id=t() AND state='pending' AND EXISTS(SELECT 1 FROM tenants x WHERE x.id=t() AND x.state='active'));
CREATE POLICY g_on_u ON support_grant FOR UPDATE TO nava_onboard USING (tenant_id=t() AND state IN ('pending','approved') AND EXISTS(SELECT 1 FROM tenants x WHERE x.id=t() AND x.state IN ('provisioning','active','suspended'))) WITH CHECK (tenant_id=t() AND state IN ('withdrawn','ended'));
CREATE POLICY s_app_s ON support_session FOR SELECT TO nava_app USING (tenant_id=t());
CREATE POLICY s_app_u ON support_session FOR UPDATE TO nava_app USING (tenant_id=t()) WITH CHECK (tenant_id=t());
CREATE POLICY s_on_i ON support_session FOR INSERT TO nava_onboard WITH CHECK (tenant_id=t() AND EXISTS(SELECT 1 FROM tenants x WHERE x.id=t() AND x.state='active') AND EXISTS (SELECT 1 FROM support_grant g
 WHERE g.tenant_id=support_session.tenant_id AND g.id=grant_id AND g.state='approved' AND g.expires_at>clock_timestamp() AND g.operator_sub=support_session.operator_sub AND support_session.expires_at<=g.expires_at));
GRANT SELECT, INSERT(tenant_id,id,operator_sub,scopes,window_minutes), UPDATE(state,ended_by_operator) ON support_grant TO nava_onboard;
GRANT SELECT, UPDATE(state,decided_by,approved_minutes,entity_definition_ids,ended_by) ON support_grant TO nava_app;
GRANT INSERT(tenant_id,id,grant_id,operator_sub,expires_at,code_hash) ON support_session TO nava_onboard;
GRANT SELECT, UPDATE(state,key_hash) ON support_session TO nava_app;
\set A '''00000000-0000-0000-0000-00000000000a'''
\set G '''00000000-0000-0000-0000-000000000001'''
\set S '''00000000-0000-0000-0000-0000000000f1'''
INSERT INTO tenants VALUES(:A,'active');
INSERT INTO support_grant(tenant_id,id,operator_sub,scopes,window_minutes,created_at) VALUES(:A,'00000000-0000-0000-0000-000000000073','op1','{config:read}',60,now()-interval '73h');
SELECT set_config('app.tenant_id',:A,false) \g /dev/null
\set new 'INSERT INTO support_grant(tenant_id,id,operator_sub,scopes,window_minutes) VALUES(t(),:G,''op1'',''{records:read}'',240)'
\set ses 'INSERT INTO support_session(tenant_id,id,grant_id,operator_sub,expires_at,code_hash) VALUES(t(),:S,:G,''op1'',now()+interval ''50 min'',''c1'')'
SET ROLE nava_onboard;
\echo V1 file: INSERT
:new;
\echo V2 backdate created_at: denied
INSERT INTO support_grant(tenant_id,id,operator_sub,scopes,window_minutes,created_at) VALUES(t(),gen_random_uuid(),'op1','{config:read}',60,now()+interval '9d');
\echo V3 onboard approves: refused
UPDATE support_grant SET state='approved' WHERE id=:G;
\echo V4 onboard edits scopes: denied
UPDATE support_grant SET scopes='{config:read,records:read}' WHERE id=:G;
\echo V5 session before approval: refused
:ses;
SET ROLE nava_app;
\echo V6 approve longer than asked: refused
UPDATE support_grant SET state='approved',decided_by=gen_random_uuid(),approved_minutes=480,entity_definition_ids=ARRAY[gen_random_uuid()] WHERE id=:G;
\echo V7 approve records:read with no type: refused
UPDATE support_grant SET state='approved',decided_by=gen_random_uuid(),approved_minutes=60 WHERE id=:G;
\echo V8 caller writes expires_at: denied
UPDATE support_grant SET state='approved',expires_at=now()+interval '9d' WHERE id=:G;
\echo V9 approve a 73 h old request: refused
UPDATE support_grant SET state='approved',decided_by=gen_random_uuid(),approved_minutes=60 WHERE id='00000000-0000-0000-0000-000000000073';
\echo V10 approve, shortened: UPDATE 1, expiry about 60 min, version 2
UPDATE support_grant SET state='approved',decided_by=gen_random_uuid(),approved_minutes=60,entity_definition_ids=ARRAY[gen_random_uuid()] WHERE id=:G;
SELECT state,version,expires_at-decided_at AS lasts FROM support_grant WHERE id=:G;
\echo V11 renew or add a type to an approved grant: refused twice
UPDATE support_grant SET approved_minutes=240 WHERE id=:G;
UPDATE support_grant SET state='ended',ended_by=gen_random_uuid(),entity_definition_ids=ARRAY[gen_random_uuid()] WHERE id=:G;
SET ROLE nava_onboard;
\echo V12 session over 60 min: refused, then a good one: INSERT
INSERT INTO support_session(tenant_id,id,grant_id,operator_sub,expires_at,code_hash) VALUES(t(),gen_random_uuid(),:G,'op1',now()+interval '61 min','cx');
:ses;
\echo V13 onboard sets a key or redeems: denied
UPDATE support_session SET key_hash='k',state='live' WHERE id=:S;
SET ROLE nava_app;
\echo V14 redeem: UPDATE 1, redeem again: refused
UPDATE support_session SET key_hash='k1',state='live' WHERE id=:S;
UPDATE support_session SET key_hash='k2',state='live' WHERE id=:S;
\echo V15 tenant suspended, onboard ends: no operator refused, with operator UPDATE 1
RESET ROLE; UPDATE tenants SET state='suspended'; SET ROLE nava_onboard;
UPDATE support_grant SET state='ended' WHERE id=:G;
UPDATE support_grant SET state='ended',ended_by_operator='op2' WHERE id=:G;
\echo V16 suspended: new request refused
INSERT INTO support_grant(tenant_id,id,operator_sub,scopes,window_minutes) VALUES(t(),gen_random_uuid(),'op1','{config:read}',60);
SET ROLE nava_app;
\echo V17 revive: refused
UPDATE support_grant SET state='approved' WHERE id=:G;
\echo V18 owner or superuser edits: refused
RESET ROLE; UPDATE support_grant SET state='approved' WHERE id=:G;
SELECT state,ended_by_operator,ended_at IS NOT NULL AS has_end,version FROM support_grant WHERE id=:G;
-- fixture for race.sh
DELETE FROM support_session; DELETE FROM support_grant; UPDATE tenants SET state='active';
SET ROLE nava_onboard; :new; SET ROLE nava_app;
UPDATE support_grant SET state='approved',decided_by=gen_random_uuid(),approved_minutes=60,entity_definition_ids=ARRAY[gen_random_uuid()] WHERE id=:G;
SET ROLE nava_onboard; :ses; SET ROLE nava_app; UPDATE support_session SET key_hash='k1',state='live' WHERE id=:S;
