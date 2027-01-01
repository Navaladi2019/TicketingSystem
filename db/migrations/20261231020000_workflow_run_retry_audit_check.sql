-- TICK-1968 (S88 P24-21; ADR-024 D9), 1 of 2: the audit action retry, of a
-- failed workflow run (subject type workflow_run, subject_id the failed run's
-- id). The CHECK mirrors audit.Actions() (TestP510bSubjectTypesMirrorRegistry).
--
-- The CHECK is replaced as a whole, so Up and Down list every older action. If
-- another story replaces it too, the one that merges second lists both.
--
-- The validation (20261231020100) is a file of its own, so a transaction of its
-- own: this one takes ACCESS EXCLUSIVE on audit_log and its partitions, and on
-- no other table, until COMMIT, and Up reads no row, because the CHECK is NOT
-- VALID. Do not merge the two. lock_timeout bounds the wait for the lock, not
-- how long it is held. Down reads the log while it holds the lock.
--
-- Down refuses while an audit entry has the action. It lifts FORCE ROW LEVEL
-- SECURITY for that read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart', 'run', 'stop', 'retry')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE action = 'retry') THEN
        RAISE EXCEPTION 'audit_log has retry rows: the older CHECK cannot be restored, and audit rows are never rewritten'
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
    'number_space_exhausted', 'policy_ref_refused', 'read', 'restart', 'run', 'stop')) NOT VALID;
