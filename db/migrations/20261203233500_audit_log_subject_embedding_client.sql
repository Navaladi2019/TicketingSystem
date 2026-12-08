-- TICK-810 (S23 P8-05; ADR-007 D2, D13; ADR-004 R2, I8): registers the audit
-- subject type embedding_client (internal/audit/subjects). A tenant admin's
-- enable, origin, share or state change of one host app for their tenant
-- (PUT /api/v1/embedding-clients/{client_id}, TICK-815) is one config entry:
-- subject_id embedding_client.id, version_before and version_after the row's
-- version.
--
-- audit_log_subject_type_check mirrors the registry exactly
-- (TestP510bSubjectTypesMirrorRegistry), so it is replaced by the same list
-- plus the new type. The new check is weaker than the old one, so every row
-- satisfies it; it is added NOT VALID here (catalogue only) and validated by
-- the next migration under SHARE UPDATE EXCLUSIVE, which blocks neither reads
-- nor audit writes.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'embedding_client', 'audit_export',
    'audit_chain', 'erasure_request')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'audit_export', 'audit_chain',
    'erasure_request')) NOT VALID;
