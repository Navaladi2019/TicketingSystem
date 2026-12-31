# `adr031_rules.sql`

````sql
\set VERBOSITY terse
\pset format unaligned
\pset tuples_only on
-- ADR-031, final rules (RFC-064 rev 1 with the corrections of the last check). Simplified tables, NOT the real schema.
-- clk() stands in for clock_timestamp(). EVERY ROLE HAS ITS OWN CONNECTION (\c): with one shared session the first draft's Stop error stayed hidden.
-- Run: docker run -d --name ar -e POSTGRES_PASSWORD=x postgres:16.10; docker exec -i ar psql -U postgres < adr031_rules.sql
CREATE ROLE nava_app LOGIN; CREATE ROLE nava_onboard LOGIN; CREATE ROLE nava_directory LOGIN; CREATE ROLE nava_groupsync LOGIN;
CREATE TABLE clock(off interval NOT NULL); INSERT INTO clock VALUES('0'); GRANT SELECT ON clock TO PUBLIC;
CREATE FUNCTION clk() RETURNS timestamptz LANGUAGE sql STABLE AS 'SELECT clock_timestamp()+off FROM public.clock';
CREATE FUNCTION t() RETURNS uuid LANGUAGE sql STABLE AS $$SELECT NULLIF(current_setting('app.tenant_id',true),'')::uuid$$;
CREATE TABLE tenants(id uuid PRIMARY KEY, state text NOT NULL DEFAULT 'active', state_version bigint NOT NULL DEFAULT 1, access_two_person boolean NOT NULL DEFAULT true);
CREATE TABLE tenant_email_domain(tenant_id uuid, domain text);
CREATE TABLE principals(tenant_id uuid, id uuid, kind text DEFAULT 'user', enabled boolean DEFAULT true, deleted_at timestamptz, email text, keycloak_user_id text, PRIMARY KEY(tenant_id,id));
CREATE TABLE tenant_admin_group(tenant_id uuid PRIMARY KEY, group_id uuid);
CREATE TABLE group_members(tenant_id uuid, group_id uuid, principal_id uuid, PRIMARY KEY(tenant_id,group_id,principal_id));
CREATE TABLE support_grant(tenant_id uuid, id uuid, state text NOT NULL DEFAULT 'pending', decided_by uuid, PRIMARY KEY(tenant_id,id));
CREATE TABLE admin_restore(tenant_id uuid REFERENCES tenants, id uuid, state text NOT NULL DEFAULT 'filed' CHECK(state IN('filed','open','placed','stopped')),
 email text, reason text NOT NULL, filed_by text NOT NULL, filed_by_email text, filed_at timestamptz NOT NULL,
 confirmed_by text, confirmed_by_email text, contact_reference text, handover_reference text, notice_at timestamptz, not_before timestamptz, lapses_at timestamptz,
 listed_admins uuid[], needs_agreement boolean, state_version bigint, candidate_principal_id uuid, keycloak_user_id text, candidate_seen_at timestamptz,
 agreed_by uuid, agreed_at timestamptz, placed_at timestamptz, admin_since timestamptz, stopped_at timestamptz, stopped_by uuid, stopped_by_operator text, stop_reason text,
 PRIMARY KEY(tenant_id,id), CHECK(confirmed_by<>filed_by), FOREIGN KEY(tenant_id,agreed_by) REFERENCES principals, FOREIGN KEY(tenant_id,stopped_by) REFERENCES principals,
 CHECK(state='stopped' OR admin_since IS NOT NULL OR (email IS NOT NULL AND email=lower(btrim(email)) AND filed_by_email IS NOT NULL)));
CREATE UNIQUE INDEX admin_restore_one ON admin_restore(tenant_id) WHERE state IN('filed','open') OR state='placed' AND admin_since IS NULL;
CREATE FUNCTION enabled_admins(uuid) RETURNS uuid[] LANGUAGE plpgsql STABLE AS $$ DECLARE a uuid[]; BEGIN
 IF NOT EXISTS(SELECT 1 FROM tenant_admin_group WHERE tenant_id=$1) THEN RAISE EXCEPTION 'administrators group not visible' USING ERRCODE='42501'; END IF;
 IF EXISTS(SELECT 1 FROM tenant_admin_group ag JOIN group_members gm USING(tenant_id,group_id) LEFT JOIN principals p ON p.tenant_id=gm.tenant_id AND p.id=gm.principal_id WHERE ag.tenant_id=$1 AND p.id IS NULL)
 THEN RAISE EXCEPTION 'a member is not visible' USING ERRCODE='42501'; END IF;
 SELECT coalesce(array_agg(p.id ORDER BY p.id),'{}') INTO a FROM tenant_admin_group ag JOIN group_members gm USING(tenant_id,group_id)
 JOIN principals p ON p.tenant_id=gm.tenant_id AND p.id=gm.principal_id WHERE ag.tenant_id=$1 AND p.kind='user' AND p.enabled AND p.deleted_at IS NULL; RETURN a; END $$;
