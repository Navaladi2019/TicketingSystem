-- TICK-1644 (S80 P19-11; ADR-019-A3 "The pin"), 3 of 4: the version of the
-- action document that a workflow version is pinned to.
--
-- The foreign key goes through trigger_entity_definition_id, which is NOT NULL,
-- so a pin that is set always names a version of the workflow's own type in its
-- own tenant. NULL is no pin; nothing writes one before S82. The column and its
-- key are one ALTER TABLE: the new column is NULL in every row, so the key has
-- nothing to check (db/fk_validate_force_rls_test.go).
--
-- Its own transaction, apart from the audit CHECKs: see 20261228080000.
--
-- Locks, held to COMMIT; lock_timeout bounds each wait for one:
--   * Up: ACCESS EXCLUSIVE on workflow_definition_versions, for the column: its
--     reads wait too. SHARE ROW EXCLUSIVE on entity_action_versions, for the
--     key. No table is rewritten.
--   * Down: ACCESS EXCLUSIVE on workflow_definition_versions, then on
--     entity_action_versions.
--
-- Down refuses while a pin is set. It lifts FORCE ROW LEVEL SECURITY for that
-- read and restores it in the same transaction.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definition_versions
    ADD COLUMN action_version integer,
    ADD CONSTRAINT workflow_definition_versions_action_version_fkey
        FOREIGN KEY (tenant_id, trigger_entity_definition_id, action_version)
        REFERENCES entity_action_versions (tenant_id, entity_definition_id, version);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definition_versions NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_definition_versions WHERE action_version IS NOT NULL) THEN
        RAISE EXCEPTION 'workflow_definition_versions has pinned rows: dropping action_version would lose which actions they run'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE workflow_definition_versions FORCE ROW LEVEL SECURITY;

ALTER TABLE workflow_definition_versions
    DROP CONSTRAINT workflow_definition_versions_action_version_fkey,
    DROP COLUMN action_version;
