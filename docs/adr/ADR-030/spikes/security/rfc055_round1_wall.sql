\set QUIET 1
\pset format unaligned
\pset tuples_only on
CREATE TABLE tenant(app_id int not null, id int primary key, ref text not null, unique(app_id,ref), unique(app_id,id));
INSERT INTO tenant VALUES(1,11,'acme'),(2,22,'acme');
ALTER TABLE tenant ENABLE ROW LEVEL SECURITY; ALTER TABLE tenant FORCE ROW LEVEL SECURITY;
CREATE POLICY t_app ON tenant USING (app_id = NULLIF(current_setting('notify.app_id',true),'')::int);
CREATE ROLE notify_api LOGIN; CREATE ROLE notify_inbox LOGIN;
-- as in RFC: tenant-only policy
CREATE TABLE inbox(tenant_id int not null, id int, subscriber text, body text, read bool default false, primary key(tenant_id,id));
INSERT INTO inbox VALUES(11,1,'alice','for alice'),(11,2,'bob','for bob'),(22,3,'eve','other host');
ALTER TABLE inbox ENABLE ROW LEVEL SECURITY; ALTER TABLE inbox FORCE ROW LEVEL SECURITY;
CREATE POLICY i_t ON inbox USING (tenant_id = NULLIF(current_setting('notify.tenant_id',true),'')::int);
-- proposed: app + tenant in every row, person policy for inbox role
CREATE TABLE inbox2(app_id int not null, tenant_id int not null, id int, subscriber text, body text, read bool default false, primary key(app_id,tenant_id,id), foreign key(app_id,tenant_id) references tenant(app_id,id));
INSERT INTO inbox2 VALUES(1,11,1,'alice','for alice'),(1,11,2,'bob','for bob'),(2,22,3,'eve','other host');
ALTER TABLE inbox2 ENABLE ROW LEVEL SECURITY; ALTER TABLE inbox2 FORCE ROW LEVEL SECURITY;
CREATE POLICY i2_wall ON inbox2 AS PERMISSIVE USING (app_id = NULLIF(current_setting('notify.app_id',true),'')::int AND tenant_id = NULLIF(current_setting('notify.tenant_id',true),'')::int);
CREATE POLICY i2_person ON inbox2 AS RESTRICTIVE TO notify_inbox USING (subscriber = NULLIF(current_setting('notify.subscriber',true),''));
-- token lookup before any tenant is known
CREATE TABLE token(app_id int, tenant_id int, subscriber text, hash text primary key, expires_at timestamptz);
INSERT INTO token VALUES(1,11,'alice','h-alice',now()+interval '10 min'),(1,11,'bob','h-bob',now()+interval '10 min');
ALTER TABLE token ENABLE ROW LEVEL SECURITY; ALTER TABLE token FORCE ROW LEVEL SECURITY;
CREATE POLICY tok_t ON token TO notify_api USING (tenant_id = NULLIF(current_setting('notify.tenant_id',true),'')::int);
CREATE POLICY tok_h ON token FOR SELECT TO notify_inbox USING (hash = NULLIF(current_setting('notify.token_hash',true),''));
GRANT SELECT ON tenant TO notify_api,notify_inbox; GRANT SELECT,UPDATE ON inbox,inbox2 TO notify_api,notify_inbox; GRANT SELECT ON token TO notify_api,notify_inbox;
SET ROLE notify_api;
\echo A1 app=1 but tenant set straight to 22 (lookup skipped), tenant-only policy:
BEGIN; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','22',true); SELECT count(*) FROM inbox; COMMIT;
\echo A2 same mistake, app+tenant policy:
BEGIN; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','22',true); SELECT count(*) FROM inbox2; COMMIT;
SET ROLE notify_inbox;
\echo B1 alice, query forgets the person, tenant-only policy: update id 2 and rows seen:
BEGIN; SELECT set_config('notify.tenant_id','11',true),set_config('notify.subscriber','alice',true); UPDATE inbox SET read=true WHERE id=2 RETURNING subscriber,body; SELECT count(*) FROM inbox; ROLLBACK;
\echo B2 same, person policy:
BEGIN; SELECT set_config('notify.app_id','1',true),set_config('notify.tenant_id','11',true),set_config('notify.subscriber','alice',true); UPDATE inbox2 SET read=true WHERE id=2 RETURNING subscriber,body; SELECT count(*) FROM inbox2; ROLLBACK;
\echo C1 token lookup with no context (rows):
SELECT count(*) FROM token;
\echo C2 token lookup by presented hash, no definer function:
BEGIN; SELECT set_config('notify.token_hash','h-alice',true); SELECT subscriber,tenant_id FROM token; COMMIT;
