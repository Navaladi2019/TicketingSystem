-- TICK-1354 (S38 P13-16): validates 20270102043000's CHECK in a transaction of
-- its own. The scan holds SHARE UPDATE EXCLUSIVE on agent_run, so runs start and
-- end meanwhile. It cannot fail: both columns are NULL in every older row.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE agent_run VALIDATE CONSTRAINT agent_run_offered_check;

-- +goose Down

-- Nothing to undo: 20270102043000's Down drops it.
SELECT 1;
