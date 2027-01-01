# `check.sql`

````sql
-- ADR-033-E1, points 1, 2 and 4. Correctness only, simplified tables.
\set ON_ERROR_STOP off
\pset footer off
CREATE ROLE nava_purge;
CREATE TABLE tenants (id int PRIMARY KEY, state text NOT NULL, legal_hold boolean NOT NULL DEFAULT false, display_name text);
CREATE TABLE file_objects (tenant_id int REFERENCES tenants, id int, state text, expires_at timestamptz, size_bytes int, PRIMARY KEY (tenant_id, id));
ALTER TABLE tenants ENABLE ROW LEVEL SECURITY;      ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
ALTER TABLE file_objects ENABLE ROW LEVEL SECURITY; ALTER TABLE file_objects FORCE ROW LEVEL SECURITY;
INSERT INTO tenants VALUES (1,'active',true,'A, on hold'),(2,'active',false,'B'),(3,'closing',false,'C, closing');
INSERT INTO file_objects SELECT 1, g, 'doomed', now() - interval '2 hours', 1 FROM generate_series(1,1001) g;
INSERT INTO file_objects VALUES (2,1,'doomed',now()-interval '1 hour',1),(2,2,'stored',NULL,1),(3,1,'doomed',now()-interval '1 hour',1);
GRANT SELECT (id, state, legal_hold) ON tenants TO nava_purge;
GRANT SELECT (tenant_id, id, state, expires_at), UPDATE (state), DELETE ON file_objects TO nava_purge;
CREATE POLICY tenants_purge_select ON tenants FOR SELECT TO nava_purge USING (true);
CREATE POLICY file_objects_purge_select ON file_objects FOR SELECT TO nava_purge USING (true);
CREATE POLICY file_objects_purge ON file_objects FOR DELETE TO nava_purge USING (state = 'doomed' AND EXISTS
  (SELECT 1 FROM tenants t WHERE t.id = tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned')));

\echo '== 1. purge sees every row, and of tenants only three columns'
SET ROLE nava_purge;
SELECT tenant_id, count(*) FROM file_objects GROUP BY 1 ORDER BY 1;
SELECT id, state, legal_hold FROM tenants ORDER BY id;
SELECT display_name FROM tenants;
SELECT size_bytes FROM file_objects;

\echo '== 2. a delete without a filter touches only tenant 2 (B), rolled back'
BEGIN; WITH d AS (DELETE FROM file_objects WHERE state='doomed' RETURNING tenant_id) SELECT tenant_id, count(*) FROM d GROUP BY 1; ROLLBACK;

\echo '== 3. the batch of 1,000 without the tenant rule in the query, oldest first: 0 rows deleted, B waits'
BEGIN; WITH d AS (DELETE FROM file_objects WHERE (tenant_id,id) IN (SELECT tenant_id,id FROM file_objects WHERE state='doomed' ORDER BY expires_at LIMIT 1000) RETURNING 1) SELECT count(*) AS deleted FROM d; ROLLBACK;

\echo '== 4. the same batch with the positive tenant rule in the query: B is cleaned'
BEGIN; WITH d AS (DELETE FROM file_objects WHERE (tenant_id,id) IN (SELECT f.tenant_id,f.id FROM file_objects f WHERE f.state='doomed' AND EXISTS
  (SELECT 1 FROM tenants t WHERE t.id=f.tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned')) ORDER BY expires_at LIMIT 1000) RETURNING tenant_id) SELECT tenant_id, count(*) FROM d GROUP BY 1; ROLLBACK;

\echo '== 5. policy on tenants missing: candidates with the positive rule, and with its negative twin'
RESET ROLE; DROP POLICY tenants_purge_select ON tenants; SET ROLE nava_purge;
SELECT (SELECT count(*) FROM file_objects f WHERE state='doomed' AND EXISTS (SELECT 1 FROM tenants t WHERE t.id=f.tenant_id AND NOT t.legal_hold)) AS positive,
       (SELECT count(*) FROM file_objects f WHERE state='doomed' AND NOT EXISTS (SELECT 1 FROM tenants t WHERE t.id=f.tenant_id AND t.legal_hold)) AS negative;
RESET ROLE; CREATE POLICY tenants_purge_select ON tenants FOR SELECT TO nava_purge USING (true);

\echo '== 6. read policy on file_objects as it should be, as nava_purge sees it in pg_policies'
SET ROLE nava_purge;
SELECT policyname, permissive, roles, cmd, qual FROM pg_policies WHERE schemaname='public' AND tablename='file_objects' AND cmd IN ('SELECT','ALL');

\echo '== 7. read policy dropped: 0 rows, no error'
RESET ROLE; DROP POLICY file_objects_purge_select ON file_objects; SET ROLE nava_purge;
SELECT count(*) AS visible FROM file_objects;
SELECT count(*) AS policies FROM pg_policies WHERE schemaname='public' AND tablename='file_objects' AND cmd IN ('SELECT','ALL');

\echo '== 8. read policy present but narrowed to open tenants without a hold: it exists, yet A and C look empty'
RESET ROLE; CREATE POLICY file_objects_purge_select ON file_objects FOR SELECT TO nava_purge USING (EXISTS
  (SELECT 1 FROM tenants t WHERE t.id=tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned')));
SET ROLE nava_purge;
SELECT tenant_id, count(*) FROM file_objects GROUP BY 1 ORDER BY 1;
SELECT count(*) AS policies, bool_and(qual = 'true') AS shows_all FROM pg_policies WHERE schemaname='public' AND tablename='file_objects' AND cmd IN ('SELECT','ALL');

\echo '== 9. right missing: an error'
RESET ROLE; REVOKE SELECT (tenant_id, id, state, expires_at) ON file_objects FROM nava_purge; SET ROLE nava_purge;
SELECT count(id) FROM file_objects;
RESET ROLE;
GRANT SELECT (tenant_id, id, state, expires_at) ON file_objects TO nava_purge;
ALTER POLICY file_objects_purge_select ON file_objects USING (true);

\echo '== 10. a transaction that has read file_objects blocks a change of its policy until it ends'
CREATE EXTENSION dblink;
BEGIN; SELECT count(*) AS visible FROM file_objects;
SELECT dblink_exec('dbname=postgres user=postgres', 'SET lock_timeout=''500ms''; DROP POLICY file_objects_purge_select ON file_objects');
ROLLBACK;
SELECT count(*) AS policies FROM pg_policies WHERE tablename='file_objects' AND cmd='SELECT';
````
