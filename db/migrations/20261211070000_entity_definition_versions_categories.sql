-- TICK-1461 (S59, ADR-015 D1): the categories member of a definition version,
-- on the immutable entity_definition_versions, and the SHA-256 of its bytes.
-- NULL in both = a type with no categories, so every existing version reads
-- as it did.
--
-- categories is json, not jsonb, and checksummed as schema is
-- (20261031150000): the bytes the publisher validated are the bytes read
-- back. The size limit counts those bytes, not characters. It must be a JSON
-- object, as layout must (TICK-1455): a stray JSON null or array would fail
-- every later publish of its type, and no role may UPDATE a version.
--
-- Online: ADD COLUMN with no default is a catalogue change, with no rewrite.
-- The checks are added NOT VALID, so nothing is scanned under ACCESS
-- EXCLUSIVE; 20261211070100 validates them. lock_timeout makes the migration
-- fail and be re-run instead of queueing every definition read behind a long
-- transaction.
--
-- records.dormant_data (D5) is 20261211070200, its own file and so its own
-- transaction: a PATCH reads the record and then its stored definition
-- version, other requests the other way round, so one transaction holding
-- ACCESS EXCLUSIVE on one table while it waits for the other could deadlock
-- with a user's request.
--
-- RLS is per row and covers the columns. nava_app may INSERT them
-- (db/grants.yaml); no role may UPDATE a version, as before.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions
    ADD COLUMN categories json,
    ADD COLUMN categories_sha256 bytea,
    ADD CONSTRAINT entity_definition_versions_categories_object_check
        CHECK (json_typeof(categories) = 'object') NOT VALID,
    ADD CONSTRAINT entity_definition_versions_categories_pair_check
        CHECK ((categories IS NULL) = (categories_sha256 IS NULL)) NOT VALID,
    ADD CONSTRAINT entity_definition_versions_categories_sha256_check
        CHECK (categories_sha256 = sha256(convert_to(categories::text, 'UTF8'))) NOT VALID,
    ADD CONSTRAINT entity_definition_versions_categories_size_check
        CHECK (octet_length(convert_to(categories::text, 'UTF8')) <= 65536) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Deletes every version's categories for good. Dropping the columns drops
-- their checks and grants with them.
ALTER TABLE entity_definition_versions
    DROP COLUMN categories,
    DROP COLUMN categories_sha256;