-- colleagues: enabled people who are not the candidate, not listed, not an operator by address. No address: counts as a colleague, but may not agree.
CREATE FUNCTION colleagues(r admin_restore, may_agree boolean) RETURNS SETOF uuid LANGUAGE sql STABLE AS $$
 SELECT p.id FROM principals p WHERE p.tenant_id=r.tenant_id AND p.kind='user' AND p.enabled AND p.deleted_at IS NULL AND p.id<>ALL(r.listed_admins)
 AND p.id IS DISTINCT FROM r.candidate_principal_id AND (r.keycloak_user_id IS NULL OR p.keycloak_user_id IS DISTINCT FROM r.keycloak_user_id)
 AND CASE WHEN p.email IS NULL THEN NOT may_agree ELSE lower(btrim(p.email)) NOT IN (r.email,lower(r.filed_by_email),lower(r.confirmed_by_email)) END $$;
CREATE FUNCTION waiting(state text,lapses_at timestamptz,admin_since timestamptz,stop_reason text,stopped_at timestamptz) RETURNS boolean LANGUAGE sql STABLE AS $$ SELECT $1='open' AND $2>clk()
 OR $1='placed' AND ($3 IS NULL OR $3>clk()-interval '7 days') OR $1='stopped' AND $4='not_added' AND $5>clk()-interval '7 days' $$;
CREATE FUNCTION admin_restore_insert() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF current_user<>'nava_directory' OR NEW.state<>'filed' THEN RAISE EXCEPTION 'only nava_directory files' USING ERRCODE='42501'; END IF;
 IF NOT EXISTS(SELECT 1 FROM tenants WHERE id=NEW.tenant_id AND state='active') THEN RAISE EXCEPTION 'tenant not active or not visible' USING ERRCODE='42501'; END IF;
 PERFORM enabled_admins(NEW.tenant_id);
 IF NOT EXISTS(SELECT 1 FROM tenant_email_domain WHERE tenant_id=NEW.tenant_id AND domain=split_part(NEW.email,'@',2)) THEN RAISE EXCEPTION 'foreign domain' USING ERRCODE='42501'; END IF;
 IF NEW.email=lower(NEW.filed_by_email) THEN RAISE EXCEPTION 'own address' USING ERRCODE='42501'; END IF;
 NEW.filed_at:=clk(); RETURN NEW; END $$;
