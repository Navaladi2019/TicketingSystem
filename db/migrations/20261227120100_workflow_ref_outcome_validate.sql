-- TICK-1676: validates the previous migration's CHECKs in a transaction of its
-- own. The scan runs under SHARE UPDATE EXCLUSIVE, so runs start and close
-- meanwhile. A CHECK's scan ignores row-level security, so it reads every
-- tenant's rows. It cannot fail: every older row has the three columns empty.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref VALIDATE CONSTRAINT workflow_ref_outcome_check;
ALTER TABLE workflow_ref VALIDATE CONSTRAINT workflow_ref_failure_check;

-- +goose Down

-- Nothing to undo: the previous migration's Down drops both.
SELECT 1;
