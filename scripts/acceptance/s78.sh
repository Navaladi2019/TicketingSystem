#!/bin/sh
# S78 acceptance kit (TICK-1581, ADR-019 D10, D11): publish a workflow that starts on a date.
# See docs/acceptance/S78/README.md. Walks the story's five steps and ruling C4:
#   1  trial publish: 1 contract is already due, nothing stored; then publish
#   2  the already-due contract stays untouched; one that becomes due afterwards gets renewal = due once;
#      a second workflow with include_already_due=true starts for the first contract too
#   3  a new active contract starts with its save; a draft starts nothing, also once it is active
#   4  a new end date, 30 days from now, starts the first contract once more
#   5  un-flagging end_date is 422 trigger_reference; publishing as a non-admin is 403
#   C4 when on record.updated: two edits of an active contract give two starts, a draft's edit none
# and tenant B, whose contract of the same type is just as due, sees nothing of it.
#
# No day passes in a kit run, so step 2 moves tenant A's time zone instead, through the API: from
# Etc/GMT+12 (UTC-12) to Pacific/Kiritimati (UTC+14), where the date is always at least one day
# later. The kit puts the zone back to UTC when it ends.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s78.sh
# It restarts nava-worker with NAVA_DATE_SWEEP_INTERVAL=1m and leaves it so. About 6 minutes.
# Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S78/tools/lib.sh

zone() { # <IANA name>: sets tenant A's time zone, prints the status
	call "$ADMIN" GET /api/v1/tenant/settings/time-zone >/dev/null
	etag=$(sed -n 's/^[Ee][Tt][Aa][Gg]: *//p' "$tmp/headers" | tr -d '\r')
	call "$ADMIN" PUT /api/v1/tenant/settings/time-zone "{\"time_zone\":\"$1\"}" "$etag"
}
finish() {
	st=$?
	ADMIN=$(token admin@tenant-a.test dev-only-admin-a 2>/dev/null) && [ "$(zone UTC)" = 200 ] || echo "s78: tenant A's time zone was not put back to UTC" >&2
	rm -rf "$tmp"
	exit "$st"
}
trap finish EXIT
BEFORE=Etc/GMT+12
AFTER=Pacific/Kiritimati

echo "== setup: run $RUN, both tenants, the contract type $TYPE, a 1-minute sweep"
setup
eq "setup: tenant A's time zone is $BEFORE" "$(zone "$BEFORE")" 200
make_type "$ADMIN" "$A"
make_type "$ADMIN_B" "$B"
FIRST=$(contract "$ADMIN" active "$(day "$BEFORE" 10)")
# Due tomorrow or later in $BEFORE, and today in $AFTER.
LATER=$(contract "$ADMIN" active "$(day "$AFTER" 30)")
CON_B=$(contract "$ADMIN_B" active "$(day UTC 10)")

echo "== step 1: trial publish, then publish"
WF1=s78_renewal_$RUN
eq "step 1: the trial run" "$(publish "$ADMIN" "$WF1" "$(due_workflow -P30D)" dry_run=true)" 200
eq "step 1: one contract is already due, not included" "$(json "$tmp/body" '[j.date_trigger.already_due.count, j.date_trigger.already_due.capped, j.date_trigger.included]')" "[1,false,false]"
eq "step 1: nothing is stored" "$(psql_su "SELECT count(*) FROM workflow_definitions WHERE tenant_id = '$A' AND key = '$WF1'")" 0
eq "step 1: publish" "$(publish "$ADMIN" "$WF1" "$(due_workflow -P30D)")" 201
eq "step 1: the answer: one already due, not included" "$(json "$tmp/body" '[j.date_trigger.already_due.count, j.date_trigger.included]')" "[1,false]"
DEF1=$(def_id "$A" "$WF1")
first_sweep "$A" "$DEF1"

echo "== C4: when on record.updated"
eq "C4: publish" "$(publish "$ADMIN" "s78_edited_$RUN" "$(edited_workflow)")" 201
DEF_E=$(def_id "$A" "s78_edited_$RUN")
EDITED=$(contract "$ADMIN" active "$(day "$AFTER" 400)")
DRAFT_E=$(contract "$ADMIN" draft "$(day "$AFTER" 400)")
eq "C4: first edit of an active contract" "$(edit "$ADMIN" "$EDITED" '{"title":"first edit"}')" 200
eq "C4: second edit of it" "$(edit "$ADMIN" "$EDITED" '{"title":"second edit"}')" 200
eq "C4: an edit of a draft contract" "$(edit "$ADMIN" "$DRAFT_E" '{"title":"first edit"}')" 200
eq "C4: two edits, two starts" "$(starts "$A" "$DEF_E" "$EDITED")" 2
eq "C4: the draft's edit starts nothing" "$(starts "$A" "$DEF_E" "$DRAFT_E")" 0

