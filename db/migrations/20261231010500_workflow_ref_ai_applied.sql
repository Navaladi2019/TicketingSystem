-- TICK-1348 (S37 P13-10; ADR-012-A3 P16, D-13-18): how many actions each AI step
-- of a failed run applied, copied to the row of the run that retries it:
-- {"<agent_run.step_id>": <applied_count>}. Ids and numbers only. NULL is "not a
-- retry", or "the failed run passed no AI step".
--
-- Written by the insert of the new run; no role updates it. nava_app and
-- nava_worker may already insert every column.
--
-- Locks: ACCESS EXCLUSIVE on workflow_ref for a catalogue change: no rewrite, no
-- scan. 20261231010700 validates the CHECK.
--
-- Down refuses while a copy exists: without it a retried run's condition on
-- "applied" would answer no.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref
    ADD COLUMN ai_applied jsonb,
    ADD CONSTRAINT workflow_ref_ai_applied CHECK (ai_applied IS NULL
        OR (retry_of IS NOT NULL AND jsonb_typeof(ai_applied) = 'object')) NOT VALID;

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM workflow_ref WHERE ai_applied IS NOT NULL) THEN
        RAISE EXCEPTION 'workflow_ref has ai_applied values: without them a retried run would take the wrong path'
            USING ERRCODE = 'object_in_use',
                  HINT = 'Wait until they are purged, 30 days after they close, or fix forward with a new migration.';
    END IF;
END
$$;
-- +goose StatementEnd

ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;

ALTER TABLE workflow_ref
    DROP CONSTRAINT workflow_ref_ai_applied,
    DROP COLUMN ai_applied;
