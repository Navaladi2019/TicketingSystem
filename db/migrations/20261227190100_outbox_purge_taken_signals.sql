-- TICK-1589 (ADR-021 "Keep signals until they are taken"): the outbox purge
-- policies keep a signal until its run took it.
--
-- nava_purge deletes a signal to an interpreter run 7 days after dispatch only
-- if the run took it (target_seq <= signal_taken_seq) or is closed. A signal
-- whose run it does not find, or whose target_key does not end in a uuid, is
-- kept; the key's shape is tested before the cast, so it raises no error. Every
-- other row, and a dead row, is deleted as before. The subqueries are scalar,
-- not EXISTS, so that each is one index lookup and never a hashed full scan.
--
-- Locks: ACCESS EXCLUSIVE on outbox for two catalogue changes, no scan. The
-- policies name workflow_ref, which takes only ACCESS SHARE on it, so a save
-- that holds outbox or workflow_ref never waits in a circle with this. They
-- read workflow_ref.signal_taken_seq, which 20261227190000 adds. The two are
-- separate files, and so separate transactions, because one that locked both
-- tables could deadlock with a save that starts a run. Until this one has run,
-- migrate.Run does not pass: the policy check expects these policies as soon as
-- the column exists.

-- +goose Up

SET LOCAL lock_timeout = '5s';

ALTER POLICY outbox_purge_select ON outbox
    USING (dead_at < now() - interval '30 days'
        OR (dispatched_at < now() - interval '7 days' AND CASE
            WHEN kind = 'nava.interpreter.signal' AND starts_with(target_key, 'nava.interpreter:') THEN
                COALESCE((SELECT w.closed_at IS NOT NULL OR outbox.target_seq <= w.signal_taken_seq
                          FROM workflow_ref w
                          WHERE w.tenant_id = outbox.tenant_id
                            AND w.outbox_id = CASE WHEN outbox.target_key ~ '^nava\.interpreter:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                                                   THEN substr(outbox.target_key, 18)::uuid END), false)
            ELSE true END));
ALTER POLICY outbox_purge ON outbox
    USING (dead_at < now() - interval '30 days'
        OR (dispatched_at < now() - interval '7 days' AND CASE
            WHEN kind = 'nava.interpreter.signal' AND starts_with(target_key, 'nava.interpreter:') THEN
                COALESCE((SELECT w.closed_at IS NOT NULL OR outbox.target_seq <= w.signal_taken_seq
                          FROM workflow_ref w
                          WHERE w.tenant_id = outbox.tenant_id
                            AND w.outbox_id = CASE WHEN outbox.target_key ~ '^nava\.interpreter:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'
                                                   THEN substr(outbox.target_key, 18)::uuid END), false)
            ELSE true END));

-- +goose Down

SET LOCAL lock_timeout = '5s';

ALTER POLICY outbox_purge ON outbox
    USING (dispatched_at < now() - interval '7 days' OR dead_at < now() - interval '30 days');
ALTER POLICY outbox_purge_select ON outbox
    USING (dispatched_at < now() - interval '7 days' OR dead_at < now() - interval '30 days');
