-- SCRATCH (TICK-1269, do not merge): T-A3-4's A3-11 attachments, applied only
-- to prove the T-A3-3 fixture sweep leaves no fixture write without its
-- platform entry. The real migration ships with T-A3-4 (TICK-1270).

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE CONSTRAINT TRIGGER tenants_platform_audit_commit_check_ins
    AFTER INSERT ON tenants
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'id');
CREATE CONSTRAINT TRIGGER tenants_platform_audit_commit_check_state
    AFTER UPDATE OF state ON tenants
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (OLD.state IS DISTINCT FROM NEW.state)
    EXECUTE FUNCTION platform_audit_commit_check('tenant', 'id');
CREATE CONSTRAINT TRIGGER tenant_identity_binding_platform_audit_commit_check
    AFTER INSERT ON tenant_identity_binding
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');
CREATE CONSTRAINT TRIGGER tenant_email_domain_platform_audit_commit_check
    AFTER INSERT OR DELETE ON tenant_email_domain
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');
CREATE CONSTRAINT TRIGGER tenant_admin_group_platform_audit_commit_check
    AFTER INSERT ON tenant_admin_group
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');
CREATE CONSTRAINT TRIGGER tenant_auditor_group_platform_audit_commit_check
    AFTER INSERT ON tenant_auditor_group
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER tenant_auditor_group_platform_audit_commit_check ON tenant_auditor_group;
DROP TRIGGER tenant_admin_group_platform_audit_commit_check ON tenant_admin_group;
DROP TRIGGER tenant_email_domain_platform_audit_commit_check ON tenant_email_domain;
DROP TRIGGER tenant_identity_binding_platform_audit_commit_check ON tenant_identity_binding;
DROP TRIGGER tenants_platform_audit_commit_check_state ON tenants;
DROP TRIGGER tenants_platform_audit_commit_check_ins ON tenants;
