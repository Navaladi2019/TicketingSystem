-- SP-1 background rows, run as the superuser after 01_tables.sql. Needs the table
-- sp1_tenant(n int, tenant_id uuid): n = 0 is the measured tenant. Settings (psql
-- or set_config): sp1.rows (all executions), sp1.big (the measured tenant's share).
-- Full size: 1,000 tenants, 1,000,000 rows, 100,000 of them in tenant 0. Tenant 0
-- has 20 apps with 50 handlers; the others have 5 apps with one handler each.
SET session_replication_role = replica;

INSERT INTO app (tenant_id, id, key, name)
SELECT t.tenant_id, md5('app' || t.n || '/' || a)::uuid, 'app-' || a, 'App ' || a
FROM sp1_tenant t, generate_series(0, CASE WHEN t.n = 0 THEN 19 ELSE 4 END) a;

INSERT INTO app_version (tenant_id, app_id, version, manifest, code, sha256, created_by, check_state)
SELECT tenant_id, id, 1, '{"format": "nava.app/v1"}', '', sha256(''), md5('sp1')::uuid, 'ready' FROM app;

INSERT INTO app_installation (tenant_id, id, app_id, app_version, records_ever)
SELECT t.tenant_id, md5('inst' || t.n || '/' || a)::uuid, md5('app' || t.n || '/' || a)::uuid, 1, true
FROM sp1_tenant t, generate_series(0, CASE WHEN t.n = 0 THEN 19 ELSE 4 END) a;

CREATE FUNCTION sp1_uuid7(t timestamptz) RETURNS uuid LANGUAGE sql VOLATILE AS $$
    SELECT (lpad(to_hex((extract(epoch FROM t) * 1000)::bigint), 12, '0') || '7' || substr(replace(gen_random_uuid()::text, '-', ''), 14))::uuid $$;

-- Executions of the last 31 days, oldest first, as they would have been written.
INSERT INTO app_execution (tenant_id, id, app_id, installation_id, handler_key, app_version, trigger_kind, record_id, origin_id,
    depth, trigger_at, changed_fields, created_at, attempt, state, outcome)
SELECT s.tenant_id, sp1_uuid7(s.at), md5('app' || s.n || '/' || s.h % s.apps)::uuid, md5('inst' || s.n || '/' || s.h % s.apps)::uuid,
       'other_' || lpad(s.h::text, 2, '0'), 1, 'event', gen_random_uuid(), sp1_uuid7(s.at), 0, s.at, '{site}', s.at, 1, 'closed', 'ok'
FROM (
    SELECT t.tenant_id, t.n, CASE WHEN t.n = 0 THEN 20 ELSE 5 END AS apps,
           floor(random() * CASE WHEN t.n = 0 THEN 50 ELSE 5 END)::int AS h, x.at
    FROM (
        SELECT CASE WHEN i <= current_setting('sp1.big')::int THEN 0
                    ELSE 1 + (i % (SELECT count(*)::int - 1 FROM sp1_tenant)) END AS n,
               now() - random() * interval '31 days' AS at
        FROM generate_series(1, current_setting('sp1.rows')::int) i
    ) x JOIN sp1_tenant t USING (n)
    ORDER BY x.at
) s;

-- Gives tenant tn k handlers of one event on entity type def, whose when wants
-- the value hit, and fills up to 50 handlers (5 in the other tenants) that listen
-- to other entity types.
CREATE FUNCTION sp1_handlers(tn int, def uuid, ev text, k int, hit text) RETURNS void LANGUAGE plpgsql AS $$
DECLARE
    tid uuid; apps int; total int;
BEGIN
    SELECT tenant_id, CASE WHEN n = 0 THEN 20 ELSE 5 END, CASE WHEN n = 0 THEN 50 ELSE 5 END
    INTO STRICT tid, apps, total FROM sp1_tenant WHERE n = tn;
    DELETE FROM app_trigger WHERE tenant_id = tid;
    INSERT INTO app_trigger (tenant_id, entity_definition_id, event, installation_id, handler_key, app_id, app_version, "when")
    SELECT tid, CASE WHEN h < k THEN def ELSE md5('type' || tn || '/' || h % 5)::uuid END,
           CASE WHEN h < k THEN ev WHEN h % 2 = 0 THEN 'record.created' ELSE 'record.updated' END,
           md5('inst' || tn || '/' || h % apps)::uuid,
           CASE WHEN h < k THEN 'on_ticket_' ELSE 'other_' END || lpad(h::text, 2, '0'),
           md5('app' || tn || '/' || h % apps)::uuid, 1,
           jsonb_build_object('field', jsonb_build_object('path', '/site', 'op', 'eq', 'value', CASE WHEN h < k THEN hit ELSE 'x' END))
    FROM generate_series(0, greatest(k, total) - 1) h;
END $$;

SELECT count(sp1_handlers(n, md5('none')::uuid, 'record.created', 0, 'x')) FROM sp1_tenant;

SET session_replication_role = origin;
