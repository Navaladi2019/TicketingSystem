-- TICK-1219 (S21d T3; ADR-006-A3 A3-4, ADR-006-E3 E3-4 (a), TA re-check
-- fix 1): the write path of the promoted slots, keyed on state. Design note:
-- docs/data/promoted-slots.md ("Write path").
--
-- 1. record_px_slots_sync(), a BEFORE INSERT OR UPDATE OF data, updated_at
--    ROW trigger on records (E3-4 (a) adopts P-1: updated_at is in the
--    column list, so a write that changes only updated_at keeps px_list_at
--    in step). On every row it fires for it first sets all six derived
--    columns (px_num_1, px_num_2, px_text_1, px_text_2, px_ts_1, px_list_at)
--    to NULL, so an incoming NEW.px_* is never kept: a writer that names
--    px_* in an INSERT (writer roles keep table-level INSERT on records)
--    stores what data gives, not what it sent (TICK-1216 / PR #1015 security
--    condition 1). Then, for each registry row of NEW's (tenant, type) with
--    a slot and
--        storage = 'slot' OR state IN ('promoting', 'demoting')
--    it sets px_<slot> := record_field_coerce(NEW.data -> field_key,
--    value_type). Only a scalar fills a slot: an array (never promoted; the
--    T2b endpoint refuses one, A3-2) gives NULL. Last,
--        px_list_at := CASE WHEN any px_* IS NOT NULL THEN NEW.updated_at END.
--
-- 2. record_field_values_sync(), D4's AFTER trigger, now writes side rows
--    for registry rows with
--        (storage = 'side' AND state IN ('backfilling', 'ready'))
--        OR state IN ('promoting', 'demoting')
--    so during both transitions every write lands in both storages (A3-4,
--    A3-5), and a field on storage 'slot' in 'ready' gets no side row.
--    Everything else is 20261127110200's body, unchanged.
--
-- Both raise unless the transaction is READ COMMITTED, as their first
-- statement (ADR-006-E1 E1-5): the D9 barrier relies on every writer above
-- the fence reading the registry after the flip. Same message and SQLSTATE
-- (25000) as 20261127110200. An UPDATE that changes only updated_at is now
-- checked too, because it fires the BEFORE trigger, which reads the registry.
--
-- D5 is unchanged: a value that does not coerce stores NULL and never fails
-- the write. It is counted in nava.field_index_uncoerced exactly once: the
-- AFTER trigger counts a field it writes side rows for; the BEFORE trigger
-- counts only a field the AFTER trigger skips (storage 'slot', state not
-- 'promoting' or 'demoting'), and only on INSERT or when the field's value
-- changed, as D4 does. An UPDATE that changes only updated_at counts nothing.
--
-- Neither trigger fires on a column-list UPDATE that names neither data nor
-- updated_at: the A3-5 sweeps (SET px_<s> = ..., px_list_at = ...) rely on it.
--
-- Same SET list as D4, SECURITY INVOKER, plpgsql: it runs as the writer,
-- under its RLS. The owner, nava_migrator, has no registry policy under
-- FORCE RLS, so a data migration that writes records as the migrator stores
-- NULL in every slot, as it indexes no side row (20261127110100); it must
-- run the promote sweep afterwards. The registry read uses the
-- record_index_fields_key unique index (tenant_id, entity_definition_id,
-- field_key), as D4's does. A trigger function needs no EXECUTE grant.
--
-- Locks: CREATE TRIGGER takes SHARE ROW EXCLUSIVE on records for
-- milliseconds (catalogue only, no scan); CREATE OR REPLACE FUNCTION takes
-- no lock on records. lock_timeout makes the migration fail and be re-run
-- instead of queueing record writes behind a long transaction. No registry
-- row holds a slot until T2b ships, so until then the BEFORE trigger stores
-- NULL everywhere, which is what every existing row already reads
-- (20261202090000): no backfill. Down drops the BEFORE trigger and restores
-- 20261127110200's AFTER body.

-- +goose Up

SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
CREATE FUNCTION record_px_slots_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER
    SET search_path = pg_catalog, public
    SET "TimeZone" = 'UTC'
    SET "DateStyle" = 'ISO, YMD'
