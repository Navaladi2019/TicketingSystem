-- TICK-1420 Part 1 (S53 P13A1-04; ADR-012-A1 A1-7, A1-8, A1-12; Security
-- review of PR #1306): the database refuses to turn the two-person rule off
-- without an approved request, whatever the Go code does.
--
-- db/grants.yaml gives nava_app UPDATE on tenants.access_two_person. A column
-- grant cannot say "only with an approval", so:
--
--   * tenants_access_two_person_guard (BEFORE UPDATE, true -> false): needs a
--     request of the same tenant with kind 'setting', setting_value false,
--     state 'approved' and decided_at = now(), that is, approved in this
--     transaction. Otherwise 42501. Turning the setting on needs no request.
--   * tenants_access_two_person_audit_commit_check (deferred, either
--     direction): needs a tenant_setting audit entry about the tenant in the
--     same transaction. Otherwise 23514 at COMMIT. It has its own function:
--     audit_commit_check reads NEW.tenant_id, which tenants does not have,
--     and CI-A3 allows that function only on tables under audited:. The
--     probe and its plan setting (ADR-004-E3) are the same.
--   * access_change_request_decide_once (BEFORE UPDATE): a decision is made
--     once, on a pending request, with decided_at = now(). Without it, code
--     could stamp an old approval with now() again and pass the guard.
--   * Two CHECKs: the requester never approves, and only the requester
--     withdraws.
--
-- db/grants.yaml narrows nava_app's INSERT in the same change: a request is
-- filed as pending, now() and undecided.
--
-- The triggers apply to nava_app only, in their WHEN clause, which is
-- evaluated as the statement's role. The operator command (nava-onboard
-- two-person-off, TICK-1422) runs as nava_onboard, has no request and writes
-- a platform audit entry instead; TICK-1422 adds its grant and its check.
-- The owner (migrations, fixtures) is not checked.
--
-- Cost: no index. The guard runs only when the setting is turned off, and
-- reads access_change_request through the list index (tenant_id, state). The
-- CHECKs scan access_change_request, which no released code writes yet, under
-- a brief ACCESS EXCLUSIVE lock. CREATE TRIGGER on tenants takes SHARE ROW
-- EXCLUSIVE for a catalogue change only; lock_timeout bounds the wait.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE access_change_request
    ADD CONSTRAINT access_change_request_approver_check CHECK (state <> 'approved' OR decided_by <> requested_by),
    ADD CONSTRAINT access_change_request_withdrawer_check CHECK (state <> 'withdrawn' OR decided_by = requested_by);

-- +goose StatementBegin
CREATE FUNCTION access_change_request_decide_once() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    IF OLD.state <> 'pending' THEN
        RAISE EXCEPTION 'access_change_request %: already %, a decision is final (ADR-012-A1 A1-8)', OLD.id, OLD.state
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    IF NEW.decided_at IS DISTINCT FROM now() THEN
        RAISE EXCEPTION 'access_change_request %: decided_at must be now(), the deciding transaction''s time (ADR-012-A1 A1-8)', OLD.id
            USING ERRCODE = 'insufficient_privilege';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER access_change_request_decide_once
    BEFORE UPDATE ON access_change_request
    FOR EACH ROW
    WHEN (current_user = 'nava_app')
    EXECUTE FUNCTION access_change_request_decide_once();

-- +goose StatementBegin
CREATE FUNCTION tenants_access_two_person_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public AS $$
BEGIN
    PERFORM 1 FROM public.access_change_request
     WHERE tenant_id = NEW.id AND state = 'approved' AND kind = 'setting'
       AND NOT setting_value AND decided_at = now()
     LIMIT 1;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'tenants.access_two_person: nava_app may turn it off only with a setting request approved in this transaction (ADR-012-A1 A1-12)'
            USING ERRCODE = 'insufficient_privilege',
                  HINT = 'Approve the request with authz.ApproveChangeRequest, which marks it approved first and then updates tenants.';
    END IF;
    RETURN NEW;
END
$$;
-- +goose StatementEnd

CREATE TRIGGER tenants_access_two_person_guard
    BEFORE UPDATE ON tenants
    FOR EACH ROW
    WHEN (OLD.access_two_person AND NOT NEW.access_two_person AND current_user = 'nava_app')
    EXECUTE FUNCTION tenants_access_two_person_guard();

-- +goose StatementBegin
CREATE FUNCTION tenants_setting_audit_commit_check() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER SET search_path = pg_catalog, public SET plan_cache_mode = force_custom_plan AS $$
DECLARE
    v_tenant uuid        := NEW.id;
    v_txid   xid8        := pg_current_xact_id();
    v_at     timestamptz := now();
BEGIN
    PERFORM 1 FROM public.audit_log
     WHERE tenant_id = v_tenant AND occurred_at = v_at AND txid = v_txid
       AND subject_type = 'tenant_setting' AND subject_id = v_tenant
     LIMIT 1;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'audit_missing: tenants tenant_setting % written without an audit entry in this transaction', v_tenant
            USING ERRCODE = '23514', CONSTRAINT = TG_NAME, TABLE = TG_TABLE_NAME, SCHEMA = TG_TABLE_SCHEMA;
    END IF;
    RETURN NULL;
END
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER tenants_access_two_person_audit_commit_check
    AFTER UPDATE ON tenants
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW
    WHEN (OLD.access_two_person IS DISTINCT FROM NEW.access_two_person AND current_user = 'nava_app')
    EXECUTE FUNCTION tenants_setting_audit_commit_check();

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER tenants_access_two_person_audit_commit_check ON tenants;
DROP FUNCTION tenants_setting_audit_commit_check();
DROP TRIGGER tenants_access_two_person_guard ON tenants;
DROP FUNCTION tenants_access_two_person_guard();
DROP TRIGGER access_change_request_decide_once ON access_change_request;
DROP FUNCTION access_change_request_decide_once();
ALTER TABLE access_change_request
    DROP CONSTRAINT access_change_request_withdrawer_check,
    DROP CONSTRAINT access_change_request_approver_check;
