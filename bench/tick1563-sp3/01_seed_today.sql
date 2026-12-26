-- SP-3 (TICK-1654, RFC-050 section 9) synthetic data on TODAY'S schema.
-- psql -v n=<records and runs>, as the bootstrap superuser with
-- session_replication_role = replica (per-row and foreign-key triggers off;
-- CHECK and NOT NULL still apply). 02_design.sql then adds the RFC's columns,
-- fills them and loads the walk log. The shape lives in sp3_run, so both
-- schemas hold the same runs:
--   n records and n runs in 10 tenants; tenant 1 holds n/2, the others share
--   the rest. Runs are spread over 31.5 days and loaded in time order, with
--   UUIDv7 ids. 30% open, 2% failed, 68% completed one hour after the start.
--   5 of 6 runs belong to one definition (d = 1) with 4 versions; the rest to
--   9 more. At n = 800,000 tenant 1 has 120,000 open runs, 100,000 of them of
--   d = 1.
--   Open runs: 80% at step 1, 1% at step 2 ("rare"), 19% at steps 3 to 20 of
--   the definition's 60.
--   One run in 10 is on a "busy" record, which so has about 20 more runs.
--   Access: 50 teams each hold 2% of a tenant's records.
-- Names: tenant md5('t'||k), person md5(k||'/p/'||j), team md5(k||'/g/'||g),
-- definition md5(k||'/wd/'||d), step md5(k||'/s/'||d||'/'||s).
\set ON_ERROR_STOP on
SET session_replication_role = replica;
SET maintenance_work_mem = '512MB';
SET synchronous_commit = off;

-- A UUIDv7 with the time of ts and the rest derived from seed.
CREATE FUNCTION sp3_u7(ts timestamptz, seed text) RETURNS uuid LANGUAGE sql IMMUTABLE PARALLEL SAFE AS $$
SELECT (lpad(to_hex((extract(epoch FROM ts) * 1000)::bigint), 12, '0') || '7' || substr(m, 1, 3) || '8' || substr(m, 4, 15))::uuid
FROM (SELECT md5(seed) AS m) x $$;

CREATE TABLE sp3_tenant AS
SELECT k, md5('t' || k)::uuid AS tid,
       CASE WHEN k = 1 THEN :n / 2
            WHEN k = 10 THEN :n - :n / 2 - 8 * ((:n / 2) / 9)
            ELSE (:n / 2) / 9 END AS n, now() AS t0
FROM generate_series(1, 10) k;
ALTER TABLE sp3_tenant ADD PRIMARY KEY (k);

INSERT INTO tenants (id, state, time_zone, display_name)
SELECT tid, 'active', 'UTC', 'SP-3 tenant ' || k FROM sp3_tenant;
INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, synced_at, kind, display_name)
SELECT t.tid, md5(t.k || '/p/' || j)::uuid, 'kc-' || t.k || '-' || j, 'p' || j || '@t' || t.k || '.example', true, now(), 'user', 'Person ' || j
FROM sp3_tenant t, generate_series(1, 500) j;
INSERT INTO groups (tenant_id, id, keycloak_group_id, path)
SELECT t.tid, md5(t.k || '/g/' || g)::uuid, 'kcg-' || t.k || '-' || g, '/t/' || t.tid || '/team' || g
FROM sp3_tenant t, generate_series(0, 50) g; -- 0 = the admins
INSERT INTO group_members (tenant_id, group_id, principal_id)
SELECT t.tid, md5(t.k || '/g/' || (1 + j % 50))::uuid, md5(t.k || '/p/' || j)::uuid FROM sp3_tenant t, generate_series(1, 500) j
UNION ALL SELECT t.tid, md5(t.k || '/g/0')::uuid, md5(t.k || '/p/1')::uuid FROM sp3_tenant t;

INSERT INTO entity_definitions (tenant_id, id, key, name, number_prefix, current_version)
SELECT tid, md5(k || '/ed')::uuid, 'ticket', 'Ticket', 'TK', 1 FROM sp3_tenant;
INSERT INTO workflow_definitions (tenant_id, id, key, entity_definition_id, current_version)
SELECT tid, md5(k || '/wd/' || d)::uuid, 'wf_' || d, md5(k || '/ed')::uuid, CASE d WHEN 1 THEN 4 ELSE 1 END
FROM sp3_tenant, generate_series(1, 10) d;
INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids, trigger_on, trigger_entity_definition_id)
SELECT tid, md5(k || '/wdv/' || d || '/' || v)::uuid, md5(k || '/wd/' || d)::uuid, v, b, sha256(convert_to(b::text, 'UTF8')), '{}', 'record.updated', md5(k || '/ed')::uuid
FROM sp3_tenant, generate_series(1, 10) d, LATERAL generate_series(1, CASE d WHEN 1 THEN 4 ELSE 1 END) v,
     LATERAL (SELECT '{"steps":[]}'::json AS b) x;

