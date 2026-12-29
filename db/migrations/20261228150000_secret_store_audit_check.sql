-- TICK-1664, TICK-1937 (S85 P23-02, P23-13; ADR-023 D1, D8), 1 of 3: the audit
-- subject types tenant_secret and tenant_adapter. The CHECK mirrors
-- internal/audit/subjects.
--
-- Three files, so three transactions: this one, the tables (20261228150100),
-- the validation of this CHECK (20261228150200). Do not merge the first two. A
-- change to a customer's settings or state writes tenants first and audit_log
-- last. One transaction that locks audit_log and then tenants deadlocks with
-- it (TestTICK1937MigrateBesideASettingsChange).
--
-- audit_log_subject_type_check is replaced as a whole. If another story's
-- migration replaces it too (S80 adds entity_actions and action_run), the one
-- merged second lists the values of both, in Up and in Down.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait for one. Up and Down
-- take ACCESS EXCLUSIVE on audit_log and its partitions, and on no other
-- table. Up reads no row, because the CHECK is NOT VALID. Down reads the log
-- for the two types while it holds the lock.
--
-- Down refuses while an audit entry of a new subject type exists, which is as
-- long as any secret or adapter row was ever written. It lifts FORCE ROW LEVEL
-- SECURITY for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection',
    'tenant_secret', 'tenant_adapter')) NOT VALID;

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

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request', 'access_change_request', 'date_sweep', 'external_access_settings',
    'external_customer', 'external_user', 'external_invitation', 'external_connection')) NOT VALID;