echo "== step 2: untouched, due later, and include_already_due"
sweeps 1 "$A" "$DEF1"
eq "step 2: the contract already due stays untouched (fired|starts|finished runs|writes)" "$(tally "$A" "$DEF1" "$FIRST")" "0|0|0|0"
eq "step 2: its renewal" "$(field "$ADMIN" "$FIRST" renewal)" none
eq "step 2: the other contract is not due yet" "$(tally "$A" "$DEF1" "$LATER")" "0|0|0|0"
sign_in
eq "step 2: a day passes (tenant A's time zone is $AFTER)" "$(zone "$AFTER")" 200
reaches 180 "$A" "$DEF1" "$LATER" "1|1|1|1"
sweeps 1 "$A" "$DEF1"
eq "step 2: the contract that became due started, once" "$(tally "$A" "$DEF1" "$LATER")" "1|1|1|1"
sign_in
eq "step 2: its renewal" "$(field "$ADMIN" "$LATER" renewal)" due
eq "step 2: the contract already due is still untouched" "$(tally "$A" "$DEF1" "$FIRST")" "0|0|0|0"
WF2=s78_renewal_all_$RUN
eq "step 2: publish a second workflow with include_already_due=true" "$(publish "$ADMIN" "$WF2" "$(due_workflow -P30D)" include_already_due=true)" 201
eq "step 2: the answer: both contracts already due, included" "$(json "$tmp/body" '[j.date_trigger.already_due.count, j.date_trigger.included]')" "[2,true]"
DEF2=$(def_id "$A" "$WF2")
reaches 180 "$A" "$DEF2" "$FIRST" "1|1|1|1"
eq "step 2: it starts for the first contract, once" "$(tally "$A" "$DEF2" "$FIRST")" "1|1|1|1"
eq "step 2: the first contract's renewal" "$(field "$ADMIN" "$FIRST" renewal)" due

echo "== step 3: saves"
sign_in
NEW=$(contract "$ADMIN" active "$(day "$AFTER" 10)")
eq "step 3: a new active contract starts with its save" "$(starts "$A" "$DEF1" "$NEW")" 1
DRAFT=$(contract "$ADMIN" draft "$(day "$AFTER" 10)")
eq "step 3: a draft starts nothing" "$(starts "$A" "$DEF1" "$DRAFT")" 0
eq "step 3: make the draft active" "$(edit "$ADMIN" "$DRAFT" '{"status":"active"}')" 200
sweeps 1 "$A" "$DEF1"
eq "step 3: the draft still starts nothing, after a sweep too" "$(starts "$A" "$DEF1" "$DRAFT")" 0
eq "step 3: the draft's renewal" "$(field "$ADMIN" "$DRAFT" renewal)" none
eq "step 3: the new contract started once" "$(starts "$A" "$DEF1" "$NEW")" 1
eq "step 3: its renewal" "$(field "$ADMIN" "$NEW" renewal)" due

echo "== step 4: a new end date"
sign_in
eq "step 4: the first contract ends 30 days from now" "$(edit "$ADMIN" "$FIRST" "{\"end_date\":\"$(day "$AFTER" 30)\"}")" 200
eq "step 4: it starts once more (second workflow)" "$(starts "$A" "$DEF2" "$FIRST")" 2
eq "step 4: and for the first workflow, whose sweep had left it alone" "$(starts "$A" "$DEF1" "$FIRST")" 1
sweeps 1 "$A" "$DEF2"
eq "step 4: a further sweep starts nothing" "$(starts "$A" "$DEF1" "$FIRST")|$(starts "$A" "$DEF2" "$FIRST")" "1|2"

echo "== step 5: refusals"
sign_in
eq "step 5: end_date no longer filterable" "$(call "$ADMIN" POST "/api/v1/entity-types/$TYPE/versions" "{\"definition\":$(definition '')}")" 422
eq "step 5: its code and pointer" "$(json "$tmp/body" 'j.code + " " + j.errors[0].pointer')" "trigger_reference /definition/schema/properties/end_date"
eq "step 5: the type is still at version 1" "$(psql_su "SELECT current_version FROM entity_definitions WHERE tenant_id = '$A' AND key = '$TYPE'")" 1
eq "step 5: Alice, not an admin, publishes" "$(publish "$ALICE" "s78_alice_$RUN" "$(due_workflow -P30D)")" 403
eq "step 5: nothing of hers is stored" "$(psql_su "SELECT count(*) FROM workflow_definitions WHERE tenant_id = '$A' AND key = 's78_alice_$RUN'")" 0

echo "== tenant B"
eq "tenant B: its due contract of the same type started nothing (fired|starts|writes)" "$(no_rows_b "$CON_B")" "0|0|0"
eq "tenant B: A's workflow does not exist for it" "$(call "$ADMIN_B" GET "/api/v1/workflow-definitions/$WF1")" 404
eq "tenant B: nor does A's contract" "$(call "$ADMIN_B" GET "/api/v1/records/$TYPE/$FIRST")" 404

[ "$bad" = 0 ] && echo "s78: PASS" || { echo "s78: FAIL"; exit 1; }
