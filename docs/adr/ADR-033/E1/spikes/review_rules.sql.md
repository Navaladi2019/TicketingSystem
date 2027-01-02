# `review_rules.sql`

````sql
-- ADR-033-E1, points 1, 2, 3, 4 and 7 after the reviews of 2027-01-01. Correctness only, simplified tables.
-- The mechanisms in B, C and D were found by the Postgres & Data Modeling Specialist and the Security & Multi-Tenancy Reviewer.
\pset footer off
SET timezone = 'UTC';
CREATE EXTENSION dblink;
CREATE ROLE parent; CREATE ROLE nava_purge IN ROLE parent;
CREATE TABLE tenants (id int PRIMARY KEY, state text NOT NULL, legal_hold boolean NOT NULL);
CREATE TABLE file_objects (tenant_id int REFERENCES tenants, id int, state text, expires_at timestamptz, PRIMARY KEY (tenant_id, id));
ALTER TABLE file_objects ENABLE ROW LEVEL SECURITY; ALTER TABLE file_objects FORCE ROW LEVEL SECURITY;
INSERT INTO tenants VALUES (1,'active',true),(2,'active',false);
INSERT INTO file_objects VALUES (1,1,'stored',NULL),(2,1,'stored',NULL);
GRANT SELECT ON tenants TO nava_purge; GRANT SELECT, UPDATE (state) ON file_objects TO nava_purge;
CREATE POLICY s ON file_objects FOR SELECT TO nava_purge USING (true);
CREATE POLICY u ON file_objects FOR UPDATE TO nava_purge USING (EXISTS (SELECT 1 FROM tenants t WHERE t.id = tenant_id AND NOT t.legal_hold));
-- The rule of E1-2 as one query.
CREATE VIEW e1_2 AS SELECT current_setting('transaction_isolation') = 'read committed'
  AND count(*) FILTER (WHERE permissive = 'PERMISSIVE' AND 'nava_purge' = ANY (roles) AND qual = 'true') > 0
  AND count(*) FILTER (WHERE permissive = 'RESTRICTIVE') = 0 AS may_delete
  FROM pg_policies WHERE schemaname = 'public' AND tablename = 'file_objects' AND cmd IN ('SELECT','ALL');
GRANT SELECT ON e1_2 TO nava_purge;
\set look 'SELECT (SELECT array_agg(tenant_id ORDER BY tenant_id) FROM file_objects) AS tenants_seen; SELECT may_delete FROM e1_2;'
\set narrow 'SELECT dblink_exec(''dbname=postgres user=postgres'', ''ALTER POLICY s ON file_objects USING (tenant_id = 2)'') AS other_session;'

\echo '== A. as designed: both tenants seen, may_delete = t'
BEGIN ISOLATION LEVEL READ COMMITTED; SET LOCAL ROLE nava_purge; :look COMMIT;

\echo '== B1. policy narrowed after the first query of the transaction, READ COMMITTED: must be f'
BEGIN ISOLATION LEVEL READ COMMITTED; SELECT count(*) AS first_query FROM tenants; :narrow SET LOCAL ROLE nava_purge; :look COMMIT;
ALTER POLICY s ON file_objects USING (true);
\echo '== B2. the same, REPEATABLE READ: tenant 1 is missing, pg_policies still says true; the isolation level makes it f'
BEGIN ISOLATION LEVEL REPEATABLE READ; SELECT count(*) AS first_query FROM tenants; :narrow SET LOCAL ROLE nava_purge; :look
SELECT qual FROM pg_policies WHERE tablename = 'file_objects' AND policyname = 's'; COMMIT;
ALTER POLICY s ON file_objects USING (true);

\echo '== C. FOR SHARE hides the held tenant although the read policy is true: so a plain SELECT is part of the rule'
SET ROLE nava_purge; SELECT tenant_id FROM file_objects FOR SHARE; RESET ROLE;

\echo '== D. a restrictive policy for nava_purge, for a role it belongs to, and for PUBLIC: each must be f'
CREATE POLICY r ON file_objects AS RESTRICTIVE FOR SELECT TO nava_purge USING (tenant_id = 2); SET ROLE nava_purge; :look RESET ROLE; DROP POLICY r ON file_objects;
CREATE POLICY r ON file_objects AS RESTRICTIVE FOR SELECT TO parent     USING (tenant_id = 2); SET ROLE nava_purge; :look RESET ROLE; DROP POLICY r ON file_objects;
CREATE POLICY r ON file_objects AS RESTRICTIVE FOR ALL    TO PUBLIC     USING (tenant_id = 2); SET ROLE nava_purge; :look RESET ROLE; DROP POLICY r ON file_objects;
\echo '== D2. read policy dropped: must be f'
DROP POLICY s ON file_objects; SET ROLE nava_purge; :look RESET ROLE; CREATE POLICY s ON file_objects FOR SELECT TO nava_purge USING (true);

