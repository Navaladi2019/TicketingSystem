-- TICK-1348 (S37 P13-10): validates 20261231010000's CHECK in a transaction of
-- its own. The scan holds SHARE UPDATE EXCLUSIVE on audit_log, so audited writes
-- go on. It cannot fail: every older row met the narrower list.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

-- Nothing to undo: the Down of 20261231010000 replaces the CHECK.
SELECT 1;
