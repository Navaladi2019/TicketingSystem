-- TICK-1489 (S63 P16-01; ADR-016 D1, D3): the database side of listing,
-- suspending and reactivating tenants. The grants are in db/grants.yaml.
--
--   * tenants.state_version and the state 'suspended'. The column has a
--     constant default, so no row is rewritten; every tenant starts at 1.
--   * tenants_state_transition: the only legal state changes are
--     provisioning -> active, active -> suspended and suspended -> active.
--     Each adds 1 to state_version, whatever the statement sent. Anything else
--     raises 42501, a same-state update included, for every role, superusers
--     included. Policies alone cannot say this: permissive policies combine
--     with OR, so tenants_activate's USING with tenants_suspend's CHECK would
--     let a tenant skip onboarding.
--   * It replaces tenants_onboard_state_guard (TICK-1422,
--     20261217100000), which skipped every write of an active tenant's state
--     by nava_onboard. It sorts first, so a suspend would have changed 0 rows
--     and reported no error.
--   * tenants_suspend, tenants_reactivate: nava_onboard, own tenant only.
--   * tenants_access_two_person_suspended_guard: tenants_reactivate's USING
--     with tenants_suspend's CHECK would let nava_onboard set
--     access_two_person on a suspended tenant. The operator override is for
--     active tenants (tenants_onboard_two_person), so this raises 42501.
--   * tenants_list, email_domain_list: nava_tenant_list reads every tenant,
--     in the columns db/grants.yaml lists. Both are on the ADR-001 A.3
--     allow-list (signed off in ADR-016 D1).
--
-- The catalogue gate pins the policies and both triggers
-- (internal/db/catalog/tenantstate.go).
--
-- Locks: ACCESS EXCLUSIVE on tenants and tenant_email_domain for catalogue
-- changes and one scan of tenants by the new CHECK; lock_timeout bounds the
-- wait (docs/data/tenant-states.md has the measured time).
--
-- Roll forward only: a suspended tenant has no state to go back to.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants
    ADD COLUMN state_version bigint NOT NULL DEFAULT 1,
    DROP CONSTRAINT tenants_state_check,
    ADD CONSTRAINT tenants_state_check CHECK (state IN ('provisioning', 'active', 'suspended'));

DROP TRIGGER tenants_onboard_state_guard ON tenants;
DROP FUNCTION tenants_onboard_state_guard();

-- +goose StatementBegin
CREATE FUNCTION tenants_state_transition() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF (OLD.state = 'provisioning' AND NEW.state = 'active')
       OR (OLD.state = 'active' AND NEW.state = 'suspended')
       OR (OLD.state = 'suspended' AND NEW.state = 'active') THEN
        NEW.state_version := OLD.state_version + 1;
        RETURN NEW;
    END IF;
    RAISE EXCEPTION 'tenants.state: % to % is not a legal change (ADR-016 D3)', OLD.state, coalesce(NEW.state, 'null')
        USING ERRCODE = 'insufficient_privilege',
              HINT = 'Legal: provisioning to active, active to suspended, suspended to active. state_version is set by the database.';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_state_transition
    BEFORE UPDATE OF state, state_version ON tenants
    FOR EACH ROW
    EXECUTE FUNCTION tenants_state_transition();

-- +goose StatementBegin
CREATE FUNCTION tenants_access_two_person_suspended_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    RAISE EXCEPTION 'tenants.access_two_person: nava_onboard may not set it on a suspended tenant (ADR-016 D3)'
        USING ERRCODE = 'insufficient_privilege',
              HINT = 'Reactivate the tenant first, in a statement of its own.';
END
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_access_two_person_suspended_guard
    BEFORE UPDATE OF access_two_person ON tenants
    FOR EACH ROW
    WHEN (OLD.state = 'suspended' AND current_user = 'nava_onboard')
    EXECUTE FUNCTION tenants_access_two_person_suspended_guard();

CREATE POLICY tenants_suspend ON tenants FOR UPDATE TO nava_onboard
    USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND state = 'active')
    WITH CHECK (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND state = 'suspended');
CREATE POLICY tenants_reactivate ON tenants FOR UPDATE TO nava_onboard
    USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND state = 'suspended')
    WITH CHECK (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND state = 'active');

CREATE POLICY tenants_list ON tenants FOR SELECT TO nava_tenant_list USING (true);
CREATE POLICY email_domain_list ON tenant_email_domain FOR SELECT TO nava_tenant_list USING (true);

-- +goose Down

-- +goose StatementBegin
DO $$
BEGIN
    RAISE EXCEPTION '20261220020000_tenant_suspension: roll forward only (ADR-016 D3)'
        USING ERRCODE = 'feature_not_supported',
              HINT = 'Ship a new migration that changes what you need; a suspended tenant has no earlier state to return to.';
END
$$;
-- +goose StatementEnd
