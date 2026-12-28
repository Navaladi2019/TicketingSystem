#!/bin/sh
# S36 acceptance kit (TICK-1346, ADR-012 D11, ADR-021, ADR-024 D6, D7): running workflows number their
# signals and save their position, and a failed one says so. See docs/acceptance/S36/README.md. Walks the story's checks:
#   1  three quick saves wake the waiting workflow three times, in the order of the saves
#   2  a signal enqueued right after the start is delivered after it
#   3  a run from before the migration gets its pending signal first, then the new ones
#   4  a save answers as before S36: same members, version up by one
#   5  while a workflow waits, its row shows its step, the end of the wait and its version; after the
#      next wake-up, the new step and the number of the signal it took
#   6  purge keeps a signal sent 8 days ago until its workflow has taken it
#   7  a workflow that writes a refused value closes as failed, with its step and reason
# and tenant B, whose own workflow waits meanwhile, is woken by none of it.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s36.sh
# It starts temporal-ui, stops nava-relay for a few seconds in checks 2 and 3 and nava-worker in check
# 6, and restarts nava-purge.
# Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S36/tools/lib.sh
finish() {
	st=$?
	dc start nava-relay nava-worker >/dev/null 2>&1 || echo "s36: nava-relay or nava-worker was not started again" >&2
	rm -rf "$tmp"
	exit "$st"
}
trap finish EXIT

echo "== setup: run $RUN, both tenants, the type $TYPE and its workflows"
setup
make_incident_type "$ADMIN" "$A"
make_incident_type "$ADMIN_B" "$B"
eq "setup: publish the waiting workflow" "$(publish "$ADMIN" "s36_waits_$RUN" "$(waits_workflow)")" 201
eq "setup: publish the failing workflow" "$(publish "$ADMIN" "s36_fails_$RUN" "$(fails_workflow)")" 201
eq "setup: publish the waiting workflow in tenant B" "$(publish "$ADMIN_B" "s36_waits_$RUN" "$(waits_workflow)")" 201
INC_B=$(incident "$ADMIN_B" waits)
RUN_B=$(run_of "$B" "$INC_B")
wait_waiting "$RUN_B"

echo "== check 1: three saves within a second"
INC=$(incident "$ADMIN" waits)
R1=$(run_of "$A" "$INC")
wait_waiting "$R1"
eq "check 1: three saves" "$(save_three "$ADMIN" "$INC")" "200 200 200"
eq "check 1: within a second" "$(psql_su "SELECT max(created_at) - min(created_at) < interval '1 second' FROM outbox WHERE target_key = 'nava.interpreter:$R1' AND kind = '$SIGNAL'")" t
wait_closed "$R1"
# The dedupe key ends in the version that the save gave the ticket.
SAVES=$(psql_su "SELECT string_agg(id::text, ' ' ORDER BY split_part(dedupe_key, ':', 3)::bigint) FROM outbox WHERE target_key = 'nava.interpreter:$R1' AND kind = '$SIGNAL'")
eq "check 1: one signal per save" "$(signals "$R1")" 3
eq "check 1: their numbers rise with the saves" "$(psql_su "SELECT bool_and(up) FROM (SELECT target_seq > lag(target_seq, 1, 0::bigint) OVER (ORDER BY split_part(dedupe_key, ':', 3)::bigint) AS up FROM outbox WHERE target_key = 'nava.interpreter:$R1' AND kind = '$SIGNAL') s")" t
eq "check 1: the workflow history shows the three wakes in the order of the saves" "$(wakes "$A" "$R1")" "$SAVES"
eq "check 1: nothing dead or undelivered" "$(undelivered "$R1")" 0
eq "check 1: the workflow completed" "$(psql_su "SELECT outcome FROM workflow_ref WHERE outbox_id = '$R1'")" completed

echo "== check 2: a signal right after the start"
sign_in
relay stop
INC2=$(incident "$ADMIN" waits)
R2=$(run_of "$A" "$INC2")
S2=$(direct_signal "$A" "$R2")
eq "check 2: the start is 0 and the signal 1, both written before anything is sent" "$(psql_su "SELECT string_agg(target_seq || ':' || (dispatched_at IS NULL), ' ' ORDER BY target_seq) FROM outbox WHERE id IN ('$R2', '$S2')")" "0:true 1:true"
relay start
wait_for 60 "SELECT dispatched_at IS NOT NULL OR dead_at IS NOT NULL FROM outbox WHERE id = '$S2'" || true
eq "check 2: nothing dead or undelivered" "$(undelivered "$R2")" 0
eq "check 2: the signal went out after the start" "$(psql_su "SELECT (SELECT dispatched_at FROM outbox WHERE id = '$R2') <= (SELECT dispatched_at FROM outbox WHERE id = '$S2')")" t
eq "check 2: the workflow received it" "$(wakes "$A" "$R2")" "$S2"

