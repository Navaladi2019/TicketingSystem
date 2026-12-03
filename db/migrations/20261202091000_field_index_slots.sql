-- TICK-1217 (S21d T2a; ADR-006-A3 A3-2, A3-5): the field-index registry
-- records where a field's filter lives and which promoted slot it holds.
--
-- storage routes reads (A3-4): 'side' reads the rfv_<type> side table, 'slot'
-- reads records.px_<s>. slot is the slot number, 1-5, against the five columns
-- of 20261202090000_records_px_slots.sql:
--   1 px_num_1   2 px_num_2   3 px_text_1   4 px_text_2   5 px_ts_1
-- A slot is local to its entity type: type A's slot 1 and type B's slot 1 are
-- different fields (the px_* index keys lead with tenant_id,
-- entity_definition_id). slot stays set from 'promoting' until the demote
-- sweep has cleared px_<s> (A3-5 demote step 6), so storage = 'side' with a
-- slot is a legal transition state; storage = 'slot' without one is not.
--
-- What the database refuses (CI-A3-6):
--   - a slot outside 1-5, or of the wrong type for value_type (num 1-2,
--     text 3-4, ts 5); a bool field never takes a slot;
--   - storage = 'slot' with no slot;
--   - two fields of one (tenant, entity type) holding the same slot
--     (record_index_fields_slot_key, partial on slot IS NOT NULL).
-- Not checked here: only scalar fields may be promoted (array fields, side
-- rows with ord > 0, stay on side tables, A3-2). The registry has no ord or
-- array marker, so the T2b promotion endpoint (TICK-1218) refuses an array
-- field from the published schema.
--
-- state gains 'promoting' and 'demoting' (A3-5): during either transition
-- every write lands in both storages (A3-4, the T3 triggers). Nothing writes
-- them until T2b; existing readers treat them like 'ready' (filters keep
-- reading the side table while storage = 'side').
--
-- Grants (db/grants.yaml): nava_worker may UPDATE storage and slot (the
-- transition workflows flip storage and clear slot); nava_app may UPDATE slot
-- (T2b assigns it with state 'promoting'). nava_app's INSERT is narrowed to
-- the eight columns publish writes, so an INSERT always gets storage 'side'
-- and slot NULL from the defaults and never skips the promote sweep (the
-- grant manifest applies it; no GRANT statement here).
--
-- Existing rows: storage 'side', slot NULL. ADD COLUMN with a constant
-- default is a catalogue change (no rewrite). The new CHECKs and the unique
-- index scan the registry under ACCESS EXCLUSIVE: one row per flagged field,
-- bounded by the per-type and per-tenant quotas (tenant_limits), so the scan
-- is milliseconds and an empty partial index (no slot is set yet). That is
-- why this is not CREATE INDEX CONCURRENTLY: the table is small, and keeping
-- the index in the same transaction as its columns keeps down/up atomic.
-- lock_timeout makes the migration fail and be re-run instead of queueing
-- publishes behind a long transaction.
-- Design: docs/data/promoted-slots.md.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE record_index_fields
    ADD COLUMN storage text NOT NULL DEFAULT 'side'
        CONSTRAINT record_index_fields_storage_check CHECK (storage IN ('side', 'slot')),
    ADD COLUMN slot smallint
        CONSTRAINT record_index_fields_slot_range_check CHECK (slot BETWEEN 1 AND 5),
    ADD CONSTRAINT record_index_fields_slot_type_check CHECK (
        slot IS NULL
        OR (value_type = 'num' AND slot IN (1, 2))
        OR (value_type = 'text' AND slot IN (3, 4))
        OR (value_type = 'ts' AND slot = 5)),
    ADD CONSTRAINT record_index_fields_storage_slot_check CHECK (storage = 'side' OR slot IS NOT NULL),
    DROP CONSTRAINT record_index_fields_state_check,
    ADD CONSTRAINT record_index_fields_state_check
        CHECK (state IN ('backfilling', 'ready', 'removing', 'promoting', 'demoting'));

-- Two fields of one entity type never share a slot. tenant_id leads, like
-- every registry key.
CREATE UNIQUE INDEX record_index_fields_slot_key
    ON record_index_fields (tenant_id, entity_definition_id, slot)
    WHERE slot IS NOT NULL;

-- +goose Down

SET LOCAL lock_timeout = '5s';

-- Refuses (23514) while a row is 'promoting' or 'demoting', and raises while
-- a row reads from its slot (storage = 'slot'): dropping storage would send
-- that field's filters back to a side table the promote step purged. Demote
-- every promoted field first. The owner is under FORCE ROW LEVEL SECURITY
-- and sets no tenant, so it sees every row only with FORCE lifted for this
-- check (inside this transaction; restored below, as in
-- 20261115090000_audit_log_action_number_space_exhausted.sql).
ALTER TABLE record_index_fields NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM record_index_fields WHERE storage = 'slot') THEN
        RAISE EXCEPTION 'record_index_fields: a field reads from its slot (storage = slot); demote it before going down'
            USING ERRCODE = '55000';
    END IF;
END
$$;
-- +goose StatementEnd
ALTER TABLE record_index_fields FORCE ROW LEVEL SECURITY;

DROP INDEX record_index_fields_slot_key;
ALTER TABLE record_index_fields
    DROP CONSTRAINT record_index_fields_state_check,
    ADD CONSTRAINT record_index_fields_state_check CHECK (state IN ('backfilling', 'ready', 'removing')),
    DROP CONSTRAINT record_index_fields_storage_slot_check,
    DROP CONSTRAINT record_index_fields_slot_type_check,
    DROP COLUMN slot,
    DROP COLUMN storage;
