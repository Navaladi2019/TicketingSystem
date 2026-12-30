-- TICK-1644 (S80 P19-11; ADR-019 D12 and annex section 3), 1 of 4: the audit
-- values of action documents. entity_actions is the publish of a version of a
-- type's action document. action_run with action run is one run of an action
-- on a record; nothing writes it yet. The CHECKs mirror
-- internal/audit/subjects and audit.Actions().
--
-- Four files, so four transactions: this one, the table (20261230010100), the
-- workflow pin (20261230010200), the validation of these CHECKs
-- (20261230010300). Do not merge them. Requests take these tables in different
-- orders: a record create reads workflow_definition_versions first and writes
-- audit_log last, a record update does the opposite, and publishing a type
-- writes entity_definitions before audit_log. One transaction that locks
-- audit_log and one of the others deadlocks with one of them, whatever its
-- order (TestTICK1644MigrateBesideACreate).
--
-- audit_log_subject_type_check is replaced as a whole. S85's migration replaced
-- it before this one, so Up and Down also list its tenant_secret and
-- tenant_adapter.
-- TestP510bSubjectTypesMirrorRegistry fails otherwise.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait for one, not how long it
-- is held. Up and Down take ACCESS EXCLUSIVE on audit_log and its partitions,
-- and on no other table: audited writes and reads of the log wait. Up reads no
-- row, because the CHECKs are NOT VALID. Down reads the log for the new values
-- while it holds the lock.
--
-- Down refuses while an audit entry of a new kind exists. It lifts FORCE ROW
-- LEVEL SECURITY for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter', 'entity_actions', 'action_run')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart', 'run')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE subject_type IN ('entity_actions', 'action_run') OR action = 'run') THEN
        RAISE EXCEPTION 'audit_log has entity_actions, action_run or run rows: the older CHECKs cannot be restored, and audit rows are never rewritten'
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
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart')) NOT VALID;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter')) NOT VALID;
