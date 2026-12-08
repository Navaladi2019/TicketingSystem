-- S21 acceptance (TICK-749): after the Bruno folder, the side tables against
-- a JSON scan of every tenant A incident, for both flagged fields (criteria 1
-- and 4: no record missed across the flip, none surplus), plus the registry
-- rows and tenant B's side rows (criterion 5: tenant B flagged nothing, so it
-- has none). Run by run-kit.sh; it fails on any non-zero `missing`, `surplus`
-- or `wrong` and on any tenant B row. It also records, without failing on
-- them, whether records_acl_group_mcv is built and the plan of Alice's AND
-- page as nava_app (TICK-1309, at the end).
\set ON_ERROR_STOP on
\pset footer off
SELECT f.tenant_id, f.field_key, f.value_type, f.state, f.progress, f.requested_version, f.updated_at
  FROM record_index_fields f ORDER BY 1, 2;

CREATE TEMP TABLE s21_inc AS
SELECT r.id, r.data
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident';
CREATE TEMP TABLE s21_f AS
SELECT field_key, id FROM record_index_fields
 WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND field_key IN ('priority', 'due_at');

SELECT 'priority' AS field,
       (SELECT count(*) FROM s21_inc WHERE data ? 'priority') AS scan_rows,
       (SELECT count(*) FROM rfv_num v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'priority'
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1') AS side_rows,
       (SELECT count(*) FROM s21_inc i WHERE i.data ? 'priority' AND NOT EXISTS (
          SELECT 1 FROM rfv_num v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'priority'
           WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND v.record_id = i.id)) AS missing,
       (SELECT count(*) FROM rfv_num v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'priority'
          LEFT JOIN s21_inc i ON i.id = v.record_id
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND (i.id IS NULL OR NOT i.data ? 'priority')) AS surplus,
       (SELECT count(*) FROM rfv_num v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'priority'
          JOIN s21_inc i ON i.id = v.record_id
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND v.value <> (i.data->>'priority')::float8) AS wrong
UNION ALL
SELECT 'due_at',
       (SELECT count(*) FROM s21_inc WHERE data ? 'due_at'),
       (SELECT count(*) FROM rfv_ts v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'due_at'
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1'),
       (SELECT count(*) FROM s21_inc i WHERE i.data ? 'due_at' AND NOT EXISTS (
          SELECT 1 FROM rfv_ts v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'due_at'
           WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND v.record_id = i.id)),
       (SELECT count(*) FROM rfv_ts v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'due_at'
          LEFT JOIN s21_inc i ON i.id = v.record_id
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND (i.id IS NULL OR NOT i.data ? 'due_at')),
       (SELECT count(*) FROM rfv_ts v JOIN s21_f f ON f.id = v.field_id AND f.field_key = 'due_at'
          JOIN s21_inc i ON i.id = v.record_id
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND v.value <> (i.data->>'due_at')::timestamptz);

-- Since S22 (TICK-752) tenant B's seeded incident type flags priority, so B
-- has its own index rows. The isolation check: no tenant B side row under a
-- field that is not one of tenant B's own registry rows (tenant A's flags
-- never index B's records), and no tenant A field id in tenant B.
SELECT 'tenant B side rows' AS check,
       (SELECT count(*) FROM rfv_num v WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000b1'
           AND NOT EXISTS (SELECT 1 FROM record_index_fields f WHERE f.tenant_id = v.tenant_id AND f.id = v.field_id))
     + (SELECT count(*) FROM rfv_ts v WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000b1'
           AND NOT EXISTS (SELECT 1 FROM record_index_fields f WHERE f.tenant_id = v.tenant_id AND f.id = v.field_id))
     + (SELECT count(*) FROM rfv_num v JOIN record_index_fields f ON f.id = v.field_id AND f.tenant_id = '00000000-0000-4000-8000-0000000000a1'
         WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000b1') AS rows;
SELECT 'tenant B priority side rows (its own index, 50 expected)' AS info, count(*) AS rows
  FROM rfv_num v JOIN record_index_fields f ON f.tenant_id = v.tenant_id AND f.id = v.field_id AND f.field_key = 'priority'
  JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id AND d.key = 'incident'
 WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000b1';

-- The records criterion 4 wrote, by due_at: created or edited while the
-- fields were backfilling and after they were ready.
SELECT i.data->>'due_at' AS due_at, count(*) AS records, min(r.updated_at) AS first_write, max(r.updated_at) AS last_write
  FROM s21_inc i JOIN records r ON r.id = i.id AND r.tenant_id = '00000000-0000-4000-8000-0000000000a1'
 WHERE i.data->>'due_at' IN ('2026-12-30T12:00:17Z', '2026-12-30T12:00:18Z')
 GROUP BY 1 ORDER BY 1;

-- When the side tables were last analyzed, against the flip times above. The
-- list plans of S21.19 depend on these statistics (TICK-749: one fresh stack
-- missed the >= 40% ACL cell by 2x, the next passed it; see the README).
SELECT relname, n_live_tup, last_analyze, last_autoanalyze, autoanalyze_count
  FROM pg_stat_all_tables WHERE relname IN ('records', 'rfv_num', 'rfv_ts') ORDER BY relname;

-- The visibility map of the side tables when the folder ended, right after
-- S21.19's cells (ADR-006-A2 A2-7: a broad ACL count reads the heap until
-- autovacuum marks pages all-visible, so a low share predicts `unknown`).
-- run-kit.sh's visibility.txt has the same columns sampled every 10 s.
SELECT c.relname, c.relpages, c.relallvisible,
       round(100.0 * c.relallvisible / nullif(c.relpages, 0), 1) AS all_visible_pct,
       s.n_live_tup, s.last_autovacuum, s.autovacuum_count
  FROM pg_class c JOIN pg_stat_all_tables s ON s.relid = c.oid
 WHERE c.relname IN ('rfv_num', 'rfv_ts') ORDER BY 1;

-- TICK-1309 (RFC-029): two facts about the planner statistic TICK-1292 added.
-- Recorded only; neither fails the run (the gate reads them, TICK-1099).
--
-- 1. records_acl_group_mcv exists and ANALYZE has built it. seed.sql ends
--    with VACUUM (ANALYZE) records after the 400,000 incidents, so on a kit
--    run it is built before S21.19. Read as pgadmin: the runtime roles cannot
--    read pg_statistic_ext_data (records_stats_visibility_adversarial_test.go).
SELECT 'records_acl_group_mcv' AS statistic,
       x.stxname IS NOT NULL AS exists,
       coalesce(array_to_string(x.stxkind, ''), '') AS kinds,
       coalesce((SELECT bool_or(d.stxdmcv IS NOT NULL) FROM pg_statistic_ext_data d WHERE d.stxoid = x.oid), false) AS mcv_built,
       coalesce((SELECT count(*) FROM pg_mcv_list_items((SELECT d.stxdmcv FROM pg_statistic_ext_data d WHERE d.stxoid = x.oid AND d.stxdmcv IS NOT NULL LIMIT 1))), 0) AS mcv_items
  FROM (SELECT 1) one
  LEFT JOIN pg_statistic_ext x ON x.stxrelid = 'records'::regclass AND x.stxname = 'records_acl_group_mcv';

-- 2. The plan of Alice's AND-filter page (S21.19's two-filter cell:
--    priority >= 2 AND due_at < 2026-01-01T12:00:00Z), as nava_app with
--    tenant A's claim. This is the group arm of her page in the D7 data-filter
--    shape (one EXISTS per side table) with her ACL's group leaf as the app
--    renders it, the same reduction TestTICK1292GroupACLEstimateAndPage uses;
--    it is not the app's full statement text (internal/records/store/list.go).
--    Expected (TICK-1292): driven from the due_at side (rfv_ts_value, then
--    records_pkey), not a walk of her group on records_list_group.
-- Every value is coalesced to '' so \gset always sets it; a missing id turns
-- into an error row below, not a stopped run.
SELECT coalesce(d.id::text, '') AS s21_def,
       coalesce((SELECT g.id::text FROM groups g WHERE g.tenant_id = d.tenant_id AND g.path = '/t/' || d.tenant_id || '/service-desk' AND g.deleted_at IS NULL), '') AS s21_sd,
       coalesce((SELECT f.id::text FROM record_index_fields f WHERE f.tenant_id = d.tenant_id AND f.entity_definition_id = d.id AND f.field_key = 'priority'), '') AS s21_prio,
       coalesce((SELECT f.id::text FROM record_index_fields f WHERE f.tenant_id = d.tenant_id AND f.entity_definition_id = d.id AND f.field_key = 'due_at'), '') AS s21_due
  FROM (SELECT 1) one
  LEFT JOIN entity_definitions d ON d.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident' \gset
-- The ids go in as transaction settings: psql variables do not reach a DO
-- block. The block switches to nava_app for the EXPLAIN only and back to
-- pgadmin to keep the plan, so the temp table needs no grant.
BEGIN;
SELECT set_config('s21.def', :'s21_def', true), set_config('s21.sd', :'s21_sd', true),
       set_config('s21.prio', :'s21_prio', true), set_config('s21.due', :'s21_due', true) \g /dev/null
CREATE TEMP TABLE s21_alice_plan (plan json) ON COMMIT DROP;
DO $$
DECLARE p json;
BEGIN
  SET LOCAL ROLE nava_app;
  PERFORM set_config('app.tenant_id', '00000000-0000-4000-8000-0000000000a1', true);
  EXECUTE format($q$EXPLAIN (FORMAT JSON)
    SELECT r.* FROM records r
     WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND r.entity_definition_id = %L::uuid
       AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = %L::uuid)
       AND EXISTS (SELECT 1 FROM rfv_num v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id
                     AND v.field_id = %L::uuid AND v.value >= 2)
       AND EXISTS (SELECT 1 FROM rfv_ts v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id
                     AND v.field_id = %L::uuid AND v.value < '2026-01-01T12:00:00Z')
     ORDER BY r.updated_at DESC, r.id DESC LIMIT 26$q$,
    current_setting('s21.def'), current_setting('s21.sd'), current_setting('s21.prio'), current_setting('s21.due'))
  INTO p;
  RESET ROLE;
  INSERT INTO s21_alice_plan VALUES (p);
