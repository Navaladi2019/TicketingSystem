#!/bin/sh
# S38 acceptance kit (TICK-1355, ADR-012): a workflow step where an AI agent works on a ticket, proposes a
# change and waits for a person. See docs/acceptance/S38/README.md, whose numbers are the story's:
#   1  the step runs: a turn, a reading tool, a proposal, the wait
#   2  accepted: the change is made once. Rejected: never, and the model is asked again only if the agent
#      may propose once more
#   3  the worker is killed during a model call, during a read, during the wait and right after the
#      approval: one change, and no second model call for an answer that was saved
#   4  no text of the ticket, the prompt or the model in Temporal's histories, failures included
#   5  publishing a workflow with an AI step is refused, and its draft stays
#   6  a run that is stopped while its agent waits: both end, and a later approval is refused
#   B  tenant B neither sees nor changes any of it, and its own agent works
#
# Usage, from the repository root, with a fresh stack up that has the kit's nava-worker
# (docs/acceptance/S38/compose.kit.yaml; `make acceptance-s38` does both):
#   sh scripts/acceptance/s38.sh
# About 5 minutes. Needs Node.js and Go. It adds admin@tenant-b.test and the table s38_effect, switches AI on
# for both tenants and starts temporal-ui, and leaves them so. New names each run: it can run twice on one stack.
# Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S38/tools/lib.sh
trap 'docker unpause "$(dc ps -q fake-model)" >/dev/null 2>&1 || true; rm -rf "$tmp"' EXIT

echo "== setup: run $RUN, two tenants with AI on, each with two agents and their workflows"
setup
make_tenant "$A"
make_tenant "$B"

echo "== checks 1 and 2: the step runs, and the proposal is accepted"
script "[$(reads), $(proposes "$SECRET" p1)]"
ticket "$A" once
waits
eq "check 1: the agent asked the model twice, and the second time it had the ticket's title from the reading tool" "$(fake report)" "$ALL_PLAYED"
eq "check 1: its turns are stored" "$(turns)" 2
eq "check 1: it waits, and nothing is changed yet" "$(state)" "running - applied:- | open | - | changes:0"
eq "check 2: the kit's helper accepts" "$(decide "$A" accept)" decided
ends "check 2, accepted"
eq "check 2: accepted: one change, and the way out is next" "$(state)" "$APPLIED"
eq "check 2: accepting it again" "$(decide "$A" accept)" suggestion_closed
eq "check 2: accepted: the model was not asked again" "$(fake report)" "$ALL_PLAYED"

echo "== check 2: rejected, and the agent may propose once"
script "[$(reads), $(proposes "$SECRET" p1)]"
ticket "$A" once
waits
eq "check 2: the kit's helper rejects" "$(decide "$A" reject)" decided
ends "check 2, rejected"
eq "check 2: rejected: no change, and the way out is on_rejected" "$(state)" "$REJECTED"
eq "check 2: rejected: the model was not asked again" "$(fake report)" "$ALL_PLAYED"

echo "== check 2: rejected, and the agent may propose twice"
script "[$(reads), $(proposes "$SECRET" p1), $(says '\"rejected\"')]"
ticket "$A" twice
waits
eq "check 2: the kit's helper rejects" "$(decide "$A" reject)" decided
ends "check 2, rejected, twice"
eq "check 2: rejected, twice: no change, and the way out is on_rejected" "$(state)" "$REJECTED"
eq "check 2: rejected, twice: the model was asked once more, with the result \"rejected\"" "$(fake report) $(turns)" "$ALL_PLAYED 3"

# after_crash <moment>: the rest of a run whose worker was killed
after_crash() {
	ends "check 3, $1"
	eq "check 3, $1: one change, and the way out is next" "$(state)" "$APPLIED"
	eq "check 3, $1: no model call but the scripted ones" "$(fake report) $(turns)" "$ALL_PLAYED 2"
}

