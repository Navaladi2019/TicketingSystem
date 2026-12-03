-- TICK-1216 (S21d T1; ADR-006-A3 A3-1, I1, I3, U4; ADR-006-E3 E3-4 (a),
-- ADR-006-E4 E4-1 (a)): the promoted filter slots on records. Five typed
-- slots a promoted field is copied into, and px_list_at, the list sort key of
-- a page filtered on one (E3-4 (c)). Slot numbers 1-5 map to px_num_1,
-- px_num_2, px_text_1, px_text_2, px_ts_1 in that order (T2a's registry CHECK
-- relies on it). One platform migration, no per-field or per-tenant DDL (I8).
--
-- Derived from data (and updated_at), rebuildable, never read into a payload
-- (A3 D1): db/audited-tables.yaml lists them in the derived class, so they
-- stay out of the audit commit check's UPDATE OF list, which this file does
-- not touch. nava_worker alone may UPDATE them (db/grants.yaml).
-- The BEFORE trigger that fills them is T3 (TICK-1219), the registry's slot
-- column T2a (TICK-1217), the read path T5 (TICK-1221). Until T3 ships every
-- row reads NULL in every slot, and the partial indexes stay empty.
--
-- Expand step, safe online: ADD COLUMN with no default is a catalogue change
-- (no rewrite, every existing row reads NULL), under ACCESS EXCLUSIVE for a
-- few milliseconds. lock_timeout makes the migration fail and be re-run
-- instead of queueing writers behind a long record transaction.
-- The indexes are 20261202090100 to 20261202090500 (CREATE INDEX
-- CONCURRENTLY, one NO TRANSACTION file per slot).

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE records
    ADD COLUMN px_num_1 double precision,
    ADD COLUMN px_num_2 double precision,
    ADD COLUMN px_text_1 text COLLATE "C",
    ADD COLUMN px_text_2 text COLLATE "C",
    ADD COLUMN px_ts_1 timestamptz,
    ADD COLUMN px_list_at timestamptz;

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Dropping a column drops its indexes and column grants with it.
ALTER TABLE records
    DROP COLUMN px_list_at,
    DROP COLUMN px_ts_1,
    DROP COLUMN px_text_2,
    DROP COLUMN px_text_1,
    DROP COLUMN px_num_2,
    DROP COLUMN px_num_1;
