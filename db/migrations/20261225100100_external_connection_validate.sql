-- TICK-1639 (S71 P17-14a): validates the previous migration's CHECK and foreign
-- key in a transaction of its own. VALIDATE CONSTRAINT scans under SHARE UPDATE
-- EXCLUSIVE (and ROW SHARE on external_connection), so writes go on while it
-- runs. Neither can fail: every older audit row met the narrower list, and no
-- identity has a connection yet.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;
ALTER TABLE external_identity VALIDATE CONSTRAINT external_identity_connection_fkey;

-- +goose Down

-- Nothing to undo: the previous migration's Down replaces or drops both.
SELECT 1;
