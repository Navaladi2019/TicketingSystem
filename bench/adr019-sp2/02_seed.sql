-- SP-2 (TICK-1583) synthetic data. psql -v n=<total records> as the bootstrap
-- superuser, with session_replication_role = replica so the bulk load skips
-- the per-row triggers (audit commit check, field sync) and foreign-key
-- triggers; CHECK constraints still apply, and 03_indexes.sql validates the
-- link checks afterwards. Every id is derived, so pgbench and the sweep can
-- name a row from (tenant number k, row number i):
--   tenant  md5('t'||k)            record    md5(k||'/r/'||i)
--   person  md5(k||'/p/'||j)       team      md5(k||'/g/'||g)
-- Shape (brief step 1.2): n records in 10 tenants, tenant 1 holds n/2, the
-- other nine share the rest. 20% open. Each tenant has three teams of 10, 50
-- and 200 people; a fifth of each team holds half of its open records. Links
-- per tenant of n_k records: n_k of type A, 0.75 n_k of B, 0.25 n_k of C, none
-- of D (1.6 n in all). Tenant 1 has two hubs of h = least(10000, n_k/4) A
-- links: record 1 is the source of h, record n_k the target of h.
-- Two date fields per record: end_date in the side table rfv_ts and
-- renew_date promoted to px_ts_1. In tenant 1, every 40th record is due on
-- 2029-06-15 (end_date) and on 2029-07-15 (renew_date): 10,000 each at
-- n = 800,000. Every other date falls in 2027-2028.
\set ON_ERROR_STOP on
SET session_replication_role = replica;
SET maintenance_work_mem = '512MB';
SET synchronous_commit = off;

CREATE FUNCTION pg_temp.rec(k int, i bigint) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT md5(k || '/r/' || i)::uuid $$;
CREATE FUNCTION pg_temp.pid(k int, j int) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT md5(k || '/p/' || j)::uuid $$;
CREATE FUNCTION pg_temp.tid(k int) RETURNS uuid LANGUAGE sql IMMUTABLE AS $$ SELECT md5('t' || k)::uuid $$;

CREATE TABLE sp2_tenant AS
SELECT k, pg_temp.tid(k) AS tid,
       CASE WHEN k = 1 THEN :n / 2
            WHEN k = 10 THEN :n - :n / 2 - 8 * ((:n / 2) / 9)
            ELSE (:n / 2) / 9 END AS n
FROM generate_series(1, 10) k;
ALTER TABLE sp2_tenant ADD PRIMARY KEY (k);
GRANT SELECT ON sp2_tenant TO nava_worker, nava_app;

INSERT INTO tenants (id, state, time_zone, display_name)
SELECT tid, 'active', 'UTC', 'SP-2 tenant ' || k FROM sp2_tenant;

-- 260 people per tenant: team 1 = people 1-10, team 2 = 11-60, team 3 = 61-260.
INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, synced_at, kind, display_name)
SELECT t.tid, pg_temp.pid(t.k, j), 'kc-' || t.k || '-' || j, 'p' || j || '@t' || t.k || '.example', true, now(), 'user', 'Person ' || j
FROM sp2_tenant t, generate_series(1, 260) j;
INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
SELECT t.tid, md5(t.k || '/g/' || g)::uuid, 'kcg-' || t.k || '-' || g, '/t/' || t.tid || '/team' || g
FROM sp2_tenant t, generate_series(1, 3) g;
INSERT INTO group_members (tenant_id, group_id, principal_id)
SELECT t.tid, md5(t.k || '/g/' || g.g)::uuid, pg_temp.pid(t.k, g.base + m)
FROM sp2_tenant t, (VALUES (1, 0, 10), (2, 10, 50), (3, 60, 200)) g(g, base, size), LATERAL generate_series(1, g.size) m;

INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
SELECT tid, md5(k || '/ed')::uuid, 'ticket', 'Ticket', 'TK', 1 FROM sp2_tenant;
INSERT INTO record_index_fields (tenant_id, id, entity_definition_id, field_key, value_type, state, requested_version, storage, slot)
SELECT tid, md5(k || '/f/end')::uuid, md5(k || '/ed')::uuid, 'end_date', 'ts', 'ready', 1, 'side', NULL FROM sp2_tenant
UNION ALL
SELECT tid, md5(k || '/f/renew')::uuid, md5(k || '/ed')::uuid, 'renew_date', 'ts', 'ready', 1, 'slot', 5 FROM sp2_tenant;

-- Two date-triggered workflows per tenant (end_date, renew_date), version 1.
INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version)
SELECT tid, md5(k || '/wd/' || f)::uuid, 'on_' || f, md5(k || '/ed')::uuid, 1
FROM sp2_tenant, unnest(ARRAY['end', 'renew']) f;
INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id)
SELECT tid, md5(k || '/wdv/' || f)::uuid, md5(k || '/wd/' || f)::uuid, 1, b, sha256(convert_to(b::text, 'UTF8')), '{}', 'record.updated', md5(k || '/ed')::uuid
FROM sp2_tenant, unnest(ARRAY['end', 'renew']) f, LATERAL (SELECT '{"steps":[]}'::json AS b) x;

-- Link types (annex 1): A many-to-many, B one source per target, C one
-- target per source, D many-to-many with no links.
INSERT INTO record_link_types (tenant_id, key, single_source, single_target)
SELECT tid, key, ss, st FROM sp2_tenant, (VALUES ('A', false, false), ('B', true, false), ('C', false, true), ('D', false, false)) v(key, ss, st);
-- One round-robin cursor per team.
INSERT INTO assignment_cursor (tenant_id, rule_key, next_position)
SELECT tid, 'rr_team' || g, 0 FROM sp2_tenant, generate_series(1, 3) g;

