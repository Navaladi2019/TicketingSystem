-- TICK-1461: validates 20261211070000's four checks in its own transaction.
-- VALIDATE CONSTRAINT scans the table under SHARE UPDATE EXCLUSIVE, so reads
-- and publishes go on while it runs. Every row it finds holds NULL in both
-- columns, or was checked when it was inserted.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions
    VALIDATE CONSTRAINT entity_definition_versions_categories_object_check,
    VALIDATE CONSTRAINT entity_definition_versions_categories_pair_check,
    VALIDATE CONSTRAINT entity_definition_versions_categories_sha256_check,
    VALIDATE CONSTRAINT entity_definition_versions_categories_size_check;

-- +goose Down

SELECT 1;
