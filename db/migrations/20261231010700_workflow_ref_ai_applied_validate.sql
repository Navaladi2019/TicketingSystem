-- TICK-1348 (S37 P13-10): validates 20261231010500's CHECK in a transaction of
-- its own. The scan holds SHARE UPDATE EXCLUSIVE on workflow_ref, so runs start
-- and close meanwhile. It cannot fail: ai_applied is NULL in every older row.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref VALIDATE CONSTRAINT workflow_ref_ai_applied;

-- +goose Down

-- Nothing to undo: 20261231010500's Down drops it.
SELECT 1;
