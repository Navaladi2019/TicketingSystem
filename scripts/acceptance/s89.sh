#!/bin/sh
# S89 acceptance kit (TICK-1959, ADR-024 D7, D8, D11): the workflow runs of a ticket, one run with its
# steps, and stopping it. See docs/acceptance/S89/README.md. The Bruno folder S89-kit walks the story's
# checks 1 to 5 as requests, and publishes every workflow; the browser part (console/e2e/s89-kit.spec.ts)
# does checks 1 to 4 on screen; and this script does what neither can:
#   3  for the run stopped by a request and the one stopped on screen: the ticket still has the version
#      it had after the change, and one audit entry names the stop
#   5  the run that tenant B and the requester tried to stop is open, with no audit entry
#   6  a run is ended in Temporal, as with Terminate in its UI. Once its wait has been over for a
#      minute, the run check (every minute here, not every hour) shows it as stopped. A run that still
#      waits for a later time isn't asked about, and stays as it is (ADR-024 D7)
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose
# nava-core embeds this branch's console, and Chromium installed (make console-browsers
# CONSOLE_BROWSERS=chromium):
#   sh scripts/acceptance/s89.sh
# About 4 minutes. Needs Node.js and npm. Screenshots: S89_EVIDENCE (default docs/acceptance/S89/evidence). It adds admin2@tenant-a.test, hr@tenant-a.test and
# admin@tenant-b.test, restarts nava-worker with NAVA_RUN_CHECK_INTERVAL=1m and starts temporal-ui,
# and leaves them so.
# Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S89/tools/lib.sh
trap 'rm -rf "$tmp"' EXIT

echo "== setup: run $RUN, the kit's users, a run check every minute"
setup

echo "== checks 1 to 5 through the API (docs/acceptance/guide/bruno/S89-kit)"
# The rest is done also when a request fails, so one run reports everything.
if sh docs/acceptance/guide/tools/api-test.sh S89-kit --env-var "s89k_run=$RUN"; then pass "checks 1 to 5: every request answered as expected"; else fail "checks 1 to 5: a request failed, see above"; fi

echo "== checks 1 to 4 on screen"
screen "check 1 on screen: three workflows, newest first; Alice sees no step, time or reason" @three "$(ticket "three runs")"
screen "check 2 on screen: the failed run, its steps, times and reason" @failed "$(ticket "three runs")"
sign_in
S3=$(new_ticket "stopped on screen" wait)
C3=$(new_ticket "not stopped, beside the screen" wait)
wait_waiting "$(run_of "$S3")"
wait_waiting "$(run_of "$C3")"
screen "check 3 on screen: stopped, and a second stop says it had already ended" @stop "$S3"
sign_in
eq "check 3 on screen: the ticket before the change (version, outcome)" "$(content "$S3")" "1 none"
eq "check 3 on screen: change it, which is what the workflow waited for" "$(change "$S3")" 200
eq "check 3 on screen: change the other ticket in the same way" "$(change "$C3")" 200
wait_for 90 "SELECT data->>'outcome' IS NOT NULL FROM records WHERE tenant_id = '$A' AND id = '$C3'" || true
eq "check 3 on screen: the run nobody stopped went on and wrote (version, outcome)" "$(content "$C3")" "3 went on"
screen "check 3 on screen: the changed ticket shows the run as stopped, and nothing written" @changed "$S3"
screen "check 4 on screen: the steps after the branch and the other workflow are hidden" @salary "$(ticket pay)"

echo "== check 6: end a run in Temporal"
sign_in
T6=$(new_ticket "ended in Temporal" pause)
R6=$(run_of "$T6")
wait_waiting "$R6"
end_in_temporal "$R6"
eq "check 6: right after it, nothing has told the platform" "$(page "$R6")" "waiting pause:current true"
L6=$(new_ticket "ended while it waits for days" wait)
RL=$(run_of "$L6")
wait_waiting "$RL"
end_in_temporal "$RL"
wait_for 120 "SELECT wait_until < now() FROM workflow_ref WHERE outbox_id = '$R6'" || fail "check 6: the wait of 45 seconds is not over"
eq "check 6: its wait is over, and it is still open" "$(psql_su "SELECT closed_at IS NULL FROM workflow_ref WHERE outbox_id = '$R6'")" t
start_check
wait_for 300 "SELECT closed_at IS NOT NULL FROM workflow_ref WHERE outbox_id = '$R6'" || fail "check 6: no run check closed the run within 300 s"
sign_in
eq "check 6: the run's page after the check" "$(page "$R6")" "stopped pause:stopped false"
eq "check 6: the ticket's list" "$(listed "$T6")" stopped
eq "check 6: it wrote nothing to the ticket (version, outcome)" "$(content "$T6")" "1 none"
eq "check 6: no person stopped it, so no audit entry says so" "$(stops "$R6")" 0
eq "check 6: the run that still waits two days is not asked about" "$(page "$RL")" "waiting hold:current true"
eq "check 6: an administrator can stop that one" "$(call "$ADMIN" POST "/api/v1/workflow-runs/$RL:stop")" 200
eq "check 6: and it shows so" "$(page "$RL")" "stopped hold:stopped false"

echo "== check 3 in the database, minutes after the change"
T3=$(ticket stopped)
eq "check 3: the ticket of the stopped run is as the change left it (version, outcome)" "$(content "$T3")" "2 none"
eq "check 3: the run nobody stopped did write (version, outcome)" "$(content "$(ticket "not stopped")")" "3 went on"
eq "check 3: one audit entry for two attempts" "$(stops "$(run_of "$T3")")" 1

eq "check 3 on screen: the ticket is as the change left it (version, outcome)" "$(content "$S3")" "2 none"
eq "check 3 on screen: one audit entry for two attempts" "$(stops "$(run_of "$S3")")" 1

echo "== check 5 in the database"
R5=$(run_of "$(ticket requester)")
eq "check 5: the run the others tried to stop is open, without an audit entry (open|entries)" "$(psql_su "SELECT closed_at IS NULL FROM workflow_ref WHERE outbox_id = '$R5'")|$(stops "$R5")" "t|0"
eq "check 5: tenant B has no run on a ticket of the kit's type" "$(psql_su "SELECT count(*) FROM workflow_ref r JOIN records x ON x.id = r.record_id JOIN entity_definitions d ON d.tenant_id = x.tenant_id AND d.id = x.entity_definition_id WHERE r.tenant_id = '$B' AND d.key = '$TYPE'")" 0

[ "$bad" = 0 ] && echo "s89: PASS" || { echo "s89: FAIL"; exit 1; }
