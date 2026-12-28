-- TICK-1345 (ADR-012 D11, amending ADR-001 A.2): workflow_ref.signal_seq, the
-- number of the last signal booked for the run. Every producer that signals a
-- run takes signal_seq + 1 as its outbox row's target_seq, in one UPDATE under
-- the run's row lock (internal/outbox); a start is 0. In the release that
-- brings it, a producer that saves a record takes
-- greatest(signal_seq + 1, records.version), so an old service that still
-- writes target_seq = version and leaves the counter alone repeats no number.
--
-- Seed: an open run's counter starts at its record's version. Every number
-- written so far is a version of that record, so the next signal comes after
-- every pending one. A closed run is never signalled and stays at 0.
--
-- Locks: ADD COLUMN with a constant default rewrites nothing. The two ALTERs
-- on records and workflow_ref take ACCESS EXCLUSIVE until commit, records
-- first, the order a save takes them, so the migration waits for a save
-- instead of deadlocking with it. Reads and writes of both tables wait while
-- the seed updates one row per open run. lock_timeout makes a blocked run
-- fail and be tried again.
--
-- Tenants: the seed is one statement over every tenant. It joins a run to its
-- record on (tenant_id, id), as workflow_ref_record_fkey does. FORCE ROW LEVEL
-- SECURITY binds the owner too, so it is lifted for this transaction only; no
-- other session can see that, and a failure rolls it back.
--
-- nava_app gets UPDATE on this column alone, and nava_worker gets it too
-- (db/grants.yaml). nava_worker's policy is workflow_ref_update.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER TABLE records NO FORCE ROW LEVEL SECURITY;
ALTER TABLE workflow_ref NO FORCE ROW LEVEL SECURITY;

ALTER TABLE workflow_ref ADD COLUMN signal_seq bigint NOT NULL DEFAULT 0;

UPDATE workflow_ref w SET signal_seq = r.version
FROM records r
WHERE r.tenant_id = w.tenant_id AND r.id = w.record_id AND w.closed_at IS NULL;

ALTER TABLE workflow_ref FORCE ROW LEVEL SECURITY;
ALTER TABLE records FORCE ROW LEVEL SECURITY;

CREATE POLICY workflow_ref_update_app ON workflow_ref FOR UPDATE TO nava_app
    USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);

-- +goose Down

SET LOCAL lock_timeout = '5s';

DROP POLICY workflow_ref_update_app ON workflow_ref;
ALTER TABLE workflow_ref DROP COLUMN signal_seq;
