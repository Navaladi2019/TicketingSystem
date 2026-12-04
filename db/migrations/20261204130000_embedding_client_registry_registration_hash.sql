-- TICK-1263 (S23; TICK-814 review R2): the operator route's replay record on
-- embedding_client_registry.
--
-- POST /api/v1/operator/embedding-clients (TICK-814) decides "is this request
-- my replay" from the registry row, not from the Keycloak client. Its INSERT
-- writes registration_hash, the lowercase hex sha-256 of the request
-- (operator, idempotency key, request body hash). On a unique violation
-- (23505) on embedding_client_registry_pkey the handler reads
-- SELECT registration_hash ... WHERE client_id = $1 in the same request: equal
-- means a replay (201), different means 409 embedding_client_exists.
--
-- Nullable: rows registered before this migration, and seed rows, carry no
-- hash; a NULL never equals a request's hash, so such a client_id answers 409.
-- The CHECK admits NULL or exactly 64 lowercase hex characters, the form
-- hex.EncodeToString gives.
--
-- Grants (db/grants.yaml): nava_onboard may INSERT the column and already
-- SELECTs the whole row (table-level). nava_app keeps its four public columns:
-- the hash is never readable by a tenant.
--
-- No index: the column is read only through the primary key, by client_id.
--
-- Lock: ADD COLUMN with no default is a catalog change, and the CHECK scans
-- the registry under ACCESS EXCLUSIVE. The registry is a platform table of
-- one row per host app (tens of rows), so the scan takes milliseconds;
-- lock_timeout bounds the wait behind the client gate's readers.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE embedding_client_registry
    ADD COLUMN registration_hash text,
    ADD CONSTRAINT embedding_client_registry_registration_hash_check
        CHECK (registration_hash IS NULL OR registration_hash ~ '^[0-9a-f]{64}$');

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE embedding_client_registry DROP COLUMN registration_hash;
