-- TICK-1357 (S39 P13-19; ADR-012-A3 P11, ADR-012-E6 E6-6): the API reads what an
-- agent said and did, for the AI run view. docs/data/ai-run-view.md has the rest.
--
--   * agent_turn_select, agent_action_select: nava_app too reads the rows of its
--     tenant. db/grants.yaml leaves out agent_action.target and
--     idempotency_key. Who may see a run is decided by internal/ai/runview.
--   * There is still no right on agent_run_key, agent_payload or
--     ai_suggestion.payload, and no new right to write.
--
-- Locks: ACCESS EXCLUSIVE on agent_turn and agent_action for a moment, to change
-- a policy.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER POLICY agent_turn_select ON agent_turn TO nava_app, nava_worker;
ALTER POLICY agent_action_select ON agent_action TO nava_app, nava_worker;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER POLICY agent_action_select ON agent_action TO nava_worker;
ALTER POLICY agent_turn_select ON agent_turn TO nava_worker;
