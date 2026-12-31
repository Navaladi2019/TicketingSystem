-- TICK-1898 (ADR-007-A3 A3-3, A3-5; RFC-058 section 5): retires every active
-- integration client in embedding_client_registry, and stops any role from
-- adding or reviving one. An operator saw the secret of each when it was
-- registered.
--
-- One transaction, and the order matters (ADR-007-A3 "The upgrade", step 3):
--   1. the CHECK, NOT VALID: its lock keeps a new registration out until COMMIT;
--   2. temporary nava_migrator policies: platform_audit_log has FORCE ROW LEVEL
--      SECURITY, so without them the owner's INSERT is refused with 42501;
--   3. the rows and one log entry for each. A row retired earlier is left alone;
--   4. the registry's commit check, now: it reads the entries through the
--      SELECT policy, and step 5 alters the table (55006 with pending triggers);
--   5. the policies go, then the CHECK is validated.
--
-- The policies admit only this transaction's own entries, so actor_system and
-- action must stay exactly as they are in the conditions.
--
-- Locks: ACCESS EXCLUSIVE on both tables to COMMIT; lock_timeout bounds each
-- wait. The registry has one row per registered client.
--
-- Down drops the CHECK and leaves the rows retired. It reopens registration for
-- an older nava-onboard (docs/operator/retire-integration-accounts.md).

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE embedding_client_registry
    ADD CONSTRAINT embedding_client_registry_integration_retired_check
        CHECK (kind <> 'integration' OR state = 'retired') NOT VALID;

CREATE POLICY ric_platform_audit_select ON platform_audit_log FOR SELECT TO nava_migrator
    USING (subject_type = 'embedding_client_registry' AND action = 'state_change'
           AND actor_system = 'migration:adr-007-a3' AND txid = pg_current_xact_id());
CREATE POLICY ric_platform_audit_insert ON platform_audit_log FOR INSERT TO nava_migrator
    WITH CHECK (subject_type = 'embedding_client_registry' AND action = 'state_change'
                AND actor_system = 'migration:adr-007-a3' AND txid = pg_current_xact_id());

-- detail is platform.Change as AppendPlatform stores it: the RFC 6902 patch
-- from {"state":"active"} to {"state":"retired"}.
WITH retired AS (
    UPDATE embedding_client_registry SET state = 'retired'
    WHERE kind = 'integration' AND state = 'active'
    RETURNING client_id
)
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source, detail)
SELECT gen_random_uuid(), 'state_change', 'embedding_client_registry', client_id, 'migration:adr-007-a3', 'system',
       '[{"op":"replace","path":"/state","value":"retired"}]'
FROM retired;

SET CONSTRAINTS embedding_client_registry_platform_audit_commit_check IMMEDIATE;

DROP POLICY ric_platform_audit_insert ON platform_audit_log;
DROP POLICY ric_platform_audit_select ON platform_audit_log;

ALTER TABLE embedding_client_registry VALIDATE CONSTRAINT embedding_client_registry_integration_retired_check;

-- No nava_migrator policy outlives the migration.
-- +goose StatementBegin
DO $$
DECLARE
    left_over text;
BEGIN
    SELECT string_agg(format('%s.%I', polrelid::regclass, polname), ', ') INTO left_over
    FROM pg_policy WHERE 'nava_migrator'::regrole = ANY (polroles);
    IF left_over IS NOT NULL THEN
        RAISE EXCEPTION 'retire integration clients: nava_migrator policies left over: %', left_over;
    END IF;
END
$$;
-- +goose StatementEnd

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE embedding_client_registry DROP CONSTRAINT embedding_client_registry_integration_retired_check;
