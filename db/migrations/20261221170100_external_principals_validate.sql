-- TICK-1512 (S69 P17-03): validates the previous migration's three CHECKs in
-- a transaction of its own. VALIDATE CONSTRAINT scans under SHARE UPDATE
-- EXCLUSIVE, so reads, group sync and audit writes go on while it runs. It
-- cannot fail: every older row met the narrower lists and the NOT NULL.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals VALIDATE CONSTRAINT principals_kind_check;
ALTER TABLE principals VALIDATE CONSTRAINT principals_external_keycloak_check;
ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

-- Nothing to undo: the previous migration's Down drops or replaces all three.
SELECT 1;
