-- TICK-821 (S24, PLAN-008 P8-16, ADR-007 D4): principals.kind tells a person
-- ('user') from a host backend's Keycloak service account ('integration').
-- Group sync sets it on INSERT: 'integration' for a service-account user whose
-- client is an active integration client in embedding_client_registry
-- (spike S2, docs/adr/ADR-007/spikes/s2-service-account-org.md;
-- docs/data/identity.md "Integration principals").
-- The resolver does not read it: both kinds pass the same checks.
--
-- NOT NULL DEFAULT 'user': every row written before this migration is a
-- person (no integration principal existed), so the default is the truth for
-- them, and a writer that forgets the column gets the narrower kind.
-- db/grants.yaml gives nava_groupsync INSERT but no UPDATE on kind: a row's
-- kind never changes after it is written, so no sync bug can turn a user into
-- an integration principal or back.
--
-- Lock: ADD COLUMN with a constant default is a catalogue change (no rewrite)
-- under a short ACCESS EXCLUSIVE lock. The CHECK is NOT VALID here and
-- validated by 20261205064100 under SHARE UPDATE EXCLUSIVE, the same split as
-- 00010/00011, so the scan never holds ACCESS EXCLUSIVE. New and updated rows
-- are checked from this migration on. No index: nothing reads by kind.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals ADD COLUMN kind text NOT NULL DEFAULT 'user';
ALTER TABLE principals ADD CONSTRAINT principals_kind_check
    CHECK (kind IN ('user', 'integration')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals DROP CONSTRAINT IF EXISTS principals_kind_check;
ALTER TABLE principals DROP COLUMN IF EXISTS kind;
