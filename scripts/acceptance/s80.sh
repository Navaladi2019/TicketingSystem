#!/bin/sh
# S80 acceptance kit (TICK-1647, ADR-019-A3): actions on a record type. See docs/acceptance/S80/README.md.
#   command  the operator's reconcile-default-actions, twice for tenant A, once after the actions were removed
#   1  "Assign to person" moves an incident to another team, its replay, and a person outside the team; "Assign to team"
#   2  publish: a trial run, unknown names, another tenant's ids, two admins, no admin
#   3  refusals of a run: 403, 404, and conditions that fail, also on a hidden field
#   4  decisions: a hidden input; the audit list and the export hide every input
#   5  a chain of workflows stops, with one cascade_cycle entry
#   contract  the handbook's example, with its requests and answers
# and tenant B sees nothing of it.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s80.sh
# Exit 0 only when every check passes; 2 when a setup step fails. New names each run: it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S80/tools/lib.sh
trap 'rm -rf "$tmp"' EXIT

echo "== setup: run $RUN, both tenants"
setup

echo "== the operator's command"
BEFORE_B=$(documents "$B")
echo "  first run (published|unchanged|skipped|failed): $(reconcile "$A")"
eq "command: tenant A's incident, request and change have a document" "$(psql_su "SELECT count(DISTINCT d.key) FROM entity_action_versions v JOIN entity_definitions d ON d.tenant_id = v.tenant_id AND d.id = v.entity_definition_id WHERE v.tenant_id = '$A' AND d.key IN ('incident', 'request', 'change')")" 3
WAS=$(documents "$A")
eq "command: a second run changes no type" "$(reconcile "$A")" "0|3|0|0"
eq "command: and writes nothing" "$(documents "$A")" "$WAS"
read_actions "$ADMIN" incident
cp "$tmp/doc" "$tmp/kept"
eq "command: the admin removes every action of incident" "$(put_actions "$ADMIN" incident '{"format":"nava.actions/v1","actions":{}}' "$TAG")" 200
TAG=$(etag)
WAS=$(documents "$A")
eq "command: a run after that changes no type" "$(reconcile "$A")" "0|3|0|0"
eq "command: and writes nothing" "$(documents "$A")" "$WAS"
eq "command: a run for tenant A wrote nothing in tenant B" "$(documents "$B")" "$BEFORE_B"
eq "command: the admin puts the actions back" "$(put_actions "$ADMIN" incident "$(cat "$tmp/kept")" "$TAG")" 200

echo "== step 1: assign to a person"
REC=$(record "$ADMIN" incident "{\"short_description\":\"S80 $RUN printer\",\"assignment_group\":\"$PLATFORM\"}")
KEY=s80-$RUN-assign
ONE="{\"team\":\"$DESK\",\"person\":\"$ALICE_ID\"}"
eq "step 1: a person outside the team" "$(run_action "$ALICE" incident "$REC" assign_to_person "{\"team\":\"$DESK\",\"person\":\"$REQUESTER_ID\"}" 1) $(problem)" "422 action_criteria_failed"
TEAM_PERSON='[j.version, j.data.assignment_group, j.data.assignee ?? "none"].join(" ")'
eq "step 1: nothing changed (version, team, person)" "$(data "$ALICE" incident "$REC" "$TEAM_PERSON")" "1 $PLATFORM none"
eq "step 1: Alice, in both teams, moves it to the service desk and to herself" "$(run_action "$ALICE" incident "$REC" assign_to_person "$ONE" 1 "$KEY")" 200
cp "$tmp/body" "$tmp/first"
eq "step 1: team and person, in one save" "$(data "$ALICE" incident "$REC" "$TEAM_PERSON")" "2 $DESK $ALICE_ID"
eq "step 1: the same request again" "$(run_action "$ALICE" incident "$REC" assign_to_person "$ONE" 1 "$KEY")" 200
eq "step 1: with the same answer" "$(cat "$tmp/body")" "$(cat "$tmp/first")"
eq "step 1: and nothing changed" "$(data "$ALICE" incident "$REC" j.version)" 2
eq "step 1: the history has the create and one entry for the action" "$(call "$ALICE" GET "/api/v1/records/incident/$REC/history") $(json "$tmp/body" 'j.items.length')" "200 2"
eq "step 1: that entry has both fields" "$(json "$tmp/body" 'j.items.find((i) => i.action === "update").changed.sort().join(" ")')" "/data/assignee /data/assignment_group"
eq "step 1: Alice assigns it to her other team" "$(run_action "$ALICE" incident "$REC" assign_to_team "{\"team\":\"$PLATFORM\"}" 2)" 200
eq "step 1: the new team, and no person" "$(data "$ALICE" incident "$REC" "$TEAM_PERSON")" "3 $PLATFORM none"

