-- TICK-1957 (ADR-024 D7, D8, D11; ADR-024-E1 E1-5): three columns on
-- workflow_ref, and the API's right to stop a run.
--
--   needs_attention_at    Temporal keeps failing to continue this run. Only the
--                         hourly check, as nava_worker, sets and clears it.
--   starter_version_ids,  the chain of starters: the definition version and the
--   starter_step_ids      step of every run above this one, topmost first, its
--                         direct starter last. One position in both arrays is
--                         one starter. Written with the row; no role updates
--                         them. No foreign key: those runs are purged first.
--
-- NULL means the chain was not recorded, as for every run from before this
-- release, and the API hides such a run. An empty array means that no workflow
-- started it. So there is no default: it would show runs that must stay hidden.
--
-- num_nulls(VARIADIC a) counts the NULLs inside an array of any dimensions.
-- 20261230020200 validates the CHECK.
--
-- workflow_ref_update_app gave nava_app every update its column grant allowed.
-- With UPDATE on closed_at and outcome (db/grants.yaml) that would let it close
-- a run in any way, so the policy is changed in place: an open run of its own
-- tenant either stays open without an outcome, which covers taking a signal
-- number, or closes as stopped at this transaction's now(). PostgreSQL joins
-- policies with OR, so a second update policy for nava_app would undo this. It
-- applies to FOR UPDATE and FOR SHARE too: nava_app can't lock a closed run.
--
-- Locks: ACCESS EXCLUSIVE on workflow_ref for catalogue changes: no rewrite, no
-- scan. lock_timeout makes a blocked run fail and be tried again.
--
-- Down takes the two column rights back before it restores the older policy, so
-- that the two never meet.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE workflow_ref
    ADD COLUMN needs_attention_at timestamptz,
    ADD COLUMN starter_version_ids uuid[],
    ADD COLUMN starter_step_ids uuid[],
    ADD CONSTRAINT workflow_ref_starters_check CHECK (
        CASE WHEN starter_version_ids IS NULL OR starter_step_ids IS NULL
             THEN starter_version_ids IS NULL AND starter_step_ids IS NULL
             ELSE cardinality(starter_version_ids) = cardinality(starter_step_ids)
                  AND coalesce(array_ndims(starter_version_ids), 1) = 1
                  AND coalesce(array_ndims(starter_step_ids), 1) = 1
                  AND num_nulls(VARIADIC starter_version_ids) = 0
                  AND num_nulls(VARIADIC starter_step_ids) = 0 END) NOT VALID;

ALTER POLICY workflow_ref_update_app ON workflow_ref
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid AND closed_at IS NULL)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid
        AND ((closed_at IS NULL AND outcome IS NULL) OR (closed_at = now() AND outcome = 'stopped')));

-- +goose Down

SET LOCAL lock_timeout = '5s';

REVOKE UPDATE (closed_at, outcome) ON workflow_ref FROM nava_app;

ALTER POLICY workflow_ref_update_app ON workflow_ref
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

ALTER TABLE workflow_ref
    DROP CONSTRAINT workflow_ref_starters_check,
    DROP COLUMN starter_step_ids,
    DROP COLUMN starter_version_ids,
    DROP COLUMN needs_attention_at;
