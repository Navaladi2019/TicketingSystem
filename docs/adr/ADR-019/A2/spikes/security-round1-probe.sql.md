# security-round1-probe.sql

Archived check for ADR-019-A2 (TICK-1592), by Security. Kept as Markdown so the docs-only CI rule applies.

~~~~sql
\set ON_ERROR_STOP on
CREATE ROLE mig NOLOGIN NOBYPASSRLS; CREATE ROLE app NOLOGIN; CREATE ROLE wrk NOLOGIN; GRANT ALL ON SCHEMA public TO mig;
SET ROLE mig;
CREATE TABLE records(tenant_id int,id int,state text,PRIMARY KEY(tenant_id,id));
CREATE TABLE record_links(tenant_id int,id int PRIMARY KEY,source_record_id int,target_record_id int,source_state text,target_state text);
CREATE FUNCTION st() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER AS $f$ BEGIN
 UPDATE record_links SET source_state=NEW.state WHERE tenant_id=NEW.tenant_id AND source_record_id=NEW.id AND source_state IS NOT NULL; RETURN NULL; END $f$;
CREATE TRIGGER b AFTER UPDATE OF state ON records FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state) EXECUTE FUNCTION st();
INSERT INTO records VALUES(1,1,'active'),(1,2,'closed'); INSERT INTO record_links VALUES(1,1,2,1,'closed',NULL);
ALTER TABLE records ENABLE ROW LEVEL SECURITY; ALTER TABLE records FORCE ROW LEVEL SECURITY;
ALTER TABLE record_links ENABLE ROW LEVEL SECURITY; ALTER TABLE record_links FORCE ROW LEVEL SECURITY;
CREATE POLICY r ON records TO app,wrk USING (tenant_id=current_setting('a.t',true)::int);
CREATE POLICY ls ON record_links FOR SELECT TO app USING (tenant_id=current_setting('a.t',true)::int);
CREATE POLICY lu ON record_links FOR UPDATE TO app,wrk USING (tenant_id=current_setting('a.t',true)::int);
GRANT SELECT,UPDATE ON records TO app,wrk; GRANT SELECT,UPDATE(source_state,target_state) ON record_links TO app,wrk;
RESET ROLE;
SET a.t='1';
\echo == app, both policies: copy follows
SET ROLE app; UPDATE records SET state='new' WHERE id=2; RESET ROLE; SELECT state,source_state FROM records r JOIN record_links l ON l.source_record_id=r.id;
SET ROLE app; UPDATE records SET state='closed' WHERE id=2; RESET ROLE;
\echo == worker, UPDATE policy but no SELECT policy on record_links
SET ROLE wrk; UPDATE records SET state='new' WHERE id=2; RESET ROLE; SELECT state,source_state FROM records r JOIN record_links l ON l.source_record_id=r.id;
SET ROLE app; UPDATE records SET state='x' WHERE id=2; UPDATE records SET state='closed' WHERE id=2; RESET ROLE;
\echo == migrator, FORCE lifted on records only, as A1 repair does
SET ROLE mig; BEGIN; ALTER TABLE records NO FORCE ROW LEVEL SECURITY; UPDATE records SET state='new' WHERE id=2; ALTER TABLE records FORCE ROW LEVEL SECURITY; COMMIT; RESET ROLE; SELECT state,source_state FROM records r JOIN record_links l ON l.source_record_id=r.id;
\echo == app can write a copy directly
SET ROLE app; UPDATE record_links SET source_state='closed'; RESET ROLE;
~~~~