CREATE TRIGGER i BEFORE INSERT ON admin_restore FOR EACH ROW EXECUTE FUNCTION admin_restore_insert();
CREATE FUNCTION admin_restore_guard() RETURNS trigger LANGUAGE plpgsql AS $$
DECLARE n admin_restore := OLD; ten_state text; ten_version bigint; ok boolean; mv text := OLD.state||'>'||NEW.state;
BEGIN
 IF current_user IN('nava_directory','nava_groupsync') THEN SELECT state,state_version INTO ten_state,ten_version FROM tenants WHERE id=OLD.tenant_id;
  IF NOT FOUND THEN RAISE EXCEPTION 'tenant not visible' USING ERRCODE='42501'; END IF; END IF;
 IF current_user='nava_directory' AND mv='filed>open' THEN
  IF num_nulls(NEW.confirmed_by,NEW.confirmed_by_email,NEW.contact_reference,NEW.handover_reference)>0 OR ten_state<>'active' OR OLD.filed_at<=clk()-interval '72 hours' OR OLD.email=lower(NEW.confirmed_by_email)
  THEN RAISE EXCEPTION 'cannot confirm' USING ERRCODE='42501'; END IF;
  n.state:='open'; n.confirmed_by:=NEW.confirmed_by; n.confirmed_by_email:=NEW.confirmed_by_email; n.contact_reference:=NEW.contact_reference; n.handover_reference:=NEW.handover_reference;
  n.notice_at:=clk(); n.listed_admins:=enabled_admins(OLD.tenant_id); n.state_version:=ten_version;
  SELECT id,keycloak_user_id INTO n.candidate_principal_id,n.keycloak_user_id FROM principals WHERE tenant_id=OLD.tenant_id AND kind='user' AND deleted_at IS NULL AND lower(btrim(email))=OLD.email;
  n.needs_agreement:=EXISTS(SELECT 1 FROM colleagues(n,false));
  n.not_before:=n.notice_at+CASE WHEN n.listed_admins='{}' THEN interval '7 days' WHEN n.needs_agreement THEN interval '14 days' ELSE interval '30 days' END; n.lapses_at:=n.not_before+interval '14 days';
 ELSIF current_user='nava_app' AND mv='open>open' THEN
  IF clk()>=OLD.lapses_at OR NEW.agreed_by IS NULL OR NOT EXISTS(SELECT 1 FROM colleagues(OLD,true) c WHERE c=NEW.agreed_by) THEN RAISE EXCEPTION 'may not agree' USING ERRCODE='42501'; END IF;
  n.agreed_by:=NEW.agreed_by; n.agreed_at:=clk();
 ELSIF current_user='nava_groupsync' AND mv='open>open' THEN
  IF NEW.keycloak_user_id IS NULL OR OLD.candidate_seen_at IS NOT NULL OR (OLD.keycloak_user_id<>NEW.keycloak_user_id) THEN RAISE EXCEPTION 'another account' USING ERRCODE='42501'; END IF;
  n.keycloak_user_id:=NEW.keycloak_user_id; n.candidate_seen_at:=clk();
 ELSIF current_user='nava_groupsync' AND mv='open>placed' THEN
  IF OLD.candidate_seen_at IS NULL OR clk()<OLD.not_before OR clk()>=OLD.lapses_at THEN RAISE EXCEPTION 'not signed in, too early or lapsed' USING ERRCODE='42501'; END IF;
  IF ten_state<>'active' OR ten_version<>OLD.state_version THEN RAISE EXCEPTION 'tenant was suspended' USING ERRCODE='42501'; END IF;
  IF NOT EXISTS(SELECT 1 FROM principals WHERE tenant_id=OLD.tenant_id AND keycloak_user_id=OLD.keycloak_user_id AND kind='user' AND enabled AND deleted_at IS NULL) THEN RAISE EXCEPTION 'the candidate is not visible or not enabled' USING ERRCODE='42501'; END IF;
  IF NOT enabled_admins(OLD.tenant_id) <@ OLD.listed_admins THEN RAISE EXCEPTION 'an administrator is there' USING ERRCODE='42501'; END IF;
  IF (OLD.needs_agreement OR EXISTS(SELECT 1 FROM colleagues(OLD,false))) AND NOT EXISTS(SELECT 1 FROM colleagues(OLD,true) c WHERE c=OLD.agreed_by) THEN RAISE EXCEPTION 'no colleague agreed' USING ERRCODE='42501'; END IF;
  n.state:='placed'; n.placed_at:=clk();
 ELSIF current_user='nava_groupsync' AND mv='placed>placed' AND OLD.admin_since IS NULL THEN
  SELECT p.id INTO n.candidate_principal_id FROM principals p WHERE p.tenant_id=OLD.tenant_id AND p.keycloak_user_id=OLD.keycloak_user_id AND p.id=ANY(enabled_admins(OLD.tenant_id));
  IF NOT FOUND THEN RAISE EXCEPTION 'not an administrator yet' USING ERRCODE='42501'; END IF;
  n.admin_since:=clk(); n.email:=NULL; n.filed_by_email:=NULL; n.confirmed_by_email:=NULL;
 ELSIF NEW.state='stopped' AND OLD.state<>'stopped' AND OLD.admin_since IS NULL THEN
  ok := CASE current_user
   WHEN 'nava_directory' THEN OLD.state IN('filed','open') AND NEW.stopped_by_operator IS NOT NULL
   WHEN 'nava_app' THEN OLD.state='open' AND NEW.stop_reason='objection' AND EXISTS(SELECT 1 FROM principals p WHERE p.tenant_id=OLD.tenant_id AND p.id=NEW.stopped_by AND p.kind='user' AND p.enabled AND p.deleted_at IS NULL)
   WHEN 'nava_groupsync' THEN CASE NEW.stop_reason
     WHEN 'admin_present' THEN OLD.state='open' AND enabled_admins(OLD.tenant_id)<>'{}'
     WHEN 'tenant_suspended' THEN OLD.state='open' AND (ten_state<>'active' OR ten_version<>OLD.state_version)
     WHEN 'lapsed' THEN OLD.state='filed' AND OLD.filed_at<=clk()-interval '72 hours' OR OLD.state='open' AND OLD.lapses_at<=clk()
     WHEN 'not_added' THEN OLD.state='placed' AND OLD.placed_at<=clk()-interval '7 days' AND NOT EXISTS(SELECT 1 FROM principals p JOIN group_members gm ON gm.tenant_id=p.tenant_id AND gm.principal_id=p.id JOIN tenant_admin_group ag ON ag.tenant_id=gm.tenant_id AND ag.group_id=gm.group_id WHERE p.tenant_id=OLD.tenant_id AND p.keycloak_user_id=OLD.keycloak_user_id)
     ELSE false END ELSE false END;
  IF ok IS NOT TRUE THEN RAISE EXCEPTION 'may not stop' USING ERRCODE='42501'; END IF;
  n.state:='stopped'; n.stopped_at:=clk(); n.stopped_by:=NEW.stopped_by; n.stopped_by_operator:=NEW.stopped_by_operator; n.stop_reason:=coalesce(NEW.stop_reason,'operator');
  n.email:=NULL; n.filed_by_email:=NULL; n.confirmed_by_email:=NULL;
 ELSE RAISE EXCEPTION '% may not move % to %',current_user,OLD.state,NEW.state USING ERRCODE='42501'; END IF;
 RETURN n; END $$;
