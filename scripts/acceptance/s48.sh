#!/bin/sh
# S48 acceptance kit (TICK-1385, strengthened for the story's acceptance on TICK-1371): the fulfiller workspace on a
# fresh stack. See docs/acceptance/S48/README.md. The seeded fulfiller is admin@tenant-a.test (it holds `internal`).
#
#   setup      seed both tenants; put the fulfiller in a second group (service-desk); raise the kit's incidents as the requester
#   AC1-3,5,6  (browser) console/e2e/s48-kit.spec.ts in Chromium with the HAR, storage and axe guards; screenshots
#              into docs/acceptance/S48/evidence. AC3 and AC5 are also checked through the API
#   isolation  (API, browser) tenant B's bob cannot list, open, edit, comment on or read the history of tenant A's ticket
#   AC4, AC6   (API, browser) with an incident access policy that masks two fields from the service desk and gives it no
#              `create`: alice@tenant-a.test is the fulfiller. The original policy is put back when the script ends
#   AC1        (browser) routing: the admin publishes a workflow that gives a new incident with no group to the service desk; a portal
#              ticket and a New ticket reach the queue, and a New ticket with a chosen group keeps it. It runs last, so the
#              workflow's edits do not move the versions the other checks use, and it is retired when the script ends
#   AC4        the canary walk with the queue, New ticket and ticket screens (console `canary` project; stub stack)
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core
# embeds this branch's console:  sh scripts/acceptance/s48.sh | tee s48.txt
# Exit 0 only when every check passes.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
RUN=$(date +%s)
tmp=$(mktemp -d)
RESTORE=0
ROUTED=0
restore_access() {
	if publish_access "$tmp/access-original.json"; then RESTORE=0; echo "  the original incident access policy is back"; else echo "s48: could not restore the incident access policy; start a fresh stack" >&2; return 1; fi
}
cleanup() {
	[ "$RESTORE" = 0 ] || restore_access || true
	if [ "$ROUTED" = 1 ]; then publish_workflow "$RETIRED" || echo "s48: could not retire the routing workflow; start a fresh stack" >&2; fi
	rm -rf "$tmp"
}
trap cleanup EXIT
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s48: $*" >&2; exit 2; }
json() { node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));const v=eval(process.argv[2]);process.stdout.write(typeof v==="string"?v:JSON.stringify(v))' "$1" "$2"; }
token() {
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
call() { # <token> <method> <path> [json body] [If-Match]
	set -- "$@" "" ""
	ctype=application/json
	[ "$2" = PATCH ] && ctype=application/merge-patch+json
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: $ctype" \
		-H "Idempotency-Key: s48-$RUN-$(key)" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
ADMIN_USER=admin@tenant-a.test
ADMIN_PASSWORD=dev-only-admin-a
INC=/api/v1/records/incident
raise() { # <title>: an incident raised by the requester with the portal's body (no group); prints its id
	[ "$(call "$REQ" POST "$INC" "{\"data\":{\"short_description\":\"$1\",\"priority\":3,\"state\":\"new\"}}")" = 201 ] || die "the requester could not create an incident: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
patch() { # <id> <json data>: as the tenant admin, on the current version
	[ "$(call "$ADMIN" GET "$INC/$1")" = 200 ] || die "admin could not read $1: $(cat "$tmp/body")"
	[ "$(call "$ADMIN" PATCH "$INC/$1" "{\"data\":$2}" "W/\"$(json "$tmp/body" j.version)\"")" = 200 ] || die "admin could not change $1: $(cat "$tmp/body")"
}
publish_access() { # <file with {rules, masks}>, as tenant A's admin
	ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
	[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || return 1
	[ "$(call "$ADMIN" PUT /api/v1/entity-types/incident/access "$(cat "$1")" "W/\"$(json "$tmp/body" j.version)\"")" = 200 ] || { cat "$tmp/body" >&2; return 1; }
}
# There is no API to delete a workflow: a version with no steps but the end retires it.
RETIRED='"start":"done","steps":[{"key":"done","type":"end"}]'
publish_workflow() { # <start and steps>: the next version of the kit's workflow on a created incident, as tenant A's admin
	ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
	[ "$(call "$ADMIN" POST /api/v1/workflow-definitions/s48_routing/versions "{\"format\":\"nava.workflow/v1\",\"trigger\":{\"on\":\"record.created\",\"entity\":\"incident\"},$1}")" = 201 ] || { cat "$tmp/body" >&2; return 1; }
}
group_id() { json "$tmp/me.json" "(j.group_paths.find((g) => g.path.endsWith('/$1')) || {}).id || ''"; }
kit() { # <label> <playwright args...>
	label=$1; shift
	if (cd console && CONSOLE_URL="$CORE" npx playwright test --project s48-kit --reporter=list "$@"); then pass "$label"; else fail "$label: see the Playwright output above"; fi
}

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
# The fulfiller's second group, so "Move to one of my groups" always has somewhere to go.
KCA="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
curl -fsS -X POST "$KCA/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli --data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" -o "$tmp/kc.json" || die "no Keycloak admin token"
kc() { curl -fsS -H "Authorization: Bearer $(json "$tmp/kc.json" j.access_token)" "$@"; }
kc "$KCA/admin/realms/nava/users?username=admin%40tenant-a.test&exact=true" -o "$tmp/user.json"
kc "$KCA/admin/realms/nava/group-by-path/t/$A/service-desk" -o "$tmp/group.json"
kc -X PUT "$KCA/admin/realms/nava/users/$(json "$tmp/user.json" 'j[0].id')/groups/$(json "$tmp/group.json" j.id)" || die "could not add the fulfiller to service-desk"
docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "group sync failed"

REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea)
ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
[ "$(call "$ADMIN" GET /api/v1/me)" = 200 ] || die "admin's me: $(cat "$tmp/body")"
cp "$tmp/body" "$tmp/me.json"
ADMINS=$(group_id admins); DESK=$(group_id service-desk)
ADMIN_ID=$(json "$tmp/me.json" j.user_id)
[ -n "$ADMINS" ] && [ -n "$DESK" ] || die "the fulfiller is not in admins and service-desk: $(cat "$tmp/me.json")"
export S48_FULFILLER_NAME="$(json "$tmp/me.json" 'j.display_name || ("User " + j.user_id.slice(0, 8))')"
echo "  the fulfiller $S48_FULFILLER_NAME is in $(json "$tmp/me.json" 'j.group_paths.map((g) => g.path).join(", ")')"
RECORD=$(raise "S48 kit $RUN")
RECORD2=$(raise "S48 conflict $RUN")
export S48_RECORD_ID="$RECORD" S48_RECORD2_ID="$RECORD2"
echo "  incidents: $RECORD, $RECORD2"
# 30 requester-raised incidents in the fulfiller's group: more than one 25-row page.
i=0
while [ $i -lt 30 ]; do i=$((i + 1)); patch "$(raise "S48 queue $RUN-$i")" "{\"assignment_group\":\"$ADMINS\"}"; done
echo "  30 requester-raised incidents are in the admins group"

echo "== AC3 (API): a stale If-Match is 412 and changes nothing"
[ "$(call "$ADMIN" GET "/api/v1/records/incident/$RECORD2")" = 200 ] || die "admin could not read the incident: $(cat "$tmp/body")"
V=$(json "$tmp/body" j.version)
[ "$(call "$ADMIN" PATCH "/api/v1/records/incident/$RECORD2" '{"data":{"priority":2}}' "W/\"$V\"")" = 200 ] || die "first PATCH: $(cat "$tmp/body")"
STATUS=$(call "$ADMIN" PATCH "/api/v1/records/incident/$RECORD2" '{"data":{"priority":1}}' "W/\"$V\"")
call "$ADMIN" GET "/api/v1/records/incident/$RECORD2" >/dev/null
if [ "$STATUS" = 412 ] && [ "$(json "$tmp/body" j.data.priority)" = 2 ]; then pass "AC3 api: the second PATCH with the same If-Match is 412 and the first value stays"; else fail "AC3 api: $STATUS $(cat "$tmp/body")"; fi

echo "== isolation (API): tenant B's bob and tenant A's ticket"
# bob holds read, create, write and internal in tenant B, so a refusal is the tenant boundary and not a missing right.
# Each refusal must be the 404 of an id that does not exist, byte for byte.
BOB=$(token bob@tenant-b.test dev-only-bob)
[ "$(call "$BOB" GET /api/v1/me)" = 200 ] || die "bob's me: $(cat "$tmp/body")"
BDESK=$(json "$tmp/body" "j.group_paths.find((g) => g.path.endsWith('/service-desk')).id")
[ "$(call "$BOB" POST "$INC" "{\"data\":{\"short_description\":\"S48 tenant B $RUN\",\"state\":\"new\",\"assignment_group\":\"$BDESK\"}}")" = 201 ] || die "bob could not create an incident in tenant B: $(cat "$tmp/body")"
export S48_B_RECORD_ID="$(json "$tmp/body" j.id)" S48_B_TITLE="S48 tenant B $RUN"
OWN=$S48_B_RECORD_ID
[ "$(call "$BOB" PATCH "$INC/$OWN" '{"data":{"priority":2}}' 'W/"1"')" = 200 ] && pass "control: bob edits bob's own ticket" || fail "control: bob's own edit: $(cat "$tmp/body")"
[ "$(call "$BOB" POST "$INC/$OWN/comments" '{"visibility":"internal","body":"own"}')" = 201 ] && pass "control: bob adds a work note to bob's own ticket" || fail "control: bob's own work note: $(cat "$tmp/body")"
# The target is in the fulfiller's queue, so bob's queue shows nothing of it because of the tenant and not the group.
patch "$RECORD2" "{\"assignment_group\":\"$ADMINS\"}"
counts() { # tenant A's ticket as its admin sees it: version, comments, history entries
	call "$ADMIN" GET "$INC/$RECORD2" >/dev/null; c1=$(json "$tmp/body" j.version)
	call "$ADMIN" GET "$INC/$RECORD2/comments" >/dev/null; c2=$(json "$tmp/body" j.items.length)
	call "$ADMIN" GET "$INC/$RECORD2/history" >/dev/null; echo "$c1/$c2/$(json "$tmp/body" j.items.length)"
}
BEFORE=$(counts)
NONE=00000000-0000-7000-8000-000000000000
refused() { # <label> <method> <path suffix> [json] [If-Match]
	a=$(call "$BOB" "$2" "$INC/$RECORD2$3" "${4:-}" "${5:-}"); cp "$tmp/body" "$tmp/a"
	b=$(call "$BOB" "$2" "$INC/$NONE$3" "${4:-}" "${5:-}")
	if [ "$a" = 404 ] && [ "$b" = 404 ] && cmp -s "$tmp/a" "$tmp/body"; then pass "isolation: bob $1: 404, same as an unknown id"; else fail "isolation: bob $1: $a / $b $(cat "$tmp/a")"; fi
}
refused "opens it" GET ""
refused "reads its comments" GET /comments
refused "reads its history" GET /history
refused "edits it with its current version" PATCH "" '{"data":{"priority":1}}' "W/\"${BEFORE%%/*}\""
refused "edits it with a stale version" PATCH "" '{"data":{"priority":1}}' 'W/"99"'
refused "resolves it" PATCH "" '{"state":"resolved"}' "W/\"${BEFORE%%/*}\""
refused "adds a public comment" POST /comments '{"visibility":"public","body":"S48 from tenant B"}'
refused "adds a work note" POST /comments '{"visibility":"internal","body":"S48 from tenant B"}'
AFTER=$(counts)
[ "$BEFORE" = "$AFTER" ] && pass "isolation: the ticket is unchanged (version/comments/history $AFTER)" || fail "isolation: the ticket changed: $BEFORE -> $AFTER"
[ "$(call "$BOB" GET "$INC?limit=200")" = 200 ] || die "bob's list: $(cat "$tmp/body")"
if grep -q "$OWN" "$tmp/body" && ! grep -q "$RECORD2\|S48 queue\|S48 conflict" "$tmp/body"; then pass "isolation: bob's list has bob's ticket and none of tenant A's"; else fail "isolation: bob's list: $(cat "$tmp/body")"; fi
[ "$(call "$BOB" GET "$INC?filter%5Bassignment_group%5D=$ADMINS")" = 200 ] && [ "$(json "$tmp/body" 'j.items.length + "/" + j.total')" = 0/0 ] && pass "isolation: bob's list by tenant A's group is empty" || fail "isolation: bob's list by group: $(cat "$tmp/body")"

echo "== browser: console/e2e/s48-kit.spec.ts"
PUBLIC="S48 public reply $RUN"
NOTE="S48 work note $RUN"
export S48_WORKNOTE="$NOTE" S48_REPLY="$PUBLIC"
QUEUE="$INC?filter%5Bassignment_group%5D%5Bin%5D=$(json "$tmp/me.json" 'j.groups.join(",")')&filter%5Bstate%5D%5Bin%5D=new,in_progress"
[ "$(call "$ADMIN" GET "$QUEUE")" = 200 ] || die "the queue's list: $(cat "$tmp/body")"
export S48_QUEUE_TOTAL="$(json "$tmp/body" 'j.total_state === "exact" ? String(j.total) : j.total_state')"
echo "  the API counts $S48_QUEUE_TOTAL open tickets in the fulfiller's groups"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null
kit "AC1 queue: paging and count" --grep "AC1 queue"
kit "AC2, AC3, AC5, AC6 and isolation browser" --grep-invert "AC1 queue|@policy|@routing"

echo "== AC5 (API): the requester's comments hold the public reply and no work note"
REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea) # the browser part outlives the first token
[ "$(call "$REQ" GET "/api/v1/records/incident/$RECORD/comments")" = 200 ] || die "requester comments: $(cat "$tmp/body")"
if grep -q "$PUBLIC" "$tmp/body" && ! grep -q "$NOTE" "$tmp/body"; then pass "AC5 api: public reply listed, no work note"; else fail "AC5 api: $(cat "$tmp/body")"; fi

echo "== AC4 and AC6 under a policy: alice works the service desk, two fields are masked from it, and it has no create"
ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || die "incident access: $(cat "$tmp/body")"
json "$tmp/body" '({rules: j.rules, masks: j.masks || []})' >"$tmp/access-original.json"
S48_MASKED_ID=$(raise "S48 masked $RUN")
export S48_MASKED_ID S48_MASKED_VALUE="S48-SECRET-$RUN" S48_MASKED_TITLE="S48 masked $RUN"
patch "$S48_MASKED_ID" "{\"assignment_group\":\"$DESK\",\"assignee\":\"$ADMIN_ID\",\"description\":\"$S48_MASKED_VALUE\"}"
cat >"$tmp/access-kit.json" <<EOF
{"rules":{"format":2,"conditions":[],"policies":[
 {"name":"kit_admins","ops":["read","write","internal"],"when":{"member_of":{"groups":["$ADMINS"]}}},
 {"name":"kit_desk_read","ops":["read","internal"],"when":{"all":[{"member_of":{"groups":["$DESK"]}},{"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}]}},
 {"name":"kit_desk_write","ops":["write"],"when":{"all":[{"member_of":{"groups":["$DESK"]}},{"cmp":{"column":"state","op":"eq","values":["in_progress"]}}]}}]},
 "masks":[{"field":"description","read":{"groups":["$ADMINS"]},"write":{"groups":["$ADMINS"]}},{"field":"assignee","read":{"groups":["$ADMINS"]},"write":{"groups":["$ADMINS"]}}]}
EOF
RESTORE=1
publish_access "$tmp/access-kit.json" || die "could not publish the kit's access policy"
ALICE=$(token alice@tenant-a.test dev-only-alice)
[ "$(call "$ALICE" GET /api/v1/entity-types/incident/capabilities)" = 200 ] || die "alice's capabilities: $(cat "$tmp/body")"
if [ "$(json "$tmp/body" 'j.ops.includes("internal") && !j.ops.includes("create") && !j.readable.includes("description") && !j.readable.includes("assignee")')" = true ]; then pass "AC4/AC6 control: alice is a fulfiller without create; description and assignee are masked"; else fail "AC4/AC6 control: alice's capabilities $(cat "$tmp/body")"; fi
[ "$(call "$ADMIN" GET "$INC/$S48_MASKED_ID")" = 200 ] && grep -q "$S48_MASKED_VALUE" "$tmp/body" && pass "AC4 control: the admin reads the masked value" || fail "AC4 control: admin's read: $(cat "$tmp/body")"
call "$ADMIN" GET "$INC/$S48_MASKED_ID/history" >/dev/null
grep -q "description" "$tmp/body" && grep -q "assignee" "$tmp/body" && pass "AC4 control: the admin's history has both fields" || fail "AC4 control: admin's history: $(cat "$tmp/body")"
absent() { # <label> <path> <must contain>
	[ "$(call "$ALICE" GET "$2")" = 200 ] || { fail "AC4 api: $1: $(cat "$tmp/body")"; return; }
	if grep -q "$3" "$tmp/body" && ! grep -q "$S48_MASKED_VALUE\|\"description\"\|\"assignee\"\|/data/description\|/data/assignee" "$tmp/body"; then pass "AC4 api: $1 has neither masked field"; else fail "AC4 api: $1: $(cat "$tmp/body")"; fi
}
absent "the ticket" "$INC/$S48_MASKED_ID" "$S48_MASKED_TITLE"
absent "the queue's list" "$INC?filter%5Bassignment_group%5D=$DESK" "$S48_MASKED_TITLE"
absent "the ticket's history" "$INC/$S48_MASKED_ID/history" '"items"'
[ "$(call "$ALICE" GET "$INC?filter%5Bassignee%5D=$ADMIN_ID")" = 400 ] && grep -q masked_field "$tmp/body" && pass "AC4 api: filtering by the masked field is 400 masked_field" || fail "AC4 api: filter by assignee: $(cat "$tmp/body")"
S=$(call "$ALICE" POST "$INC" "{\"data\":{\"short_description\":\"S48 no create $RUN\",\"state\":\"new\"}}")
[ "$S" = 403 ] && pass "AC6 api: alice's create is 403" || fail "AC6 api: alice's create: $S $(cat "$tmp/body")"
kit "AC4 masked fields and AC6 no New button, browser" --grep "@policy"
restore_access || fail "the original incident access policy is not back"

echo "== AC1 routing: a workflow gives new incidents with no group to the service desk"
# A condition cannot test for "no group": a missing field equals nothing, not even null. So the workflow keeps a group
# that is in this list, the groups the New form offers the fulfiller, and routes everything else.
publish_workflow "\"start\":\"has_group\",\"steps\":[
 {\"key\":\"has_group\",\"type\":\"condition\",\"field\":\"/assignment_group\",\"op\":\"in\",\"value\":$(json "$tmp/me.json" j.groups),\"then\":\"done\",\"else\":\"route\"},
 {\"key\":\"route\",\"type\":\"update_record\",\"set\":{\"assignment_group\":\"$DESK\"},\"next\":\"done\"},
 {\"key\":\"done\",\"type\":\"end\"}]" || die "could not publish the routing workflow"
ROUTED=1
kit "AC1 routing: portal and New tickets reach the fulfiller's queue" --grep "@routing"

echo "== AC4: the canary walk with every workspace screen"
if (cd console && npx vite build >/dev/null && npx vite build --mode canary >/dev/null && npx playwright test --project canary --reporter=list); then pass "AC4 canary walk green"; else fail "AC4 canary walk"; fi

[ "$bad" = 0 ] && echo "s48: PASS" || { echo "s48: FAIL"; exit 1; }
