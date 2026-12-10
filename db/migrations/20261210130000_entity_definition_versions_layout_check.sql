-- TICK-1455: entity_definition_versions.layout must be a JSON object, as
-- fixed_columns and states must (TICK-378). The store decodes it into
-- metadata.Layout when a publish keeps it, so one stray row would fail every
-- later publish of its type, and no role may UPDATE a version. NULL, the
-- default rendering, stays legal: a CHECK that evaluates to NULL passes.
--
-- Top-level type only; the publish checks the rest (ADR-014 L2). Added NOT
-- VALID, a catalogue change with no scan; the next migration validates it.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions
    ADD CONSTRAINT entity_definition_versions_layout_check
        CHECK (jsonb_typeof(layout) = 'object') NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions DROP CONSTRAINT entity_definition_versions_layout_check;