CREATE TABLE sp3_record AS
SELECT t.k, i::int AS i, sp3_u7(t.t0 - interval '40 days' + (i::float8 / t.n) * interval '40 days', t.k || '/r/' || i) AS rec
FROM sp3_tenant t, LATERAL generate_series(1, t.n) i;
ALTER TABLE sp3_record ADD PRIMARY KEY (k, i);

INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state,
                     requester_id, assignee_id, assignment_group_id, created_by, created_at, updated_at, data, px_list_at)
SELECT t.tid, x.rec, 1, md5(t.k || '/ed')::uuid, 1, 'TK-' || x.i, CASE WHEN x.i % 5 = 0 THEN 'open' ELSE 'closed' END,
       md5(t.k || '/p/' || (1 + h % 500))::uuid, md5(t.k || '/p/' || (1 + (h / 500) % 500))::uuid, md5(t.k || '/g/' || (1 + (h / 7) % 50))::uuid,
       md5(t.k || '/p/' || (1 + h % 500))::uuid, ts, ts,
       jsonb_build_object('title', 'Synthetic ticket ' || x.i || ' ' || repeat('x', 200), 'priority', (ARRAY['low', 'medium', 'high'])[1 + x.i % 3]), ts
FROM sp3_record x JOIN sp3_tenant t USING (k),
     LATERAL (SELECT abs(hashint8(x.i)::bigint) AS h, t.t0 - (1 - x.i::float8 / t.n) * interval '40 days' AS ts) a
ORDER BY ts, t.k;
-- One record in 1,000 is shared with one person.
INSERT INTO record_shares (tenant_id, record_id, user_id, principal_kind)
SELECT t.tid, x.rec, md5(x.k || '/p/' || (1 + (x.i / 1000) % 500))::uuid, 'user' FROM sp3_record x JOIN sp3_tenant t USING (k) WHERE x.i % 1000 = 0;

-- The runs. st: o open, f failed, c completed.
CREATE TABLE sp3_run AS
SELECT t.k, i::int AS i, sp3_u7(ts, t.k || '/w/' || i) AS run,
       CASE WHEN i % 10 = 0 THEN 1 + (i / 10) % greatest(t.n / 200, 1) ELSE i END::int AS ri,
       CASE WHEN h % 100 < 30 THEN 'o' WHEN h % 100 < 32 THEN 'f' ELSE 'c' END::"char" AS st,
       CASE WHEN (h / 100) % 6 < 5 THEN 1 ELSE 2 + (h / 600) % 9 END::int AS d,
       CASE WHEN p < 80 THEN 1 WHEN p < 81 THEN 2 ELSE 3 + (h / 7) % 18 END::int AS step,
       1 + (h / 11) % 4 AS v, ts
FROM sp3_tenant t, LATERAL generate_series(1, t.n) i,
     LATERAL (SELECT abs(hashint8extended(i, t.k) / 2) AS h, abs(hashint8extended(i, 100 + t.k) / 2) % 100 AS p,
                     t.t0 - (1 - i::float8 / t.n) * interval '31.5 days' AS ts) a;
ALTER TABLE sp3_run ADD PRIMARY KEY (k, i);

INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, created_at, closed_at, record_changed_signal_id)
SELECT t.tid, w.run, r.rec, 'nava.interpreter', w.ts, CASE WHEN w.st <> 'o' THEN w.ts + interval '1 hour' END,
       CASE WHEN w.st = 'o' AND w.i % 4 = 0 THEN md5('signal')::uuid END
FROM sp3_run w JOIN sp3_tenant t USING (k) JOIN sp3_record r ON r.k = w.k AND r.i = w.ri
ORDER BY w.ts, w.k;

-- What pgbench picks from: the open runs of a tenant, numbered.
CREATE TABLE sp3_open AS
SELECT w.k, row_number() OVER (PARTITION BY w.k ORDER BY w.i)::int AS j, w.run, r.rec, w.d
FROM sp3_run w JOIN sp3_record r ON r.k = w.k AND r.i = w.ri WHERE w.st = 'o';
ALTER TABLE sp3_open ADD PRIMARY KEY (k, j);
GRANT SELECT ON sp3_tenant, sp3_open, sp3_run, sp3_record TO nava_app, nava_worker;
RESET session_replication_role;