EXCEPTION WHEN OTHERS THEN
  -- Record, never fail the run (TICK-1309).
  RESET ROLE;
  INSERT INTO s21_alice_plan VALUES (json_build_array(json_build_object('error', SQLERRM)));
END $$;
-- top_node is the plan's root; driven_from names the side the page starts
-- from: due_at (rfv_ts_value read, records_list_group not), group (her group
-- walked on records_list_group), or other.
WITH RECURSIVE n(node) AS (
  SELECT plan->0->'Plan' FROM s21_alice_plan
  UNION ALL
  SELECT c FROM n, json_array_elements(coalesce(n.node->'Plans', '[]'::json)) c
), idx AS (SELECT string_agg(DISTINCT node->>'Index Name', ',') AS indexes,
                  bool_or(node->>'Index Name' = 'rfv_ts_value') AS ts_side,
                  bool_or(node->>'Index Name' = 'records_list_group') AS group_walk FROM n)
SELECT 'alice AND page (nava_app)' AS plan,
       coalesce(p.plan->0->>'error', '') AS error,
       p.plan->0->'Plan'->>'Node Type' AS top_node,
       p.plan->0->'Plan'->>'Plan Rows' AS top_rows,
       p.plan->0->'Plan'->>'Total Cost' AS top_cost,
       CASE WHEN idx.group_walk THEN 'group (records_list_group)'
            WHEN idx.ts_side THEN 'due_at (rfv_ts_value)'
            ELSE 'other' END AS driven_from,
       idx.indexes
  FROM s21_alice_plan p, idx;
COMMIT;
