-- TICK-1425 (S54, ADR-014 L1): the form layout of a definition version, on
-- the immutable entity_definition_versions. NULL is the default rendering, so
-- every existing version reads as it did. It is jsonb outside the hashed
-- schema bytes: schema_sha256 and its CHECK do not change.
--
-- Online: ADD COLUMN with no default is a catalogue change, with no rewrite
-- and no scan. lock_timeout makes the migration fail and be re-run instead of
-- queueing record writes behind a long transaction.
--
-- RLS is per row and covers the column. nava_app may INSERT it
-- (db/grants.yaml); no role may UPDATE a version, as before.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions ADD COLUMN layout jsonb;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions DROP COLUMN layout;
