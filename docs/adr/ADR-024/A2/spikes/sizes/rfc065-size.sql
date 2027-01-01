\set ON_ERROR_STOP 1
\timing off
-- Columns and indexes as on main (347af55ba6), without foreign keys and row security.
CREATE TABLE wk (tenant_id uuid NOT NULL, idempotency_key text NOT NULL, definition_id uuid NOT NULL, action text NOT NULL,
  record_id uuid NOT NULL, number text NOT NULL, version bigint NOT NULL, schema_version int NOT NULL, audit_entry_id uuid,
  actor_principal_id uuid, way_out text);
CREATE UNIQUE INDEX wk_key ON wk (tenant_id, idempotency_key, actor_principal_id) NULLS NOT DISTINCT;
CREATE TABLE ref (tenant_id uuid, outbox_id uuid, record_id uuid, kind text, created_at timestamptz, closed_at timestamptz,
  record_changed_signal_id uuid, signal_seq bigint, outcome text, failed_step_id uuid, failure_code text, step_id uuid, cause uuid,
  definition_version_id uuid, wait_until timestamptz, signal_taken_seq bigint, walk_step_id uuid, walk_scheduled_at timestamptz,
  walk_attempt int, definition_id uuid, position_tracked bool, retry_of uuid, write_key_run_id uuid, start_step_id uuid,
  needs_attention_at timestamptz, starter_version_ids uuid[], starter_step_ids uuid[], PRIMARY KEY (tenant_id, outbox_id));
CREATE INDEX ref_record ON ref (tenant_id, record_id, kind, created_at DESC);
CREATE INDEX ref_purge ON ref (closed_at) WHERE closed_at IS NOT NULL;
CREATE TABLE walk (tenant_id uuid, run_id uuid, walk_step_id uuid, at timestamptz, from_step_id uuid, from_exit uuid, steps uuid[],
  PRIMARY KEY (tenant_id, run_id, walk_step_id));
CREATE TEMP TABLE r AS SELECT i, gen_random_uuid() run, gen_random_uuid() rec, gen_random_uuid() v, gen_random_uuid() s FROM generate_series(1,20000) i;
\set t '''11111111-1111-7111-8111-111111111111'''
INSERT INTO ref SELECT :t, run, rec, 'nava.interpreter', now(), now(), null, 1, 'completed', null, null, s, run, v, null, 1, s, now(), 1, v, true,
  null, null, null, null, '{}', '{}' FROM r;
INSERT INTO walk SELECT :t, run, gen_random_uuid(), now(), s, v, ARRAY[s, v] FROM r, generate_series(1,4);
INSERT INTO wk SELECT :t, 'wf:t:'||:t||':nava.interpreter:'||run||':'||s, v, 'update', rec, 'INC0000042', 3, 1, gen_random_uuid(), null, null FROM r;
VACUUM FULL ref; VACUUM FULL walk; VACUUM FULL wk;
SELECT 'run row' what, pg_total_relation_size('ref')/20000 bytes UNION ALL SELECT '4 log rows', pg_total_relation_size('walk')/20000
UNION ALL SELECT 'write key today', pg_total_relation_size('wk')/20000;
ALTER TABLE wk ADD run_id uuid, ADD run_step_id uuid, ADD run_version_id uuid, ADD starter_version_ids uuid[], ADD starter_step_ids uuid[];
UPDATE wk SET run_id = r.run, run_step_id = r.s, run_version_id = r.v, starter_version_ids = '{}', starter_step_ids = '{}' FROM r WHERE r.rec = wk.record_id;
CREATE INDEX wk_record_run ON wk (tenant_id, record_id) WHERE run_id IS NOT NULL;
VACUUM FULL wk;
SELECT 'write key with link, no starters' what, pg_total_relation_size('wk')/20000 bytes, pg_relation_size('wk_record_run')/20000 idx;
UPDATE wk SET starter_version_ids = array_fill(run_id, ARRAY[7]), starter_step_ids = array_fill(run_id, ARRAY[7]); VACUUM FULL wk;
SELECT 'write key with link, 7 starters' what, pg_total_relation_size('wk')/20000 bytes;
INSERT INTO wk SELECT :t, 'person-'||i, v, 'update', rec, 'INC0000042', 4, 1, gen_random_uuid(), v, null, null, null, null, null, null FROM r;
ANALYZE wk;
SET plan_cache_mode = force_custom_plan;
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, SUMMARY OFF) SELECT audit_entry_id, run_id, run_step_id, run_version_id, starter_version_ids, starter_step_ids FROM wk
 WHERE tenant_id = :t AND record_id = (SELECT rec FROM r LIMIT 1) AND run_id IS NOT NULL;
-- The link written from the run's row, in the insert itself
EXPLAIN (ANALYZE, BUFFERS, TIMING OFF, SUMMARY OFF) INSERT INTO wk SELECT :t, 'x', o.definition_id, 'update', o.record_id, 'N', 5, 1, gen_random_uuid(), null, null,
 o.outbox_id, o.step_id, o.definition_version_id, o.starter_version_ids, o.starter_step_ids FROM ref o WHERE o.tenant_id = :t AND o.outbox_id = (SELECT run FROM r LIMIT 1);
