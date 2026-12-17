-- SP-2 second run (ADR-019-A1): link fixtures in tenant k, as the bootstrap
-- superuser. psql -v k= -v limits='{5000,10000,20000}' -v over=<leaves of the
-- over-limit fixture>. Roots are records 2.., which the seed leaves without
-- A links of their own (its record 1 is the hub). Table sp2_fixture names them.
--   exact1000_src / _tgt  1,000 links at each level
--   limit_<L>             1,000 visible links, whose own L - 1,000 are hidden
--                         but for 100: exactly L links in all
--   over                  as limit_, with :over links at the second level
-- The reader sees a record when they are its requester, its assignee or in
-- its group (the columns and the shape internal/authz/plan.go renders).
\set ON_ERROR_STOP on
SET session_replication_role = replica;
CREATE FUNCTION pg_temp.rec(k int, i bigint) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT md5(k || '/r/' || i)::uuid $$;
SELECT tid, n FROM sp2_tenant WHERE k = :k \gset
CREATE TABLE IF NOT EXISTS sp2_fixture (k int, name text, i bigint, PRIMARY KEY (k, name));
GRANT SELECT ON sp2_fixture TO nava_worker, nava_app;
INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, synced_at, kind, display_name)
VALUES (:'tid', md5(:k || '/p/900')::uuid, 'kc-' || :k || '-900', 'reader@t' || :k || '.example', true, now(), 'user', 'Reader');

CREATE TEMP TABLE spec AS
SELECT row_number() OVER (ORDER BY ord) AS f, name, leaves FROM (
    SELECT 0 AS ord, 'exact1000_src' AS name, 1000 AS leaves
    UNION ALL SELECT l, 'limit_' || l, l - 1000 FROM unnest(:'limits'::int[]) l
    UNION ALL SELECT 1000000, 'over', :over) s;
INSERT INTO sp2_fixture SELECT :k, name, f + 1 FROM spec;
-- Middle records: no B link of their own. Far records: no B link to them
-- (type B allows one source).
CREATE TEMP TABLE mid AS
SELECT i, row_number() OVER (ORDER BY md5(i::text)) - 1 AS rn FROM generate_series(1000, :n - 1) i
 WHERE NOT EXISTS (SELECT 1 FROM record_links l WHERE l.tenant_id = :'tid' AND l.source_record_id = pg_temp.rec(:k, i) AND l.link_type = 'B');
CREATE TEMP TABLE a AS
SELECT s.f, g, m.i AS mid FROM spec s, generate_series(0, 999) g, mid m WHERE m.rn = (s.f - 1) * 1000 + g;
CREATE TEMP TABLE leaf AS
SELECT i, row_number() OVER (ORDER BY md5('l' || i)) - 1 AS rn FROM generate_series(1000, :n - 1) i
 WHERE NOT EXISTS (SELECT 1 FROM record_links l WHERE l.tenant_id = :'tid' AND l.target_record_id = pg_temp.rec(:k, i) AND l.link_type = 'B')
   AND i NOT IN (SELECT mid FROM a);
CREATE TEMP TABLE b AS
SELECT s.f, s.name, x.g, a.mid, l.i AS leaf
  FROM (SELECT *, coalesce(sum(leaves) OVER (ORDER BY f ROWS BETWEEN UNBOUNDED PRECEDING AND 1 PRECEDING), 0) AS base FROM spec) s
  JOIN LATERAL generate_series(0, s.leaves - 1) x(g) ON true
  JOIN a ON a.f = s.f AND a.g = x.g % 1000
  JOIN leaf l ON l.rn = s.base + x.g;
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at, single_source, single_target)
SELECT :'tid'::uuid, gen_random_uuid(), pg_temp.rec(:k, f + 1), pg_temp.rec(:k, mid), 'A', md5(:k || '/p/1')::uuid, now(), false, false FROM a
UNION ALL
SELECT :'tid'::uuid, gen_random_uuid(), pg_temp.rec(:k, mid), pg_temp.rec(:k, leaf), 'B', md5(:k || '/p/1')::uuid, now(), true, false FROM b;
UPDATE records SET requester_id = md5(:k || '/p/900')::uuid
 WHERE tenant_id = :'tid' AND id IN (SELECT pg_temp.rec(:k, mid) FROM a JOIN spec USING (f) WHERE name <> 'exact1000_src'
                                     UNION ALL SELECT pg_temp.rec(:k, leaf) FROM b WHERE name <> 'exact1000_src' AND g < 100);

-- The target end: a root with no A link to it, and 1,000 sources that each
-- have the seed's one B link to them.
CREATE TEMP TABLE troot AS
SELECT i FROM generate_series(1000, :n - 1) i
 WHERE NOT EXISTS (SELECT 1 FROM record_links l WHERE l.tenant_id = :'tid' AND l.target_record_id = pg_temp.rec(:k, i) AND l.link_type = 'A') LIMIT 1;
INSERT INTO sp2_fixture SELECT :k, 'exact1000_tgt', i FROM troot;
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at, single_source, single_target)
SELECT :'tid'::uuid, gen_random_uuid(), pg_temp.rec(:k, m.i), pg_temp.rec(:k, t.i), 'A', md5(:k || '/p/1')::uuid, now(), false, false
  FROM troot t, (SELECT i FROM generate_series(1000, :n - 1) i
                  WHERE i NOT IN (SELECT i FROM troot)
                    AND EXISTS (SELECT 1 FROM record_links l WHERE l.tenant_id = :'tid' AND l.target_record_id = pg_temp.rec(:k, i)
                                 AND l.link_type = 'B') ORDER BY md5(i::text) LIMIT 1000) m;
-- The hubs: the reader sees 3 of each one's links.
UPDATE records SET requester_id = md5(:k || '/p/900')::uuid WHERE tenant_id = :'tid' AND id IN (
    (SELECT target_record_id FROM record_links WHERE tenant_id = :'tid' AND source_record_id = pg_temp.rec(:k, 1) AND link_type = 'A' ORDER BY 1 LIMIT 3)
    UNION ALL
    (SELECT source_record_id FROM record_links WHERE tenant_id = :'tid' AND target_record_id = pg_temp.rec(:k, :n) AND link_type = 'A' ORDER BY 1 LIMIT 3));
INSERT INTO sp2_fixture VALUES (:k, 'hub_src', 1), (:k, 'hub_tgt', :n);
RESET session_replication_role;
SELECT f.name, f.i,
       (SELECT count(*) FROM record_links l WHERE l.tenant_id = :'tid' AND l.link_type = 'A'
           AND CASE WHEN f.name LIKE '%tgt' THEN l.target_record_id ELSE l.source_record_id END = pg_temp.rec(:k, f.i)) AS level1
  FROM sp2_fixture f WHERE k = :k ORDER BY i;
