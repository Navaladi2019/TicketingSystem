-- SP-2 second run (ADR-019-A1): the Rollout migration, one transaction, as
-- nava_migrator. Spike only. Tables with their grants, then FORCE lifted on
-- records (an ACCESS EXCLUSIVE lock: reads and writes wait from here to the
-- commit), then the trigger, then the fill, then FORCE back.
\set ON_ERROR_STOP on
\timing on
BEGIN;
SET LOCAL lock_timeout = '5s';
CREATE TABLE assignment_availability (
    tenant_id      uuid        NOT NULL,
    principal_id   uuid        NOT NULL,
    principal_kind text        NOT NULL DEFAULT 'user' CHECK (principal_kind = 'user'),
    available      boolean     NOT NULL,
    updated_at     timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT assignment_availability_pkey PRIMARY KEY (tenant_id, principal_id),
    CONSTRAINT assignment_availability_principal_fkey FOREIGN KEY (tenant_id, principal_id, principal_kind)
        REFERENCES principals (tenant_id, id, kind)
);
CREATE TABLE assignee_state_count (
    tenant_id            uuid   NOT NULL,
    principal_id         uuid   NOT NULL,
    entity_definition_id uuid   NOT NULL,
    state                text   NOT NULL,
    n                    bigint NOT NULL,
    CONSTRAINT assignee_state_count_pkey PRIMARY KEY (tenant_id, principal_id, entity_definition_id, state)
) WITH (fillfactor = 50);
DO $$
DECLARE t text;
BEGIN
    FOREACH t IN ARRAY ARRAY['assignment_availability', 'assignee_state_count'] LOOP
        EXECUTE format('ALTER TABLE %I ENABLE ROW LEVEL SECURITY', t);
        EXECUTE format($p$CREATE POLICY %1$s_select ON %1$I FOR SELECT TO nava_app, nava_worker
            USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
        EXECUTE format($p$CREATE POLICY %1$s_insert ON %1$I FOR INSERT TO nava_app, nava_worker
            WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
        EXECUTE format($p$CREATE POLICY %1$s_update ON %1$I FOR UPDATE TO nava_app, nava_worker
            USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
            WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)$p$, t);
    END LOOP;
END $$;
GRANT SELECT, INSERT, UPDATE (available, updated_at) ON assignment_availability TO nava_app;
GRANT SELECT ON assignment_availability TO nava_worker;
GRANT SELECT, INSERT, UPDATE (n) ON assignee_state_count TO nava_app, nava_worker;
GRANT SELECT (kind, enabled) ON principals TO nava_worker;
ALTER TABLE assignment_availability FORCE ROW LEVEL SECURITY;

-- Per statement, as the writer. Changes are added up per key and applied in
-- key order, so two opposite reassignments don't deadlock.
CREATE FUNCTION assignee_state_count_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER
    SET search_path = pg_catalog, public
AS $f$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        INSERT INTO assignee_state_count AS c (tenant_id, principal_id, entity_definition_id, state, n)
        SELECT x.tenant_id, x.assignee_id, x.entity_definition_id, x.state, sum(x.d)
          FROM (SELECT tenant_id, assignee_id, entity_definition_id, state, 1 AS d FROM newt
                UNION ALL
                SELECT tenant_id, assignee_id, entity_definition_id, state, -1 FROM oldt) x
         WHERE x.assignee_id IS NOT NULL
         GROUP BY 1, 2, 3, 4 HAVING sum(x.d) <> 0 ORDER BY 1, 2, 3, 4
        ON CONFLICT (tenant_id, principal_id, entity_definition_id, state) DO UPDATE SET n = c.n + excluded.n;
    ELSIF TG_OP = 'INSERT' THEN
        INSERT INTO assignee_state_count AS c (tenant_id, principal_id, entity_definition_id, state, n)
        SELECT tenant_id, assignee_id, entity_definition_id, state, count(*) FROM newt
         WHERE assignee_id IS NOT NULL GROUP BY 1, 2, 3, 4 ORDER BY 1, 2, 3, 4
        ON CONFLICT (tenant_id, principal_id, entity_definition_id, state) DO UPDATE SET n = c.n + excluded.n;
    ELSE
        INSERT INTO assignee_state_count AS c (tenant_id, principal_id, entity_definition_id, state, n)
        SELECT tenant_id, assignee_id, entity_definition_id, state, -count(*) FROM oldt
         WHERE assignee_id IS NOT NULL GROUP BY 1, 2, 3, 4 ORDER BY 1, 2, 3, 4
        ON CONFLICT (tenant_id, principal_id, entity_definition_id, state) DO UPDATE SET n = c.n + excluded.n;
    END IF;
    RETURN NULL;
END
$f$;

\echo FILL-LOCK-START
SELECT clock_timestamp() AS locked \gset
ALTER TABLE records NO FORCE ROW LEVEL SECURITY;
CREATE TRIGGER records_assignee_count_ins AFTER INSERT ON records
    REFERENCING NEW TABLE AS newt FOR EACH STATEMENT EXECUTE FUNCTION assignee_state_count_sync();
CREATE TRIGGER records_assignee_count_upd AFTER UPDATE ON records
    REFERENCING OLD TABLE AS oldt NEW TABLE AS newt FOR EACH STATEMENT EXECUTE FUNCTION assignee_state_count_sync();
CREATE TRIGGER records_assignee_count_del AFTER DELETE ON records
    REFERENCING OLD TABLE AS oldt FOR EACH STATEMENT EXECUTE FUNCTION assignee_state_count_sync();
INSERT INTO assignee_state_count (tenant_id, principal_id, entity_definition_id, state, n)
SELECT tenant_id, assignee_id, entity_definition_id, state, count(*) FROM records
 WHERE assignee_id IS NOT NULL GROUP BY 1, 2, 3, 4;
ALTER TABLE records FORCE ROW LEVEL SECURITY;
ALTER TABLE assignee_state_count FORCE ROW LEVEL SECURITY;
COMMIT;
\timing off
SELECT 'RESULT fill all tenants blocked_ms=' || round(extract(epoch FROM clock_timestamp() - :'locked'::timestamptz) * 1000)
    || ' count_rows=' || (SELECT reltuples FROM pg_class WHERE relname = 'assignee_state_count') AS fill;