AS $f$
DECLARE
    f       record;
    v       jsonb;
    c_num   double precision;
    c_text  text;
    c_ts    timestamptz;
    missed  bigint := 0;
    cur     text;
    acc     jsonb := '{}';
    def_key text;
    prev    bigint := 0;
BEGIN
    -- ADR-006-E1 E1-5: the first statement. See 20261127110200.
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'records writes must run at READ COMMITTED, not % (ADR-006-E1 E1-5)',
            current_setting('transaction_isolation')
            USING ERRCODE = 'invalid_transaction_state',
                  HINT = 'The field-index barrier (ADR-006 D9) is sound only for READ COMMITTED writers.';
    END IF;

    -- Never keep an incoming value: every derived column is recomputed.
    NEW.px_num_1 := NULL;
    NEW.px_num_2 := NULL;
    NEW.px_text_1 := NULL;
    NEW.px_text_2 := NULL;
    NEW.px_ts_1 := NULL;
    NEW.px_list_at := NULL;

    FOR f IN
        SELECT r.field_key, r.value_type, r.slot,
               (r.storage = 'slot' AND r.state NOT IN ('promoting', 'demoting')) AS counts
        FROM record_index_fields r
        WHERE r.tenant_id = NEW.tenant_id AND r.entity_definition_id = NEW.entity_definition_id
          AND r.slot IS NOT NULL
          AND (r.storage = 'slot' OR r.state IN ('promoting', 'demoting'))
    LOOP
        v := NEW.data -> f.field_key;
        c_num := NULL;
        c_text := NULL;
        c_ts := NULL;
        IF v IS NOT NULL AND jsonb_typeof(v) NOT IN ('null', 'array') THEN
            SELECT c.value_num, c.value_text, c.value_ts INTO c_num, c_text, c_ts
            FROM record_field_coerce(v, f.value_type) c;
            IF f.counts AND c_num IS NULL AND c_text IS NULL AND c_ts IS NULL
               AND (TG_OP = 'INSERT' OR (OLD.data -> f.field_key) IS DISTINCT FROM v) THEN
                missed := missed + 1;
            END IF;
        ELSIF f.counts AND jsonb_typeof(v) = 'array'
              AND (TG_OP = 'INSERT' OR (OLD.data -> f.field_key) IS DISTINCT FROM v) THEN
            missed := missed + (SELECT count(*) FROM jsonb_array_elements(v) x WHERE jsonb_typeof(x) <> 'null');
        END IF;
        CASE f.slot
        WHEN 1 THEN NEW.px_num_1 := c_num;
        WHEN 2 THEN NEW.px_num_2 := c_num;
        WHEN 3 THEN NEW.px_text_1 := c_text;
        WHEN 4 THEN NEW.px_text_2 := c_text;
        WHEN 5 THEN NEW.px_ts_1 := c_ts;
        END CASE;
    END LOOP;

    IF NEW.px_num_1 IS NOT NULL OR NEW.px_num_2 IS NOT NULL OR NEW.px_text_1 IS NOT NULL
       OR NEW.px_text_2 IS NOT NULL OR NEW.px_ts_1 IS NOT NULL THEN
        NEW.px_list_at := NEW.updated_at;
    END IF;

    IF missed > 0 THEN
        -- As D4: only a JSON object of whole numbers is kept; anything else
        -- in the setting is discarded, never cast unchecked.
        cur := current_setting('nava.field_index_uncoerced', true);
        IF cur IS NOT NULL AND pg_input_is_valid(cur, 'jsonb') THEN
            IF jsonb_typeof(cur::jsonb) = 'object' THEN
                acc := cur::jsonb;
            END IF;
        END IF;
        def_key := NEW.entity_definition_id::text;
        IF jsonb_typeof(acc -> def_key) = 'number' THEN
            IF pg_input_is_valid(acc ->> def_key, 'bigint') THEN
                prev := (acc ->> def_key)::bigint;
            END IF;
        END IF;
        PERFORM set_config('nava.field_index_uncoerced',
            (acc || jsonb_build_object(def_key, prev + missed))::text, true);
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER records_px_slots_sync
    BEFORE INSERT OR UPDATE OF data, updated_at ON records
    FOR EACH ROW EXECUTE FUNCTION record_px_slots_sync();

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_field_values_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER
    SET search_path = pg_catalog, public
    SET "TimeZone" = 'UTC'
    SET "DateStyle" = 'ISO, YMD'
