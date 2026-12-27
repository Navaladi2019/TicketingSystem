-- TICK-1664 (S85 P23-02): validates the previous migration's CHECK in a
-- transaction of its own. The scan holds SHARE UPDATE EXCLUSIVE, so audit
-- writes go on. It cannot fail: every older row met the narrower list.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

-- Nothing to undo: the previous migration's Down replaces the CHECK.
SELECT 1;