echo "== check 3: a run from before the migration"
sign_in
INC3=$(incident "$ADMIN" waits)
R3=$(run_of "$A" "$INC3")
wait_waiting "$R3"
relay stop
eq "check 3: the save whose signal stays pending" "$(save "$ADMIN" "$INC3" 1 old)" 200
# What the release before S36 leaves: the signal carries the ticket's version and the run has no
# counter. Then the migration's own seed statement, for this run.
OLD=$(psql_su "UPDATE outbox SET target_seq = (SELECT version FROM records WHERE tenant_id = '$A' AND id = '$INC3') WHERE target_key = 'nava.interpreter:$R3' AND kind = '$SIGNAL' RETURNING id")
psql_su "UPDATE workflow_ref SET signal_seq = 0 WHERE outbox_id = '$R3'"
psql_su "UPDATE workflow_ref w SET signal_seq = r.version FROM records r WHERE r.tenant_id = w.tenant_id AND r.id = w.record_id AND w.closed_at IS NULL AND w.outbox_id = '$R3'"
eq "check 3: the run is as the migration leaves it (counter, number of the pending signal)" "$(psql_su "SELECT w.signal_seq || ' ' || o.target_seq FROM workflow_ref w, outbox o WHERE w.outbox_id = '$R3' AND o.id = '$OLD'")" "2 2"
DIRECT=$(direct_signal "$A" "$R3")
eq "check 3: a new save" "$(save "$ADMIN" "$INC3" 2 new)" 200
NEW=$(psql_su "SELECT id FROM outbox WHERE target_key = 'nava.interpreter:$R3' AND kind = '$SIGNAL' AND id NOT IN ('$OLD', '$DIRECT')")
relay start
wait_closed "$R3"
eq "check 3: the pending signal arrives first, then the new ones" "$(wakes "$A" "$R3")" "$OLD $DIRECT $NEW"
eq "check 3: nothing dead or undelivered" "$(undelivered "$R3")" 0

echo "== check 4: a save's answer"
sign_in
MEMBERS=created_at,data,id,number,schema_version,state,updated_at,version
for flow in none waits; do
	INC4=$(incident "$ADMIN" "$flow")
	[ "$flow" = none ] || wait_waiting "$(run_of "$A" "$INC4")"
	eq "check 4: a save, workflow: $flow" "$(save "$ADMIN" "$INC4" 1 changed)" 200
	eq "check 4: its members" "$(json "$tmp/body" 'Object.keys(j).sort().join()')" "$MEMBERS"
	eq "check 4: its version is one up" "$(json "$tmp/body" j.version)" 2
	eq "check 4: its ETag" "$(sed -n 's/^[Ee][Tt][Aa][Gg]: *//p' "$tmp/headers" | tr -d '\r')" 'W/"2"'
done

echo "== check 5: the saved position"
sign_in
INC5=$(incident "$ADMIN" waits)
R5=$(run_of "$A" "$INC5")
wait_waiting "$R5"
eq "check 5: while it waits: step, number of the signal taken" "$(position "$R5")" "wait1 0"
eq "check 5: the wait ends a day after it began" "$(psql_su "SELECT wait_until > now() + interval '1 day' - interval '5 minutes' AND wait_until <= now() + interval '1 day' FROM workflow_ref WHERE outbox_id = '$R5'")" t
eq "check 5: its definition and version are the published ones" "$(psql_su "SELECT w.definition_version_id = v.id AND w.definition_id = v.definition_id FROM workflow_ref w, workflow_definition_versions v JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id AND d.current_version = v.version
	WHERE w.outbox_id = '$R5' AND v.tenant_id = '$A' AND d.key = 's36_waits_$RUN'")" t
END1=$(psql_su "SELECT wait_until FROM workflow_ref WHERE outbox_id = '$R5'")
eq "check 5: the save that wakes it" "$(save "$ADMIN" "$INC5" 1 one)" 200
SEQ5=$(psql_su "SELECT target_seq FROM outbox WHERE target_key = 'nava.interpreter:$R5' AND kind = '$SIGNAL'")
wait_step_is "$R5" wait2
eq "check 5: after the wake-up: the new step, the number of the signal it took" "$(position "$R5")" "wait2 $SEQ5"
eq "check 5: and a new end of the wait" "$(psql_su "SELECT wait_until > '$END1' FROM workflow_ref WHERE outbox_id = '$R5'")" t