echo "== step 2: publish an action"
again
ADDED=s80_mark_$RUN
read_actions "$ADMIN" incident
OLD=$TAG
NEXT=$(with_action "$ADDED" "{$NO_INPUTS,\"edits\":[{\"set\":{\"field\":\"priority\",\"value\":1}}]}")
WAS=$(documents "$A")
eq "step 2: a trial run" "$(put_actions "$ADMIN" incident "$NEXT" "$OLD" dry_run=true)" 200
cp "$tmp/body" "$tmp/trial"
eq "step 2: nothing is stored" "$(documents "$A")" "$WAS"
bad_action() { # <what> <action> <expected pointer and rule>
	eq "step 2: $1" "$(put_actions "$ADMIN" incident "$(with_action s80_bad "{$NO_INPUTS,$2}")" "$OLD") $(problem)" "422 invalid_actions | /actions/s80_bad$3"
}
bad_action "a field the type lacks" '"edits":[{"set":{"field":"colour","value":"red"}}]' "/edits/0/set/field unknown_field"
bad_action "a state it lacks" '"edits":[{"set":{"field":"state","value":"asleep"}}]' "/edits/0/set/value unknown_state"
bad_action "a team nobody has" "\"edits\":[{\"set\":{\"field\":\"assignment_group\",\"value\":\"$NOBODY\"}}]" "/edits/0/set/value unknown_reference"
bad_action "a team of tenant B" "\"edits\":[{\"set\":{\"field\":\"assignment_group\",\"value\":\"$DESK_B\"}}]" "/edits/0/set/value unknown_reference"
bad_action "a person nobody knows" "\"edits\":[{\"set\":{\"field\":\"assignee\",\"value\":\"$NOBODY\"}}]" "/edits/0/set/value unknown_reference"
bad_action "a person of tenant B" "\"edits\":[{\"set\":{\"field\":\"assignee\",\"value\":\"$ADMIN_B_ID\"}}]" "/edits/0/set/value unknown_reference"
eq "step 2: nothing is stored" "$(documents "$A")" "$WAS"
eq "step 2: Alice, not an admin" "$(put_actions "$ALICE" incident "$NEXT" "$OLD")" 403
eq "step 2: publish" "$(put_actions "$ADMIN" incident "$NEXT" "$OLD")" 200
eq "step 2: the answer of the trial run" "$(cat "$tmp/body")" "$(cat "$tmp/trial")"
eq "step 2: another admin, who began from the version before" "$(put_actions "$ADMIN" incident "$NEXT" "$OLD") $(problem)" "412 version_conflict"

