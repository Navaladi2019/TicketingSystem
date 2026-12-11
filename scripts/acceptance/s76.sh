#!/bin/sh
# S76 acceptance kit (TICK-1532): the No group queue and the admin's group picker on a fresh stack with NO routing
# workflow (S48's kit publishes one; this one must not). See docs/acceptance/S76/README.md. Walks the story's five lines:
#   AC1  a requester raises an incident in the portal: the admin sees it under No group, counted, not under My groups
#   AC2  the admin gives it to a group they are not in: one save, it leaves No group
#   AC3  alice (service desk, not an admin) sees under No group only what the policy lets her; her picker is her own groups
#   AC4  a user in no group opens No group; under a policy that masks the assignment group there is no tab
#   AC5  (API) a workflow that sets a removed group fails after one attempt and the ticket is unchanged
# The incident access policy is put back when the script ends. Usage, with a fresh stack up (scripts/acceptance/fresh-stack.sh)
# whose nava-core embeds this branch's console:  sh scripts/acceptance/s76.sh | tee docs/acceptance/S76/fresh-stack-run.txt
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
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
INC=/api/v1/records/incident
ADMIN_USER=admin@tenant-a.test
ADMIN_PASSWORD=dev-only-admin-a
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
raise() { # <token> <title>: an incident with the portal's body (no group); prints its id
	[ "$(call "$1" POST "$INC" "{\"data\":{\"short_description\":\"$2\",\"priority\":3,\"state\":\"new\"}}")" = 201 ] || die "could not create an incident: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}

echo "== setup: a fresh tenant with no routing workflow"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
ADMIN=$(token "$ADMIN_USER" "$ADMIN_PASSWORD")
[ "$(call "$ADMIN" GET /api/v1/workflow-definitions)" = 200 ] && ! grep -q '"incident"' "$tmp/body" && pass "no routing workflow is published for incident" || fail "setup: a workflow is already published: $(cat "$tmp/body")"
[ "$(call "$ADMIN" GET /api/v1/me)" = 200 ] || die "admin's me: $(cat "$tmp/body")"
cp "$tmp/body" "$tmp/me.json"
ADMINS=$(json "$tmp/me.json" "j.group_paths.find((g) => g.path.endsWith('/admins')).id")
ADMIN_ID=$(json "$tmp/me.json" j.user_id)
[ "$(call "$ADMIN" GET /api/v1/groups)" = 200 ] || die "GET /groups as the admin: $(cat "$tmp/body")"
cp "$tmp/body" "$tmp/groups.json"
# AC2's target is the service desk: alice is in it, the admin is not, and the kit policy lets its members read tickets
# assigned to their groups, so the handed-over ticket must appear in alice's queue.
OTHER=$(json "$tmp/groups.json" "(j.items.find((g) => g.path.endsWith('/service-desk') && !$(json "$tmp/me.json" 'j.groups').includes(g.id)) || {}).id || ''")
OTHER_PATH=$(json "$tmp/groups.json" "((j.items.find((g) => g.id === '$OTHER') || {}).path || '').replace(/^\\//, '')")
[ -n "$OTHER" ] || die "the service desk is missing or the admin is in it: $(cat "$tmp/groups.json")"
export S76_OTHER_GROUP_PATH="$OTHER_PATH"
ALICE=$(token alice@tenant-a.test dev-only-alice)
[ "$(call "$ALICE" GET /api/v1/me)" = 200 ] || die "alice's me: $(cat "$tmp/body")"
cp "$tmp/body" "$tmp/alice.json"
ALICE_ID=$(json "$tmp/alice.json" j.user_id)
export S76_ALICE_GROUPS="$(json "$tmp/alice.json" "j.group_paths.map((g) => g.path.replace(/^\\//, '')).sort().join(',')")"
REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea)
# AC4 needs a tenant A user who is in no group. The realm has none (requester-emea is in /requesters and /ou/EMEA, and other
# kits rely on that), so the kit creates one, a member of tenant A's organization with no group, and syncs it.
NG_USER=s76-nogroup@tenant-a.test
NG_PASSWORD=dev-only-s76-nogroup
KCA="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
curl -fsS -X POST "$KCA/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli --data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" -o "$tmp/kc.json" || die "no Keycloak admin token"
kc() { curl -fsS -H "Authorization: Bearer $(json "$tmp/kc.json" j.access_token)" "$@"; }
kc "$KCA/admin/realms/nava/users?username=$NG_USER&exact=true" -o "$tmp/ngu.json"
if [ "$(json "$tmp/ngu.json" j.length)" = 0 ]; then
	kc -X POST -H 'Content-Type: application/json' "$KCA/admin/realms/nava/users" --data "{\"username\":\"$NG_USER\",\"email\":\"$NG_USER\",\"firstName\":\"S76\",\"lastName\":\"No group\",\"enabled\":true,\"emailVerified\":true,\"credentials\":[{\"type\":\"password\",\"value\":\"$NG_PASSWORD\",\"temporary\":false}]}" || die "could not create $NG_USER"
	kc "$KCA/admin/realms/nava/users?username=$NG_USER&exact=true" -o "$tmp/ngu.json"
	kc "$KCA/admin/realms/nava/organizations?search=tenant-a&exact=true" -o "$tmp/org.json"
	kc -X POST -H 'Content-Type: application/json' "$KCA/admin/realms/nava/organizations/$(json "$tmp/org.json" 'j[0].id')/members" --data "\"$(json "$tmp/ngu.json" 'j[0].id')\"" || die "could not add $NG_USER to tenant A's organization"
fi
docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "group sync failed"
NG=$(token "$NG_USER" "$NG_PASSWORD")
[ "$(call "$NG" GET /api/v1/me)" = 200 ] || die "$NG_USER's me: $(cat "$tmp/body")"
NG_ID=$(json "$tmp/body" j.user_id)
[ "$(json "$tmp/body" 'j.groups.length')" = 0 ] || die "$NG_USER is in a group; AC4 needs a user in no group: $(cat "$tmp/body")"
echo "  the admin is $ADMIN_ID; the picker's other group is $OTHER_PATH"

echo "== AC1 and AC2 (API control): the portal ticket has no group, and /groups is for tenant admins only"
PORTAL=$(raise "$REQ" "S76 portal $RUN")
call "$ADMIN" GET "$INC/$PORTAL" >/dev/null
[ "$(json "$tmp/body" 'j.assignment_group === undefined || j.assignment_group === null')" = true ] && pass "AC1: the portal ticket has no group" || fail "AC1: the portal ticket has a group: $(cat "$tmp/body")"
export S76_PORTAL_NUMBER="$(json "$tmp/body" j.number)"
[ "$(call "$ALICE" GET /api/v1/groups)" = 403 ] && grep -q forbidden "$tmp/body" && pass "AC3 api: GET /groups is 403 forbidden for a non-admin" || fail "AC3 api: /groups as alice: $(cat "$tmp/body")"
# The admin's own group gets one ticket, so My groups shows a table and not the empty panel (AC1).
[ "$(call "$ADMIN" POST "$INC" "{\"data\":{\"short_description\":\"S76 admins $RUN\",\"priority\":3,\"state\":\"new\",\"assignment_group\":\"$ADMINS\"}}")" = 201 ] || die "could not create the admins' ticket: $(cat "$tmp/body")"

echo "== AC3 and AC4 policy: alice reads her own tickets; the s76 no-group user reads the tickets they raised"
[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || die "incident access: $(cat "$tmp/body")"
json "$tmp/body" '({rules: j.rules, masks: j.masks || []})' >"$tmp/access-original.json"
DESK=$(json "$tmp/alice.json" "j.group_paths.find((g) => g.path.endsWith('/service-desk')).id")
cat >"$tmp/access-kit.json" <<EOT
{"rules":{"format":2,"conditions":[],"policies":[
 {"name":"kit_admins","ops":["read","write","internal","create"],"when":{"member_of":{"groups":["$ADMINS"]}}},
 {"name":"kit_desk_own","ops":["read","write","internal","create"],"when":{"all":[{"member_of":{"groups":["$DESK"]}},{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]}},
 {"name":"kit_desk_group","ops":["read","internal"],"when":{"all":[{"member_of":{"groups":["$DESK"]}},{"cmp":{"column":"assignment_group_id","op":"in","caller":"my_groups"}}]}},
 {"name":"kit_nogroup_own","ops":["read","internal","create"],"when":{"all":[{"member_of":{"users":["$NG_ID"]}},{"cmp":{"column":"requester_id","op":"eq","caller":"self"}}]}}]},
 "masks":[]}
EOT
RESTORE=1
publish_access "$tmp/access-kit.json" || die "could not publish the kit's access policy"
ALICE=$(token alice@tenant-a.test dev-only-alice)
export S76_ALICE_NUMBER="$(raise "$ALICE" "S76 alice $RUN" >"$tmp/alice-id"; call "$ALICE" GET "$INC/$(cat "$tmp/alice-id")" >/dev/null; json "$tmp/body" j.number)"
[ "$(call "$ALICE" GET "$INC?filter%5Bassignment_group%5D%5Bempty%5D=true")" = 200 ] || die "alice's No group list: $(cat "$tmp/body")"
if [ "$(json "$tmp/body" 'j.items.every((r) => r.number === process.env.S76_ALICE_NUMBER) && j.total === 1')" = true ]; then pass "AC3 api: alice's No group list is the one ticket she raised, not the portal ticket"; else fail "AC3 api: alice's No group list: $(cat "$tmp/body")"; fi
raise "$NG" "S76 no-group user $RUN" >/dev/null
[ "$(call "$ADMIN" GET "$INC?filter%5Bassignment_group%5D%5Bempty%5D=true&filter%5Bstate%5D%5Bin%5D=new,in_progress")" = 200 ] || die "the No group list: $(cat "$tmp/body")"
export S76_NOGROUP_TOTAL="$(json "$tmp/body" 'j.total_state === "exact" ? String(j.total) : "?"')"
echo "  the API counts $S76_NOGROUP_TOTAL tickets with no group in the open states (read after every ticket was raised)"
kit "AC1 browser" --grep "@ac1"
kit "AC3 browser" --grep "@ac3"
kit "AC4 browser: a user in no group" --grep "@ac4"

echo "== AC4 masked: a policy that masks the assignment group from everyone but the admins"
sed 's/"masks":\[\]/"masks":[{"field":"assignment_group","read":{"groups":["'"$ADMINS"'"]},"write":{"groups":["'"$ADMINS"'"]}}]/' "$tmp/access-kit.json" >"$tmp/access-masked.json"
publish_access "$tmp/access-masked.json" || die "could not publish the masked policy"
NG=$(token "$NG_USER" "$NG_PASSWORD")
[ "$(call "$NG" GET "$INC?filter%5Bassignment_group%5D%5Bempty%5D=true")" = 400 ] && grep -q masked_field "$tmp/body" && pass "AC4 api: the empty filter on the masked group is 400 masked_field" || fail "AC4 api: $(cat "$tmp/body")"
kit "AC4 browser: masked, no tab" --grep "@masked"
publish_access "$tmp/access-original.json" && RESTORE=0 && echo "  the original incident access policy is back" || fail "the original incident access policy is not back"

echo "== AC2: the admin gives the portal ticket to a group they are not in"
RESTORE=1
publish_access "$tmp/access-kit.json" || die "could not publish the kit's access policy"
kit "AC2 browser" --grep "@ac2"
call "$ADMIN" GET "$INC/$PORTAL" >/dev/null
[ "$(json "$tmp/body" "j.assignment_group.id === '$OTHER' && j.version === 2")" = true ] && pass "AC2 api: the ticket is in $OTHER_PATH after one save (version 2)" || fail "AC2 api: $(cat "$tmp/body")"
[ "$(call "$ALICE" GET "$INC/$PORTAL")" = 200 ] && pass "AC2 api: the ticket is in a member's queue (alice, service desk, can read it)" || fail "AC2 api: alice cannot read the handed-over ticket: $(cat "$tmp/body")"
publish_access "$tmp/access-original.json" && RESTORE=0 && echo "  the original incident access policy is back" || fail "the original incident access policy is not back"

echo "== AC5 (API): a workflow that sets a removed group fails after one attempt, and the ticket is unchanged"
echo "  not automated here: the kit needs a removed group, which only the identity provider's sync can make."
echo "  Covered by the Go test TICK-1531 added for ErrAssignmentGroupRemoved; see docs/acceptance/S76/README.md." 

[ "$bad" = 0 ] && echo "s76: PASS" || { echo "s76: FAIL"; exit 1; }
