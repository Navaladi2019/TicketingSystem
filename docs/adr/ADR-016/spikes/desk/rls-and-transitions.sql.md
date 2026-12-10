Archived verbatim: `rls-and-transitions.sql`

~~~~sql
\set QUIET 1
CREATE ROLE onb; CREATE ROLE opread; CREATE ROLE app;
CREATE TABLE tenants(id int primary key, state text, display_name text, hash bytea);
CREATE TABLE binding(tenant_id int, org text);
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY; ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
ALTER TABLE binding ENABLE ROW LEVEL SECURITY; ALTER TABLE binding FORCE ROW LEVEL SECURITY;
GRANT SELECT,INSERT ON tenants TO onb; GRANT UPDATE(state) ON tenants TO onb; GRANT INSERT ON binding TO onb;
GRANT SELECT(id,state,display_name) ON tenants TO opread;
GRANT SELECT ON tenants TO app;
CREATE FUNCTION cur() RETURNS int LANGUAGE sql STABLE AS $$ SELECT NULLIF(current_setting('app.tenant_id',true),'')::int $$;
CREATE POLICY s ON tenants FOR SELECT TO onb USING (id=cur());
CREATE POLICY sa ON tenants FOR SELECT TO app USING (id=cur());
CREATE POLICY a ON tenants FOR UPDATE TO onb USING (id=cur() AND state='provisioning') WITH CHECK (id=cur() AND state='active');
CREATE POLICY b ON binding FOR INSERT TO onb WITH CHECK (tenant_id IN (SELECT id FROM tenants WHERE state='provisioning'));
INSERT INTO tenants VALUES (1,'provisioning','A'),(2,'provisioning','B'),(3,'active','C');
\set QUIET 0
\echo == T1 baseline: onb bound to tenant 1 inserts a binding for tenant 2 (want refused)
BEGIN; SET ROLE onb; SET LOCAL app.tenant_id='1'; INSERT INTO binding VALUES(2,'x'); ROLLBACK; RESET ROLE;
\echo == T2 option B: list policy TO onb USING(true), same insert
CREATE POLICY list_bad ON tenants FOR SELECT TO onb USING (true);
BEGIN; SET ROLE onb; SET LOCAL app.tenant_id='1'; INSERT INTO binding VALUES(2,'x'); ROLLBACK; RESET ROLE;
DROP POLICY list_bad ON tenants;
\echo == T3 option A: list policy TO opread
CREATE POLICY list_ok ON tenants FOR SELECT TO opread USING (true);
BEGIN; SET ROLE opread; SELECT id,state,display_name FROM tenants ORDER BY id; ROLLBACK;
BEGIN; SET ROLE opread; SELECT hash FROM tenants; ROLLBACK;
BEGIN; SET ROLE opread; UPDATE tenants SET state='active'; ROLLBACK;
BEGIN; SET ROLE opread; SELECT * FROM binding; ROLLBACK;
BEGIN; SET ROLE onb; SELECT id FROM tenants; SET LOCAL app.tenant_id='1'; INSERT INTO binding VALUES(2,'x'); ROLLBACK;
BEGIN; SET ROLE app; SELECT id FROM tenants; SET LOCAL app.tenant_id='1'; SELECT id FROM tenants; ROLLBACK;
\echo == T4 pairwise suspend/reactivate policies, provisioning to suspended to active (want refused)
CREATE POLICY u1 ON tenants FOR UPDATE TO onb USING (id=cur() AND state='active') WITH CHECK (id=cur() AND state='suspended');
CREATE POLICY u2 ON tenants FOR UPDATE TO onb USING (id=cur() AND state='suspended') WITH CHECK (id=cur() AND state='active');
BEGIN; SET ROLE onb; SET LOCAL app.tenant_id='1'; UPDATE tenants SET state='suspended' WHERE id=1; UPDATE tenants SET state='active' WHERE id=1; ROLLBACK;
\echo == T5 with the transition trigger
CREATE FUNCTION trans() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $$ BEGIN
 IF OLD.state IS DISTINCT FROM NEW.state AND (OLD.state,NEW.state) NOT IN (('provisioning','active'),('active','suspended'),('suspended','active')) THEN RAISE EXCEPTION 'tenants: % to % refused',OLD.state,NEW.state USING ERRCODE='23514'; END IF; RETURN NEW; END $$;
CREATE TRIGGER t BEFORE UPDATE OF state ON tenants FOR EACH ROW EXECUTE FUNCTION trans();
BEGIN; SET ROLE onb; SET LOCAL app.tenant_id='1'; UPDATE tenants SET state='suspended' WHERE id=1; ROLLBACK;
BEGIN; SET ROLE onb; SET LOCAL app.tenant_id='3'; UPDATE tenants SET state='suspended' WHERE id=3; UPDATE tenants SET state='active' WHERE id=3; UPDATE tenants SET state='provisioning' WHERE id=3; ROLLBACK;
BEGIN; SET ROLE onb; SET LOCAL app.tenant_id='1'; UPDATE tenants SET state='suspended' WHERE id=3; ROLLBACK;

~~~~
