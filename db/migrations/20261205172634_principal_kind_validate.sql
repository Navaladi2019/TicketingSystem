-- TICK-821: validates 20261205064000's principals_kind_check in its own
-- transaction. VALIDATE CONSTRAINT scans the table under SHARE UPDATE
-- EXCLUSIVE, so reads and sync writes go on while it runs. Every existing row
-- holds the default 'user', so it cannot fail.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals VALIDATE CONSTRAINT principals_kind_check;

-- +goose Down

-- Nothing to undo: 20261205064000's Down drops the constraint.
SELECT 1;
