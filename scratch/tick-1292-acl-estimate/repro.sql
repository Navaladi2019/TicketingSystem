-- TICK-1292: plan-choice repro for Alice's AND-filter page (S21 seed, scaled 1/10).
-- Estimates and plan choice only; no timings are claimed from this script.
-- Shape mirrors the S21 seed: one tenant, one type, 5% of records in Alice's
-- group and the rest with a NULL group (null_frac 0.95), one ts side row per
-- record with about 0.14% under the due_at cutoff.
\set ON_ERROR_STOP on
DROP TABLE IF EXISTS records, rfv_ts;
CREATE TABLE records (
  tenant_id uuid NOT NULL, id uuid NOT NULL, entity_definition_id uuid NOT NULL,
  assignment_group_id uuid, updated_at timestamptz NOT NULL, pad text,
  PRIMARY KEY (tenant_id, id));
CREATE INDEX records_list_group ON records
  (tenant_id, entity_definition_id, assignment_group_id DESC, updated_at DESC, id DESC);
CREATE TABLE rfv_ts (
  tenant_id uuid NOT NULL, record_id uuid NOT NULL, field_id uuid NOT NULL,
  value timestamptz NOT NULL, PRIMARY KEY (tenant_id, record_id, field_id));
CREATE INDEX rfv_ts_value ON rfv_ts (tenant_id, field_id, value, record_id);

INSERT INTO records
SELECT 'a1a1a1a1-0000-4000-8000-000000000001', gen_random_uuid(),
       'dddddddd-0000-4000-8000-000000000001',
       CASE WHEN random() < 0.05 THEN 'aaaaaaaa-0000-4000-8000-000000000001'::uuid END,
       now() - (g || ' minutes')::interval, repeat('x', 200)
FROM generate_series(1, 40000) g;
INSERT INTO rfv_ts
SELECT tenant_id, id, 'ffffffff-0000-4000-8000-000000000001',
       CASE WHEN random() < 0.0014 THEN timestamptz '2025-06-01' ELSE timestamptz '2027-06-01' END
FROM records;
VACUUM ANALYZE records; VACUUM ANALYZE rfv_ts;

\echo '== group scan estimate: production predicate (IS NOT NULL AND =)'
EXPLAIN SELECT 1 FROM records r WHERE r.tenant_id = 'a1a1a1a1-0000-4000-8000-000000000001'
  AND r.entity_definition_id = 'dddddddd-0000-4000-8000-000000000001'
  AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = 'aaaaaaaa-0000-4000-8000-000000000001');
\echo '== same without the redundant IS NOT NULL (reference only)'
EXPLAIN SELECT 1 FROM records r WHERE r.tenant_id = 'a1a1a1a1-0000-4000-8000-000000000001'
  AND r.entity_definition_id = 'dddddddd-0000-4000-8000-000000000001'
  AND r.assignment_group_id = 'aaaaaaaa-0000-4000-8000-000000000001';

\set page 'EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, SUMMARY OFF) SELECT r.* FROM records r WHERE r.tenant_id = ''a1a1a1a1-0000-4000-8000-000000000001'' AND r.entity_definition_id = ''dddddddd-0000-4000-8000-000000000001'' AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ''aaaaaaaa-0000-4000-8000-000000000001'') AND EXISTS (SELECT 1 FROM rfv_ts v WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = ''ffffffff-0000-4000-8000-000000000001'' AND v.value < ''2026-01-01'') ORDER BY r.updated_at DESC, r.id DESC LIMIT 51'
\echo '== page, before'
:page;

CREATE STATISTICS records_acl_group_mcv (mcv) ON tenant_id, entity_definition_id, assignment_group_id FROM records;
ANALYZE records;
\echo '== group scan estimate, after CREATE STATISTICS (mcv)'
EXPLAIN SELECT 1 FROM records r WHERE r.tenant_id = 'a1a1a1a1-0000-4000-8000-000000000001'
  AND r.entity_definition_id = 'dddddddd-0000-4000-8000-000000000001'
  AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = 'aaaaaaaa-0000-4000-8000-000000000001');
\echo '== page, after'
:page;
