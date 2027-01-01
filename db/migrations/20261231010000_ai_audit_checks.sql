-- TICK-1348 (S37 P13-10; ADR-012 D7, D10): the audit subject types of the AI
-- configuration tables: tenant_ai_settings, ai_model_config, agent_version. The
-- CHECK mirrors internal/audit/subjects (TestP510bSubjectTypesMirrorRegistry).
--
-- The CHECK is replaced as a whole. If another story's migration replaces it
-- too, the one merged second lists the values of both, in Up and in Down.
--
-- A file of its own, so a transaction of its own: it takes ACCESS EXCLUSIVE on
-- audit_log and its partitions, and on no other table, until COMMIT. Up reads
-- no row, because the CHECK is NOT VALID; 20261231010600 validates it.
--
-- Down refuses while an audit entry has one of the types. It lifts FORCE ROW
-- LEVEL SECURITY for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter', 'entity_actions', 'action_run', 'workflow_run',
    'tenant_ai_settings', 'ai_model_config', 'agent_version')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type IN ('tenant_ai_settings', 'ai_model_config', 'agent_version')) THEN
        RAISE EXCEPTION 'audit_log has entries of the AI configuration: the older CHECK cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter', 'entity_actions', 'action_run', 'workflow_run')) NOT VALID;
