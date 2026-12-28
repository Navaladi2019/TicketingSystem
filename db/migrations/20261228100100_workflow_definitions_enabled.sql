-- TICK-1882 (ADR-024 D5; PLAN-024 D-24-13): a workflow can be switched off.
-- enabled is what new starts will read; switched_off_at, empty while the
-- workflow is on, tells whether it was switched off earlier the same day.
-- Every existing workflow is on. The CHECK is validated by 20261228100500.
--
-- nava_app may update both columns (db/grants.yaml), and the switch needs an
-- audit entry, as every change of this table: the commit-check trigger's
-- column list gains them (db/audited-tables.yaml). A trigger's list cannot be
-- altered, so it is dropped and made again in this transaction, under a lock
-- that lets no write in between.
--
-- Locks: ACCESS EXCLUSIVE on workflow_definitions for catalogue changes: a
-- constant default rewrites nothing, and nothing is scanned.
--
-- Down refuses while a workflow is switched off, because the older schema
-- would start it again.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definitions
    ADD COLUMN enabled boolean NOT NULL DEFAULT true,
    ADD COLUMN switched_off_at timestamptz,
    ADD CONSTRAINT workflow_definitions_enabled_check CHECK (enabled = (switched_off_at IS NULL)) NOT VALID;

DROP TRIGGER workflow_definitions_audit_commit_check ON workflow_definitions;
CREATE CONSTRAINT TRIGGER workflow_definitions_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF current_version, updated_at, enabled, switched_off_at ON workflow_definitions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('workflow_definition', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definitions NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_definitions WHERE NOT enabled) THEN
        RAISE EXCEPTION 'workflow_definitions has workflows that are switched off: the older schema would start them again'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Switch them on first, or fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE workflow_definitions FORCE ROW LEVEL SECURITY;

DROP TRIGGER workflow_definitions_audit_commit_check ON workflow_definitions;
CREATE CONSTRAINT TRIGGER workflow_definitions_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF current_version, updated_at ON workflow_definitions
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('workflow_definition', 'id');

ALTER TABLE workflow_definitions
    DROP CONSTRAINT workflow_definitions_enabled_check,
    DROP COLUMN switched_off_at,
    DROP COLUMN enabled;
