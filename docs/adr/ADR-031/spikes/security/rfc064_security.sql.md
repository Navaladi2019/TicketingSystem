# `rfc064_security.sql`

````sql
-- Security review of RFC-064 rev 0. Run each part in a fresh database: rfc064_rules.sql up to its line 'R1', then the part. PostgreSQL 16.10.
-- PART 1: attacks on rev 0
\echo ==== S1 nobody ever saw the notice: file, confirm, wait, place
SET ROLE nava_directory; :file; :confirm;
RESET ROLE; UPDATE clock SET off='7 days 1 minute'; SET ROLE nava_groupsync; :place;
\echo ==== S2 Keycloak step fails for 7 days, X joins on day 14 (written_at still NULL), approves one hour later
RESET ROLE; UPDATE clock SET off='14 days 2 minutes';
INSERT INTO group_members VALUES(:A,:GR,:X,clk());
UPDATE clock SET off='14 days 1 hour'; SET ROLE nava_app;
INSERT INTO support_grant(tenant_id,id) VALUES(:A,:X);
UPDATE support_grant SET state='approved',decided_by=:X;
RESET ROLE; SELECT state, written_at IS NULL AS not_written FROM admin_restore;
SELECT clk()-added_at AS x_is_admin_for FROM group_members WHERE principal_id=:X;
\echo ==== S3 two-person rule off by nava_onboard at the same moment
SET ROLE nava_onboard; UPDATE tenants SET access_two_person=false WHERE id=:A;
\echo ==== S4 nava_app stops and names somebody else, an id that does not exist
RESET ROLE; UPDATE clock SET off='40 days'; SET ROLE nava_directory; :file; :confirm;
SET ROLE nava_app; UPDATE admin_restore SET state='stopped',stopped_by='00000000-0000-0000-0000-00000000dead',stop_reason='objection' WHERE state='open';
\echo ==== S5 nava_directory cannot see group_members rows (missing policy): old admin enabled and listed
RESET ROLE; UPDATE principals SET enabled=true WHERE id=:OLDADM; ALTER TABLE group_members ENABLE ROW LEVEL SECURITY;
SET ROLE nava_directory; :file; :confirm;
SELECT not_before-notice_at AS notice, listed_admins FROM admin_restore WHERE state='open';

-- PART 2: prototype of the fixes for B1 and B2 (fresh database)
-- Proposed fix, prototype: colleague confirmation, 30 days when a listed admin exists and no colleague does, wait from written_at
ALTER TABLE principals ADD email text;
CREATE FUNCTION colleagues(uuid,text,uuid[]) RETURNS uuid[] LANGUAGE sql STABLE AS $$
 SELECT coalesce(array_agg(id),'{}') FROM principals WHERE tenant_id=$1 AND kind='user' AND enabled AND deleted_at IS NULL AND lower(email) IS DISTINCT FROM $2 AND id<>ALL($3) $$;
ALTER TABLE admin_restore ADD agreed_by uuid;
GRANT UPDATE(agreed_by) ON admin_restore TO nava_app;
UPDATE principals SET email='old@acme.test' WHERE id=:OLDADM; UPDATE principals SET email='x@acme.test' WHERE id=:X; UPDATE principals SET email='y@acme.test' WHERE id=:Y;
CREATE FUNCTION sec_guard() RETURNS trigger LANGUAGE plpgsql AS $$ DECLARE c uuid[]; BEGIN
 c:=colleagues(OLD.tenant_id,OLD.email,OLD.listed_admins);
 IF OLD.state='open' AND NEW.state='placed' THEN
  IF c<>'{}' AND OLD.agreed_by IS NULL THEN RAISE EXCEPTION 'no colleague agreed' USING ERRCODE='42501'; END IF;
  IF c='{}' AND OLD.agreed_by IS NULL AND OLD.listed_admins<>'{}' AND clk()<OLD.notice_at+interval '30 days' THEN RAISE EXCEPTION 'no colleague: 30 days' USING ERRCODE='42501'; END IF;
 ELSIF NEW.agreed_by IS DISTINCT FROM OLD.agreed_by THEN
  IF current_user<>'nava_app' OR OLD.state<>'open' OR NEW.state<>'open' OR OLD.agreed_by IS NOT NULL OR NEW.agreed_by<>ALL(c) THEN RAISE EXCEPTION 'may not agree' USING ERRCODE='42501'; END IF;
 END IF; RETURN NEW; END $$;
CREATE TRIGGER a_sec BEFORE UPDATE ON admin_restore FOR EACH ROW EXECUTE FUNCTION sec_guard();
-- let the agreement through the author's guard
ALTER TABLE admin_restore DISABLE TRIGGER u;
CREATE TRIGGER u2 BEFORE UPDATE ON admin_restore FOR EACH ROW WHEN (OLD.agreed_by IS NOT DISTINCT FROM NEW.agreed_by) EXECUTE FUNCTION admin_restore_guard();
CREATE OR REPLACE FUNCTION support_wait() RETURNS trigger LANGUAGE plpgsql AS $$ BEGIN
 IF NEW.state='approved' AND EXISTS(SELECT 1 FROM admin_restore r WHERE r.tenant_id=NEW.tenant_id
   AND (r.state='open' AND r.lapses_at>clk() OR r.state='placed' AND (r.written_at IS NULL OR r.written_at>clk()-interval '7 days'))
   AND NOT EXISTS(SELECT 1 FROM tenant_admin_group ag JOIN group_members gm USING(tenant_id,group_id)
     WHERE ag.tenant_id=NEW.tenant_id AND gm.principal_id=NEW.decided_by AND gm.added_at<r.notice_at))
 THEN RAISE EXCEPTION 'admin_restore_wait' USING ERRCODE='42501'; END IF; RETURN NEW; END $$;
SET ROLE nava_directory; :file; :confirm;
\echo ==== F1 day 7, nobody agreed: refused
RESET ROLE; UPDATE clock SET off='7 days 1 minute'; SET ROLE nava_groupsync; :place;
\echo ==== F2 the candidate agrees with themselves: refused. A colleague agrees, then place: UPDATE 1 twice
SET ROLE nava_app; UPDATE admin_restore SET agreed_by=:X WHERE state='open'; UPDATE admin_restore SET agreed_by=:Y WHERE state='open';
SET ROLE nava_groupsync; :place;
\echo ==== F3 = S2 again: joins day 14, approves: refused
RESET ROLE; UPDATE clock SET off='14 days 2 minutes'; INSERT INTO group_members VALUES(:A,:GR,:X,clk()); SET ROLE nava_groupsync; UPDATE admin_restore SET written_at=now() WHERE state='placed';
SET ROLE nava_app; INSERT INTO support_grant(tenant_id,id) VALUES(:A,:X); UPDATE support_grant SET state='approved',decided_by=:X;
\echo ==== F4 7 days after written_at: UPDATE 1
RESET ROLE; UPDATE clock SET off='21 days 3 minutes'; SET ROLE nava_app; UPDATE support_grant SET state='approved',decided_by=:X;
\echo ==== F5 no colleague: only the candidate and a listed administrator on leave; day 15 refused
RESET ROLE; DELETE FROM group_members WHERE principal_id=:X; UPDATE principals SET enabled=true WHERE id=:OLDADM; UPDATE principals SET enabled=false WHERE id=:Y;
UPDATE clock SET off='40 days'; SET ROLE nava_directory; :file; :confirm; RESET ROLE; UPDATE clock SET off='55 days'; SET ROLE nava_groupsync; :place;
````
