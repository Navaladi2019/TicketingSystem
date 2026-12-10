-- TICK-1455: validates the previous migration's
-- entity_definition_versions_layout_check in its own transaction. VALIDATE
-- CONSTRAINT scans the table under SHARE UPDATE EXCLUSIVE, so reads and
-- publishes go on while it runs. The API has only ever written an object or
-- NULL.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE entity_definition_versions VALIDATE CONSTRAINT entity_definition_versions_layout_check;

-- +goose Down

SELECT 1;
