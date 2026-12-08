-- Design spike S-1294 (TICK-1295), part B: A1-6 (3)'s adversarial fixture,
-- a filter value anti-correlated with updated_at. psql -v field=<priority's
-- record_index_fields id> -v op=add|drop, as the superuser.
--
-- F1: value 101 on the 4,000 oldest incidents of tenant A (seed ordinals
-- 396001..400000, updated_at = 2026-11-01 - n minutes, so the last 1% of an
-- updated_at DESC walk). 1% of the type, as priority = 1, but every match
-- sits at the far end of the sort index: a walked page reads ~396k records
-- before its first match. Written as a second element (ord 1) of priority's
-- side rows, so the primary key (tenant, record, field, ord) takes it beside
-- the real value; the list's EXISTS matches any ord, as for an array field.
-- records.data is not touched: the spike's statements read the side table
-- only. Alice sees the service-desk 5% of them (about 200, under the 1,001
-- cap): the "narrow ACL whose count does not reach the cap" with the
-- anti-correlation on top. Alice priority = 1 (about 200 matches) is the same
-- narrow case without it.
--
-- session_replication_role = replica: no trigger runs (the records exist,
-- the field exists, so the foreign keys hold anyway). op=drop removes it.
\set ON_ERROR_STOP on
SET session_replication_role = replica;
SELECT :'op' = 'add' AS adding \gset
\if :adding
INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value)
SELECT r.tenant_id, :'field'::uuid, r.id, 1, 101
  FROM records r
  JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id AND d.key = 'incident'
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000a1'
   AND r.number BETWEEN 'INC0396001' AND 'INC0400000';
\else
DELETE FROM rfv_num
 WHERE tenant_id = '00000000-0000-4000-8000-0000000000a1' AND field_id = :'field'::uuid AND ord = 1 AND value = 101;
\endif
SET session_replication_role = origin;
SELECT count(*) AS f1_rows,
       count(*) FILTER (WHERE r.assignment_group_id IS NOT NULL) AS f1_alice_visible
  FROM rfv_num v JOIN records r ON r.tenant_id = v.tenant_id AND r.id = v.record_id
 WHERE v.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND v.field_id = :'field'::uuid AND v.value = 101;
