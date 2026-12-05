-- S21d acceptance (TICK-1224): the database behind criteria 1 to 5, after the
-- Bruno folder. Run by run-kit.sh as the superuser; every `check|` line must
-- end `|ok`. The end state the folder leaves (README, "The run"):
--
--   tenant A incident  priority     promoted (slot 1), then demoted: side, ready, slot NULL
--                      s21d_level   promoted (slot 2), then unflagged: no registry row
--                      s21d_score   refused while slot 2 was taken, promoted after the unflag: slot 2, ready
--   tenant A s21d_q1, s21d_q2       8 small promotions that bring tenant A to 10 (the tenant cap)
--   tenant B incident  s21d_weight  promoted: slot 1, ready
\set ON_ERROR_STOP on
\pset footer off
\pset format unaligned
\pset tuples_only on

CREATE TEMP TABLE v_inc AS
SELECT r.id, r.data, r.updated_at, r.px_num_1, r.px_num_2, r.px_text_1, r.px_text_2, r.px_ts_1, r.px_list_at
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident';
CREATE TEMP TABLE v_reg AS
SELECT f.*, d.key AS type_key
  FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id;

SELECT 'registry|' || tenant_id || '|' || type_key || '|' || field_key || '|' || value_type || '|' || state || '|' || storage || '|' || coalesce(slot::text, '-')
  FROM v_reg WHERE tenant_id IN ('00000000-0000-4000-8000-0000000000a1', '00000000-0000-4000-8000-0000000000b1')
 ORDER BY tenant_id, type_key, field_key;

-- End state of the registry (criteria 2, 4).
SELECT 'check|A incident priority: demoted back to side, ready, slot freed|' || count(*) || '|'
       || CASE WHEN count(*) = 1 THEN 'ok' ELSE 'FAIL' END
  FROM v_reg WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND type_key = 'incident' AND field_key = 'priority'
   AND state = 'ready' AND storage = 'side' AND slot IS NULL;
SELECT 'check|A incident s21d_level: unflagged, no registry row|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_reg WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND type_key = 'incident' AND field_key = 's21d_level';
SELECT 'check|A incident s21d_score: in the freed slot 2, ready|' || count(*) || '|'
       || CASE WHEN count(*) = 1 THEN 'ok' ELSE 'FAIL' END
  FROM v_reg WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND type_key = 'incident' AND field_key = 's21d_score'
   AND state = 'ready' AND storage = 'slot' AND slot = 2;
SELECT 'check|tenant A promoted fields at the end (10 cap reached, one unflagged, one demoted, score added: 9)|' || count(*) || '|'
       || CASE WHEN count(*) = 9 THEN 'ok' ELSE 'FAIL' END
  FROM v_reg WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND slot IS NOT NULL;
SELECT 'check|B incident s21d_weight: slot 1, ready|' || count(*) || '|'
       || CASE WHEN count(*) = 1 THEN 'ok' ELSE 'FAIL' END
  FROM v_reg WHERE tenant_id = '00000000-0000-4000-8000-0000000000b1' AND type_key = 'incident' AND field_key = 's21d_weight'
   AND state = 'ready' AND storage = 'slot' AND slot = 1;
SELECT 'check|no field of either tenant left in promoting or demoting|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_reg WHERE state IN ('promoting', 'demoting');

-- Criterion 4: px_num_1 (priority's slot, demoted) is NULL on every tenant A
-- incident; px_num_2 holds exactly s21d_score (never a stale s21d_level).
SELECT 'check|A incidents with px_num_1 set after the demote (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_inc WHERE px_num_1 IS NOT NULL;
SELECT 'check|A incidents whose px_num_2 differs from s21d_score (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_inc WHERE px_num_2 IS DISTINCT FROM (data->>'s21d_score')::float8;
SELECT 'check|A incidents with a px_num_2 below 1000 (a stale s21d_level value) (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_inc WHERE px_num_2 < 1000;
SELECT 'check|A incidents with a text or ts slot set (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_inc WHERE px_text_1 IS NOT NULL OR px_text_2 IS NOT NULL OR px_ts_1 IS NOT NULL;
-- CI-A3-7 on the kit's data: px_list_at = updated_at where any slot is set, else NULL.
SELECT 'check|A incidents whose px_list_at is not updated_at-if-any-slot (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_inc
 WHERE px_list_at IS DISTINCT FROM CASE WHEN coalesce(px_num_1, px_num_2) IS NOT NULL OR coalesce(px_text_1, px_text_2) IS NOT NULL
                                           OR px_ts_1 IS NOT NULL THEN updated_at END;

-- Criterion 2: the demote rebuilt priority's side rows; they equal the JSON scan.
CREATE TEMP TABLE v_pf AS
SELECT id FROM record_index_fields
 WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND field_key = 'priority'
   AND entity_definition_id = (SELECT id FROM entity_definitions WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND key = 'incident');
SELECT 'check|priority side rows missing against the JSON scan (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM v_inc i WHERE i.data ? 'priority' AND NOT EXISTS (
    SELECT 1 FROM rfv_num v JOIN v_pf f ON f.id = v.field_id
     WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND v.record_id = i.id AND v.value = (i.data->>'priority')::float8);
