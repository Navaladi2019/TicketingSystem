-- TICK-1512 (S69 P17-03; ADR-017 D1, D14): the principal kind 'external' (an
-- outside user) and each tenant's outside-access settings.
--
--   * principals: keycloak_user_id is nullable, principals_kind_check also
--     admits 'external', and principals_external_keycloak_check ties the two:
--     an outside user has no Keycloak id, every other principal has one. kind
--     stays NOT NULL DEFAULT 'user'. principals_keycloak_user_key treats NULLs
--     as distinct, so a tenant holds any number of outside users.
--   * No policy lets a role insert an external row: principals_insert, the
--     only INSERT policy, refuses the kind (20261210205000). Story S70 adds
--     the role and the policy that do.
--   * external_access_settings: at most one row per tenant; no row means
--     everything is off. doc is checked in Go; the CHECK here only keeps it an
--     object. RLS is enabled and forced, one policy per command, TO nava_app
--     only, and no DELETE policy or grant: access is switched off in doc.
--   * Audit (db/audited-tables.yaml): every write needs a config entry under
--     the new subject type external_access_settings (subject_id the tenant id)
--     in its transaction. audit_log_subject_type_check mirrors
--     internal/audit/subjects.
--
-- Locks: catalogue changes only, under short ACCESS EXCLUSIVE locks on
-- principals and audit_log, and a SHARE ROW EXCLUSIVE lock on tenants for the
-- new foreign key (it blocks writes to tenants, not reads), all bounded by
-- lock_timeout; no scan, no rewrite, no index. The three CHECKs are NOT VALID
-- here and validated by the next migration under SHARE UPDATE EXCLUSIVE; new
-- and updated rows are checked from this one on.
--
-- Down refuses while an outside user, or an audit entry about the settings,
-- exists: the older schema cannot hold the first, and audit rows are never
-- rewritten. It lifts FORCE ROW LEVEL SECURITY for those two reads and
-- restores it in the same transaction. Its SET NOT NULL scans principals under
-- ACCESS EXCLUSIVE.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals
    ALTER COLUMN keycloak_user_id DROP NOT NULL,
    DROP CONSTRAINT principals_kind_check,
    ADD CONSTRAINT principals_kind_check CHECK (kind IN ('user', 'integration', 'external')) NOT VALID,
    ADD CONSTRAINT principals_external_keycloak_check CHECK ((kind = 'external') = (keycloak_user_id IS NULL)) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings')) NOT VALID;

CREATE TABLE external_access_settings (
    tenant_id uuid   NOT NULL,
    version   bigint NOT NULL DEFAULT 1,
    doc       jsonb  NOT NULL,
    CONSTRAINT external_access_settings_pkey PRIMARY KEY (tenant_id),
    CONSTRAINT external_access_settings_tenant_fkey FOREIGN KEY (tenant_id) REFERENCES tenants (id),
    CONSTRAINT external_access_settings_version_check CHECK (version >= 1),
    CONSTRAINT external_access_settings_doc_check CHECK (jsonb_typeof(doc) = 'object')
);
ALTER TABLE external_access_settings ENABLE ROW LEVEL SECURITY;
ALTER TABLE external_access_settings FORCE ROW LEVEL SECURITY;

CREATE POLICY external_access_settings_select ON external_access_settings FOR SELECT TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_access_settings_insert ON external_access_settings FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY external_access_settings_update ON external_access_settings FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER external_access_settings_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF version, doc ON external_access_settings
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('external_access_settings', 'tenant_id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals NO FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM principals WHERE kind = 'external') THEN
        RAISE EXCEPTION 'principals has external rows: the older schema requires a Keycloak id on every principal'
            USING ERRCODE = 'object_in_use',
                  HINT = 'There is no rollback after the first outside user (ADR-017). Switch outside access off in external_access_settings and fix forward.';
    END IF;
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type = 'external_access_settings') THEN
        RAISE EXCEPTION 'audit_log has external_access_settings rows: the older CHECK cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;
ALTER TABLE principals FORCE ROW LEVEL SECURITY;

DROP TABLE external_access_settings;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep')) NOT VALID;

ALTER TABLE principals
    DROP CONSTRAINT principals_external_keycloak_check,
    DROP CONSTRAINT principals_kind_check,
    ADD CONSTRAINT principals_kind_check CHECK (kind IN ('user', 'integration')) NOT VALID,
    ALTER COLUMN keycloak_user_id SET NOT NULL;
