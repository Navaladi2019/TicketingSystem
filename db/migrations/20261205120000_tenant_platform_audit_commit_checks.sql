-- TICK-1270 (S33 T-A3-4; ADR-004-A3 A3-11): attach the platform commit check
-- to the tenant lifecycle tables. From here a COMMIT that inserts a tenants
-- row, changes tenants.state, inserts a tenant_identity_binding row, inserts
-- or deletes a tenant_email_domain row, or inserts a tenant_admin_group or
-- tenant_auditor_group row fails with 23514 (platform_audit_commit_check)
-- unless the same transaction wrote a platform_audit_log entry for subject
-- tenant, key = the tenant id. internal/onboard writes those entries in the
-- same transaction, so it ships with this migration (A3-15).
--
-- Not checked, by design (db/audited-tables.yaml mirror_exempt): nava_app's
-- UPDATE of tenants.time_zone (audited as tenant_setting in the tenant's own
-- log), and nava_groupsync's DELETE of the two group pointer rows (Keycloak
-- is the source). tenants gets two triggers: INSERT, and UPDATE OF state
-- WHEN the state really changes, so SET state = state commits with no entry.
-- CREATE CONSTRAINT TRIGGER takes SHARE ROW EXCLUSIVE for a catalogue change
-- only; lock_timeout bounds the wait behind a long writer.
--
-- This migration changes the manifest's `attached` flags; that is a
-- security-review change.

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
