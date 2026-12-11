-- TICK-1406 (S50 P8A2-05; ADR-007-A2 A2-5, § Theme): a tenant's brand theme for
-- the hosted portal. One optional row per tenant: no row is the defaults
-- (`{"light": {}}`). body is {"light": {token: value}, "dark": {...}} with
-- only allow-listed brand tokens in the fixed grammar; the Go store
-- (internal/tenantsettings/theme) checks the grammar and the contrast of the
-- final values before it writes, and the shape CHECK below is only the
-- backstop. version counts the writes of the row (1 on insert).
--
-- tenant_id leads the primary key. RLS is enabled and forced; one policy per
-- command, TO nava_app only. There is no DELETE policy and no DELETE grant:
-- a theme is cleared by writing an empty one.
--
-- Audit (db/audited-tables.yaml): every write needs a config entry under the
-- tenant_setting subject (subject_id the tenant id) in its transaction;
-- tenant_theme_audit_commit_check enforces it at commit.
--
-- A new, empty table: only the foreign key to tenants takes a lock on an
-- existing table (SHARE ROW EXCLUSIVE, milliseconds). One migration, no
-- backfill.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE tenant_theme (
    tenant_id  uuid        NOT NULL,
    version    integer     NOT NULL DEFAULT 1,
    body       jsonb       NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenant_theme_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT tenant_theme_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT tenant_theme_version_check CHECK (version >= 1),
    CONSTRAINT tenant_theme_body_check CHECK (
        jsonb_typeof(body) = 'object'
        AND body ? 'light'
        AND jsonb_typeof(body -> 'light') = 'object'
        AND (body - 'light' - 'dark') = '{}'::jsonb
        AND (NOT body ? 'dark' OR jsonb_typeof(body -> 'dark') = 'object')
        AND octet_length(body::text) <= 4096
    )
);
ALTER TABLE tenant_theme ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_theme FORCE ROW LEVEL SECURITY;

CREATE POLICY tenant_theme_select ON tenant_theme FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_theme_insert ON tenant_theme FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_theme_update ON tenant_theme FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER tenant_theme_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF body, version, updated_at ON tenant_theme
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('tenant_setting', 'tenant_id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TABLE IF EXISTS tenant_theme;
