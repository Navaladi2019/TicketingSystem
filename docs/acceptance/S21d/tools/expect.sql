-- S21d acceptance (TICK-1224): what a JSON scan of the records gives,
-- computed once after seed.sql and before the Bruno folder, as `name=value`
-- lines that run-kit.sh passes to Bruno as --env-var. The scan reads `data`
-- directly, never a side table or a px_* slot.
--
-- "agent" is what Alice (agent@tenant-a) may read under tenant A's default
-- incident ACL: records assigned to one of her groups (service-desk), or that
-- she raised (none are). The md5 is over the ids as text, sorted (C order),
-- joined by ',' (lib/s21d.js sorts the same strings the same way).
\set ON_ERROR_STOP on
CREATE TEMP TABLE s21d_a AS
SELECT r.id, r.data, r.assignment_group_id, r.requester_id
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident';
CREATE TEMP TABLE s21d_alice AS
SELECT p.id AS alice, array_agg(gm.group_id) AS groups
  FROM principals p LEFT JOIN group_members gm ON gm.tenant_id = p.tenant_id AND gm.principal_id = p.id
 WHERE p.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND p.email = 'alice@tenant-a.test'
 GROUP BY p.id;
CREATE TEMP VIEW s21d_agent AS
SELECT a.* FROM s21d_a a, s21d_alice x WHERE a.assignment_group_id = ANY (x.groups) OR a.requester_id = x.alice;

\pset format unaligned
\pset tuples_only on
SELECT 's21d_a_n=' || count(*) FROM s21d_a;
SELECT 's21d_agent_n=' || count(*) FROM s21d_agent;
-- Criterion 1: Alice's 10% (priority 2) and 20% (priority 3) lists.
SELECT 's21d_p2_agent_n=' || count(*) || E'\n' || 's21d_p2_agent_md5=' || md5(coalesce(string_agg(id::text, ',' ORDER BY id::text COLLATE "C"), ''))
  FROM s21d_agent WHERE data->>'priority' = '2';
SELECT 's21d_p3_agent_n=' || count(*) || E'\n' || 's21d_p3_agent_md5=' || md5(coalesce(string_agg(id::text, ',' ORDER BY id::text COLLATE "C"), ''))
  FROM s21d_agent WHERE data->>'priority' = '3';
SELECT 's21d_p2_admin_n=' || count(*) FROM s21d_a WHERE data->>'priority' = '2';
SELECT 's21d_p3_admin_n=' || count(*) FROM s21d_a WHERE data->>'priority' = '3';
SELECT 's21d_p1_admin_n=' || count(*) FROM s21d_a WHERE data->>'priority' = '1';
-- Criterion 2: the seeded records it edits during promoting and demoting.
-- priority 1, no group (Alice cannot read them, so criterion 1's lists do not
-- move), s21d_score below 2000 (criterion 5's list does not move).
SELECT 's21d_edit_ids=' || string_agg(id::text, ',' ORDER BY id::text COLLATE "C")
  FROM (SELECT id FROM s21d_a WHERE data->>'priority' = '1' AND assignment_group_id IS NULL
          AND (data->>'s21d_score')::int < 2000 ORDER BY id::text COLLATE "C" LIMIT 6) e;
-- Criterion 5: the old tickets that lack s21d_level (exactly s21d_score >= 2000).
SELECT 's21d_nolevel_n=' || count(*) || E'\n' || 's21d_nolevel_md5=' || md5(coalesce(string_agg(id::text, ',' ORDER BY id::text COLLATE "C"), ''))
  FROM s21d_a WHERE NOT data ? 's21d_level';
SELECT 's21d_score2000_n=' || count(*) FROM s21d_a WHERE (data->>'s21d_score')::int >= 2000;
-- Criterion 3: tenant B's incidents (kit.mjs setup created them through the
-- API) with s21d_weight 1, and tenant A's priority-1 count, the value that
-- a tenant-blind slot 1 would mix in.
SELECT 's21d_b_w1_n=' || count(*) || E'\n' || 's21d_b_w1_md5=' || md5(coalesce(string_agg(r.id::text, ',' ORDER BY r.id::text COLLATE "C"), ''))
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000b1' AND d.key = 'incident' AND r.data->>'s21d_weight' = '1';
SELECT 's21d_b_n=' || count(*)
  FROM records r JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id
 WHERE r.tenant_id = '00000000-0000-4000-8000-0000000000b1' AND d.key = 'incident';
