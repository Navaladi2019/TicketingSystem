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
--   * tenants_access_two_person_operator_audit_check: nava_onboard's change of
--     the setting needs an 'update' platform_audit_log entry for the tenant in
--     the same transaction (an activation's state_change does not count), else
--     23514 at COMMIT. It does not fire for nava_app, which
--     cannot read that table and has its own check
--     (tenants_access_two_person_audit_commit_check, TICK-1420). It has its
--     own function: a platform_audit_commit_check trigger says that only
--     nava_onboard may write the column (ADR-004-A3 A3-10 rule (i)), and
--     nava_app writes this one.
--
--   * tenants_onboard_state_guard: nava_onboard never writes the state of an
--     active tenant: such an UPDATE changes 0 rows. tenants_activate alone
--     ensured that before, by matching provisioning rows only; the policy above now admits active rows to an
--     UPDATE, so without the guard SET state = 'active' would pass on one.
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

-- +goose StatementBegin
CREATE FUNCTION tenants_access_two_person_operator_audit_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    PERFORM 1 FROM platform_audit_log
     WHERE txid = pg_current_xact_id() AND subject_type = 'tenant' AND subject_key = NEW.id::text
       AND action = 'update'
     LIMIT 1;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'platform_audit_missing: tenants tenant written without a platform audit entry in this transaction'
            USING ERRCODE = '23514', CONSTRAINT = TG_NAME, TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA,
                  HINT = 'Write the platform_audit_log entry as nava_onboard in the same transaction.';
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER tenants_access_two_person_operator_audit_check
    AFTER UPDATE OF access_two_person ON tenants
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    WHEN (OLD.access_two_person IS DISTINCT FROM NEW.access_two_person AND current_user = 'nava_onboard')
    EXECUTE FUNCTION tenants_access_two_person_operator_audit_check();

-- +goose StatementBegin
CREATE FUNCTION tenants_onboard_state_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    -- NULL skips the row: the statement changes nothing and reports 0 rows, as
    -- it did when no policy showed an active tenant to this UPDATE.
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_onboard_state_guard
    BEFORE UPDATE OF state ON tenants
    FOR EACH ROW
    WHEN (OLD.state = 'active' AND current_user = 'nava_onboard')
    EXECUTE FUNCTION tenants_onboard_state_guard();

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER tenants_access_two_person_operator_audit_check ON tenants;
DROP FUNCTION tenants_access_two_person_operator_audit_check();
DROP POLICY tenants_onboard_two_person ON tenants;
DROP TRIGGER tenants_onboard_state_guard ON tenants;
DROP FUNCTION tenants_onboard_state_guard();
