-- TICK-1422 (S53 P13A1-06; ADR-012-A1 A1-12, OQ1): the operator override of
-- the two-person rule, `nava-onboard two-person-off`, which runs as
-- nava_onboard. db/grants.yaml gives that role SELECT and UPDATE on
-- tenants.access_two_person; with the grant alone the command would change no
-- row, because tenants_activate covers a provisioning tenant only.
--
--   * tenants_onboard_two_person: nava_onboard may update its transaction's
--     tenant while it is active, and only into an active one. state = 'active'
--     is in USING and in WITH CHECK: the role also holds UPDATE (state) and
--     permissive policies combine with OR, so a looser check would let it move
--     an active tenant back to provisioning.
--   * tenants_access_two_person_platform_audit_commit_check: nava_onboard's
--     change of the setting needs a platform_audit_log entry for the tenant in
--     the same transaction, else 23514 at COMMIT. It does not fire for
--     nava_app, which cannot read that table and has its own check
--     (tenants_access_two_person_audit_commit_check, TICK-1420).
--
-- CREATE CONSTRAINT TRIGGER takes SHARE ROW EXCLUSIVE and CREATE POLICY ACCESS
-- EXCLUSIVE on tenants, both for a catalogue change only; lock_timeout bounds
-- the wait.

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE POLICY tenants_onboard_two_person ON tenants FOR UPDATE TO nava_onboard
    USING (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
           AND state = 'active')
    WITH CHECK (id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
                AND state = 'active');

CREATE CONSTRAINT TRIGGER tenants_access_two_person_platform_audit_commit_check
    AFTER UPDATE OF access_two_person ON tenants
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    WHEN (OLD.access_two_person IS DISTINCT FROM NEW.access_two_person AND current_user = 'nava_onboard')
    EXECUTE FUNCTION platform_audit_commit_check('tenant', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER tenants_access_two_person_platform_audit_commit_check ON tenants;
DROP POLICY tenants_onboard_two_person ON tenants;
