-- TICK-1644 (S80 P19-11; ADR-019-A3 "The table", "The pin"; ADR-019 D12 and
-- annex section 3): the published versions of an entity type's action
-- document, the version a workflow version is pinned to, and the audit values
-- of both. Every grant is in db/grants.yaml.
--
--   * entity_action_versions: one row per published version, never changed. No
--     role has UPDATE or DELETE, and no policy admits either. doc is json, not
--     jsonb, so the stored text is the published bytes: doc_sha256 and the
--     262,144-byte limit are both taken from it (as
--     workflow_definition_versions.body). published_by is NULL only for a
--     version that onboarding or the operator command wrote. The primary key
--     is the only index: every read names the type.
--   * workflow_definition_versions.action_version: the pin. The foreign key
--     goes through trigger_entity_definition_id, which is NOT NULL, so a pin
--     that is set always names a version of the workflow's own type in its own
--     tenant. NULL is no pin; nothing writes one before S82. The column and
--     its key are one ALTER TABLE: the new column is NULL in every row, so the
--     key has nothing to check (db/fk_validate_force_rls_test.go).
--   * Audit (db/audited-tables.yaml): a version needs an audit_log entry of
--     subject type entity_actions, for the same entity type, at COMMIT.
--     action_run with action run is one run of an action on a record; nothing
--     writes it yet. The CHECKs mirror internal/audit/subjects and
--     audit.Actions().
--
-- audit_log_subject_type_check is replaced as a whole. If another story's
-- migration replaces it too (S85 adds tenant_secret and tenant_adapter), the one
-- merged second lists the values of both, in Up and in Down.
-- TestP510bSubjectTypesMirrorRegistry fails otherwise.
--
-- Locks, all held to COMMIT; lock_timeout bounds each wait for one, not how
-- long it is held:
--   * ACCESS EXCLUSIVE on audit_log (and its partitions), taken first, because
--     a record write reaches audit_log before the workflow tables. Audited
--     writes and reads of the log wait until COMMIT.
--   * SHARE ROW EXCLUSIVE on entity_definitions and principals, for the new
--     table's foreign keys: their writes wait, reads go on.
--   * ACCESS EXCLUSIVE on workflow_definition_versions, for the new column:
--     its reads wait too. No table is rewritten.
-- The audit CHECKs are NOT VALID here and validated by the next migration.
--
-- Down refuses while a pin, a document version or an audit entry of a new kind
-- exists. It lifts FORCE ROW LEVEL SECURITY for those reads and restores it in
-- the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'entity_actions', 'action_run')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart', 'run')) NOT VALID;

CREATE TABLE entity_action_versions (
    tenant_id            uuid        NOT NULL,
    entity_definition_id uuid        NOT NULL,
    version              integer     NOT NULL,
    doc                  json        NOT NULL,
    doc_sha256           bytea       NOT NULL,
    published_by         uuid,
    published_at         timestamptz NOT NULL DEFAULT now(),
    CONSTRAINT entity_action_versions_pkey PRIMARY KEY (tenant_id, entity_definition_id, version),
    CONSTRAINT entity_action_versions_entity_definition_fkey FOREIGN KEY (tenant_id, entity_definition_id)
        REFERENCES entity_definitions (tenant_id, id),
    CONSTRAINT entity_action_versions_published_by_fkey FOREIGN KEY (tenant_id, published_by)
        REFERENCES principals (tenant_id, id),
    CONSTRAINT entity_action_versions_version_check CHECK (version >= 1),
    CONSTRAINT entity_action_versions_doc_check CHECK (json_typeof(doc) = 'object'),
    CONSTRAINT entity_action_versions_doc_sha256_check
        CHECK (doc_sha256 = sha256(convert_to(doc::text, 'UTF8'))),
    CONSTRAINT entity_action_versions_doc_size_check
        CHECK (octet_length(convert_to(doc::text, 'UTF8')) <= 262144)
);
ALTER TABLE entity_action_versions ENABLE ROW LEVEL SECURITY;
ALTER TABLE entity_action_versions FORCE ROW LEVEL SECURITY;

-- No UPDATE or DELETE policy: there is nothing to allow.
CREATE POLICY entity_action_versions_select ON entity_action_versions FOR SELECT TO nava_app, nava_worker
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
CREATE POLICY entity_action_versions_insert ON entity_action_versions FOR INSERT TO nava_app
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

CREATE CONSTRAINT TRIGGER entity_action_versions_audit_commit_check
    AFTER INSERT OR DELETE ON entity_action_versions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('entity_actions', 'entity_definition_id');

ALTER TABLE workflow_definition_versions
    ADD COLUMN action_version integer,
    ADD CONSTRAINT workflow_definition_versions_action_version_fkey
        FOREIGN KEY (tenant_id, trigger_entity_definition_id, action_version)
        REFERENCES entity_action_versions (tenant_id, entity_definition_id, version);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workflow_definition_versions NO FORCE ROW LEVEL SECURITY;
ALTER TABLE entity_action_versions NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_definition_versions WHERE action_version IS NOT NULL) THEN
        RAISE EXCEPTION 'workflow_definition_versions has pinned rows: dropping action_version would lose which actions they run'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
    IF EXISTS (SELECT 1 FROM entity_action_versions) THEN
        RAISE EXCEPTION 'entity_action_versions has rows: published action documents are never deleted'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type IN ('entity_actions', 'action_run') OR action = 'run') THEN
        RAISE EXCEPTION 'audit_log has entity_actions, action_run or run rows: the older CHECKs cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE workflow_definition_versions FORCE ROW LEVEL SECURITY;
ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

ALTER TABLE workflow_definition_versions
    DROP CONSTRAINT workflow_definition_versions_action_version_fkey,
    DROP COLUMN action_version;
DROP TABLE entity_action_versions;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection')) NOT VALID;
