package catalog

import (
	"context"
	"maps"
)

// outboxPurgeable is the deparsed USING of outbox_purge and
// outbox_purge_select since 20261227190100 (TICK-1589, ADR-021 "Keep signals
// until they are taken"): a dead row 30 days on, and a dispatched one 7 days
// on, except that a signal to an interpreter run also waits until its run took
// it or closed. A signal whose run is not found, or whose target_key does not
// end in a uuid, is never purgeable.
const outboxPurgeable = `((dead_at < (now() - '30 days'::interval)) OR ((dispatched_at < (now() - '7 days'::interval)) AND
CASE
    WHEN ((kind = 'nava.interpreter.signal'::text) AND starts_with(target_key, 'nava.interpreter:'::text)) THEN COALESCE(( SELECT ((w.closed_at IS NOT NULL) OR (outbox.target_seq <= w.signal_taken_seq))
       FROM workflow_ref w
      WHERE ((w.tenant_id = outbox.tenant_id) AND (w.outbox_id =
            CASE
                WHEN (outbox.target_key ~ '^nava\.interpreter:[0-9a-f]{8}(-[0-9a-f]{4}){3}-[0-9a-f]{12}$'::text) THEN (substr(outbox.target_key, 18))::uuid
                ELSE NULL::uuid
            END))), false)
    ELSE true
END))`

// signalTakenDue reports whether 20261227190000 has run, so the purge policies
// that it and 20261227190100 change are due. The outbox ones read
// workflow_ref.signal_taken_seq, so the column cannot be dropped without them.
// A database that stopped between the two fails the check, on purpose.
func signalTakenDue(ctx context.Context, q Querier) (bool, error) {
	cols, err := strs(ctx, q, `SELECT a.attname::text FROM pg_catalog.pg_attribute a
		WHERE a.attrelid = pg_catalog.to_regclass('public.workflow_ref') AND a.attname = 'signal_taken_seq' AND NOT a.attisdropped`)
	return len(cols) > 0, err
}

// beforeSignalTaken is allow as it was before 20261227190000: signals were
// purged by age alone, and nava_purge saw only the runs it may delete.
// PolicyProblems uses it while signalTakenDue is false, so a run that stops
// before that migration passes.
func beforeSignalTaken(allow map[string]Policy) map[string]Policy {
	out := maps.Clone(allow)
	const expired = "((dispatched_at < (now() - '7 days'::interval)) OR (dead_at < (now() - '30 days'::interval)))"
	out["public.outbox.outbox_purge"] = Policy{"DELETE", "nava_purge", expired, ""}
	out["public.outbox.outbox_purge_select"] = Policy{"SELECT", "nava_purge", expired, ""}
	out["public.workflow_ref.workflow_ref_purge_select"] = Policy{"SELECT", "nava_purge", "(closed_at < (now() - '30 days'::interval))", ""}
	return out
}
