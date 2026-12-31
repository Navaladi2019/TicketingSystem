-- TICK-1684 (S20 P25-01; ADR-025, ADR-011-A1 A1-1), 1 of 5: tenants.address_label,
-- the fixed, meaningless name a tenant has in the public API's host names.
--
-- The database draws it: 't' and 20 hexadecimal digits, from the DEFAULT. No
-- runtime role holds INSERT or UPDATE on the column (db/grants.yaml), so nobody
-- chooses or changes one. UNIQUE (id, address_label) is there for a later
-- table's foreign key that carries both.
--
-- Locks: ACCESS EXCLUSIVE on tenants to COMMIT, for reads too. The DEFAULT is
-- volatile, so ADD COLUMN rewrites the table and its indexes, and the two UNIQUE
-- constraints build theirs. tenants has one short row per tenant; the time grows
-- with the number of tenants, not with their data. lock_timeout bounds the wait
-- for the lock, not the rewrite.
--
-- Down drops the labels. A later Up draws new ones, so do not go down once an
-- address has been given out.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants
    ADD COLUMN address_label text NOT NULL
        DEFAULT ('t' || left(gen_random_uuid()::text, 8) || right(gen_random_uuid()::text, 12)),
    ADD CONSTRAINT tenants_address_label_check CHECK (address_label ~ '^t[0-9a-f]{20}$'),
    ADD CONSTRAINT tenants_address_label_key UNIQUE (address_label),
    ADD CONSTRAINT tenants_id_address_label_key UNIQUE (id, address_label);

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE tenants DROP COLUMN address_label;
