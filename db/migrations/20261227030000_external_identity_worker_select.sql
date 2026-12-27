-- TICK-1724 (S72 P17-17b; ADR-017-E4 E4-1): nava_worker reads how an outside
-- user signs in. A workflow step that tests an access rule for a person builds
-- them from the database, and a guest and a customer see different tickets.
-- The columns are in db/grants.yaml: tenant_id, principal_id and method, never
-- subject, which holds the hash of a guest's code.
--
-- ALTER POLICY ... TO replaces the whole role list, so it names every role.
-- The tenant condition does not change.
--
-- Lock: ACCESS EXCLUSIVE on external_identity to COMMIT, a catalog change with
-- no scan. lock_timeout bounds the wait for it.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER POLICY external_identity_select ON external_identity TO nava_app, nava_portal, nava_erasure, nava_onboard, nava_worker;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER POLICY external_identity_select ON external_identity TO nava_app, nava_portal, nava_erasure, nava_onboard;
