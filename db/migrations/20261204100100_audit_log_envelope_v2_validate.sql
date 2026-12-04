-- TICK-817: validates the previous migration's audit_log_envelope_v2_check in
-- its own transaction. VALIDATE CONSTRAINT scans under SHARE UPDATE
-- EXCLUSIVE, so reads and audit writes go on while it runs.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_envelope_v2_check;

-- +goose Down

SELECT 1;
