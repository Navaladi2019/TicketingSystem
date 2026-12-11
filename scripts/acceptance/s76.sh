#!/bin/sh
# S76 acceptance kit (TICK-1532): the No group queue and the admin's group picker on a fresh stack with NO routing
# workflow (S48's kit publishes one; this one must not). See docs/acceptance/S76/README.md. Walks the story's lines:
#   AC1  a requester raises an incident in the portal: the admin sees it under No group, counted, not under My groups
#   AC2  the admin gives it to a group they are not in (service-desk): one save, it leaves No group, it is in alice's queue
#   AC3  alice (service desk, not an admin) sees under No group only what the policy lets her; her picker is her own groups
#   AC4  a user in no group opens No group; under a policy that masks the assignment group there is no tab
#   AC5  (API) a removed group fails after one attempt: covered by TICK-1531's Go tests, not here
#   isolation: tenant B's bob cannot read the portal ticket, list it under No group, or list tenant A's groups
# The user in no group is agent-emea: only in the org unit /ou/EMEA, which is not a group, so /me lists no groups and the
# tenant still resolves. The incident access policy is put back when the script ends. Usage, with a fresh stack up (scripts/acceptance/fresh-stack.sh)
# whose nava-core embeds this branch's console:  sh scripts/acceptance/s76.sh | tee docs/acceptance/S76/fresh-stack-run.txt
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
A=00000000-0000-4000-8000-0000000000a1
RUN=$(date +%s)
tmp=$(mktemp -d)
RESTORE=0
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s76: $*" >&2; exit 2; }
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
		-H "Idempotency-Key: s76-$RUN-$(key)" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}
