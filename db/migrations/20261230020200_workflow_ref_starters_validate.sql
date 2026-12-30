-- TICK-1957: validates 20261230020000's CHECK in a transaction of its own. The
-- scan runs under SHARE UPDATE EXCLUSIVE, so runs start and close meanwhile. A
-- CHECK's scan ignores row-level security, so it reads every tenant's rows. It
-- cannot fail: the CHECK already held for every row written since, and in every
-- older row both arrays are NULL.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref VALIDATE CONSTRAINT workflow_ref_starters_check;

-- +goose Down

-- Nothing to undo: 20261230020000's Down drops it.
SELECT 1;
