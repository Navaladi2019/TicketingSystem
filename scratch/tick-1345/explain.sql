-- TICK-1345: the plan of outbox.signalSeqSQL as nava_app under RLS, and what
-- outbox_interpreter_target_seq costs. Reads buffers, WAL and bytes, not time.
-- Run as the superuser on a throwaway database that holds the migrations:
--   psql -d nava -f scratch/tick-1345/explain.sql
-- 100,000 runs of one tenant and 1,000 of another, 3 outbox rows each.
\set ON_ERROR_STOP on
\pset pager off
SELECT version();
BEGIN;
SET LOCAL session_replication_role = replica;
\set big '''13450000-0000-4000-8000-00000000000a'''
\set small '''13450000-0000-4000-8000-00000000000b'''
CREATE TEMP TABLE runs ON COMMIT DROP AS
  SELECT t::uuid AS tenant, md5(t || n)::uuid AS run, md5('r' || t || n)::uuid AS record
  FROM (VALUES (:big, 100000), (:small, 1000)) v(t, c), generate_series(1, c) n;
INSERT INTO records (tenant_id, id, version) SELECT tenant, record, 2 FROM runs;
INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, signal_seq) SELECT tenant, run, record, 'nava.interpreter', 2 FROM runs;
INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, dispatched_at)
  SELECT gen_random_uuid(), tenant, 'nava.interpreter.signal', run || ':' || s, 'nava.interpreter:' || run, s, now()
  FROM runs, generate_series(0, 2) s;
COMMIT;
VACUUM ANALYZE workflow_ref, outbox, records;
SELECT relname, pg_size_pretty(pg_relation_size(oid)) AS size, reltuples::bigint AS rows, round(pg_relation_size(oid) / nullif(reltuples, 0)) AS bytes_per_row
FROM pg_class WHERE relname IN ('outbox', 'outbox_pkey', 'outbox_dedupe_key', 'outbox_interpreter_target_seq', 'workflow_ref') ORDER BY 1;

SELECT run AS one, record AS rec FROM (SELECT md5(:big || 500)::uuid AS run, md5('r' || :big || 500)::uuid AS record) x \gset
\set body 'EXPLAIN (ANALYZE, BUFFERS, WAL, COSTS OFF, TIMING OFF, SUMMARY OFF)'
BEGIN;
SET LOCAL ROLE nava_app;
SELECT set_config('app.tenant_id', :big, true);
\echo == take a number
:body UPDATE workflow_ref SET signal_seq = greatest(signal_seq + 1, 3)
  WHERE tenant_id = :big AND outbox_id = :'one' AND record_id = :'rec' AND kind = 'nava.interpreter' AND closed_at IS NULL RETURNING signal_seq;
\echo == insert an interpreter signal, with the index
:body INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq)
  SELECT gen_random_uuid(), :big, 'nava.interpreter.signal', 'x' || n, 'nava.interpreter:' || :'one', 100 + n FROM generate_series(1, 1000) n;
ROLLBACK;
BEGIN;
DROP INDEX outbox_interpreter_target_seq;
SET LOCAL ROLE nava_app;
SELECT set_config('app.tenant_id', :big, true);
\echo == the same insert, without it
:body INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq)
  SELECT gen_random_uuid(), :big, 'nava.interpreter.signal', 'x' || n, 'nava.interpreter:' || :'one', 100 + n FROM generate_series(1, 1000) n;
ROLLBACK;
SELECT n_tup_upd, n_tup_hot_upd FROM pg_stat_user_tables WHERE relname = 'workflow_ref';
