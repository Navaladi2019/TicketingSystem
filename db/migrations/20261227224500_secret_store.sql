-- TICK-1664 (S85 P23-02; ADR-023 D1, D3, D8, D10, D11, D14, D16; RFC-049 §5):
-- the store for customers' secrets, the registry of built-in connectors, and
-- the policies of nava_rekey, the key rotation's role. Every grant is in
-- db/grants.yaml; docs/data/secret-store.md has the diagram and the reasons.
--
--   * tenant_secret: one encrypted value. Replace keeps the id and raises
--     version. ciphertext is a value of 1 byte to 16 KiB plus 28 bytes. A new
--     kind is added NOT VALID and validated by the next migration.
--   * tenant_secret_key: a version's data key, locked ("wrapped") with one
--     master key, kek_id. The foreign key names the version too, so a wrap of
--     a replaced value cannot be stored late. Nothing cascades: wraps are
--     deleted before their secret. 1,168 bytes today; the CHECK leaves room
--     for another encryption suite. The primary key serves the foreign key
--     and the rotation's paging, so there is no other index.
--   * tenant_adapter: no row means the adapter's default. The application
--     sets version and updated_at. id is there because an audit entry's
--     subject is a uuid.
--   * Four policies, allow-listed in internal/db/catalog/policy.go, let
--     nava_rekey reach every tenant. The gate pins them and the four columns
--     of tenant_secret it may read (internal/db/catalog/rekey.go).
--   * Audit (db/audited-tables.yaml): tenant_secret and tenant_adapter need an
--     audit_log entry at COMMIT; tenant_secret_key is exempt.
--     audit_log_subject_type_check mirrors internal/audit/subjects.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait: ACCESS EXCLUSIVE on
-- audit_log for the CHECK, which is NOT VALID here and validated by the next
-- migration, and SHARE ROW EXCLUSIVE on tenants for two foreign keys of empty
-- tables. Neither scans a table.
--
-- Down refuses while an audit entry of a new subject type exists, which is as
-- long as any secret or adapter row was ever written. It lifts FORCE ROW LEVEL
-- SECURITY on audit_log for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter')) NOT VALID;

CREATE TABLE tenant_secret (
    tenant_id   uuid        NOT NULL,
    id          uuid        NOT NULL DEFAULT gen_random_uuid(),
    kind        text        NOT NULL,
    version     int         NOT NULL,
    ciphertext  bytea       NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    replaced_at timestamptz,
    CONSTRAINT tenant_secret_pkey PRIMARY KEY (tenant_id, id),
    CONSTRAINT tenant_secret_id_version_key UNIQUE (tenant_id, id, version),
    CONSTRAINT tenant_secret_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT tenant_secret_kind_check CHECK (kind IN ('inbound_hmac', 'ai_model_key')),
    CONSTRAINT tenant_secret_version_check CHECK (version >= 1),
    CONSTRAINT tenant_secret_ciphertext_check CHECK (octet_length(ciphertext) BETWEEN 29 AND 16412)
);
ALTER TABLE tenant_secret ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_secret FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_secret_select ON tenant_secret FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_insert ON tenant_secret FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_update ON tenant_secret FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_delete ON tenant_secret FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_rekey_select ON tenant_secret FOR SELECT TO nava_rekey USING (true);
CREATE CONSTRAINT TRIGGER tenant_secret_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF ciphertext, version, replaced_at ON tenant_secret
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('tenant_secret', 'id');

CREATE TABLE tenant_secret_key (
    tenant_id      uuid  NOT NULL,
    secret_id      uuid  NOT NULL,
    kek_id         text  NOT NULL,
    secret_version int   NOT NULL,
    wrapped_dek    bytea NOT NULL,
    CONSTRAINT tenant_secret_key_pkey PRIMARY KEY (tenant_id, secret_id, kek_id),
    CONSTRAINT tenant_secret_key_secret_fkey FOREIGN KEY (tenant_id, secret_id, secret_version)
        REFERENCES tenant_secret (tenant_id, id, version),
    CONSTRAINT tenant_secret_key_kek_id_check CHECK (kek_id ~ '^(inbound|outbound):[a-z0-9]+:s[0-9]+:[0-9a-f]{32}$'),
    CONSTRAINT tenant_secret_key_wrapped_dek_check CHECK (octet_length(wrapped_dek) BETWEEN 48 AND 4096)
);
ALTER TABLE tenant_secret_key ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_secret_key FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_secret_key_select ON tenant_secret_key FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_key_insert ON tenant_secret_key FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_key_delete ON tenant_secret_key FOR DELETE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_secret_key_rekey_select ON tenant_secret_key FOR SELECT TO nava_rekey USING (true);
CREATE POLICY tenant_secret_key_rekey_insert ON tenant_secret_key FOR INSERT TO nava_rekey WITH CHECK (true);
CREATE POLICY tenant_secret_key_rekey_delete ON tenant_secret_key FOR DELETE TO nava_rekey USING (true);

CREATE TABLE tenant_adapter (
    tenant_id       uuid        NOT NULL,
    adapter_key     text        NOT NULL,
    id              uuid        NOT NULL DEFAULT gen_random_uuid(),
    enabled         boolean     NOT NULL,
    adapter_version int         NOT NULL,
    config          jsonb       NOT NULL DEFAULT '{}',
    version         bigint      NOT NULL DEFAULT 1,
    created_at      timestamptz NOT NULL DEFAULT now(),
    updated_at      timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT tenant_adapter_pkey PRIMARY KEY (tenant_id, adapter_key),
    CONSTRAINT tenant_adapter_id_key UNIQUE (tenant_id, id),
    CONSTRAINT tenant_adapter_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT tenant_adapter_adapter_key_check CHECK (adapter_key ~ '^[a-z][a-z0-9_]*([.][a-z][a-z0-9_]*)+$'),
    CONSTRAINT tenant_adapter_adapter_version_check CHECK (adapter_version >= 1),
    CONSTRAINT tenant_adapter_config_check CHECK (jsonb_typeof(config) = 'object' AND octet_length(config::text) <= 16384),
    CONSTRAINT tenant_adapter_version_check CHECK (version >= 1)
);
ALTER TABLE tenant_adapter ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_adapter FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_adapter_select ON tenant_adapter FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_adapter_insert ON tenant_adapter FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY tenant_adapter_update ON tenant_adapter FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE CONSTRAINT TRIGGER tenant_adapter_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF enabled, adapter_version, config, version, updated_at ON tenant_adapter
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('tenant_adapter', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type IN ('tenant_secret', 'tenant_adapter')) THEN
        RAISE EXCEPTION 'audit_log has tenant_secret or tenant_adapter rows: the older CHECK cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

DROP TABLE tenant_adapter, tenant_secret_key, tenant_secret;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection')) NOT VALID;