AS $f$
DECLARE
    f       record;
    v       jsonb;
    values_ bigint;
    written bigint;
    missed  bigint := 0;
    cur     text;
    acc     jsonb := '{}';
    def_key text;
    prev    bigint := 0;
BEGIN
    -- ADR-006-E1 E1-5: the first statement. See 20261127110200.
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'records writes must run at READ COMMITTED, not % (ADR-006-E1 E1-5)',
            current_setting('transaction_isolation')
            USING ERRCODE = 'invalid_transaction_state',
                  HINT = 'The field-index barrier (ADR-006 D9) is sound only for READ COMMITTED writers.';
    END IF;

    -- ADR-006-A3 A3-4: side rows for side-stored fields, and for every field
    -- in a transition (dual write).
    FOR f IN
        SELECT r.id, r.field_key, r.value_type FROM record_index_fields r
        WHERE r.tenant_id = NEW.tenant_id AND r.entity_definition_id = NEW.entity_definition_id
          AND ((r.storage = 'side' AND r.state IN ('backfilling', 'ready'))
               OR r.state IN ('promoting', 'demoting'))
    LOOP
        v := NEW.data -> f.field_key;
        IF TG_OP = 'UPDATE' THEN
            IF (OLD.data -> f.field_key) IS NOT DISTINCT FROM v THEN
                CONTINUE;
            END IF;
            CASE f.value_type
            WHEN 'text' THEN
                DELETE FROM rfv_text WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            WHEN 'num' THEN
                DELETE FROM rfv_num WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            WHEN 'ts' THEN
                DELETE FROM rfv_ts WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            WHEN 'bool' THEN
                DELETE FROM rfv_bool WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            END CASE;
        END IF;
        IF v IS NULL OR jsonb_typeof(v) = 'null' THEN
            CONTINUE;
        END IF;
        CASE f.value_type
        WHEN 'text' THEN
            INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_text FROM record_field_coerce(v, 'text') c;
        WHEN 'num' THEN
            INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_num FROM record_field_coerce(v, 'num') c;
        WHEN 'ts' THEN
            INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_ts FROM record_field_coerce(v, 'ts') c;
        WHEN 'bool' THEN
            INSERT INTO rfv_bool (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_bool FROM record_field_coerce(v, 'bool') c;
        END CASE;
        GET DIAGNOSTICS written = ROW_COUNT;
        IF jsonb_typeof(v) = 'array' THEN
            SELECT count(*) INTO values_ FROM jsonb_array_elements(v) x WHERE jsonb_typeof(x) <> 'null';
        ELSE
            values_ := 1;
        END IF;
        missed := missed + values_ - written;
    END LOOP;

    IF missed > 0 THEN
        -- Only a JSON object of whole numbers this trigger wrote is kept;
        -- anything else in the setting is discarded, never cast unchecked.
        cur := current_setting('nava.field_index_uncoerced', true);
        IF cur IS NOT NULL AND pg_input_is_valid(cur, 'jsonb') THEN
            IF jsonb_typeof(cur::jsonb) = 'object' THEN
                acc := cur::jsonb;
            END IF;
        END IF;
        def_key := NEW.entity_definition_id::text;
        IF jsonb_typeof(acc -> def_key) = 'number' THEN
            IF pg_input_is_valid(acc ->> def_key, 'bigint') THEN
                prev := (acc ->> def_key)::bigint;
            END IF;
        END IF;
        PERFORM set_config('nava.field_index_uncoerced',
            (acc || jsonb_build_object(def_key, prev + missed))::text, true);
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER records_px_slots_sync ON records;
DROP FUNCTION record_px_slots_sync();

-- 20261127110200's body: side rows for backfilling and ready, any storage.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION record_field_values_sync() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER
    SET search_path = pg_catalog, public
    SET "TimeZone" = 'UTC'
    SET "DateStyle" = 'ISO, YMD'
AS $f$
DECLARE
    f       record;
    v       jsonb;
    values_ bigint;
    written bigint;
    missed  bigint := 0;
    cur     text;
    acc     jsonb := '{}';
    def_key text;
    prev    bigint := 0;
BEGIN
    -- ADR-006-E1 E1-5: the first statement. See the header.
    IF current_setting('transaction_isolation') <> 'read committed' THEN
        RAISE EXCEPTION 'records writes must run at READ COMMITTED, not % (ADR-006-E1 E1-5)',
            current_setting('transaction_isolation')
            USING ERRCODE = 'invalid_transaction_state',
                  HINT = 'The field-index barrier (ADR-006 D9) is sound only for READ COMMITTED writers.';
    END IF;

    FOR f IN
        SELECT r.id, r.field_key, r.value_type FROM record_index_fields r
        WHERE r.tenant_id = NEW.tenant_id AND r.entity_definition_id = NEW.entity_definition_id
          AND r.state IN ('backfilling', 'ready')
    LOOP
        v := NEW.data -> f.field_key;
        IF TG_OP = 'UPDATE' THEN
            IF (OLD.data -> f.field_key) IS NOT DISTINCT FROM v THEN
                CONTINUE;
            END IF;
            CASE f.value_type
            WHEN 'text' THEN
                DELETE FROM rfv_text WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            WHEN 'num' THEN
                DELETE FROM rfv_num WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            WHEN 'ts' THEN
                DELETE FROM rfv_ts WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            WHEN 'bool' THEN
                DELETE FROM rfv_bool WHERE tenant_id = NEW.tenant_id AND record_id = NEW.id AND field_id = f.id;
            END CASE;
        END IF;
        IF v IS NULL OR jsonb_typeof(v) = 'null' THEN
            CONTINUE;
        END IF;
        CASE f.value_type
        WHEN 'text' THEN
            INSERT INTO rfv_text (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_text FROM record_field_coerce(v, 'text') c;
        WHEN 'num' THEN
            INSERT INTO rfv_num (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_num FROM record_field_coerce(v, 'num') c;
        WHEN 'ts' THEN
            INSERT INTO rfv_ts (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_ts FROM record_field_coerce(v, 'ts') c;
        WHEN 'bool' THEN
            INSERT INTO rfv_bool (tenant_id, field_id, record_id, ord, value)
            SELECT NEW.tenant_id, f.id, NEW.id, c.ord, c.value_bool FROM record_field_coerce(v, 'bool') c;
        END CASE;
        GET DIAGNOSTICS written = ROW_COUNT;
        IF jsonb_typeof(v) = 'array' THEN
            SELECT count(*) INTO values_ FROM jsonb_array_elements(v) x WHERE jsonb_typeof(x) <> 'null';
        ELSE
            values_ := 1;
        END IF;
        missed := missed + values_ - written;
    END LOOP;

    IF missed > 0 THEN
        -- Only a JSON object of whole numbers this trigger wrote is kept;
        -- anything else in the setting is discarded, never cast unchecked.
        cur := current_setting('nava.field_index_uncoerced', true);
        IF cur IS NOT NULL AND pg_input_is_valid(cur, 'jsonb') THEN
            IF jsonb_typeof(cur::jsonb) = 'object' THEN
                acc := cur::jsonb;
            END IF;
        END IF;
        def_key := NEW.entity_definition_id::text;
        IF jsonb_typeof(acc -> def_key) = 'number' THEN
            IF pg_input_is_valid(acc ->> def_key, 'bigint') THEN
                prev := (acc ->> def_key)::bigint;
            END IF;
        END IF;
        PERFORM set_config('nava.field_index_uncoerced',
            (acc || jsonb_build_object(def_key, prev + missed))::text, true);
    END IF;
    RETURN NULL;
END
$f$;
-- +goose StatementEnd
