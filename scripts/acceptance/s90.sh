#!/bin/sh
# S90 acceptance kit (TICK-1885, ADR-024): save, check, publish and switch off a workflow through the
# API. See docs/acceptance/S90/README.md. The Bruno folder S90-kit walks the story's six checks as
# requests; then this script reads from the database what no request shows:
#   3  after the refused publish: four versions, the fourth current, and the draft
#   4  both runs are recorded as completed, each at the end step with the expected result
#   5  a ticket created while the workflow was off booked no start; the open run ended; after
#      switching on, one start
#   6  tenant B has nothing of it, and its own ticket started nothing
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s90.sh
# About 1 minute. Needs Node.js and npm. It adds admin2@tenant-a.test and admin@tenant-b.test.
# Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S90/tools/lib.sh
trap 'rm -rf "$tmp"' EXIT

echo "== setup: run $RUN, two administrators in tenant A, one in tenant B"
setup

echo "== checks 1 to 6 through the API (docs/acceptance/guide/bruno/S90-kit)"
# The database is read also when a request fails, so one run reports everything.
if sh docs/acceptance/guide/tools/api-test.sh S90-kit --env-var "s90k_run=$RUN"; then pass "checks 1 to 6: every request answered as expected"; else fail "checks 1 to 6: a request failed, see above"; fi

echo "== check 3 in the database"
eq "check 3: four versions, 4 is current, the draft is kept, on (versions|current|drafts|on)" "$(stored "$A" "$(wf shared)")" "4|4|1|true"

echo "== check 4 in the database"
T=$(ticket "$A" approved)
wait_closed "$T"
eq "check 4: completed at the end step with the result approved" "$(ended "$T")" "$(wf approves) 1 completed end approved"
T=$(ticket "$A" refused)
wait_closed "$T"
eq "check 4: the refused change went on and completed" "$(ended "$T")" "$(wf refused) 1 completed end needs_review"

echo "== check 5 in the database"
eq "check 5: the ticket created while it was off, also now that it is on again (starts|runs)" "$(starts "$A" "$(ticket "$A" "while off")")" "0|0"
T=$(ticket "$A" "open run")
wait_closed "$T"
# signal_seq 0 on a run that still listens: the save came before the wait. Higher: a signal was booked and did not arrive.
echo "the run's signals: $(psql_su "SELECT 'signal_seq ' || signal_seq || ', listens ' || (record_changed_signal_id IS NOT NULL) FROM workflow_ref WHERE tenant_id = '$A' AND record_id = '$T'")"
eq "check 5: the run that was open completed" "$(ended "$T")" "$(wf waits) 1 completed end none"
eq "check 5: the ticket after switching on (starts|runs)" "$(starts "$A" "$(ticket "$A" "on again")")" "1|1"

echo "== check 6 in the database"
eq "check 6: tenant B has no version, workflow or draft under the key" "$(stored "$B" "$(wf shared)")" "0||0|"
T=$(ticket "$B" "tenant B")
[ -n "$T" ] || fail "check 6: tenant B's ticket was not found"
eq "check 6: tenant B's ticket of the same type started nothing (starts|runs)" "$(starts "$B" "$T")" "0|0"

[ "$bad" = 0 ] && echo "s90: PASS" || { echo "s90: FAIL"; exit 1; }
