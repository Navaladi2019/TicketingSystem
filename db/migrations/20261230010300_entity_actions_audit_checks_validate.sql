-- TICK-1644 (S80 P19-11), 4 of 4: validates the two CHECKs on audit_log that
-- 20261230010000 added, in a transaction of its own. VALIDATE CONSTRAINT reads
-- the whole log under SHARE UPDATE EXCLUSIVE, so audited writes and reads go
-- on. It cannot fail: every older row met the narrower lists.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_action_check;

-- +goose Down

-- Nothing to undo, and no lock: the Down of 20261230010000 replaces both.
SELECT 1;
