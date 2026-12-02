-- TICK-1218 (S21d T2b; ADR-006-A3 A3-3, A3-5; TICK-1217 review): the API
-- role may change record_index_fields.slot in one way only, the operator
-- promotion's assignment.
--
-- db/grants.yaml gives UPDATE (slot) to nava_app (the T2b endpoint assigns a
-- slot) and to nava_worker (the A3-5 transitions clear it). A column grant
-- cannot say "only from ready, only together with promoting", so this BEFORE
-- trigger does. For nava_app, an UPDATE that changes slot must take a field
-- that is ready, on its side table, with no slot, to a slot and state
-- 'promoting', in the same statement. Anything else raises 42501:
--   - a slot changed on a row that is backfilling, removing, promoting or
--     demoting (a second promote racing the sweep, or a move mid-transition);
--   - a slot set without state = 'promoting' (dual-write off: px_<s> would
--     never be filled, and a later reader would trust an empty slot);
--   - a slot cleared or moved (demote frees a slot only at A3-5 step 6,
--     after px_<s> is NULL for every row of the type; that is the worker's).
-- nava_worker and the owner are not checked: the transitions are the
-- worker's, and migrations and fixtures run as the owner. The check reads
-- current_user, the role the statement runs as (SECURITY INVOKER).
--
-- The trigger fires only when slot changes (WHEN OLD.slot IS DISTINCT FROM
-- NEW.slot), so publish's state and progress writes and the worker's state
-- flips never reach it. No row is read or written: the cost is one function
-- call per slot change, which is one per promotion.

-- +goose Up

SET LOCAL lock_timeout = '5s';

-- +goose StatementBegin
CREATE FUNCTION record_index_fields_slot_guard() RETURNS trigger
    LANGUAGE plpgsql SECURITY INVOKER
    SET search_path = pg_catalog, public
AS $f$
BEGIN
    IF current_user = 'nava_app'
       AND NOT (OLD.state = 'ready' AND OLD.storage = 'side' AND OLD.slot IS NULL
                AND NEW.state = 'promoting' AND NEW.slot IS NOT NULL) THEN
        RAISE EXCEPTION 'record_index_fields: nava_app may set slot only on a ready side field with state promoting (ADR-006-A3 A3-5)'
            USING ERRCODE = 'insufficient_privilege',
                  HINT = 'Assign a slot through the operator promote route; the demote workflow clears it.';
    END IF;
    RETURN NEW;
END
$f$;
-- +goose StatementEnd

CREATE TRIGGER record_index_fields_slot_guard
    BEFORE UPDATE OF slot ON record_index_fields
    FOR EACH ROW
    WHEN (OLD.slot IS DISTINCT FROM NEW.slot)
    EXECUTE FUNCTION record_index_fields_slot_guard();

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP TRIGGER record_index_fields_slot_guard ON record_index_fields;
DROP FUNCTION record_index_fields_slot_guard();
