# `sec1.sql`

````sql
-- Security re-check of RFC-064 rev 1. Append to rfc064_rev1.sql up to its line 'P1'.
\echo T1 S1 again, a colleague exists and nobody clicks, at every day of the notice: refused each time
SELECT seed(31,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(31,0)::text,false) \g /dev/null
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open'; RESET ROLE;
UPDATE clock SET off='7 days 1 hour' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
UPDATE clock SET off='14 days 1 hour' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
UPDATE clock SET off='20 days 1 hour' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
\echo T2 S2 again: placed on day 7, sync stalls 8 days after the Keycloak change; X joins our database on day 15 and approves: refused; 7 days later: UPDATE
SELECT seed(32,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(32,0)::text,false) \g /dev/null
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open'; RESET ROLE;
UPDATE clock SET off='7 days 1 minute' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
UPDATE clock SET off='15 days' \g /dev/null
INSERT INTO group_members VALUES(u(32,0),u(32,99),u(32,2)) \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='placed' AND tenant_id=t(); RESET ROLE;
SET ROLE nava_app; INSERT INTO support_grant VALUES(t(),gen_random_uuid()); UPDATE support_grant SET state='approved',decided_by=u(32,2) WHERE state='pending' AND tenant_id=t(); RESET ROLE;
UPDATE clock SET off='22 days 1 minute' \g /dev/null
SET ROLE nava_app; INSERT INTO support_grant VALUES(t(),gen_random_uuid()); UPDATE support_grant SET state='approved',decided_by=u(32,2) WHERE state='pending' AND tenant_id=t(); RESET ROLE;
\echo T3 the accomplice agrees under another address, then takes the candidate address: placing refused
SELECT seed(33,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(33,0)::text,false) \g /dev/null
UPDATE principals SET email='alias@acme.test' WHERE id=u(33,2) \g /dev/null
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SET ROLE nava_app; UPDATE admin_restore SET agreed_by=u(33,2) WHERE state='open' AND tenant_id=t(); RESET ROLE;
UPDATE principals SET email='x@acme.test' WHERE id=u(33,2) \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open' AND tenant_id=t(); RESET ROLE;
UPDATE clock SET off='8 days' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
\echo T4 the restored person files nothing new: a second restore confirmed during the first wait lists them; approval still refused
SELECT seed(34,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(34,0)::text,false) \g /dev/null
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open'; RESET ROLE;
UPDATE clock SET off='7 days 1 minute' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
INSERT INTO group_members VALUES(u(34,0),u(34,99),u(34,2)) \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='placed' AND tenant_id=t(); RESET ROLE;
UPDATE clock SET off='8 days' \g /dev/null
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'y@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SET ROLE nava_app; INSERT INTO support_grant VALUES(t(),gen_random_uuid()); UPDATE support_grant SET state='approved',decided_by=u(34,2) WHERE state='pending' AND tenant_id=t(); RESET ROLE;
\echo T5 placed and added, then disabled before admin_since: can the row ever finish? day 60
SELECT seed(35,false,'{}') \g /dev/null
SELECT set_config('app.tenant_id',u(35,0)::text,false) \g /dev/null
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open'; RESET ROLE;
UPDATE clock SET off='7 days 1 minute' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
INSERT INTO group_members VALUES(u(35,0),u(35,99),u(35,2)) \g /dev/null
UPDATE principals SET enabled=false WHERE id=u(35,2) \g /dev/null
UPDATE clock SET off='60 days' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='placed' AND tenant_id=t(); RESET ROLE;
SET ROLE nava_groupsync; UPDATE admin_restore SET state='stopped',stop_reason='not_added' WHERE state='placed' AND tenant_id=t(); RESET ROLE;
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
\echo T6 a colleague exists, the admins group is empty, nava_directory cannot see principals (no policy); group sync can
SELECT seed(36,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(36,0)::text,false) \g /dev/null
DELETE FROM group_members WHERE tenant_id=u(36,0) \g /dev/null
ALTER TABLE principals ENABLE ROW LEVEL SECURITY; DROP POLICY IF EXISTS pa ON principals; DROP POLICY IF EXISTS pb ON principals; CREATE POLICY pa ON principals TO nava_app,nava_groupsync USING(true);
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SELECT '   '||state||', needs_agreement '||coalesce(needs_agreement::text,'-')||', notice '||coalesce((not_before-notice_at)::text,'-')||', agreed '||(agreed_by IS NOT NULL) FROM admin_restore WHERE tenant_id=t();
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open'; RESET ROLE;
UPDATE clock SET off='8 days' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
\echo T7 the same, group sync cannot see principals either
SELECT seed(37,false,'{3}') \g /dev/null
SELECT set_config('app.tenant_id',u(37,0)::text,false) \g /dev/null
DELETE FROM group_members WHERE tenant_id=u(37,0) \g /dev/null
ALTER TABLE principals ENABLE ROW LEVEL SECURITY; DROP POLICY IF EXISTS pa ON principals; DROP POLICY IF EXISTS pb ON principals; CREATE POLICY pb ON principals TO nava_app USING(true);
SET ROLE nava_directory; INSERT INTO admin_restore(tenant_id,id,email,reason,filed_by,filed_by_email) VALUES(t(),gen_random_uuid(),'x@acme.test','left','op1','op1@acme.test'); UPDATE admin_restore SET state='open',confirmed_by='op2',confirmed_by_email='op2@nava.test',contact_reference='c',handover_reference='h' WHERE state='filed'; RESET ROLE;
SELECT '   '||state||', needs_agreement '||coalesce(needs_agreement::text,'-')||', notice '||coalesce((not_before-notice_at)::text,'-')||', agreed '||(agreed_by IS NOT NULL) FROM admin_restore WHERE tenant_id=t();
SET ROLE nava_groupsync; UPDATE admin_restore SET keycloak_user_id='k2' WHERE state='open'; RESET ROLE;
UPDATE clock SET off='8 days' \g /dev/null
SET ROLE nava_groupsync; UPDATE admin_restore SET state='placed' WHERE state='open' AND tenant_id=t(); RESET ROLE;
SELECT '   '||state||', needs_agreement '||coalesce(needs_agreement::text,'-')||', notice '||coalesce((not_before-notice_at)::text,'-')||', agreed '||(agreed_by IS NOT NULL) FROM admin_restore WHERE tenant_id=t();
````
