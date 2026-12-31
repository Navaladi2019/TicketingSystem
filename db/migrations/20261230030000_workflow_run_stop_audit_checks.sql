-- TICK-1958 (S89 P24-05; ADR-024 D11), 1 of 2: the audit values of the stop of
-- a workflow run: subject type workflow_run (subject_id is the run's id) with
-- action stop. The CHECKs mirror internal/audit/subjects and audit.Actions()
-- (TestP510bSubjectTypesMirrorRegistry).
--
-- Each CHECK is replaced as a whole. 20261230010000 (S80) replaced them before
-- this file, so Up and Down also list its entity_actions, action_run and run.
--
-- The validation (20261230030100) is a file of its own, so a transaction of its
-- own: this one takes ACCESS EXCLUSIVE on audit_log and its partitions, and on
-- no other table, until COMMIT, and Up reads no row, because the CHECKs are NOT
-- VALID. Do not merge the two. lock_timeout bounds the wait for the lock, not
-- how long it is held. Down reads the log while it holds the lock.
--
-- Down refuses while an audit entry has one of the two values. It lifts FORCE
-- ROW LEVEL SECURITY for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter', 'entity_actions', 'action_run', 'workflow_run')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart', 'run', 'stop')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type = 'workflow_run' OR action = 'stop') THEN
        RAISE EXCEPTION 'audit_log has workflow_run or stop rows: the older CHECKs cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart', 'run')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter', 'entity_actions', 'action_run')) NOT VALID;
