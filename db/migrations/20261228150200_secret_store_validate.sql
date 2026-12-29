-- TICK-1664, TICK-1937 (S85 P23-02, P23-13), 3 of 3: validates the CHECK of
-- 20261228150000 in a transaction of its own. The scan holds SHARE UPDATE EXCLUSIVE, so audit
-- writes go on. It cannot fail: every older row met the narrower list.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

-- Nothing to undo: the Down of 20261228150000 replaces the CHECK.
SELECT 1;
