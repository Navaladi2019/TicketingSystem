-- SP-2: plans of the sweep's statements (the same SQL as sweep/main.go, with
-- literals), tenant 1, as nava_worker, rolled back. The page bounds are the
-- sweep day of 02_seed.sql; the record is the first one due.
\pset pager off
SELECT md5('t1')::uuid AS t, md5('1/f/end')::uuid AS f_end, md5('1/wd/end')::uuid AS d_end,
       md5('1/wd/renew')::uuid AS d_renew, md5('1/ed')::uuid AS e, md5('1/r/7')::uuid AS r7,
       md5('1/r/9')::uuid AS r9 \gset
BEGIN;
SET LOCAL ROLE nava_worker;
SELECT set_config('app.tenant_id', :'t', true) IS NOT NULL AS guard;
\echo -- page, side table (rfv_ts), first page
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT v.record_id, v.value FROM rfv_ts v
 WHERE v.tenant_id = :'t' AND v.field_id = :'f_end' AND v.value > '2029-06-14Z' AND v.value <= '2029-06-15Z'
   AND (v.value, v.record_id) > ('2029-06-14Z'::timestamptz, '00000000-0000-0000-0000-000000000000'::uuid)
   AND NOT EXISTS (SELECT 1 FROM date_trigger_fired f
                    WHERE f.tenant_id = v.tenant_id AND f.record_id = v.record_id AND f.definition_id = :'d_end'
                      AND f.due_value = (v.value AT TIME ZONE 'UTC')::date)
 ORDER BY v.value, v.record_id LIMIT 500;
\echo -- page, promoted slot (px_ts_1), first page
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT r.id, r.px_ts_1 FROM records r
 WHERE r.tenant_id = :'t' AND r.entity_definition_id = :'e' AND r.px_ts_1 > '2029-07-14Z' AND r.px_ts_1 <= '2029-07-15Z'
   AND (r.px_ts_1, r.id) > ('2029-07-14Z'::timestamptz, '00000000-0000-0000-0000-000000000000'::uuid)
   AND NOT EXISTS (SELECT 1 FROM date_trigger_fired f
                    WHERE f.tenant_id = r.tenant_id AND f.record_id = r.id AND f.definition_id = :'d_renew'
                      AND f.due_value = (r.px_ts_1 AT TIME ZONE 'UTC')::date)
 ORDER BY r.px_ts_1, r.id LIMIT 500;
\echo -- one record: lock, re-read (side, slot), definition, fired row, claim, outbox
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT causation_depth, version FROM records WHERE id = :'r7' AND tenant_id = :'t' FOR UPDATE;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT value FROM rfv_ts WHERE tenant_id = :'t' AND record_id = :'r7' AND field_id = :'f_end' AND ord = 0;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT px_ts_1 FROM records WHERE tenant_id = :'t' AND id = :'r9';
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
SELECT v.id FROM workflow_definitions d JOIN workflow_definition_versions v
    ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
 WHERE d.tenant_id = :'t' AND d.id = :'d_end';
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
VALUES (:'t', :'r7', :'d_end', '2029-06-15', 'started') ON CONFLICT DO NOTHING;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
INSERT INTO cascade_start (tenant_id, causation_origin_id, record_id, definition_id, outbox_id)
VALUES (:'t', gen_random_uuid(), :'r7', :'d_end', gen_random_uuid()) ON CONFLICT DO NOTHING RETURNING outbox_id;
EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)
INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq, causation_id, causation_depth, payload)
VALUES (gen_random_uuid(), :'t', 'nava.interpreter', 1, 'date.due:x:' || :'r7', 'nava.interpreter:x', 0, gen_random_uuid(), 0,
        jsonb_build_object('definition_version_id', md5('1/wdv/end')::uuid::text, 'record_id', :'r7'))
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING;
ROLLBACK;