CREATE TRIGGER u BEFORE UPDATE ON admin_restore FOR EACH ROW EXECUTE FUNCTION admin_restore_guard();
CREATE FUNCTION support_wait() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.state='approved' AND EXISTS(SELECT 1 FROM admin_restore r WHERE r.tenant_id=NEW.tenant_id AND waiting(r.state,r.lapses_at,r.admin_since,r.stop_reason,r.stopped_at) AND (NEW.decided_by=ANY(r.listed_admins)) IS NOT TRUE)
 THEN RAISE EXCEPTION 'admin_restore_wait' USING ERRCODE='42501'; END IF; RETURN NEW; END $$;
CREATE TRIGGER w BEFORE UPDATE ON support_grant FOR EACH ROW EXECUTE FUNCTION support_wait();
ALTER TABLE admin_restore ENABLE ROW LEVEL SECURITY; ALTER TABLE admin_restore FORCE ROW LEVEL SECURITY;
CREATE POLICY s ON admin_restore FOR SELECT TO nava_app,nava_onboard,nava_directory,nava_groupsync USING(tenant_id=t());
CREATE POLICY i ON admin_restore FOR INSERT TO nava_directory WITH CHECK(tenant_id=t());
CREATE POLICY u ON admin_restore FOR UPDATE TO nava_app,nava_directory,nava_groupsync USING(tenant_id=t()) WITH CHECK(tenant_id=t());
GRANT SELECT(id,state,state_version) ON tenants TO nava_directory,nava_groupsync; GRANT SELECT(id,state,access_two_person) ON tenants TO nava_app;
GRANT SELECT ON tenant_email_domain TO nava_directory; GRANT SELECT ON principals,tenant_admin_group,group_members TO nava_directory,nava_groupsync,nava_app;
GRANT SELECT ON admin_restore TO nava_onboard,nava_directory,nava_groupsync;
GRANT SELECT(tenant_id,id,state,email,reason,filed_by,filed_at,confirmed_by,notice_at,not_before,lapses_at,listed_admins,needs_agreement,candidate_principal_id,keycloak_user_id,candidate_seen_at,agreed_by,agreed_at,placed_at,admin_since,stopped_at,stopped_by,stopped_by_operator,stop_reason) ON admin_restore TO nava_app;
GRANT INSERT(tenant_id,id,email,reason,filed_by,filed_by_email), UPDATE(state,confirmed_by,confirmed_by_email,contact_reference,handover_reference,stopped_by_operator) ON admin_restore TO nava_directory;
GRANT UPDATE(state,agreed_by,stopped_by,stop_reason) ON admin_restore TO nava_app; GRANT UPDATE(state,keycloak_user_id,stop_reason) ON admin_restore TO nava_groupsync;
GRANT SELECT,INSERT,UPDATE ON support_grant TO nava_app;
CREATE FUNCTION u(n int,k int) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT ('00000000-0000-0000-'||lpad(n::text,4,'0')||'-'||lpad(k::text,12,'0'))::uuid $$;
CREATE FUNCTION seed(n int, adm boolean, who int[]) RETURNS void LANGUAGE sql AS $$
 UPDATE clock SET off='0'; INSERT INTO tenants(id) VALUES(u(n,0)); INSERT INTO tenant_email_domain VALUES(u(n,0),'acme.test'); INSERT INTO tenant_admin_group VALUES(u(n,0),u(n,99));
 INSERT INTO principals(tenant_id,id,enabled,email,keycloak_user_id) VALUES(u(n,0),u(n,1),adm,'old@acme.test','k1'),(u(n,0),u(n,2),true,'X@acme.test','k2');
 INSERT INTO principals(tenant_id,id,email,keycloak_user_id) SELECT u(n,0),u(n,k),CASE k WHEN 3 THEN 'c@acme.test' WHEN 5 THEN 'Op1@acme.test' END,'k'||k FROM unnest(who) k;
 INSERT INTO group_members VALUES(u(n,0),u(n,99),u(n,1)) $$;
