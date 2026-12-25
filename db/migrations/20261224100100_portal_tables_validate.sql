-- TICK-1534 (S70 P17-08): validates the previous migration's CHECK in a
-- transaction of its own. VALIDATE CONSTRAINT scans under SHARE UPDATE
-- EXCLUSIVE, so audit writes go on while it runs. It cannot fail: every older
-- row met the narrower list.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

-- Nothing to undo: the previous migration's Down replaces it.
SELECT 1;
