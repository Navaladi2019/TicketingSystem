-- TICK-1882: validates the CHECKs that 20261229124100 to 20261229124400 added
-- NOT VALID, in a transaction of its own. Each scan runs under SHARE UPDATE
-- EXCLUSIVE, so reads and writes of all four tables go on, and it conflicts
-- with no lock a save or a publish takes. A CHECK's scan ignores row-level
-- security, so it reads every tenant's rows. None can fail: in every older row
-- the new columns are empty, or hold their default.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definitions VALIDATE CONSTRAINT workflow_definitions_enabled_check;
ALTER TABLE workflow_definition_versions
    VALIDATE CONSTRAINT workflow_definition_versions_layout_check,
    VALIDATE CONSTRAINT workflow_definition_versions_name_check,
    VALIDATE CONSTRAINT workflow_definition_versions_labels_check,
    VALIDATE CONSTRAINT workflow_definition_versions_result_labels_check;
ALTER TABLE workflow_ref VALIDATE CONSTRAINT workflow_ref_retry_check;
ALTER TABLE record_write_keys
    VALIDATE CONSTRAINT record_write_keys_action_check,
    VALIDATE CONSTRAINT record_write_keys_way_out_check,
    VALIDATE CONSTRAINT record_write_keys_audit_entry_check;

-- +goose Down

-- Nothing to undo: the Downs of the four migrations drop every one.
SELECT 1;
