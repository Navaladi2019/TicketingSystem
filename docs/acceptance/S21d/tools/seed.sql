-- S21d acceptance (TICK-1224): 400,000 incidents in tenant A, in one
-- statement, as the bootstrap superuser. Same shape as the S21 kit seed
-- (docs/acceptance/S21/tools/seed.sql): direct writes with
-- session_replication_role = replica, because the API would take about 35
-- minutes. Every value is a hash of the record's ordinal n, so expect.sql and
-- every rerun see the same rows.
--
-- Run by run-kit.sh after kit.mjs setup, which published the incident
-- version with s21d_level and s21d_score and removed every flag (so no index
-- misses the bulk write; kit.mjs flag publishes the three flags afterwards
-- and the platform backfills them through its own path).
--
--   priority     (hash 'p' || n) % 100:  0 -> 1 (1%), 1..10 -> 2 (10%),
--                11..30 -> 3 (20%), 31..99 -> 4 (69%).
--                priority = 2 is the 10% filter, priority = 3 the 20% one.
--   s21d_level   1 + (hash 'l' || n) % 4, except n % 200 = 0 (0.5%, 2,000
--                records) where the key is absent: criterion 5's old tickets.
--   s21d_score   1000 + (hash 'c' || n) % 1000 where s21d_level is present;
--                2000 + n % 10 where it is absent. So
--                filter[s21d_score][gte]=2000 is exactly the 2,000 records
--                without s21d_level, and no seeded score is ever below 1000:
--                a filter s21d_score=1..4 matching anything would be a stale
--                slot value (criterion 4). 987654 is never seeded: it is
--                criterion 2's write marker.
--   assignment_group  service-desk for (hash 'g' || n) % 100 < 6 (6%), else
--                none. Alice (agent@tenant-a, service-desk) sees about 6%:
--                the "narrow ACL" of A3-7 band (iii).
--   updated_at   one minute apart, newest first (as S21).
--   requester / created_by  admin@tenant-a (never Alice)
\set ON_ERROR_STOP on
\timing on
SET max_parallel_workers_per_gather = 0;
SET session_replication_role = replica;

CREATE TEMP TABLE s21d_ctx AS
SELECT d.tenant_id, d.id AS def, d.current_version AS ver,
       (SELECT id FROM principals WHERE tenant_id = d.tenant_id AND email = 'admin@tenant-a.test') AS admin_id,
       (SELECT id FROM groups WHERE tenant_id = d.tenant_id AND path = '/t/' || d.tenant_id || '/service-desk' AND deleted_at IS NULL) AS sd
  FROM entity_definitions d
 WHERE d.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident';

DO $$
BEGIN
  IF (SELECT count(*) FROM s21d_ctx WHERE admin_id IS NOT NULL AND sd IS NOT NULL) <> 1 THEN
    RAISE EXCEPTION 's21d seed: tenant A needs its incident type, admin@tenant-a and the service-desk group (run tools/seed.sh)';
  END IF;
  IF EXISTS (SELECT 1 FROM records r JOIN s21d_ctx c ON r.tenant_id = c.tenant_id AND r.entity_definition_id = c.def) THEN
    RAISE EXCEPTION 's21d seed: tenant A already has incidents; the kit seeds a fresh stack only';
  END IF;
  IF EXISTS (SELECT 1 FROM record_index_fields f JOIN s21d_ctx c ON f.tenant_id = c.tenant_id AND f.entity_definition_id = c.def) THEN
    RAISE EXCEPTION 's21d seed: a tenant A incident field is still flagged; the bulk write would skip its index (wait for kit.mjs setup''s removal)';
  END IF;
END $$;

INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
                     requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data, causation_depth)
SELECT c.tenant_id,
       md5('s21d/' || x.n)::uuid,
       1, c.def, c.ver, 'INC' || lpad(x.n::text, 7, '0'),
       (ARRAY['new', 'in_progress', 'resolved', 'closed'])[1 + x.hs % 4],
       c.admin_id, NULL,
       CASE WHEN x.hg % 100 < 6 THEN c.sd END,
       c.admin_id,
       x.upd - interval '1 day', x.upd,
       jsonb_build_object(
         'short_description', 'S21d seed ' || x.n,
         'priority', CASE WHEN x.hp % 100 = 0 THEN 1 WHEN x.hp % 100 <= 10 THEN 2 WHEN x.hp % 100 <= 30 THEN 3 ELSE 4 END,
         's21d_score', CASE WHEN x.n % 200 = 0 THEN 2000 + x.n % 10 ELSE 1000 + x.hc % 1000 END)
       || CASE WHEN x.n % 200 = 0 THEN '{}'::jsonb ELSE jsonb_build_object('s21d_level', 1 + x.hl % 4) END,
       0
  FROM s21d_ctx c,
       LATERAL (
         SELECT n,
                hashtextextended('p' || n, 0) & 2147483647 AS hp,
                hashtextextended('l' || n, 0) & 2147483647 AS hl,
                hashtextextended('c' || n, 0) & 2147483647 AS hc,
                hashtextextended('g' || n, 0) & 2147483647 AS hg,
                hashtextextended('s' || n, 0) & 2147483647 AS hs,
                timestamptz '2026-11-01 00:00:00+00' - n * interval '1 minute' AS upd
           FROM generate_series(1, 400000) n
       ) x;

INSERT INTO record_counters (tenant_id, entity_definition_id, next)
SELECT tenant_id, def, 400001 FROM s21d_ctx
ON CONFLICT (tenant_id, entity_definition_id, scope_key) DO UPDATE SET next = GREATEST(record_counters.next, EXCLUDED.next);

SET session_replication_role = origin;
RESET max_parallel_workers_per_gather;
VACUUM (ANALYZE) records;

SELECT r.tenant_id, count(*) AS incidents,
       count(*) FILTER (WHERE r.data->>'priority' = '2') AS priority_2,
       count(*) FILTER (WHERE r.data->>'priority' = '3') AS priority_3,
       count(*) FILTER (WHERE NOT r.data ? 's21d_level') AS no_level,
       count(*) FILTER (WHERE r.assignment_group_id IS NOT NULL) AS service_desk
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id AND d.key = 'incident'
 GROUP BY 1 ORDER BY 1;