echo "== step 3: refused runs"
again
HIDDEN='{"field":{"path":"/note","op":"eq","value":"ready"}}'
make_type "$CASE" "S80 case $RUN" "K$LETTERS" \
	'{"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["title"],"properties":{"title":{"type":"string","minLength":1},"note":{"type":"string"},"state":{"type":"string","enum":["open","closed"],"default":"open"}}},"fixed_columns":{"state":"state"},"states":{"initial":"open","states":["open","closed"],"transitions":[{"from":"open","to":"closed"}]}}' \
	"{\"rules\":[{\"id\":\"s80-writers\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":[\"$ADMIN_ID\",\"$ALICE_ID\"]}},{\"id\":\"s80-reader\",\"ops\":[\"read\"],\"who\":{\"users\":[\"$REQUESTER_ID\"]}}],\"masks\":[{\"field\":\"note\",\"read\":{\"users\":[\"$ADMIN_ID\"]},\"write\":{\"users\":[\"$ADMIN_ID\"]}}]}"
eq "step 3: the actions of a type whose note only the admin sees" "$(put_actions "$ADMIN" "$CASE" "{\"format\":\"nava.actions/v1\",\"actions\":{
	\"rename\":{$TEXT,\"edits\":[{\"set\":{\"field\":\"title\",\"param\":\"text\"}}]},
	\"remark\":{$TEXT,\"edits\":[{\"set\":{\"field\":\"note\",\"param\":\"text\"}}]},
	\"close_ready\":{$NO_INPUTS,\"criteria\":{\"field\":{\"path\":\"/title\",\"op\":\"eq\",\"value\":\"ready\"}},\"edits\":[{\"set\":{\"field\":\"state\",\"value\":\"closed\"}}]},
	\"close_hidden\":{$NO_INPUTS,\"criteria\":$HIDDEN,\"edits\":[{\"set\":{\"field\":\"state\",\"value\":\"closed\"}}]}}}" 'W/"0"')" 200
YES=$(record "$ADMIN" "$CASE" '{"title":"one","note":"ready"}')
NO=$(record "$ADMIN" "$CASE" '{"title":"two","note":"not yet"}')
eq "step 3: a record the caller can read" "$(call "$REQUESTER" GET "/api/v1/records/$CASE/$YES")" 200
eq "step 3: but not write" "$(run_action "$REQUESTER" "$CASE" "$YES" rename '{"text":"x"}' 1) $(problem)" "403 forbidden"
eq "step 3: a record the caller can't read" "$(run_action "$OUTSIDER" "$CASE" "$YES" rename '{"text":"x"}' 1) $(problem)" "404 not_found"
FIXED="422 action_criteria_failed This action's conditions aren't met."
refusal() { json "$tmp/body" 'j.status + " " + j.code + " " + j.detail'; }
# The whole answer but instance, which names the request.
answer() { json "$tmp/body" '(({ instance, ...rest }) => rest)(j)'; }
run_action "$ALICE" "$CASE" "$YES" close_ready '{}' 1 >/dev/null
eq "step 3: conditions that fail" "$(refusal)" "$FIXED"
run_action "$ALICE" "$CASE" "$YES" close_hidden '{}' 1 >/dev/null
eq "step 3: a condition on a field hidden from her, which holds" "$(refusal)" "$FIXED"
HOLDS=$(answer)
run_action "$ALICE" "$CASE" "$NO" close_hidden '{}' 1 >/dev/null
eq "step 3: the same condition, which doesn't hold" "$(refusal)" "$FIXED"
eq "step 3: with the same answer in full" "$(answer)" "$HOLDS"
eq "step 3: neither record changed" "$(data "$ADMIN" "$CASE" "$YES" j.version) $(data "$ADMIN" "$CASE" "$NO" j.version)" "1 1"
eq "step 3: control: the admin, who sees the field, runs it" "$(run_action "$ADMIN" "$CASE" "$YES" close_hidden '{}' 1)" 200

echo "== step 4: decisions"
again
SECRET=secret-$RUN
eq "step 4: Alice runs an action with an input" "$(run_action "$ALICE" "$CASE" "$NO" rename '{"text":"scanner"}' 1)" 200
eq "step 4: the admin runs one that sets the note" "$(run_action "$ADMIN" "$CASE" "$NO" remark "{\"text\":\"$SECRET\"}" 2)" 200
decisions() { call "$1" GET "/api/v1/records/$CASE/$NO/decisions" >/dev/null; json "$tmp/body" 'j.items.map((d) => d.action + " " + d.actor_id + " " + JSON.stringify(d.inputs)).join(", ")'; }
eq "step 4: the admin sees who ran what, and both inputs" "$(decisions "$ADMIN")" "remark $ADMIN_ID [{\"name\":\"text\",\"value\":\"$SECRET\"}], rename $ALICE_ID [{\"name\":\"text\",\"value\":\"scanner\"}]"
eq "step 4: Alice sees the note's input hidden" "$(decisions "$ALICE")" "remark $ADMIN_ID [{\"hidden\":true,\"name\":\"text\"}], rename $ALICE_ID [{\"name\":\"text\",\"value\":\"scanner\"}]"
eq "step 4: someone who can't read the record" "$(call "$OUTSIDER" GET "/api/v1/records/$CASE/$NO/decisions")" 404
eq "step 4: the audit list hides the inputs, for the admin too" "$(call "$ADMIN" GET "/api/v1/audit/entries?subject_id=$NO&limit=50") $(json "$tmp/body" 'j.items.filter((e) => e.subject_type === "action_run").map((e) => JSON.stringify(e.diff)).join(" ")')" '200 {"redacted":"diff"} {"redacted":"diff"}'
curl -fsS -H "Authorization: Bearer $ADMIN" "$CORE/api/v1/audit/entries:export?subject_id=$NO&stubs=false" -o "$tmp/export" || die "the export failed"
grep '"subject_type":"action_run"' "$tmp/export" >"$tmp/runs" || true
eq "step 4: so does the export (its entries of the two runs, how many are redacted, how many show an input)" "$(grep -c . "$tmp/runs") $(grep -c 'redacted' "$tmp/runs") $(grep -c "$SECRET\|scanner" "$tmp/runs")" "2 2 0"

echo "== step 5: a chain of workflows stops"
again
MARK="S80 $RUN step"
NEVER='"when":{"field":{"path":"/description","op":"eq","value":"never"}}'
publish_workflow "s80_first_$RUN" "{\"on\":\"record.created\",\"entity\":\"incident\",$NEVER}" \
	"\"start\":\"mark\",\"steps\":[{\"key\":\"mark\",\"type\":\"update_record\",\"set\":{\"description\":\"$MARK\"},\"next\":\"done\"},{\"key\":\"done\",\"type\":\"end\"}]"
publish_workflow "s80_second_$RUN" "{\"on\":\"record.updated\",\"entity\":\"incident\",\"when\":{\"field\":{\"path\":\"/description\",\"op\":\"eq\",\"value\":\"$MARK\"}}}" \
	"\"start\":\"raise\",\"steps\":[{\"key\":\"raise\",\"type\":\"update_record\",\"set\":{\"priority\":1},\"next\":\"done\"},{\"key\":\"done\",\"type\":\"end\"}]"
read_actions "$ADMIN" incident
eq "step 5: an action that starts the first workflow" "$(put_actions "$ADMIN" incident "$(with_action "s80_chain_$RUN" "{$NO_INPUTS,\"edits\":[],\"side_effects\":[{\"start_workflow\":{\"workflow\":\"s80_first_$RUN\"}}]}")" "$TAG")" 200
LOOP=$(record "$ADMIN" incident "{\"short_description\":\"S80 $RUN chain\",\"assignment_group\":\"$DESK\",\"priority\":4}")
eq "step 5: Alice runs it" "$(run_action "$ALICE" incident "$LOOP" "s80_chain_$RUN" '{}' 1)" 200
CYCLES="FROM audit_log WHERE tenant_id = '$A' AND subject_type = 'cascade_key' AND diff::text LIKE '%$LOOP%'"
wait_for 120 "SELECT count(*) > 0 $CYCLES" || true
sleep 10 # a chain that did not stop would start more by now
eq "step 5: each workflow started once" "$(starts "$A" "$(def_id "$A" "s80_first_$RUN")" "$LOOP") $(starts "$A" "$(def_id "$A" "s80_second_$RUN")" "$LOOP")" "1 1"
again
eq "step 5: both changed the incident (version, description, priority)" "$(data "$ADMIN" incident "$LOOP" '[j.version, j.data.description, j.data.priority].join(" ")')" "4 $MARK 1"
SUBJECT=$(psql_su "SELECT DISTINCT subject_id $CYCLES")
eq "step 5: the audit log has one entry for the refused start" "$(call "$ADMIN" GET "/api/v1/audit/entries?subject_type=cascade_key&subject_id=$SUBJECT") $(json "$tmp/body" 'j.items.map((e) => e.action).join(" ")')" "200 cascade_cycle"
echo "  the entry: $(json "$tmp/body" 'j.items[0]')"
STOPPED=$(json "$tmp/body" 'j.items[0].causation_id + " " + j.items[0].diff[0].value.definition_id')
call "$ADMIN" GET "/api/v1/audit/entries?subject_type=action_run&subject_id=$LOOP" >/dev/null
eq "step 5: it refused the second workflow, in the chain that Alice's action began (causation, workflow)" "$STOPPED" "$(json "$tmp/body" 'j.items.length === 1 && j.items[0].causation_id || "no single action_run entry with a causation_id"') $(def_id "$A" "s80_second_$RUN")"

echo "== the handbook's example: renew a contract"
again
make_type "$CONTRACT" Contract "C$LETTERS" \
	'{"schema":{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false,"required":["name"],"properties":{"name":{"type":"string","minLength":1},"status":{"type":"string","enum":["active","ended"],"default":"active"},"end_date":{"type":"string","format":"date"}}},"fixed_columns":{"status":"state"},"states":{"initial":"active","states":["active","ended"],"transitions":[{"from":"active","to":"ended"}]}}' \
	"{\"rules\":[{\"id\":\"s80-contracts\",\"ops\":[\"read\",\"write\"],\"who\":{\"users\":[\"$ADMIN_ID\"]}}],\"masks\":[]}"
RENEWED=s80_contract_renewed_$RUN
publish_workflow "$RENEWED" "{\"on\":\"record.created\",\"entity\":\"$CONTRACT\",\"when\":{\"field\":{\"path\":\"/name\",\"op\":\"eq\",\"value\":\"never\"}}}" '"start":"done","steps":[{"key":"done","type":"end"}]'
RENEW="{\"format\":\"nava.actions/v1\",\"actions\":{\"renew_contract\":{\"title\":\"Renew contract\",
	\"params\":{\"type\":\"object\",\"additionalProperties\":false,\"required\":[\"new_end_date\"],\"properties\":{\"new_end_date\":{\"type\":\"string\",\"format\":\"date\"}}},
	\"criteria\":{\"field\":{\"path\":\"/status\",\"op\":\"eq\",\"value\":\"active\"}},
	\"edits\":[{\"set\":{\"field\":\"end_date\",\"param\":\"new_end_date\"}}],
	\"side_effects\":[{\"start_workflow\":{\"workflow\":\"$RENEWED\"}}]}}}"
ACTIONS=/api/v1/entity-types/$CONTRACT/actions
example "a trial run of the publish" "$ADMIN" PUT "$ACTIONS?dry_run=true" "$RENEW" 'W/"0"'
eq "contract: the trial run" "$status" 200
example "publish the action" "$ADMIN" PUT "$ACTIONS" "$RENEW" 'W/"0"'
eq "contract: the publish" "$status" 200
ACTIVE_ONE=$(record "$ADMIN" "$CONTRACT" '{"name":"Office lease","end_date":"2027-01-31"}')
ENDED=$(record "$ADMIN" "$CONTRACT" '{"name":"Old lease","end_date":"2026-01-31"}')
eq "contract: end the second contract" "$(call "$ADMIN" PATCH "/api/v1/records/$CONTRACT/$ENDED" '{"data":{"status":"ended"}}' 'W/"1"' application/merge-patch+json)" 200
INPUT='{"inputs":{"new_end_date":"2028-01-31"}}'
example "renew the active contract" "$ADMIN" POST "/api/v1/records/$CONTRACT/$ACTIVE_ONE/actions/renew_contract" "$INPUT" 'W/"1"'
eq "contract: renewed" "$status" 200
eq "contract: its end date" "$(data "$ADMIN" "$CONTRACT" "$ACTIVE_ONE" j.data.end_date)" 2028-01-31
eq "contract: the workflow started once" "$(starts "$A" "$(def_id "$A" "$RENEWED")" "$ACTIVE_ONE")" 1
example "renew the contract that has ended" "$ADMIN" POST "/api/v1/records/$CONTRACT/$ENDED/actions/renew_contract" "$INPUT" 'W/"2"'
eq "contract: refused" "$status $(problem)" "422 action_criteria_failed"
eq "contract: and nothing happened (version, end date, workflow starts)" "$(data "$ADMIN" "$CONTRACT" "$ENDED" '[j.version, j.data.end_date].join(" ")') $(starts "$A" "$(def_id "$A" "$RENEWED")" "$ENDED")" "2 2026-01-31 0"
example "why did the end date change?" "$ADMIN" GET "/api/v1/records/$CONTRACT/$ACTIVE_ONE/decisions"
eq "contract: its one decision" "$status $(json "$tmp/body" 'j.items.map((d) => d.action + " " + d.inputs[0].value).join(", ")')" "200 renew_contract 2028-01-31"

echo "== tenant B"
eq "tenant B: A's incident does not exist for it, nor do its decisions" "$(call "$ADMIN_B" GET "/api/v1/records/incident/$REC") $(call "$ADMIN_B" GET "/api/v1/records/incident/$REC/decisions") $(run_action "$ADMIN_B" incident "$REC" assign_to_person "$ONE" 3)" "404 404 404"
eq "tenant B: A's incident did not change" "$(psql_su "SELECT version FROM records WHERE id = '$REC'")" 3
eq "tenant B: the kit wrote no action document for it" "$(documents "$B")" "$BEFORE_B"

[ "$bad" = 0 ] && echo "s80: PASS" || { echo "s80: FAIL"; exit 1; }