\echo P1 a colleague exists, nobody clicks: placing after 8 days refused, and after the notice lapses closed as lapsed
SELECT seed(1,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
UPDATE clock SET off='21 days 1 hour' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='lapsed' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(1,0)::text,false) \g /dev/null
\echo P2 who may agree: candidate, a person without an address, the operators own account: refused three times; the listed administrator: refused
SELECT seed(2,true,'{3,4,5}') \g /dev/null
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(2,2) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(2,4) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(2,5) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(2,1) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\echo P3 the colleague agrees: UPDATE; placing after 13 days refused, after 14 days UPDATE
\c - nava_app
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(2,3) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE clock SET off='13 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE clock SET off='14 days 1 minute' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(2,0)::text,false) \g /dev/null
\echo P4 the colleague agreed, then was disabled: placing refused
SELECT seed(3,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(3,3) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
UPDATE principals SET enabled=false WHERE id=u(3,3) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(3,0)::text,false) \g /dev/null
\echo P5 the colleague agreed, then another person stops it: UPDATE, addresses erased
SELECT seed(4,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(4,3) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='objection',stopped_by=u(4,3) WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(4,0)::text,false) \g /dev/null
SELECT '   '||state||', '||num_nonnulls(email,filed_by_email,confirmed_by_email)||' addresses left' FROM admin_restore WHERE tenant_id=t();
\echo P6 nobody else, a gone administrator listed: 30 days; placing after 29 refused, after 30 UPDATE
SELECT seed(5,true,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
UPDATE clock SET off='29 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
UPDATE clock SET off='30 days 1 minute' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(5,0)::text,false) \g /dev/null
\echo P7 nobody else at all: 7 days, UPDATE. The only other account is the operators own: also 7 days
SELECT seed(6,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
UPDATE clock SET off='7 days 1 minute' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(6,0)::text,false) \g /dev/null
SELECT seed(7,false,'{5}') \g /dev/null
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(7,0)::text,false) \g /dev/null
\echo P8 a colleague appears during a notice that needed no agreement: placing refused until they agree
SELECT seed(8,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
INSERT INTO principals(tenant_id,id,email,keycloak_user_id) VALUES(u(8,0),u(8,3),'c@acme.test','k3') \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(8,3) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(8,0)::text,false) \g /dev/null
\echo P9 the candidate hasnt signed in: placing refused. Another Keycloak account with that address: refused
SELECT seed(9,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k9' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(9,0)::text,false) \g /dev/null
\echo P10 the Keycloak step fails for 8 days: administrator since refused; approval refused; a second restore refused (23505)
SELECT seed(10,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE clock SET off='7 days 1 minute' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE clock SET off='15 days 2 minutes' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='placed' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
INSERT INTO support_grant VALUES(t(),gen_random_uuid());
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE support_grant SET state='approved',decided_by=u(10,2) WHERE state='pending' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\echo P11 now a member: since UPDATE; approval refused 6 d 23 h 59 min later, UPDATE after 7 days and a minute
INSERT INTO group_members VALUES(u(10,0),u(10,99),u(10,2)) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='placed' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE clock SET off='22 days 1 minute' \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
INSERT INTO support_grant VALUES(t(),gen_random_uuid());
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE support_grant SET state='approved',decided_by=u(10,2) WHERE state='pending' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE clock SET off='22 days 3 minutes' \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
INSERT INTO support_grant VALUES(t(),gen_random_uuid());
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
UPDATE support_grant SET state='approved',decided_by=u(10,2) WHERE state='pending' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(10,0)::text,false) \g /dev/null
\echo P12 never added: closing as not_added after 6 days refused, after 7 UPDATE; if they join after all, approval still refused
SELECT seed(11,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE clock SET off='7 days 1 minute' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE clock SET off='13 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='not_added' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE clock SET off='14 days 1 hour' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='not_added' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
INSERT INTO group_members VALUES(u(11,0),u(11,99),u(11,2)) \g /dev/null
UPDATE clock SET off='15 days' \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
INSERT INTO support_grant VALUES(t(),gen_random_uuid());
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
UPDATE support_grant SET state='approved',decided_by=u(11,2) WHERE state='pending' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(11,0)::text,false) \g /dev/null
\echo P13 not_added while they are a member: refused
SELECT seed(12,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
UPDATE clock SET off='7 days 1 minute' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
INSERT INTO group_members VALUES(u(12,0),u(12,99),u(12,2)) \g /dev/null
UPDATE clock SET off='15 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='not_added' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(12,0)::text,false) \g /dev/null
\echo P14 an administrator appears who wasnt listed: placing refused; group sync stops it: UPDATE
SELECT seed(13,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
UPDATE principals SET enabled=true WHERE id=u(13,1) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='admin_present' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(13,0)::text,false) \g /dev/null
\echo P15 admin_present with no enabled administrator: refused
SELECT seed(14,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='admin_present' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(14,0)::text,false) \g /dev/null
\echo P16 suspended and reactivated: placing refused; closing as tenant_suspended UPDATE
SELECT seed(15,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
UPDATE tenants SET state_version=3 WHERE id=u(15,0) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='tenant_suspended' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(15,0)::text,false) \g /dev/null
\echo P17 a listed administrator approves during the notice: UPDATE. A colleague made administrator during it: refused
SELECT seed(16,true,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
INSERT INTO support_grant VALUES(t(),gen_random_uuid());
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
UPDATE support_grant SET state='approved',decided_by=u(16,1) WHERE state='pending' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
INSERT INTO group_members VALUES(u(16,0),u(16,99),u(16,3)) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
INSERT INTO support_grant VALUES(t(),gen_random_uuid());
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
UPDATE support_grant SET state='approved',decided_by=u(16,3) WHERE state='pending' AND tenant_id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(16,0)::text,false) \g /dev/null
\echo P18 two-person rule switched off before filing: stored false, in effect during the notice true
SELECT seed(17,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
UPDATE tenants SET access_two_person=false WHERE id=u(17,0) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
SELECT '   stored '||access_two_person||', in effect '||(access_two_person OR EXISTS(SELECT 1 FROM admin_restore r WHERE r.tenant_id=tenants.id AND waiting(r.state,r.lapses_at,r.admin_since,r.stop_reason,r.stopped_at))) FROM tenants WHERE id=t();
\c - postgres
SELECT set_config('app.tenant_id',u(17,0)::text,false) \g /dev/null
\echo P19 operators: own address, same operator twice, confirming operators address is the candidates, after 72 hours: refused four times; then lapsed UPDATE
SELECT seed(18,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'op1@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op1',confirmed_by_email='op1@acme.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='X@acme.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
UPDATE clock SET off='73 hours' \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='lapsed' WHERE state<>'stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(18,0)::text,false) \g /dev/null
\echo P20 nava_onboard files, agrees, stops: denied three times. Owner changes a row: refused
SELECT seed(19,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
\c - nava_onboard
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by) VALUES(t(),gen_random_uuid(),'x@acme.test','r','op1');
\c - postgres
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
\c - nava_onboard
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_by=u(19,3);
\c - postgres
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
\c - nava_onboard
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped';
\c - postgres
SELECT set_config('app.tenant_id',u(19,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open' WHERE tenant_id=t();
\echo P21 a stop in the name of a person of tenant 1: refused. nava_app writes agreed_at: denied
SELECT seed(20,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='objection',stopped_by=u(1,3) WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
\c - nava_app
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
UPDATE admin_restore SET agreed_at=now();
\c - postgres
SELECT set_config('app.tenant_id',u(20,0)::text,false) \g /dev/null
\echo P22 the tenants row isnt visible to group sync: placing refused, not passed
SELECT seed(21,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
SELECT '   notice '||(not_before-notice_at)||', agreement needed '||needs_agreement||', listed '||cardinality(listed_admins) FROM admin_restore WHERE state='open' AND tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(21,0)::text,false) \g /dev/null
ALTER TABLE tenants DISABLE ROW LEVEL SECURITY;
\echo P23 a colleague without a Keycloak id, candidate unknown to us: agreement needed true. nava_app reads an operators address: denied
SELECT seed(23,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(23,0)::text,false) \g /dev/null
DELETE FROM principals WHERE tenant_id=t() AND id=u(23,2) \g /dev/null
INSERT INTO principals(tenant_id,id,email) VALUES(t(),u(23,3),'c@acme.test') \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(23,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(23,0)::text,false) \g /dev/null
SELECT '   agreement needed '||needs_agreement FROM admin_restore WHERE tenant_id=t();
\c - nava_app
SELECT set_config('app.tenant_id',u(23,0)::text,false) \g /dev/null
SELECT filed_by_email FROM admin_restore;
\c - postgres
SELECT set_config('app.tenant_id',u(23,0)::text,false) \g /dev/null
\echo P24 empty administrators group, a colleague exists, nava_directory cannot see principals: the confirmation passes, placing refused
SELECT seed(24,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
DELETE FROM group_members WHERE tenant_id=t() \g /dev/null
DROP POLICY IF EXISTS pr ON principals \g /dev/null
CREATE POLICY pr ON principals FOR SELECT TO nava_app,nava_groupsync USING(tenant_id=t()) \g /dev/null
ALTER TABLE principals ENABLE ROW LEVEL SECURITY \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
SELECT '   agreement needed '||needs_agreement||', state '||state FROM admin_restore WHERE tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(24,0)::text,false) \g /dev/null
\echo P25 the same, and group sync cannot see principals either: placing refused
SELECT seed(25,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
DELETE FROM group_members WHERE tenant_id=t() \g /dev/null
DROP POLICY IF EXISTS pr ON principals \g /dev/null
CREATE POLICY pr ON principals FOR SELECT TO nava_app USING(tenant_id=t()) \g /dev/null
ALTER TABLE principals ENABLE ROW LEVEL SECURITY \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
SELECT '   agreement needed '||needs_agreement||', state '||state FROM admin_restore WHERE tenant_id=t();
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(25,0)::text,false) \g /dev/null
ALTER TABLE principals DISABLE ROW LEVEL SECURITY \g /dev/null
\echo P26 the candidate is disabled before placing: refused
SELECT seed(26,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
UPDATE principals SET enabled=false WHERE tenant_id=t() AND id=u(26,2) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(26,0)::text,false) \g /dev/null
\echo P27 filing for a suspended tenant: refused
SELECT seed(27,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(27,0)::text,false) \g /dev/null
UPDATE tenants SET state='suspended',state_version=2 WHERE id=t() \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(27,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
\c - postgres
SELECT set_config('app.tenant_id',u(27,0)::text,false) \g /dev/null
\echo P28 stuck: in the group, then disabled. admin_since and not_added refused. Staff remove them from the group: not_added UPDATE
SELECT seed(28,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
\c - nava_directory
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test');
UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed';
\c - postgres
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
UPDATE clock SET off='8 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='open';
\c - postgres
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
INSERT INTO group_members VALUES(t(),u(28,99),u(28,2)) \g /dev/null
UPDATE principals SET enabled=false WHERE tenant_id=t() AND id=u(28,2) \g /dev/null
UPDATE clock SET off='16 days' \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='placed' WHERE state='placed' AND admin_since IS NULL;
\c - postgres
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='not_added' WHERE state='placed';
\c - postgres
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
DELETE FROM group_members WHERE tenant_id=t() AND principal_id=u(28,2) \g /dev/null
\c - nava_groupsync
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
UPDATE admin_restore SET state='stopped',stop_reason='not_added' WHERE state='placed';
\c - postgres
SELECT set_config('app.tenant_id',u(28,0)::text,false) \g /dev/null
````
