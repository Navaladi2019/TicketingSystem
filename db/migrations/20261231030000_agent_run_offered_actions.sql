-- TICK-1354 (S38 P13-16; ADR-012-A3 "What counts as a change"): the actions an
-- agent's run may propose, asked for once before the first model call.
--
--   offered_actions   their names; empty means that none is left, and the step
--                     takes on_error
--   actions_left_out  the step lists an action that is missing here, so the step
--                     only suggests
--
-- NULL is "not asked yet". nava_worker writes both once, WHERE offered_actions
-- IS NULL, so a repeated activity reads the first answer (db/grants.yaml).
--
-- Locks: ACCESS EXCLUSIVE on agent_run for a catalogue change: no rewrite, no
-- scan. 20261231030100 validates the CHECK.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE agent_run
    ADD COLUMN offered_actions text[],
    ADD COLUMN actions_left_out boolean,
    ADD CONSTRAINT agent_run_offered_check CHECK (
        CASE WHEN offered_actions IS NULL OR actions_left_out IS NULL
             THEN offered_actions IS NULL AND actions_left_out IS NULL
             ELSE cardinality(offered_actions) <= 20
                  AND coalesce(array_ndims(offered_actions), 1) = 1
                  AND num_nulls(VARIADIC offered_actions) = 0 END) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE agent_run
    DROP CONSTRAINT agent_run_offered_check,
    DROP COLUMN actions_left_out,
    DROP COLUMN offered_actions;