echo "== check 6: purge keeps a signal until it is taken"
sign_in
INC6=$(incident "$ADMIN" waits)
R6=$(run_of "$A" "$INC6")
wait_waiting "$R6"
dc stop nava-worker >/dev/null 2>&1 || die "could not stop nava-worker"
eq "check 6: a save while no worker runs" "$(save "$ADMIN" "$INC6" 1 one)" 200
S6=$(psql_su "SELECT id FROM outbox WHERE target_key = 'nava.interpreter:$R6' AND kind = '$SIGNAL'")
wait_for 60 "SELECT dispatched_at IS NOT NULL FROM outbox WHERE id = '$S6'" || fail "check 6: the signal was not sent within 60 s"
# The start of check 1's finished run gets the same age. Purge must delete it, which shows that purge ran.
psql_su "UPDATE outbox SET created_at = created_at - interval '8 days', dispatched_at = dispatched_at - interval '8 days' WHERE id IN ('$S6', '$R1')"
dc restart nava-purge >/dev/null 2>&1 || die "could not restart nava-purge"
wait_for 60 "SELECT NOT EXISTS (SELECT 1 FROM outbox WHERE id = '$R1')" || fail "check 6: purge did not delete another sent row of the same age within 60 s"
eq "check 6: sent 8 days ago and not taken: still there after a purge run (signal|taken)" "$(psql_su "SELECT count(*) || '|' || (SELECT signal_taken_seq FROM workflow_ref WHERE outbox_id = '$R6') FROM outbox WHERE id = '$S6'")" "1|0"
dc start nava-worker >/dev/null 2>&1 || die "could not start nava-worker"
wait_step_is "$R6" wait2
dc restart nava-purge >/dev/null 2>&1 || die "could not restart nava-purge"
wait_for 60 "SELECT NOT EXISTS (SELECT 1 FROM outbox WHERE id = '$S6')" || true
eq "check 6: once taken, purge deletes it, while the workflow goes on waiting (signal|open)" "$(psql_su "SELECT (SELECT count(*) FROM outbox WHERE id = '$S6') || '|' || (closed_at IS NULL) FROM workflow_ref WHERE outbox_id = '$R6'")" "0|true"

echo "== check 7: a workflow that fails"
sign_in
INC7=$(incident "$ADMIN" fails)
R7=$(run_of "$A" "$INC7")
wait_waiting "$R7"
eq "check 7: the save that wakes it" "$(save "$ADMIN" "$INC7" 1 one)" 200
wait_closed "$R7"
eq "check 7: outcome, failed step and reason" "$(psql_su "SELECT w.outcome || ' ' || s.key || ' ' || w.failure_code FROM workflow_ref w
	JOIN outbox o ON o.tenant_id = w.tenant_id AND o.id = w.outbox_id
	JOIN workflow_definition_versions v ON v.tenant_id = o.tenant_id AND v.id = (o.payload->>'definition_version_id')::uuid,
	jsonb_each_text(v.step_ids) s WHERE w.outbox_id = '$R7' AND s.value = w.failed_step_id::text")" "failed bad validation"
eq "check 7: the refused value was not written" "$(field "$ADMIN" "$INC7" result)" none
eq "check 7: the next save" "$(save "$ADMIN" "$INC7" 2 two)" 200
eq "check 7: it writes no signal for the failed run" "$(signals "$R7")" 1

echo "== tenant B"
eq "tenant B: its waiting run has its own start and nothing else (rows|counter|open)" "$(psql_su "SELECT (SELECT string_agg(kind || ':' || target_seq, ' ' ORDER BY target_seq) FROM outbox WHERE target_key = 'nava.interpreter:$RUN_B') || '|' || signal_seq || '|' || (closed_at IS NULL) FROM workflow_ref WHERE outbox_id = '$RUN_B'")" "nava.interpreter:0|0|true"
eq "tenant B: its position did not move (step, signal taken)" "$(position "$RUN_B")" "wait1 0"
eq "tenant B: A's incident does not exist for it" "$(call "$ADMIN_B" GET "/api/v1/records/$TYPE/$INC")" 404
eq "tenant B: nor can it save it" "$(save "$ADMIN_B" "$INC" 4 stolen)" 404
eq "tenant B: which wrote nothing" "$(psql_su "SELECT version FROM records WHERE tenant_id = '$A' AND id = '$INC'")" 4

[ "$bad" = 0 ] && echo "s36: PASS" || { echo "s36: FAIL"; exit 1; }
