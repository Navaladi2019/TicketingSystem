-- TICK-1882 (ADR-024 D14; moved here from S81's P19-18): a workflow step
-- stores the way out it took under its write key, so a repeat of the step
-- leaves by the same edge.
--
--   way_out    next, on_rejected or on_no_match. Empty for a write that is not
--              a workflow step, and for every existing row. A create never has
--              one; an update that a step saved may.
--   no_write   a new action: the step finished and changed nothing. It must
--              have a way_out, and only it may lack an audit entry. Its
--              record_id, version and schema_version are the record's then.
--
-- The unique index stays as it is: one key, one row, written or not. The
-- INSERT of nava_app and nava_worker is table-wide and covers way_out; neither
-- may update a row. 20261228100500 validates the three CHECKs.
--
-- Locks: ACCESS EXCLUSIVE on record_write_keys for catalogue changes: no
-- rewrite, no scan. The action CHECK is replaced in one statement, so there is
-- no moment without one.
--
-- Down refuses while a no_write row exists: the older schema cannot hold it,
-- and without it the step would run again. It drops way_out without asking.
-- It scans the table under ACCESS EXCLUSIVE, for NOT NULL and the older CHECK:
-- every record write waits meanwhile.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE record_write_keys
    ADD COLUMN way_out text,
    ALTER COLUMN audit_entry_id DROP NOT NULL,
    DROP CONSTRAINT record_write_keys_action_check,
    ADD CONSTRAINT record_write_keys_action_check CHECK (action IN ('create', 'update', 'no_write')) NOT VALID,
    ADD CONSTRAINT record_write_keys_way_out_check CHECK (
        CASE WHEN way_out IS NULL THEN action <> 'no_write'
             ELSE action <> 'create' AND way_out IN ('next', 'on_rejected', 'on_no_match') END) NOT VALID,
    ADD CONSTRAINT record_write_keys_audit_entry_check CHECK (audit_entry_id IS NOT NULL OR action = 'no_write') NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE record_write_keys NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM record_write_keys WHERE action = 'no_write') THEN
        RAISE EXCEPTION 'record_write_keys has no_write rows: the older schema cannot hold them, and without them a finished step would run again'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE record_write_keys FORCE ROW LEVEL SECURITY;

ALTER TABLE record_write_keys
    DROP CONSTRAINT record_write_keys_audit_entry_check,
    DROP CONSTRAINT record_write_keys_way_out_check,
    DROP CONSTRAINT record_write_keys_action_check,
    ADD CONSTRAINT record_write_keys_action_check CHECK (action IN ('create', 'update')),
    ALTER COLUMN audit_entry_id SET NOT NULL,
    DROP COLUMN way_out;
