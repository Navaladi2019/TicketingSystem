-- TICK-1357 (S39; ADR-012-E9 E9-3): whether an AI run's workflow run is a retry.
--
-- The AI run view hides the AI step of a retried run from everyone from whom a
-- choice in the workflow is hidden. It can't ask workflow_ref.retry_of: that row
-- goes 30 days after its run closed, and the answer must stay the same.
--
-- NULL is "not recorded", and hides the run from everyone. nava_worker sets the
-- value when it inserts the row (TICK-1354), and no role updates it. The grants
-- don't change: nava_app and nava_worker already read every column, and
-- nava_worker inserts every column.
--
-- Locks: ACCESS EXCLUSIVE on agent_run for a catalogue change: no rewrite, no
-- scan.
--
-- Down refuses while a value is recorded: without it the AI runs would stay
-- hidden from everyone for good.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE agent_run ADD COLUMN is_retry boolean;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE agent_run NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM agent_run WHERE is_retry IS NOT NULL) THEN
        RAISE EXCEPTION 'agent_run has is_retry values: without them these runs would be hidden from everyone'
            USING ERRCODE = 'object_in_use', HINT = 'Fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE agent_run FORCE ROW LEVEL SECURITY;

ALTER TABLE agent_run DROP COLUMN is_retry;