echo "== check 3: killed during a model call"
# The stopped fake model takes the call and doesn't answer. Once it goes on, the worker that asked is dead:
# the answer is lost, so this one call is made again.
script "[$(reads), $(reads), $(proposes "$SECRET" p1)]"
docker pause "$(dc ps -q fake-model)" >/dev/null || die "could not pause fake-model"
ticket "$A" once
wait_running "$A" googleadk.InvokeModel
sleep 2
kill_worker
docker unpause "$(dc ps -q fake-model)" >/dev/null || die "could not unpause fake-model"
sleep 2
eq "check 3, during a model call: the model had been asked once, and nothing was saved" "$(fake report) $(turns)" '{"remaining":2,"unexpected":[]} 0'
start_worker
waits
eq "check 3, during a model call: accept" "$(decide "$A" accept)" decided
after_crash "during a model call"

echo "== check 3: killed during a read"
script "[$(reads ',"wait_seconds":15'), $(proposes "$SECRET" p1)]"
ticket "$A" once
wait_running "$A" nava.agent.Read
sleep 1
kill_worker
eq "check 3, during a read: the first answer is saved, and no second one" "$(fake report) $(turns)" '{"remaining":1,"unexpected":[]} 1'
start_worker
waits
eq "check 3, during a read: accept" "$(decide "$A" accept)" decided
after_crash "during a read"

echo "== check 3: killed during the wait"
script "[$(reads), $(proposes "$SECRET" p1)]"
ticket "$A" once
waits
sleep 1
kill_worker
eq "check 3, during the wait: accept while no worker runs" "$(decide "$A" accept)" decided
eq "check 3, during the wait: nothing is changed without a worker" "$(state)" "running - applied:- | open | - | changes:0"
start_worker
after_crash "during the wait"

echo "== check 3: killed right after the approval"
script "[$(reads), $(proposes "$SECRET" p1)]"
ticket "$A" once
waits
worker=$(dc ps -q nava-worker)
decide "$A" accept >"$tmp/answer" # no pipe or second lookup before the kill: the worker is fast
docker kill "$worker" >/dev/null || die "could not kill nava-worker"
answer=$(cat "$tmp/answer")
eq "check 3, right after the approval: accept" "$answer" decided
echo "     at the kill: $(state)"
start_worker
after_crash "right after the approval"

echo "== check 4: failures, whose texts hold the ticket's title"
# The first attempt to read fails with the title in its error. Then the model refuses the request.
script "[$(reads ',"fail_first":true'), {\"expect\":{\"last_role\":\"tool\"},\"reply\":{\"error\":\"bad_request\"}}]"
ticket "$A" once
ends "check 4"
eq "check 4: the way out is on_error, and nothing is changed" "$(state)" "failed on_error applied:0 | completed | error | changes:0"
history "t:$A:nava.agent:$AGENT_ID" || die "no history: $(cat "$tmp/history.err")"
seen=$(node docs/acceptance/S38/tools/leak.mjs "$SECRET" "$tmp/history.json") || true
case $seen in
*" 0 failures"* | "") fail "check 4: the history shows no failure, so the check proves nothing: $seen" ;;
*) pass "check 4: this run's history has failures: $seen" ;;
esac

echo "== check 5: publishing a workflow with an AI step"
sign_in
KEY=s38_refused_$RUN
DRAFT="/api/v1/workflow-definitions/$KEY/draft"
code=$(curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X PUT -H "Authorization: Bearer $ADMIN" -H 'Content-Type: application/json' \
	-H "Idempotency-Key: s38-$RUN-$(rand 8)" -H 'If-None-Match: *' --data "{\"base_version\":0,\"body\":$(ai_workflow once 1)}" "$CORE$DRAFT")