# The record's group, as an id or null, whichever shape the API returns it in.
GROUP_OF='((g) => g == null ? null : typeof g === "object" ? g.id : g)(j.data && "assignment_group" in j.data ? j.data.assignment_group : j.assignment_group)'
INC=/api/v1/records/incident
NOGROUP_Q="filter%5Bassignment_group%5D%5Bempty%5D=true"
ADMIN_USER=admin@tenant-a.test
ADMIN_PASSWORD=dev-only-admin-a
NG_USER=agent-emea@tenant-a.test
NG_PASSWORD=dev-only-agent-emea
publish_access() { # <file with {rules, masks}>, as tenant A's admin
	ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
	[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || return 1
	[ "$(call "$ADMIN" PUT /api/v1/entity-types/incident/access "$(cat "$1")" "W/\"$(json "$tmp/body" j.version)\"")" = 200 ] || { cat "$tmp/body" >&2; return 1; }
}
cleanup() {
	[ "$RESTORE" = 0 ] || publish_access "$tmp/access-original.json" || echo "s76: could not restore the incident access policy; start a fresh stack" >&2
	rm -rf "$tmp"
}
trap cleanup EXIT
kit() { # <label> <playwright args...>
	label=$1; shift
	if (cd console && CONSOLE_URL="$CORE" npx playwright test --project s76-kit --reporter=list "$@"); then pass "$label"; else fail "$label: see the Playwright output above"; fi
}
raise() { # <token> <title> [group id]: an incident with the portal's body (no group unless given); prints its id
	[ "$(call "$1" POST "$INC" "{\"data\":{\"short_description\":\"$2\",\"priority\":3,\"state\":\"new\"${3:+,\"assignment_group\":\"$3\"}}}")" = 201 ] || die "could not create an incident: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
number_of() { # <token> <id>
	[ "$(call "$1" GET "$INC/$2")" = 200 ] || die "could not read $2: $(cat "$tmp/body")"
	json "$tmp/body" j.number
}

echo "== setup: a fresh tenant with no routing workflow"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
# The API has no list of workflow definitions, so the database answers: tenant A has none.
WF=$(MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c "PGPASSWORD=\$(cat /run/pg_superuser_password) psql -At -U pgadmin -d nava -c \"SELECT count(*) FROM workflow_definitions WHERE tenant_id = '$A'\"") || die "could not count tenant A's workflow definitions"
[ "$WF" = 0 ] && pass "setup: tenant A has no workflow definition (no routing workflow)" || fail "setup: tenant A has $WF workflow definition(s); run the kit on a fresh stack"
[ "$(call "$ADMIN" GET /api/v1/me)" = 200 ] || die "admin's me: $(cat "$tmp/body")"
cp "$tmp/body" "$tmp/me.json"
ADMINS=$(json "$tmp/me.json" "(j.group_paths.find((g) => g.path.endsWith('/admins')) || {}).id || ''")
ADMIN_ID=$(json "$tmp/me.json" j.user_id)
[ -n "$ADMINS" ] || die "the admin is not in /admins: $(cat "$tmp/me.json")"
ALICE=$(token alice@tenant-a.test dev-only-alice)
[ "$(call "$ALICE" GET /api/v1/me)" = 200 ] || die "alice's me: $(cat "$tmp/body")"
cp "$tmp/body" "$tmp/alice.json"
export S76_ALICE_GROUPS="$(json "$tmp/alice.json" "j.group_paths.map((g) => g.path.replace(/^\\//, '')).sort().join(',')")"
DESK=$(json "$tmp/alice.json" "(j.group_paths.find((g) => g.path.endsWith('/service-desk')) || {}).id || ''")
[ -n "$DESK" ] || die "alice is not in /service-desk: $(cat "$tmp/alice.json")"
[ "$(json "$tmp/me.json" "j.groups.includes('$DESK')")" = false ] || die "the admin is in /service-desk; AC2 needs a group the admin is not in (was S48's kit run on this stack?)"
[ "$(call "$ADMIN" GET /api/v1/groups)" = 200 ] || die "GET /groups as the admin: $(cat "$tmp/body")"
OTHER_PATH=$(json "$tmp/body" "((j.items.find((g) => g.id === '$DESK') || {}).path || '').replace(/^\\//, '')")
[ -n "$OTHER_PATH" ] || die "GET /groups does not list /service-desk: $(cat "$tmp/body")"
export S76_OTHER_GROUP_PATH="$OTHER_PATH"
NG=$(token "$NG_USER" "$NG_PASSWORD")
[ "$(call "$NG" GET /api/v1/me)" = 200 ] || die "$NG_USER's me: $(cat "$tmp/body")"
NG_ID=$(json "$tmp/body" j.user_id)
[ "$(json "$tmp/body" 'j.groups.length')" = 0 ] || die "$NG_USER is in a group; AC4 needs a user in no group: $(cat "$tmp/body")"
pass "setup: $NG_USER is in no group"
# A ticket in the admin's own group, so My groups shows a list and not the empty panel.
ADMIN_TICKET=$(raise "$ADMIN" "S76 admins $RUN" "$ADMINS")
REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea)
echo "  the admin is $ADMIN_ID; the picker's other group is $OTHER_PATH; the no-group user is $NG_ID"

echo "== AC1 (API): the portal ticket has no group; /groups is for tenant admins only"
PORTAL=$(raise "$REQ" "S76 portal $RUN")
call "$ADMIN" GET "$INC/$PORTAL" >/dev/null
[ "$(json "$tmp/body" "$GROUP_OF === null")" = true ] && pass "AC1 api: the portal ticket has no group" || fail "AC1 api: the portal ticket has a group: $(cat "$tmp/body")"
export S76_PORTAL_NUMBER="$(json "$tmp/body" j.number)"
export S76_ADMIN_NUMBER="$(number_of "$ADMIN" "$ADMIN_TICKET")"
[ "$(call "$ALICE" GET /api/v1/groups)" = 403 ] && grep -q forbidden "$tmp/body" && pass "AC3 api: GET /groups is 403 forbidden for a non-admin" || fail "AC3 api: /groups as alice: $(cat "$tmp/body")"

echo "== isolation (API): tenant B's bob and tenant A's portal ticket"
BOB=$(token bob@tenant-b.test dev-only-bob)
[ "$(call "$BOB" GET "$INC/$PORTAL")" = 404 ] && pass "isolation: bob cannot open the portal ticket (404)" || fail "isolation: bob opens the portal ticket: $(cat "$tmp/body")"
[ "$(call "$BOB" GET "$INC?$NOGROUP_Q&limit=200")" = 200 ] || die "bob's No group list: $(cat "$tmp/body")"
! grep -q "$PORTAL\|S76 " "$tmp/body" && pass "isolation: bob's No group list has none of tenant A's tickets" || fail "isolation: bob's No group list: $(cat "$tmp/body")"
STATUS=$(call "$BOB" GET /api/v1/groups)
if [ "$STATUS" = 403 ] || ! grep -q "$A" "$tmp/body"; then pass "isolation: bob's /groups ($STATUS) names none of tenant A's groups"; else fail "isolation: bob's /groups: $(cat "$tmp/body")"; fi

echo "== AC3 and AC4 policy: alice reads what she raised and what is in her groups; $NG_USER reads what they raised"
[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || die "incident access: $(cat "$tmp/body")"
json "$tmp/body" '({rules: j.rules, masks: j.masks || []})' >"$tmp/access-original.json"
cat >"$tmp/access-kit.json" <<EOT
{"rules":{"format":2,"conditions":[],"policies":[
 {"name":"kit_admins","ops":["read","write","internal"],"when":{"member_of":{"groups":["$ADMINS"]}}},
 {"name":"kit_desk_own","ops":["read","write","internal"],"when":{"all":[{"member_of":{"groups":["$DESK"]}},{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]}},
 {"name":"kit_desk_queue","ops":["read","write","internal"],"when":{"all":[{"member_of":{"groups":["$DESK"]}},{"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}]}},
 {"name":"kit_nogroup_own","ops":["read","write","internal"],"when":{"all":[{"member_of":{"users":["$NG_ID"]}},{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]}}]},
 "masks":[]}
EOT
RESTORE=1
publish_access "$tmp/access-kit.json" || die "could not publish the kit's access policy"
ALICE=$(token alice@tenant-a.test dev-only-alice)
ALICE_TICKET=$(raise "$ALICE" "S76 alice $RUN")
export S76_ALICE_NUMBER="$(number_of "$ALICE" "$ALICE_TICKET")"
[ "$(call "$ALICE" GET "$INC?$NOGROUP_Q")" = 200 ] || die "alice's No group list: $(cat "$tmp/body")"
if [ "$(json "$tmp/body" 'j.items.every((r) => r.number === process.env.S76_ALICE_NUMBER) && j.total === 1')" = true ]; then pass "AC3 api: alice's No group list is the one ticket she raised, not the portal ticket"; else fail "AC3 api: alice's No group list: $(cat "$tmp/body")"; fi
NG=$(token "$NG_USER" "$NG_PASSWORD")
NG_TICKET=$(raise "$NG" "S76 no-group user $RUN")
[ "$(call "$NG" GET "$INC?$NOGROUP_Q")" = 200 ] && [ "$(json "$tmp/body" 'j.items.length')" = 1 ] && pass "AC4 api: the no-group user's No group list is the ticket they raised" || fail "AC4 api: the no-group user's No group list: $(cat "$tmp/body")"
# Read last: every no-group ticket of this run is raised by now (portal, no-group user, alice).
[ "$(call "$ADMIN" GET "$INC?$NOGROUP_Q&filter%5Bstate%5D%5Bin%5D=new,in_progress")" = 200 ] || die "the No group list: $(cat "$tmp/body")"
export S76_NOGROUP_TOTAL="$(json "$tmp/body" 'j.total_state === "exact" ? String(j.total) : "?"')"
echo "  the API counts $S76_NOGROUP_TOTAL tickets with no group in the open states"
kit "AC1 browser" --grep "@ac1"
kit "AC3 browser" --grep "@ac3"
kit "AC4 browser: a user in no group" --grep "@ac4"

echo "== AC4 masked: a policy that masks the assignment group from everyone but the admins"
sed 's/"masks":\[\]/"masks":[{"field":"assignment_group","read":{"groups":["'"$ADMINS"'"]},"write":{"groups":["'"$ADMINS"'"]}}]/' "$tmp/access-kit.json" >"$tmp/access-masked.json"
publish_access "$tmp/access-masked.json" || die "could not publish the masked policy"
NG=$(token "$NG_USER" "$NG_PASSWORD")
[ "$(call "$NG" GET "$INC?$NOGROUP_Q")" = 400 ] && grep -q masked_field "$tmp/body" && pass "AC4 api: the empty filter on the masked group is 400 masked_field" || fail "AC4 api: $(cat "$tmp/body")"
kit "AC4 browser: masked, no tab" --grep "@masked"

echo "== AC2: the admin gives the portal ticket to $OTHER_PATH, a group they are not in"
publish_access "$tmp/access-kit.json" || die "could not publish the kit's access policy"
kit "AC2 browser" --grep "@ac2"
call "$ADMIN" GET "$INC/$PORTAL" >/dev/null
[ "$(json "$tmp/body" "$GROUP_OF === '$DESK' && j.version === 2")" = true ] && pass "AC2 api: the ticket is in $OTHER_PATH after one save (version 2)" || fail "AC2 api: $(cat "$tmp/body")"
ALICE=$(token alice@tenant-a.test dev-only-alice)
[ "$(call "$ALICE" GET "$INC/$PORTAL")" = 200 ] && pass "AC2 api: alice, a member of $OTHER_PATH, reads it" || fail "AC2 api: alice cannot read it: $(cat "$tmp/body")"
kit "AC2 browser: in a member's queue" --grep "@member"
publish_access "$tmp/access-original.json" && RESTORE=0 && echo "  the original incident access policy is back" || fail "the original incident access policy is not back"

echo "== AC5 (API): a workflow that sets a removed group fails after one attempt, and the ticket is unchanged"
echo "  not in this kit: covered by the Go tests TICK-1531 added for ErrAssignmentGroupRemoved; see docs/acceptance/S76/README.md."

[ "$bad" = 0 ] && echo "s76: PASS" || { echo "s76: FAIL"; exit 1; }
