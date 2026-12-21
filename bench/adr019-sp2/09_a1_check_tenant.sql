-- SP-2 second run: tenant 11, for the correctness checks only (never timed).
-- 36,000 records without links, ten new people in team 4, then link shapes
-- whose answers are known. Names and answers are in sp2_fixture / a1.sh.
\set ON_ERROR_STOP on
SET session_replication_role = replica;
CREATE FUNCTION pg_temp.rec(i bigint) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT md5('11/r/' || i)::uuid $$;
CREATE FUNCTION pg_temp.ln(s bigint, t bigint, ty text) RETURNS void LANGUAGE sql AS $$
    INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at, single_source, single_target)
    VALUES (md5('t11')::uuid, gen_random_uuid(), pg_temp.rec(s), pg_temp.rec(t), ty, md5('11/p/1')::uuid, now(), ty = 'B', false) $$;
INSERT INTO sp2_tenant SELECT 11, md5('t11')::uuid, 36000;
SELECT tid FROM sp2_tenant WHERE k = 11 \gset
INSERT INTO tenants (id, state, time_zone, display_name) VALUES (:'tid', 'active', 'UTC', 'SP-2 checks');
INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, synced_at, kind, display_name)
SELECT :'tid'::uuid, md5('11/p/' || j)::uuid, 'kc-11-' || j, 'p' || j || '@t11.example', true, now(), 'user', 'Person ' || j
  FROM (SELECT generate_series(1, 260) UNION ALL SELECT generate_series(901, 910)) x(j);
INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
SELECT :'tid'::uuid, md5('11/g/' || g)::uuid, 'kcg-11-' || g, '/t/' || :'tid' || '/team' || g FROM unnest(ARRAY[3, 4]) g;
INSERT INTO group_members (tenant_id, group_id, principal_id)
SELECT :'tid'::uuid, md5('11/g/4')::uuid, md5('11/p/' || j)::uuid FROM generate_series(901, 910) j
UNION ALL SELECT :'tid'::uuid, md5('11/g/3')::uuid, md5('11/p/' || j)::uuid FROM generate_series(61, 260) j;
INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
VALUES (:'tid', md5('11/ed')::uuid, 'ticket', 'Ticket', 'TK', 1);
INSERT INTO record_link_types (tenant_id, key, single_source, single_target)
VALUES (:'tid', 'A', false, false), (:'tid', 'B', true, false);
INSERT INTO assignment_cursor (tenant_id, rule_key, next_position) VALUES (:'tid', 'rr_team3', 0);
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
                     requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data)
SELECT :'tid'::uuid, pg_temp.rec(i), 1, md5('11/ed')::uuid, 1, 'TK-' || i, CASE WHEN i % 5 = 0 THEN 'open' ELSE 'closed' END,
       md5('11/p/1')::uuid, CASE WHEN i % 7 = 0 THEN NULL ELSE md5('11/p/' || (61 + i % 200))::uuid END,
       md5('11/g/3')::uuid, md5('11/p/1')::uuid, now(), now(), '{"title": "check"}'
  FROM generate_series(1, 36000) i;
\i /bench/08_a1_fixtures.sql
SET session_replication_role = replica;

-- deep3: 10,000 A links; only the last three targets have a B link, to open
-- records. The true answer two levels deep is 3.
SELECT count(pg_temp.ln(20, 1000 + g, 'A')) FROM generate_series(1, 10000) g;
SELECT count(pg_temp.ln(1000 + g, 35000 + (g - 9997) * 5, 'B')) FROM generate_series(9998, 10000) g
 WHERE NOT EXISTS (SELECT 1 FROM record_links WHERE tenant_id = :'tid' AND link_type = 'B' AND target_record_id = pg_temp.rec(35000 + (g - 9997) * 5));
-- over1 / exact1: 1,001 and 1,000 links, 200 of them to open records.
SELECT count(pg_temp.ln(21, 12000 + g, 'A')) FROM generate_series(1, 1001) g;
SELECT count(pg_temp.ln(22, 12000 + g, 'A')) FROM generate_series(1, 1000) g;
-- twopaths: 30 <-A- 31, 32 <-B- 35: one open record, two paths.
SELECT pg_temp.ln(31, 30, 'A'), pg_temp.ln(32, 30, 'A'), pg_temp.ln(35, 31, 'B'), pg_temp.ln(35, 32, 'B');
-- vis3: 3 visible open targets and 10,000 hidden. clean3: only those 3.
UPDATE records SET requester_id = md5('11/p/900')::uuid WHERE tenant_id = :'tid' AND id IN (pg_temp.rec(40), pg_temp.rec(45), pg_temp.rec(50));
-- Hidden: the fixtures above made some records visible, so skip those.
SELECT count(pg_temp.ln(23, i, 'A')) FROM (SELECT i FROM generate_series(1000, 35999) i
  JOIN records r ON r.tenant_id = :'tid' AND r.id = pg_temp.rec(i) AND r.requester_id <> md5('11/p/900')::uuid ORDER BY i LIMIT 10000) x;
SELECT count(pg_temp.ln(r, t, 'A')) FROM unnest(ARRAY[23, 24]) r, unnest(ARRAY[40, 45, 50]) t;
-- deepvis3: one visible middle record with 3 visible and 2,000 hidden B links.
UPDATE records SET requester_id = md5('11/p/900')::uuid WHERE tenant_id = :'tid' AND id = pg_temp.rec(55);
SELECT pg_temp.ln(25, 55, 'A');
SELECT count(pg_temp.ln(55, t, 'B')) FROM unnest(ARRAY[40, 45, 50]) t;
SELECT count(pg_temp.ln(55, i, 'B')) FROM (SELECT i FROM generate_series(1000, 34000) i
  JOIN records r ON r.tenant_id = :'tid' AND r.id = pg_temp.rec(i) AND r.requester_id <> md5('11/p/900')::uuid
  WHERE NOT EXISTS (SELECT 1 FROM record_links WHERE tenant_id = :'tid' AND link_type = 'B' AND target_record_id = pg_temp.rec(i)) LIMIT 2000) x;
INSERT INTO sp2_fixture VALUES (11, 'deep3', 20), (11, 'over1', 21), (11, 'exact1', 22), (11, 'vis3', 23), (11, 'clean3', 24),
    (11, 'deepvis3', 25), (11, 'twopaths', 30);
RESET session_replication_role;
