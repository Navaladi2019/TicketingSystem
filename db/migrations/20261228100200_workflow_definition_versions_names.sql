-- TICK-1882 (ADR-024 D1): what the builder shows of a published version: its
-- layout, its name, a label per step and a label per result key. None of them
-- changes what runs, and all are empty for the versions published before. The
-- limits are workflow_drafts', validated by 20261228100500.
--
-- Versions stay unchangeable: no role gets an UPDATE. nava_app's INSERT and
-- both roles' SELECT are table-wide and cover the new columns.
--
-- Locks: ACCESS EXCLUSIVE on workflow_definition_versions for a catalogue
-- change: no rewrite, no scan. A file of its own: a publish locks
-- workflow_definitions and then this table, and a transaction that held both
-- could deadlock with it.
--
-- Down drops the columns without asking, because they change no run.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definition_versions
    ADD COLUMN layout json,
    ADD COLUMN name text,
    ADD COLUMN labels jsonb,
    ADD COLUMN result_labels jsonb,
    ADD CONSTRAINT workflow_definition_versions_layout_check
        CHECK (json_typeof(layout) = 'object' AND octet_length(layout::text) <= 262144) NOT VALID,
    ADD CONSTRAINT workflow_definition_versions_name_check CHECK (char_length(name) BETWEEN 1 AND 200) NOT VALID,
    ADD CONSTRAINT workflow_definition_versions_labels_check
        CHECK (jsonb_typeof(labels) = 'object' AND octet_length(labels::text) <= 65536) NOT VALID,
    ADD CONSTRAINT workflow_definition_versions_result_labels_check
        CHECK (jsonb_typeof(result_labels) = 'object' AND octet_length(result_labels::text) <= 65536) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Each CHECK reads one column and goes with it.
ALTER TABLE workflow_definition_versions
    DROP COLUMN result_labels,
    DROP COLUMN labels,
    DROP COLUMN name,
    DROP COLUMN layout;
