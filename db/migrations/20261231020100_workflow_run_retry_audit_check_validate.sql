-- TICK-1968 (S88 P24-21), 2 of 2: validates the CHECK on audit_log that
-- 20261231020000 added, in a transaction of its own. VALIDATE CONSTRAINT reads
-- the whole log under SHARE UPDATE EXCLUSIVE, so audited writes and reads go
-- on. It cannot fail: every older row met the narrower list.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_action_check;

-- +goose Down

-- Nothing to undo, and no lock: the Down of 20261231020000 replaces it.
SELECT 1;
