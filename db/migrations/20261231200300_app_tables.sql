-- TICK-1684 (S20 P25-01; ADR-025 D1 to D3, D5, D15; ADR-001-A8; ADR-026 D4a), 4 of
-- 5: the installations of apps and agents, and the apps' API keys. Every grant is
-- in db/grants.yaml; docs/data/app-installations.md has the diagram, the indexes
-- and the reasons.
--
--   * app_installation: one app or agent a tenant has installed, with the account
--     it acts as. kind decides which of app_key and agent_key is set and which
--     scopes are allowed. One live installation per key and tenant; an
--     uninstalled row stays, because audit entries name it.
--   * scoped_token: one API key of an app. Only its SHA-256 is stored. One foreign
--     key carries installation, account and kind, so a key cannot act as another
--     installation's account, and an agent has no key. 2160 hours, not 90 days: a
--     day is 23 or 25 hours long at a change of the clocks.
--   * app_installation_guard, for every role: 'uninstalled' is final; records_ever
--     is set with the first records:* scope and never goes back. nava_app has no
--     right on the column. scoped_token_guard: revoked_at is final, and
--     expires_at never moves later; rotation only shortens it (RFC-048 section 6).
--   * nava_worker reads seven columns of its own tenant's installations.
--     nava_purge gets nothing here: TICK-1686 adds the purge of expired keys, for
--     which scoped_token_expires_at is.
--   * No DELETE policy or grant on either table.
--   * Audit (db/audited-tables.yaml): a write of app_installation needs an entry
--     at COMMIT. scoped_token is exempt.
--   * No index on installed_by and issued_by: principals are marked deleted, never
--     deleted, so no foreign-key check looks them up from that side.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait for one:
--   * Up: SHARE ROW EXCLUSIVE on principals, for foreign keys of empty tables.
--     Writes of principals wait, reads go on. No table is scanned.
--   * Down: ACCESS EXCLUSIVE on both tables and on principals.
--
-- Down refuses while an account of kind app exists; every installation needs one.
-- It lifts FORCE ROW LEVEL SECURITY for that read and restores it.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE TABLE app_installation (
    tenant_id        uuid         NOT NULL,
    id               uuid         NOT NULL,
    kind             text         NOT NULL DEFAULT 'app',
    app_key          text,
    agent_key        text,
    display_name     text         NOT NULL,
    principal_id     uuid         NOT NULL,
    principal_kind   text         NOT NULL DEFAULT 'app',
    scopes           text[]       NOT NULL,
    records_ever     boolean      NOT NULL DEFAULT false,
    state            text         NOT NULL DEFAULT 'enabled',
    rate_limit_share numeric(3,2) NOT NULL DEFAULT 0.50,
    version          integer      NOT NULL DEFAULT 1,
    installed_by     uuid         NOT NULL,
    created_at       timestamptz  NOT NULL DEFAULT now(),
    updated_at       timestamptz  NOT NULL DEFAULT now(),
    CONSTRAINT app_installation_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT app_installation_principal_key UNIQUE (tenant_id, principal_id),
    CONSTRAINT app_installation_id_principal_kind_key UNIQUE (tenant_id, id, principal_id, kind),
    CONSTRAINT app_installation_principal_fkey FOREIGN KEY (tenant_id, principal_id, principal_kind)
        REFERENCES principals (tenant_id, id, kind),
    CONSTRAINT app_installation_installed_by_fkey FOREIGN KEY (tenant_id, installed_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT app_installation_kind_check CHECK (kind IN ('app', 'agent')),
    CONSTRAINT app_installation_key_check CHECK (CASE kind
        WHEN 'app' THEN app_key IS NOT NULL AND agent_key IS NULL
        WHEN 'agent' THEN agent_key IS NOT NULL AND app_key IS NULL
        ELSE false END),
    CONSTRAINT app_installation_app_key_check CHECK (app_key ~ '^[a-z][a-z0-9_]{1,40}$'),
    CONSTRAINT app_installation_agent_key_check CHECK (agent_key ~ '^[a-z][a-z0-9_.-]{0,127}$'),
    CONSTRAINT app_installation_display_name_check CHECK (char_length(display_name) BETWEEN 1 AND 100),
    CONSTRAINT app_installation_principal_kind_check CHECK (principal_kind = 'app'),
    -- One dimension, not empty, no NULL. array_position fails on two dimensions,
    -- and array_ndims of an empty list is NULL.
    CONSTRAINT app_installation_scopes_check CHECK (CASE WHEN array_ndims(scopes) = 1
        THEN array_position(scopes, NULL) IS NULL ELSE false END),
    CONSTRAINT app_installation_kind_scopes_check CHECK (CASE kind
        WHEN 'app' THEN scopes <@ ARRAY['number_format:read', 'number_format:write']
        WHEN 'agent' THEN scopes <@ ARRAY['entity_type:read', 'records:read']
        ELSE false END),
    CONSTRAINT app_installation_records_ever_check
        CHECK (records_ever OR NOT scopes && ARRAY['records:read', 'records:write']),
    CONSTRAINT app_installation_state_check CHECK (state IN ('enabled', 'disabled', 'uninstalled')),
    CONSTRAINT app_installation_rate_limit_share_check CHECK (rate_limit_share > 0 AND rate_limit_share <= 1),
    CONSTRAINT app_installation_version_check CHECK (version >= 1)
);
CREATE UNIQUE INDEX app_installation_live_app_key ON app_installation (tenant_id, app_key) WHERE state <> 'uninstalled';
CREATE UNIQUE INDEX app_installation_live_agent_key ON app_installation (tenant_id, agent_key) WHERE state <> 'uninstalled';
ALTER TABLE app_installation ENABLE ROW LEVEL SECURITY;
ALTER TABLE app_installation FORCE ROW LEVEL SECURITY;
CREATE POLICY app_installation_select ON app_installation FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY app_installation_insert ON app_installation FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY app_installation_update ON app_installation FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose StatementBegin
CREATE FUNCTION app_installation_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF TG_OP = 'UPDATE' THEN
        IF OLD.state = 'uninstalled' AND NEW.state IS DISTINCT FROM OLD.state THEN
            RAISE EXCEPTION 'app_installation.state: an uninstalled app stays uninstalled'
                USING ERRCODE = 'insufficient_privilege', HINT = 'Install the app again: that is a new row.';
        END IF;
        IF OLD.records_ever AND NEW.records_ever IS NOT TRUE THEN
            RAISE EXCEPTION 'app_installation.records_ever never goes back to false (ADR-026 D4a)'
                USING ERRCODE = 'insufficient_privilege';
        END IF;
    END IF;
    IF NEW.scopes && ARRAY['records:read', 'records:write'] THEN
        NEW.records_ever := true;
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER app_installation_guard BEFORE INSERT OR UPDATE ON app_installation
    FOR EACH ROW EXECUTE FUNCTION app_installation_guard();

CREATE CONSTRAINT TRIGGER app_installation_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF display_name, scopes, state, rate_limit_share, version, updated_at ON app_installation
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('app_installation', 'id');

CREATE TABLE scoped_token (
    tenant_id         uuid        NOT NULL,
    id                uuid        NOT NULL,
    token_hash        bytea       NOT NULL,
    audience          text        NOT NULL,
    installation_id   uuid        NOT NULL,
    principal_id      uuid        NOT NULL,
    installation_kind text        NOT NULL DEFAULT 'app',
    scopes            text[]      NOT NULL,
    issued_by         uuid        NOT NULL,
    created_at        timestamptz NOT NULL DEFAULT now(),
    expires_at        timestamptz NOT NULL,
    revoked_at        timestamptz,
    last_used_at      timestamptz,
    CONSTRAINT scoped_token_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT scoped_token_token_hash_key UNIQUE (tenant_id, token_hash),
    CONSTRAINT scoped_token_installation_fkey FOREIGN KEY (tenant_id, installation_id, principal_id, installation_kind)
        REFERENCES app_installation (tenant_id, id, principal_id, kind),
    CONSTRAINT scoped_token_issued_by_fkey FOREIGN KEY (tenant_id, issued_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT scoped_token_token_hash_check CHECK (octet_length(token_hash) = 32),
    CONSTRAINT scoped_token_audience_check CHECK (audience = 'api'),
    CONSTRAINT scoped_token_installation_kind_check CHECK (installation_kind = 'app'),
    -- As app_installation_scopes_check; <@ is false for a NULL scope.
    CONSTRAINT scoped_token_scopes_check CHECK (CASE WHEN array_ndims(scopes) = 1
        THEN scopes <@ ARRAY['number_format:read', 'number_format:write'] ELSE false END),
    CONSTRAINT scoped_token_lifetime_check CHECK (expires_at <= created_at + interval '2160 hours')
);
CREATE INDEX scoped_token_installation ON scoped_token (tenant_id, installation_id);
CREATE INDEX scoped_token_expires_at ON scoped_token (expires_at);
ALTER TABLE scoped_token ENABLE ROW LEVEL SECURITY;
ALTER TABLE scoped_token FORCE ROW LEVEL SECURITY;
CREATE POLICY scoped_token_select ON scoped_token FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_insert ON scoped_token FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY scoped_token_update ON scoped_token FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose StatementBegin
CREATE FUNCTION scoped_token_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at THEN
        RAISE EXCEPTION 'scoped_token.revoked_at: a revoked key stays revoked'
            USING ERRCODE = 'insufficient_privilege', HINT = 'Create a new key.';
    END IF;
    IF NEW.expires_at > OLD.expires_at THEN
        RAISE EXCEPTION 'scoped_token.expires_at: a key''s expiry never moves later'
            USING ERRCODE = 'insufficient_privilege', HINT = 'Create a new key.';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd
CREATE TRIGGER scoped_token_guard BEFORE UPDATE ON scoped_token
    FOR EACH ROW WHEN (NEW.expires_at > OLD.expires_at
        OR (OLD.revoked_at IS NOT NULL AND NEW.revoked_at IS DISTINCT FROM OLD.revoked_at))
    EXECUTE FUNCTION scoped_token_guard();

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM principals WHERE kind = 'app') THEN
        RAISE EXCEPTION 'principals has app rows: installed apps and their keys are never dropped'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE principals FORCE ROW LEVEL SECURITY;

DROP TABLE scoped_token, app_installation;
DROP FUNCTION scoped_token_guard();
DROP FUNCTION app_installation_guard();
