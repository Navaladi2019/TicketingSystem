#!/bin/sh
# stack-case: job=stack-stories order=64 mode=serial
# P19-08 (TICK-1581, ADR-019 D10, D11): a date trigger end to end on the running stack, from
# publish to sweep, relay, workflow and the changed record, with nava-worker sweeping every minute.
#   1. Tenants A and B, both on UTC, publish the same trigger with include_already_due=true.
#      A's contract was due yesterday, B's is due in 3 days, so a midnight during the run changes
#      nothing. After two finished sweeps A has one fired row, one start row, one finished run and
#      one write; B has none.
#   2. when on updates (ruling C4): a record.updated workflow with status = active starts on each
#      of two edits of an active contract and on no edit of a draft.
#   3. With nava-worker and nava-relay stopped, a second due contract is loaded with SQL, so no
#      save starts it. Once both run again it fires once, and the first contract stays at once.
# In stack-stories, so not on the stack of s11b_workflows, which checks that tenant B has no workflow
# definition. Order 64: after console_e2e (32). Serial: it recreates nava-worker and stops the relay; the worker gets its
# default interval back on exit. About 4 minutes. Needs Node.js.
set -eu
. "$(dirname "$0")/../case-env.sh"
. docs/acceptance/S78/tools/lib.sh
restore() {
	st=$?
	rm -rf "$tmp"
	unset NAVA_DATE_SWEEP_INTERVAL
	dc up -d --no-deps --wait --wait-timeout 180 nava-worker nava-relay >/dev/null 2>&1 || { echo "FAIL nava-worker and nava-relay not restored"; [ "$st" -ne 0 ] || st=1; }
	exit "$st"
}
trap restore EXIT

setup
eq "both tenants are on UTC" "$(psql_su "SELECT string_agg(time_zone, ',') FROM tenants WHERE id IN ('$A', '$B')")" "UTC,UTC"
make_type "$ADMIN" "$A"
make_type "$ADMIN_B" "$B"

echo "== 1: publish in both tenants, two sweeps"
YESTERDAY=$(day UTC -1)
DUE=$(contract "$ADMIN" active "$YESTERDAY")
NOT_DUE=$(contract "$ADMIN_B" active "$(day UTC 3)")
WF=s78_due_$RUN
eq "1: tenant A publishes" "$(publish "$ADMIN" "$WF" "$(due_workflow P0D)" include_already_due=true)" 201
eq "1: tenant A: one is already due, and included" "$(json "$tmp/body" '[j.date_trigger.already_due.count, j.date_trigger.included]')" "[1,true]"
eq "1: tenant B publishes" "$(publish "$ADMIN_B" "$WF" "$(due_workflow P0D)" include_already_due=true)" 201
eq "1: tenant B: none is due" "$(json "$tmp/body" 'j.date_trigger.already_due.count')" 0
DEF_A=$(def_id "$A" "$WF")
DEF_B=$(def_id "$B" "$WF")
first_sweep "$A" "$DEF_A"
first_sweep "$B" "$DEF_B"

echo "== 2: when on updates, before the second sweep"
eq "2: publish the record.updated workflow" "$(publish "$ADMIN" "s78_edited_$RUN" "$(edited_workflow)")" 201
DEF_E=$(def_id "$A" "s78_edited_$RUN")
EDITED=$(contract "$ADMIN" active "$(day UTC 400)")
DRAFT=$(contract "$ADMIN" draft "$(day UTC 400)")
eq "2: first edit of the active contract" "$(edit "$ADMIN" "$EDITED" '{"title":"first edit"}')" 200
eq "2: second edit of it" "$(edit "$ADMIN" "$EDITED" '{"title":"second edit"}')" 200
eq "2: an edit of the draft" "$(edit "$ADMIN" "$DRAFT" '{"title":"first edit"}')" 200
reaches 60 "$A" "$DEF_E" "$EDITED" "0|2|2|0"
eq "2: two edits, two starts (fired|starts|runs|writes)" "$(tally "$A" "$DEF_E" "$EDITED")" "0|2|2|0"
eq "2: the draft's edit starts nothing" "$(tally "$A" "$DEF_E" "$DRAFT")" "0|0|0|0"

sweeps 1 "$A" "$DEF_A"
sweeps 1 "$B" "$DEF_B"
reaches 60 "$A" "$DEF_A" "$DUE" "1|1|1|1"
eq "1: tenant A's contract, once (fired|starts|runs|writes)" "$(tally "$A" "$DEF_A" "$DUE")" "1|1|1|1"
eq "1: the record was changed" "$(field "$ADMIN" "$DUE" renewal)" due
eq "1: tenant B's contract, nothing" "$(tally "$B" "$DEF_B" "$NOT_DUE")" "0|0|0|0"
eq "1: tenant B has no start row and no fired row of this type" "$(psql_su "SELECT (SELECT count(*) FROM date_trigger_fired WHERE tenant_id = '$B') || '|' || (SELECT count(*) FROM outbox o JOIN records r ON r.tenant_id = o.tenant_id AND r.id = (o.payload->>'record_id')::uuid JOIN entity_definitions d ON d.tenant_id = r.tenant_id AND d.id = r.entity_definition_id WHERE o.tenant_id = '$B' AND o.kind = 'nava.interpreter' AND d.key = '$TYPE')")" "0|0"

echo "== 3: worker and relay stopped, a due contract loaded with SQL, both started again"
dc stop nava-worker nava-relay >/dev/null 2>&1 || die "could not stop nava-worker and nava-relay"
LOADED=$(uuid)
psql_su "BEGIN;
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state, created_by, created_at, updated_at, data, causation_origin_id, causation_depth)
	SELECT tenant_id, '$LOADED', 1, entity_definition_id, schema_version, '${PREFIX}9000001', state, created_by, now(), now(),
		jsonb_build_object('title', 'loaded with SQL', 'state', 'open', 'status', 'active', 'end_date', '$YESTERDAY'), '$LOADED', 0
	FROM records WHERE tenant_id = '$A' AND id = '$DUE';
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source)
	VALUES ('$A', gen_random_uuid(), 'record', 'create', 'record', '$LOADED', 1, 'system', 'system');
COMMIT;" || die "could not load the second contract"
eq "3: nothing starts while they are stopped" "$(tally "$A" "$DEF_A" "$LOADED")" "0|0|0|0"
dc up -d --no-deps --wait --wait-timeout 180 nava-worker nava-relay >/dev/null 2>&1 || die "could not start nava-worker and nava-relay"
reaches 180 "$A" "$DEF_A" "$LOADED" "1|1|1|1"
sweeps 1 "$A" "$DEF_A"
eq "3: the loaded contract, once" "$(tally "$A" "$DEF_A" "$LOADED")" "1|1|1|1"
eq "3: the first contract, still once" "$(tally "$A" "$DEF_A" "$DUE")" "1|1|1|1"
eq "3: tenant B's contract, still nothing" "$(tally "$B" "$DEF_B" "$NOT_DUE")" "0|0|0|0"

[ "$bad" = 0 ] || { echo "s78_date_triggers: FAIL"; exit 1; }
echo "s78_date_triggers: PASS"
