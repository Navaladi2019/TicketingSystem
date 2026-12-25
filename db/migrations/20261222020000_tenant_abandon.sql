-- TICK-1522 (S75 P18-01; ADR-018 D1, D9): the database side of cancelling a
-- customer setup that failed halfway. The grants are in db/grants.yaml.
--
--   * tenants_state_check also admits 'abandoned', the final state of a
--     cancelled setup. The row is kept so an old request cannot revive it.
--   * tenants_state_transition (TICK-1489) also allows provisioning ->
--     abandoned, adding 1 to state_version like its other moves. Nothing
--     leaves abandoned. The trigger itself is unchanged; only its function's
--     text is replaced, and the catalogue gate pins that text
--     (internal/db/catalog/tenantstate.go): row-level security does not back
--     it up. Permissive UPDATE policies combine with OR across USING and
--     CHECK, so tenants_suspend's USING (active) with tenants_abandon's CHECK
--     (abandoned) would let nava_onboard cancel a live tenant.
--   * tenants_abandon: nava_onboard, own tenant, provisioning -> abandoned.
--   * email_domain_release: a tenant's domains are freed once it is
--     abandoned (was: while provisioning), so a setup that is merely slow
--     never loses its domains.
--   * binding_release, binding_onboard_select: nava_onboard deletes its own
--     abandoned tenant's binding; the DELETE's WHERE reads tenant_id, so
--     nava_onboard reads that column of its own tenant's binding, nothing
--     else (db/grants.yaml).
--   * tenant_identity_binding_platform_audit_commit_check also fires on
--     DELETE (amends ADR-004-A3 A3-11). platform_audit_commit_check is
--     unchanged: any entry for that tenant in the same transaction satisfies
--     it, as it already does for tenant_email_domain's deletes.
--
-- Locks: ACCESS EXCLUSIVE on tenants, tenant_email_domain and
-- tenant_identity_binding for catalogue changes and one scan of tenants by
-- the new CHECK; lock_timeout bounds the wait (docs/data/tenant-states.md).
--
-- Roll forward only: an abandoned tenant has no state to go back to.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants
    DROP CONSTRAINT tenants_state_check,
    ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning', 'active', 'suspended', 'abandoned'));

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION tenants_state_transition() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF (OLD.state = 'provisioning' AND NEW.state = 'active')
       OR (OLD.state = 'active' AND NEW.state = 'suspended')
       OR (OLD.state = 'suspended' AND NEW.state = 'active')
       OR (OLD.state = 'provisioning' AND NEW.state = 'abandoned') THEN
        NEW.state_version := OLD.state_version + 1;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'tenants.state: % to % is not a legal change (ADR-016 D3, ADR-018 D1)', OLD.state, coalesce(NEW.state, 'null')
        USING ERRCODE = 'insufficient_privilege',
              HINT = 'Legal: provisioning to active, active to suspended, suspended to active, provisioning to abandoned. state_version is set by the database.';
END
$$;
-- +goose StatementEnd

CREATE POLICY tenants_abandon ON tenants FOR UPDATE TO nava_onboard
    USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND state = 'provisioning')
    WITH CHECK (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND state = 'abandoned');

-- tenants_onboard_select shows nava_onboard only the tenant of its
-- transaction, so each subquery adds "and that tenant is abandoned".
ALTER POLICY email_domain_release ON tenant_email_domain
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND tenant_id IN (SELECT id FROM tenants WHERE state = 'abandoned'));
CREATE POLICY binding_release ON tenant_identity_binding FOR DELETE TO nava_onboard
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND tenant_id IN (SELECT id FROM tenants WHERE state = 'abandoned'));
CREATE POLICY binding_onboard_select ON tenant_identity_binding FOR SELECT TO nava_onboard
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

DROP TRIGGER tenant_identity_binding_platform_audit_commit_check ON tenant_identity_binding;
CREATE CONSTRAINT TRIGGER tenant_identity_binding_platform_audit_commit_check
    AFTER INSERT OR DELETE ON tenant_identity_binding
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION platform_audit_commit_check('tenant', 'tenant_id');

-- +goose Down

-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION '20261222020000_tenant_abandon: roll forward only (ADR-018 D9)'
        USING ERRCODE = 'feature_not_supported',
              HINT = 'Ship a new migration that changes what you need; an abandoned tenant has no earlier state to return to.';
END
$$;
-- +goose StatementEnd
