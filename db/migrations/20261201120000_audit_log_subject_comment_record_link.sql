-- TICK-902 (S12 P3-50, D-3-24; ADR-004 R2, I8): registers the audit subject
-- types comment and record_link (internal/audit/subjects). A comment or work
-- note and a link between two records are each one audit entry: domain
-- record, action create, source user, subject_id the comment's or the link's
-- id, entity_definition_id that of the (source) record.
--
-- audit_log_subject_type_check mirrors the registry exactly
-- (TestP510bSubjectTypesMirrorRegistry), so it is replaced by the same list
-- plus the two types. The new check is weaker than the old one, so every row
-- satisfies it; it is added NOT VALID here (catalogue only) and validated by
-- the next migration under SHARE UPDATE EXCLUSIVE, which blocks neither reads
-- nor audit writes.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'comment', 'record_link', 'audit_export', 'audit_chain',
    'erasure_request')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE audit_log DROP CONSTRAINT audit_log_subject_type_check;
ALTER TABLE audit_log ADD CONSTRAINT audit_log_subject_type_check CHECK (subject_type IN (
    'record', 'cascade_key', 'entity_definition', 'acl_policy', 'workflow_definition', 'number_format',
    'tenant_setting', 'tenant_limits', 'audit_export', 'audit_chain', 'erasure_request')) NOT VALID;