\echo '== E. an upload of 23:59 whose attempts fail after midnight, and one that fails at most 10 times on its day'
CREATE TABLE attachment_uploads (id int PRIMARY KEY, size_bytes int, charged_bytes int, attempts smallint NOT NULL DEFAULT 1 CHECK (attempts BETWEEN 1 AND 10), created_at timestamptz, expires_at timestamptz);
-- One failed attempt at time t. Returns true if a new id was reserved, false if the upload ended.
CREATE FUNCTION fail_attempt(u int, t timestamptz) RETURNS boolean LANGUAGE plpgsql AS $$
BEGIN
  UPDATE attachment_uploads SET attempts = attempts + 1, charged_bytes = charged_bytes + size_bytes
   WHERE id = u AND expires_at > t AND attempts < 10 AND date_trunc('day', created_at) = date_trunc('day', t)
     AND (SELECT coalesce(sum(charged_bytes), 0) FROM attachment_uploads WHERE created_at >= date_trunc('day', t)) + size_bytes <= 1000;
  IF FOUND THEN RETURN true; END IF;
  UPDATE attachment_uploads SET expires_at = t WHERE id = u AND expires_at > t; RETURN false;
END $$;
INSERT INTO attachment_uploads VALUES (1,25,25,1,'2027-01-01 23:59','2027-01-02 00:59'),(2,900,900,1,'2027-01-01 12:00','2027-01-01 13:00');
SELECT fail_attempt(1,'2027-01-02 00:10') AS held_new_id;
SELECT expires_at <= '2027-01-02 00:10' AND created_at < '2027-01-02' AS next_put_is_404 FROM attachment_uploads WHERE id = 1;
DELETE FROM attachment_uploads; INSERT INTO attachment_uploads VALUES (1,25,25,1,'2027-01-01 23:59','2027-01-02 00:59');
SELECT fail_attempt(1,'2027-01-02 00:10') AS not_held_new_id;
DELETE FROM attachment_uploads; INSERT INTO attachment_uploads VALUES (3,1,1,1,'2027-01-02 10:00','2027-01-02 11:00'),(4,0,0,1,'2027-01-02 10:00','2027-01-02 11:00');
SELECT u AS upload, count(*) FILTER (WHERE fail_attempt(u,'2027-01-02 10:01')) AS new_ids_after_20_failures FROM (VALUES (3),(4)) v(u), generate_series(1,20) GROUP BY u ORDER BY u;

\echo '== F. 100,000 doomed rows of held tenant 1, one of tenant 2: rows read past, by age and by tenant'
INSERT INTO tenants SELECT g,'active',false FROM generate_series(3,1000) g;
CREATE INDEX by_age ON file_objects (expires_at) WHERE state <> 'stored';
INSERT INTO file_objects SELECT 1, g+10, 'doomed', now() - interval '2 hours' FROM generate_series(1,100000) g;
INSERT INTO file_objects VALUES (2,2,'doomed', now() - interval '1 hour');
VACUUM ANALYZE file_objects; ANALYZE tenants;
SET ROLE nava_purge;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT f.tenant_id, f.id FROM file_objects f JOIN tenants t ON t.id = f.tenant_id WHERE f.state = 'doomed' AND NOT t.legal_hold AND t.state = 'active' ORDER BY f.expires_at LIMIT 1000;
RESET ROLE; CREATE INDEX doomed_by_tenant ON file_objects (tenant_id, expires_at) WHERE state = 'doomed'; VACUUM ANALYZE file_objects; SET ROLE nava_purge;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, TIMING OFF, SUMMARY OFF) SELECT d.* FROM tenants t CROSS JOIN LATERAL (SELECT f.tenant_id, f.id FROM file_objects f WHERE f.tenant_id = t.id AND f.state = 'doomed' ORDER BY f.expires_at LIMIT 1000) d WHERE NOT t.legal_hold AND t.state = 'active' LIMIT 1000;
````