eq "check 5: it can be saved as a draft" "$code" 200
etag=$(tr -d '\r' <"$tmp/headers" | sed -n 's/^[Ee][Tt][Aa][Gg]: //p')
eq "check 5: the draft is there" "$(call "$ADMIN" GET "$DRAFT") $(json "$tmp/body" j.body.steps[0].type)" "200 agent"
cp "$tmp/body" "$tmp/draft"
why='[j.code, ...j.errors.map((e) => e.pointer + " " + e.rule)].join(" ")'
eq "check 5: publish it" "$(publish "$ADMIN" "$KEY" "$(ai_workflow once 1)") $(json "$tmp/body" "$why")" "422 workflow_definition_invalid /steps/ai/type not_available"
eq "check 5: publish the draft" "$(call "$ADMIN" POST "$DRAFT:publish" '{}' "$etag") $(json "$tmp/body" "$why")" "422 workflow_definition_invalid /steps/ai/type not_available"
call "$ADMIN" GET "$DRAFT" >/dev/null
if cmp -s "$tmp/draft" "$tmp/body"; then pass "check 5: the draft is as it was"; else fail "check 5: the draft changed: $(head -c 300 "$tmp/body")"; fi
eq "check 5: nothing was published" "$(psql_su "SELECT count(*) FROM workflow_definition_versions v JOIN workflow_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.definition_id WHERE d.key = '$KEY'")" 0

echo "== check 6, and tenant B: a run whose agent waits"
script "[$(reads), $(proposes "$SECRET" p1)]"
ticket "$A" once
waits
eq "tenant B: read tenant A's run" "$(call "$ADMIN_B" GET "/api/v1/workflow-runs/$RUN_ID")" 404
eq "tenant B: stop it" "$(call "$ADMIN_B" POST "/api/v1/workflow-runs/$RUN_ID:stop")" 404
eq "tenant B: accept what its agent proposed" "$(decide "$B" accept)" suggestion_closed
eq "tenant B: it still waits, and nothing is changed" "$(state)" "running - applied:- | open | - | changes:0"
eq "check 6: stop the run" "$(call "$ADMIN" POST "/api/v1/workflow-runs/$RUN_ID:stop") $(json "$tmp/body" j.state)" "200 stopped"
STOPPED="cancelled - applied:- | stopped | - | changes:0"
eq "check 6: the run and its agent have ended, with no way out" "$(state)" "$STOPPED"
eq "check 6: the agent's own row says so too" "$(psql_su "SELECT outcome FROM workflow_ref WHERE outbox_id = '$AGENT_ID'")" stopped
eq "check 6: approve afterwards" "$(decide "$A" accept)" suggestion_closed
sleep 5
eq "check 6: and nothing is changed" "$(state)" "$STOPPED"

echo "== tenant B: its own agent"
script "[$(reads), $(proposes "$SECRET" p1)]"
ticket "$B" once
waits
eq "tenant B: accept" "$(decide "$B" accept)" decided
ends "tenant B"
eq "tenant B: one change, and the way out is next" "$(state)" "$APPLIED"

echo "== check 4: the histories of all these runs"
# The same search must find the word where it is, or finding nothing would prove nothing.
b64=$(printf '{"title":"%s"}' "$SECRET" | base64 | tr -d '\n')
printf '{"events":[{"eventId":"1","eventType":"control","data":"%s"}]}' "$b64" >"$tmp/control.json"
if node docs/acceptance/S38/tools/leak.mjs "$SECRET" "$tmp/control.json" >/dev/null; then fail "check 4: the search misses an encoded text"; else pass "check 4: the search finds an encoded text"; fi
eq "check 4: the texts are in our database, in every run" "$(psql_su "SELECT count(DISTINCT t.run_id) FROM agent_turn t JOIN agent_run a ON a.id = t.run_id WHERE a.agent_key = '$AGENT' AND t.content::text LIKE '%$SECRET%'")" "$(grep -c nava.agent "$TRIED")"
n=0
set --
while read -r id; do
	history "$id" || die "no history of $id: $(cat "$tmp/history.err")"
	n=$((n + 1))
	mv "$tmp/history.json" "$tmp/h$n.json"
	set -- "$@" "$tmp/h$n.json"
done <"$TRIED"
eq "check 4: two histories for each of these runs" "$n" "$(wc -l <"$TRIED" | tr -d ' ')"
if seen=$(node docs/acceptance/S38/tools/leak.mjs "$SECRET" "$@"); then pass "check 4: $n histories, $seen"; else fail "check 4: $n histories, $seen"; fi

[ "$bad" = 0 ] && echo "s38: PASS" || { echo "s38: FAIL"; exit 1; }