SELECT 'check|priority side rows surplus or wrong against the JSON scan (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM rfv_num v JOIN v_pf f ON f.id = v.field_id
  LEFT JOIN v_inc i ON i.id = v.record_id
 WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1'
   AND (i.id IS NULL OR NOT i.data ? 'priority' OR v.value <> (i.data->>'priority')::float8);
-- The records criterion 2 wrote (marker s21d_score 987654 during promoting,
-- 987655 during demoting): priority 4 in data, never 1 in a side row.
SELECT 'check|criterion 2 records: 10 written, all priority 4 in data|' || count(*) || '|'
       || CASE WHEN count(*) = 10 AND bool_and(data->>'priority' = '4') THEN 'ok' ELSE 'FAIL' END
  FROM v_inc WHERE data->>'s21d_score' IN ('987654', '987655');

-- Criterion 3: tenant isolation of slot 1. Tenant B's px_num_1 equals its own
-- s21d_weight on every B incident, and no tenant A row carries a value under
-- tenant B's registry (A's px_num_1 is NULL above).
SELECT 'check|B incidents whose px_num_1 differs from s21d_weight (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id AND d.key = 'incident'
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000b1'
   AND r.px_num_1 IS DISTINCT FROM (r.data->>'s21d_weight')::float8;
SELECT 'check|B side rows under a tenant A field id (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM rfv_num v JOIN record_index_fields f ON f.id = v.field_id AND f.tenant_id = '00000000-0000-4000-8000-0000000000a1'
 WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000b1';

-- Criterion 4 ("writes nothing") and A3-3 (audited): every operator request
-- the folder sent carries a reason that starts `S21d kit ok` when it is meant
-- to succeed and `S21d kit refused` when it is meant to be refused. Refused
-- ones leave no audit entry; accepted ones leave exactly one each:
-- tenant A 12 (promote priority, s21d_level, 8 small, s21d_score; demote
-- priority), tenant B 1 (s21d_weight). The replay (S21d.11) adds none.
SELECT 'check|audit entries of refused promotions (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM audit_log a WHERE row_to_json(a)::text LIKE '%S21d kit refused%';
SELECT 'check|tenant A audit entries of accepted promotions and demotions (12)|' || count(*) || '|'
       || CASE WHEN count(*) = 12 THEN 'ok' ELSE 'FAIL' END
  FROM audit_log a WHERE a.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND row_to_json(a)::text LIKE '%S21d kit ok%';
SELECT 'check|tenant B audit entries of accepted promotions (1)|' || count(*) || '|'
       || CASE WHEN count(*) = 1 THEN 'ok' ELSE 'FAIL' END
  FROM audit_log a WHERE a.tenant_id = '00000000-0000-4000-8000-0000000000b1' AND row_to_json(a)::text LIKE '%S21d kit ok%';
SELECT 'check|promotion audit entries that carry a px_ column or slot value (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM audit_log a WHERE row_to_json(a)::text LIKE '%S21d kit%' AND row_to_json(a)::text LIKE '%px\_%';
-- Criterion 3: no record audit entry anywhere names a px_ column (the sweeps
-- write records outside the pipeline and must not be audited; I4, CI-A3-3).
SELECT 'check|record audit entries naming a px_ column (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM audit_log a WHERE a.tenant_id IN ('00000000-0000-4000-8000-0000000000a1', '00000000-0000-4000-8000-0000000000b1')
   AND row_to_json(a)::text LIKE '%"px\_%';
SELECT 'audit|' || a.occurred_at || '|' || a.tenant_id || '|' || a.domain || '|' || a.action || '|' || a.subject_type
  FROM audit_log a WHERE row_to_json(a)::text LIKE '%S21d kit%' ORDER BY a.occurred_at;

-- I4 / CI-A3-3 on the kit's data: the sweeps never touched version or
-- updated_at. Seeded rows the folder did not write are still at version 1
-- with their seeded updated_at (one minute apart from 2026-11-01), after two
-- promote sweeps, one demote sweep and one unflag sweep over all 400,000.
SELECT 'check|seeded A incidents not written by the folder but no longer at version 1 or their seeded updated_at (0)|' || count(*) || '|'
       || CASE WHEN count(*) = 0 THEN 'ok' ELSE 'FAIL' END
  FROM records r JOIN generate_series(1, 400000) n ON r.id = md5('s21d/' || n)::uuid
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000a1'
   AND n % 200 <> 0                                   -- criterion 5's records, rewritten by the S29 job
   AND r.data->>'s21d_score' NOT IN ('987654', '987655') -- criterion 2's edits
   AND (r.version <> 1 OR r.updated_at <> timestamptz '2026-11-01 00:00:00+00' - n * interval '1 minute');

\pset tuples_only off
\pset format aligned
SELECT relname, n_live_tup, n_dead_tup, last_autovacuum, last_autoanalyze
  FROM pg_stat_all_tables WHERE relname IN ('records', 'rfv_num') ORDER BY relname;
SELECT indexrelname, pg_size_pretty(pg_relation_size(indexrelid)) AS size, idx_scan
  FROM pg_stat_all_indexes WHERE relname = 'records' AND indexrelname LIKE 'records_px_%' ORDER BY 1;
