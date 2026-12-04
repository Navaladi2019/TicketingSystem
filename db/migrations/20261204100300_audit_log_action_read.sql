-- TICK-815 (S23 P8-10, ADR-007-A1 D1-A1.7): registers the audit action read.
-- GET /api/v1/embedding-clients/{client_id} is audited: a 200 writes one
-- config / read entry under the embedding_client subject, version_before and
-- version_after the row version read, content_sha256 that version's hash. The
-- existing audit_log_config_content_check already admits it.
--
-- audit_log_action_check mirrors audit.Actions() exactly
-- (TestP510bSubjectTypesMirrorRegistry), so it is replaced by the same list
-- plus 'read'. The new check is weaker than the old one, so every existing
-- row satisfies it; it is added NOT VALID (catalogue only) and validated by
-- the next migration under SHARE UPDATE EXCLUSIVE, as 20261120160100 did.
--
-- Down refuses while any read row exists: the old CHECK would not hold for
-- it, and audit rows are never rewritten. As in 20261120160100, Down lifts
-- FORCE ROW LEVEL SECURITY for the guard and restores it in the same
-- transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused', 'read')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM audit_log WHERE action = 'read') THEN
        RAISE EXCEPTION 'audit_log has read rows: the 16-action CHECK cannot be restored, and audit rows are never rewritten'
            USING ERRCODE = 'object_in_use';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE audit_log FORCE ROW LEVEL SECURITY;

ALTER TABLE audit_log DROP CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_action_check CHECK (action IN (
    'create', 'update', 'publish', 'enable', 'disable', 'delete', 'promote', 'rollback',
    'state_change', 'export', 'erase', 'reseed', 'cascade_cycle', 'cascade_too_deep',
    'number_space_exhausted', 'policy_ref_refused')) NOT VALID;
