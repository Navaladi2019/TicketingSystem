-- TICK-1348 (S37 P13-10; ADR-012 D7, D10): a customer's AI settings, and the
-- versions of its agents. docs/data/ai-tables.md has the diagram and reasons.
--
--   * tenant_ai_settings: no row means not opted in, and 30 days of text.
--     residency NULL is no restriction; the list of regions is the
--     installation's, not the database's. turn_text_retention_days has an upper
--     limit of 100 years: the purge adds it to a time, in one statement for all
--     tenants, and an overflow there would stop the purge for every tenant.
--   * agent_version: never changes once published. id is there because an audit
--     entry's subject is a uuid.
--   * tenant_ai_settings_purge_select, allow-listed in
--     internal/db/catalog/policy.go: nava_purge reads every tenant's retention,
--     in the two columns db/grants.yaml lists.
--
-- Locks: SHARE ROW EXCLUSIVE on tenants for the foreign keys of empty tables:
-- writes of tenants wait, reads go on. Down takes ACCESS EXCLUSIVE on it to
-- drop them. Each file of this task that adds foreign keys locks one older
-- table only, so that it can't deadlock with a request that writes two.
--
-- Down refuses while a row exists.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE tenant_ai_settings (
    tenant_id                uuid    NOT NULL,
    opt_in                   boolean NOT NULL DEFAULT false,
    residency                text,
    turn_text_retention_days int     NOT NULL DEFAULT 30,
    monthly_cost_cap_micros  bigint,
    row_version              bigint  NOT NULL DEFAULT 1,
    CONSTRAINT tenant_ai_settings_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT tenant_ai_settings_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT tenant_ai_settings_residency_check CHECK (residency ~ '^[a-z0-9][a-z0-9-]{0,62}$'),
    CONSTRAINT tenant_ai_settings_retention_check CHECK (turn_text_retention_days BETWEEN 0 AND 36500),
    CONSTRAINT tenant_ai_settings_cost_cap_check CHECK (monthly_cost_cap_micros >= 0),
    CONSTRAINT tenant_ai_settings_row_version_check CHECK (row_version >= 1)
);
ALTER TABLE tenant_ai_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_ai_settings FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_ai_settings_select ON tenant_ai_settings FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_ai_settings_insert ON tenant_ai_settings FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_ai_settings_update ON tenant_ai_settings FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_ai_settings_purge_select ON tenant_ai_settings FOR SELECT TO nava_purge USING (true);
CREATE CONSTRAINT TRIGGER tenant_ai_settings_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF opt_in, residency, turn_text_retention_days, monthly_cost_cap_micros, row_version
    ON tenant_ai_settings
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('tenant_ai_settings', 'tenant_id');

CREATE TABLE agent_version (
    tenant_id    uuid        NOT NULL,
    agent_key    text        NOT NULL,
    version      int         NOT NULL,
    id           uuid        NOT NULL DEFAULT gen_random_uuid(),
    source       text        NOT NULL,
    spec         jsonb       NOT NULL,
    published_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT agent_version_pkey PRIMARY KEY (tenant_id, agent_key, version),
    CONSTRAINT agent_version_id_key UNIQUE (tenant_id, id),
    CONSTRAINT agent_version_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT agent_version_agent_key_check CHECK (agent_key ~ '^[a-z][a-z0-9_.-]{0,127}$'),
    CONSTRAINT agent_version_version_check CHECK (version >= 1),
    CONSTRAINT agent_version_source_check CHECK (source IN ('platform', 'tenant')),
    CONSTRAINT agent_version_spec_check CHECK (jsonb_typeof(spec) = 'object')
);
ALTER TABLE agent_version ENABLE ROW LEVEL SECURITY;
ALTER TABLE agent_version FORCE ROW LEVEL SECURITY;
CREATE POLICY agent_version_select ON agent_version FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY agent_version_insert ON agent_version FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose StatementBegin
CREATE FUNCTION agent_version_immutable() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    RAISE EXCEPTION 'agent_version %: a published version never changes (ADR-012 D10)', OLD.id
        USING ERRCODE = 'insufficient_privilege', HINT = 'Publish a new version.';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER agent_version_immutable BEFORE UPDATE ON agent_version
    FOR EACH ROW EXECUTE FUNCTION agent_version_immutable();
CREATE CONSTRAINT TRIGGER agent_version_audit_commit_check
    AFTER INSERT OR DELETE ON agent_version
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('agent_version', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenant_ai_settings NO FORCE ROW LEVEL SECURITY;
ALTER TABLE agent_version NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM tenant_ai_settings) OR EXISTS (SELECT 1 FROM agent_version) THEN
        RAISE EXCEPTION 'tenant_ai_settings or agent_version has rows: AI settings and published agents are never dropped'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

DROP TABLE agent_version, tenant_ai_settings;
DROP FUNCTION agent_version_immutable();
