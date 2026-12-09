-- TICK-1375 (S46, PLAN-014 P14-04, ADR-013 D8): the name the console shows for
-- a person. Group sync writes it from the IdP's first and last name, or the
-- IdP display name; never the email or the username. NULL means "no name",
-- and readers send it as null with no fallback.
--
-- No policy changes: principals_insert and principals_update already hold the
-- write to the transaction's tenant, and principals_select the read.
-- db/grants.yaml adds the column to nava_groupsync's column-level UPDATE.
--
-- Lock: ADD COLUMN of a nullable column with no default is a catalogue change
-- (no rewrite) under a short ACCESS EXCLUSIVE lock. No index: it is read by
-- primary key only.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals ADD COLUMN display_name text;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE principals DROP COLUMN IF EXISTS display_name;
