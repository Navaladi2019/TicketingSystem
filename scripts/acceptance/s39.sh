#!/bin/sh
# S39 acceptance kit (TICK-1358, ADR-012 D10, ADR-012-A3 P11): what an AI run read, said, did and cost, and who
# sees it. See docs/acceptance/S39/README.md. It makes three administrators of tenant A, a ticket type and five
# tickets, writes one AI run on each into the database (docs/acceptance/S39/seed), and runs the Bruno folder
# S39-kit, which does the story's five checks. This script does what requests can't:
#   3  the workflow run's own row goes, as 30 days after its end: the AI run's answers stay the same
#   5  a stored turn is changed; before that, the same run had chain_verified true
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s39.sh                   # all checks, about a minute
#   sh scripts/acceptance/s39.sh tamper <AI run>   # change a stored turn of a run, for the checks by hand
# Needs Go, Node.js and npm. It adds admin2@tenant-a.test, admin@tenant-b.test and other-<run>@tenant-a.test, and
# leaves them. Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S39/tools/lib.sh
trap 'rm -rf "$tmp"' EXIT

if [ "${1:-}" = tamper ]; then
	case ${2:-} in '' | *[!0-9a-f-]*) die "usage: s39.sh tamper <AI run>" ;; esac
	[ "$(tamper "$2")" = "$2" ] || die "no AI run $2 with two turns"
	echo "s39: changed the second turn of $2"
	exit 0
fi

echo "== setup: run $RUN, the users, the tickets and the AI runs"
setup
all_sign_in
tickets
ai_runs
eq "setup: five AI runs, all ended, with two turns each (runs|ended|turns)" \
	"$(psql_su "SELECT count(*) || '|' || count(closed_at) || '|' || (SELECT count(*) FROM agent_turn WHERE run_id::text LIKE '$RUN-0039-%') FROM agent_run WHERE id::text LIKE '$RUN-0039-%'")" "5|5|10"

echo "== check 5: change a stored turn"
T=$(id 15)
eq "check 5: before the change, chain_verified" "$(verified "$T")" true
eq "check 5: the kit changes one number of one turn" "$(tamper "$T")" "$T"

echo "== checks 1 to 5 through the API (docs/acceptance/guide/bruno/S39-kit)"
# The rest is done also when a request fails, so one run reports everything.
if sh docs/acceptance/guide/tools/api-test.sh S39-kit --env-var "s39k_run=$RUN" --env-var "s39k_at=$AT" \
	--env-var "s39k_other_username=$OTHER_NAME" --env-var "s39k_other_password=$OTHER_PASSWORD" \
	--env-var "s39k_accepted=$(ticket accepted)" --env-var "s39k_rejected=$(ticket rejected)" \
	--env-var "s39k_admin_name=$(psql_su "SELECT display_name FROM principals WHERE tenant_id = '$A' AND id = '$ADMIN_ID'")" \
	--env-var "s39k_head=$(psql_su "SELECT encode(chain_head, 'hex') FROM agent_run WHERE id = '$(id 11)'")"; then
	pass "checks 1 to 5: every request answered as expected"
else
	fail "checks 1 to 5: a request failed, see above"
fi

echo "== check 3: the workflow run's own row goes, as 30 days after its end"
all_sign_in
before=$(answers "$(id 13)" "$(id 23)")
eq "check 3: delete it" "$(psql_su "DELETE FROM workflow_ref WHERE tenant_id = '$A' AND outbox_id = '$(id 23)' RETURNING outbox_id")" "$(id 23)"
eq "check 3: the workflow run's page is gone" "$(call "$ADMIN" GET "/api/v1/workflow-runs/$(id 23)")" 404
if [ "$(answers "$(id 13)" "$(id 23)")" = "$before" ] && [ "$(echo "$before" | grep -c '^200 ')" = 4 ]; then
	pass "check 3: the AI run and the list answer both administrators as before"
else
	fail "check 3: the AI run's answers changed: $before"
fi

echo "== the answers, for the record"
show "check 1, the administrator" "$ADMIN" "$AI/$(id 11)"
show "check 2, the administrator who can't read the salary, the accepted run" "$SECOND" "$AI/$(id 11)"
show "check 2, the same, the rejected run" "$SECOND" "$AI/$(id 12)"
show "check 2, the same, the accepted run's workflow run" "$SECOND" "/api/v1/workflow-runs/$(id 21)"
show "check 2, the same, the ticket's decisions" "$SECOND" "/api/v1/records/$TYPE/$(ticket accepted)/decisions"
show "check 3, the administrator" "$ADMIN" "$AI/$(id 13)"
show "check 4, the administrator" "$ADMIN" "$AI?workflow_id=$(id 24)"
show "check 5, tenant B's administrator" "$ADMIN_B" "$AI/$(id 11)"
show "check 5, the administrator who can't open the ticket" "$OTHER" "$AI/$(id 11)"
show "check 5, the administrator, the changed run" "$ADMIN" "$AI/$T"

[ "$bad" = 0 ] && echo "s39: PASS" || { echo "s39: FAIL"; exit 1; }