-- Records.
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
                     requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at,
                     data, px_ts_1, px_list_at)
SELECT t.tid, pg_temp.rec(t.k, i), 1, md5(t.k || '/ed')::uuid, 1, 'TK-' || i,
       CASE WHEN open THEN 'open' ELSE 'closed' END,
       pg_temp.pid(t.k, 1 + i % 260),
       pg_temp.pid(t.k, base + 1 + CASE WHEN open AND (i / 5) % 2 = 0 THEN h % (size / 5) ELSE h % size END),
       md5(t.k || '/g/' || g)::uuid,
       pg_temp.pid(t.k, 1 + i % 260),
       ts, ts,
       jsonb_build_object('title', 'Synthetic ticket ' || i || ' ' || repeat('x', 200),
                          'priority', (ARRAY['low', 'medium', 'high'])[1 + i % 3],
                          'end_date', to_char(end_date, 'YYYY-MM-DD'),
                          'renew_date', to_char(renew_date, 'YYYY-MM-DD')),
       renew_date, ts
FROM sp2_tenant t,
     LATERAL generate_series(1, t.n) i,
     LATERAL (SELECT i % 5 = 0 AS open, 1 + i % 3 AS g, abs(hashint8(i)) AS h,
                     now() - (i % 1000) * interval '1 hour' AS ts,
                     CASE WHEN t.k = 1 AND i % 40 = 7 THEN timestamptz '2029-06-15 00:00Z'
                          ELSE timestamptz '2027-01-01 00:00Z' + (i % 730) * interval '1 day' END AS end_date,
                     CASE WHEN t.k = 1 AND i % 40 = 9 THEN timestamptz '2029-07-15 00:00Z'
                          ELSE timestamptz '2027-01-01 00:00Z' + ((i * 7) % 730) * interval '1 day' END AS renew_date) a,
     LATERAL (SELECT CASE a.g WHEN 1 THEN 0 WHEN 2 THEN 10 ELSE 60 END AS base,
                     CASE a.g WHEN 1 THEN 10 WHEN 2 THEN 50 ELSE 200 END AS size) s;

INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
SELECT r.tenant_id, md5(t.k || '/f/end')::uuid, r.id, 0, (r.data ->> 'end_date')::date::timestamp AT TIME ZONE 'UTC'
FROM records r JOIN sp2_tenant t ON t.tid = r.tenant_id;

-- Links. other(i, mult, add) is a scrambled record number that is never i.
CREATE FUNCTION pg_temp.other(n bigint, i bigint, mult bigint, add bigint) RETURNS bigint LANGUAGE sql IMMUTABLE AS $$
    SELECT CASE WHEN o = i THEN i % n + 1 ELSE o END FROM (SELECT 1 + (i * mult + add) % n AS o) x $$;
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at,
                          single_source, single_target)
SELECT t.tid, md5(t.k || '/l/A/' || i)::uuid,
       CASE WHEN t.k = 1 AND i <= hub THEN pg_temp.rec(1, 1) ELSE pg_temp.rec(t.k, i) END,
       CASE WHEN t.k = 1 AND i <= hub THEN pg_temp.rec(1, i + 1)
            WHEN t.k = 1 AND i <= 2 * hub THEN pg_temp.rec(1, t.n)
            ELSE pg_temp.rec(t.k, pg_temp.other(t.n, i, 7919, 13)) END,
       'A', pg_temp.pid(t.k, 1), now(), false, false
FROM sp2_tenant t, LATERAL (SELECT least(10000, t.n / 4) AS hub) h, LATERAL generate_series(1, t.n) i
-- A scrambled target that is a hub would repeat a hub pair: skip those few.
WHERE NOT (t.k = 1 AND i > 2 * hub AND pg_temp.other(t.n, i, 7919, 13) IN (1, t.n));
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at,
                          single_source, single_target)
SELECT t.tid, md5(t.k || '/l/B/' || i)::uuid, pg_temp.rec(t.k, pg_temp.other(t.n, i, 104729, 7)), pg_temp.rec(t.k, i),
       'B', pg_temp.pid(t.k, 1), now(), true, false
FROM sp2_tenant t, LATERAL generate_series(1, (t.n * 3) / 4) i;
INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by, created_at,
                          single_source, single_target)
SELECT t.tid, md5(t.k || '/l/C/' || i)::uuid, pg_temp.rec(t.k, i), pg_temp.rec(t.k, pg_temp.other(t.n, i, 15485863, 3)),
       'C', pg_temp.pid(t.k, 1), now(), false, true
FROM sp2_tenant t, LATERAL generate_series(1, t.n / 4) i;

-- Fired history: rows stay as long as the record does (annex 2), so the
-- sweep's NOT EXISTS reads a full table. Every record has fired once for each
-- trigger on a past date (2026), except on the sweep days.
INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome, created_at)
SELECT r.tenant_id, r.id, md5(t.k || '/wd/' || f)::uuid, date '2026-01-01' + (abs(hashint8(i)) % 365)::int, 'started', now()
FROM sp2_tenant t, LATERAL generate_series(1, t.n) i, unnest(ARRAY['end', 'renew']) f,
     LATERAL (SELECT t.tid AS tenant_id, pg_temp.rec(t.k, i) AS id) r;

RESET session_replication_role;
SELECT k, n, (SELECT count(*) FROM records r WHERE r.tenant_id = t.tid) AS records,
       (SELECT count(*) FROM records r WHERE r.tenant_id = t.tid AND state = 'open') AS open
FROM sp2_tenant t ORDER BY k;
SELECT link_type, count(*) FROM record_links GROUP BY 1 ORDER BY 1;
