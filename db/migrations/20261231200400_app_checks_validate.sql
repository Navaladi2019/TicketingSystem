-- TICK-1684 (S20 P25-01; ADR-025), 5 of 5: validates the CHECKs that 20261231200100
-- and 20261231200200 added. VALIDATE CONSTRAINT reads the whole table under SHARE
-- UPDATE EXCLUSIVE, so reads and writes go on. It cannot fail: every older row met
-- the narrower lists, and no row of kind app is older than the CHECKs.
-- lock_timeout bounds the wait for each lock.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals VALIDATE CONSTRAINT principals_kind_check;
ALTER TABLE principals VALIDATE CONSTRAINT principals_external_keycloak_check;
ALTER TABLE audit_log VALIDATE CONSTRAINT audit_log_subject_type_check;

-- +goose Down

-- Nothing to undo, and no lock: the Downs of 20261231200100 and 20261231200200
-- replace all three.
SELECT 1;
