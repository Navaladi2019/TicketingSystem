-- P19-02 (TICK-1575): validates the previous migration's three CHECKs, each
-- in this one transaction. VALIDATE CONSTRAINT scans under SHARE UPDATE
-- EXCLUSIVE, so reads, publishes and audit writes go on while it runs.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_definition_versions VALIDATE CONSTRAINT workflow_definition_versions_trigger_on_check;
ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_action_check;
ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

SELECT 1;
