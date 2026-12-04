-- TICK-815 (S23 P8-10; ADR-007 D13): attach the audit commit check to
-- embedding_client (ADR-004 CI-A3), as TICK-810's migration said the PUT
-- route would. From here a raw INSERT or DELETE of a row, or an UPDATE of
-- allowed_origins, state, rate_limit_share, version or updated_at, fails at
-- COMMIT with audit_missing unless the same transaction wrote an audit_log
-- entry (subject_type embedding_client, subject_id the row's id;
-- db/audited-tables.yaml).
--
-- The one runtime writer is the PUT /api/v1/embedding-clients/{client_id}
-- route, which writes its config entry in the write transaction, one per
-- write. The table holds no rows before this route ships; the trigger checks
-- only rows written after it exists. CREATE CONSTRAINT TRIGGER takes SHARE
-- ROW EXCLUSIVE on its table for a catalogue change only; lock_timeout bounds
-- the wait behind a long writer.
--
-- This migration changes the manifest's `attached` flag for embedding_client
-- to true; that is a security-review change (D-P10).

-- +goose Up

SET LOCAL lock_timeout = '5s';

CREATE CONSTRAINT TRIGGER embedding_client_audit_commit_check
    AFTER INSERT OR DELETE OR UPDATE OF allowed_origins, state, rate_limit_share, version, updated_at ON embedding_client
    DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION audit_commit_check('embedding_client', 'id');

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER embedding_client_audit_commit_check ON embedding_client;
