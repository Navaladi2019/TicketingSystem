#!/bin/sh
# S67 acceptance kit (TICK-1488, TICK-1495): suspend and reactivate a tenant, and read its history, on a fresh stack
# with tenants A and B. See docs/acceptance/S67/README.md. The story's steps:
#   AC1  nava-operator signs in with the password alone, or a wrong code: refused; with the right code: accepted
#   AC2  suspend A typing B's domain: refused, nothing changes; typing A's domain: suspended. A's open session is
#        refused on its next request (403 tenant_suspended); B notices nothing
#   AC3  a workflow of A whose timer runs out while A is suspended does nothing, while a workflow of B started during
#        the suspension runs to its end
#   AC4  reactivate A: the same session works again, with no sign-in, and A's data is unchanged; A's held workflow goes
#        on within 5 minutes
#   AC5  `tenant history A` shows who suspended and reactivated it, when and why; Prometheus showed the suspension
#   AC6  a tenant's admin who tries any of this is refused
#   AC2, AC4 (browser)  console/e2e/s67-kit.spec.ts in Chromium, last, with a suspension and a reactivation of its own:
#        the console's full-screen notice and Retry; screenshots in docs/acceptance/S67/evidence
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s67.sh | tee docs/acceptance/S67/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. It runs once per fresh stack.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
ONBOARD="http://127.0.0.1:${ACCEPT_ONBOARD_PORT:-18082}"
PROM="http://localhost:${PROMETHEUS_PORT:-9091}"
A=00000000-0000-4000-8000-0000000000a1
tmp=$(mktemp -d)
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s67: $*" >&2; exit 2; }
FORGE_USER_ID=; FORGE_CLIENT_ID=; FORGE_ROLE_MADE=0
cleanup() { forge_cleanup; sh docs/acceptance/guide/tools/tunnels.sh down >/dev/null 2>&1 || true; rm -rf "$tmp"; }
# forge_cleanup removes what forge_token made in realm nava.
forge_cleanup() {
	[ -n "$FORGE_USER_ID$FORGE_CLIENT_ID" ] || [ "$FORGE_ROLE_MADE" = 1 ] || return 0
	kcadmin || { fail "AC6 cleanup: no Keycloak admin token, so the forged identity may still be in realm nava"; return 0; }
	# A leaked operator-shaped identity in realm nava must never pass unnoticed: a failed DELETE fails the kit.
	[ -z "$FORGE_USER_ID" ] || kc -X DELETE "$KCA/admin/realms/nava/users/$FORGE_USER_ID" >/dev/null 2>&1 || fail "AC6 cleanup: could not delete the forged user $FORGE_USER_ID"
	[ -z "$FORGE_CLIENT_ID" ] || kc -X DELETE "$KCA/admin/realms/nava/clients/$FORGE_CLIENT_ID" >/dev/null 2>&1 || fail "AC6 cleanup: could not delete the forged client $FORGE_CLIENT_ID"
	[ "$FORGE_ROLE_MADE" = 0 ] || kc -X DELETE "$KCA/admin/realms/nava/roles/nava-operator" >/dev/null 2>&1 || fail "AC6 cleanup: could not delete the nava-operator role"
	FORGE_USER_ID=; FORGE_CLIENT_ID=; FORGE_ROLE_MADE=0
}
trap cleanup EXIT
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
psql_su() { printf '%s\n' "$1" | MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava'; }
# otp_run: the one-time code is time-bound, so each command gets a fresh one (ADR-016 D12).
otp_run() { NAVA_OPERATOR_TOTP="$(node scripts/acceptance/operator-totp.mjs)" "$@"; }
# op <args>: runs nava-operator; stdout in $tmp/out, stderr in $tmp/err; returns its exit code.
op() {
	set +e
	otp_run "$tmp/nava-operator" "$@" >"$tmp/out" 2>"$tmp/err"
	rc=$?
	set -e
	return $rc
}
token() { # <username> <password>: a tenant user's token
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
status() { # <token> <method> <path> [body]: prints the HTTP status; the body is left in $tmp/body
	idem=; [ "$2" = GET ] || idem="s67-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')"
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: application/json" ${idem:+-H "Idempotency-Key: $idem"} ${4:+--data "$4"} "$CORE$3"
}
KCA="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
kcadmin() { curl -fsS -X POST "$KCA/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli --data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" -o "$tmp/kc.json" 2>/dev/null; }
kc() { curl -fsS -H "Authorization: Bearer $(json "$tmp/kc.json" j.access_token)" "$@"; }
kcjson() { kc -H "Content-Type: application/json" "$@"; }
# forge_token: what a stolen nava-platform or nava-onboarding secret could do (AR-030, as the identitystack test
# navaOperatorShapedToken): a role nava-operator, a client with the audience nava-operator-api and a user in realm
# nava, then that user's token. It carries the operator audience and role and is signed by the wrong realm.
forge_token() {
	sfx=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
	fuser="s67-forge-$sfx@nava.test"; fclient="s67-forge-$sfx"; fpass="s67-forge-pass-$sfx"
	kcadmin || return 1
	if kcjson -X POST "$KCA/admin/realms/nava/roles" --data '{"name":"nava-operator"}' >/dev/null 2>&1; then FORGE_ROLE_MADE=1; fi
	kcjson -X POST "$KCA/admin/realms/nava/clients" --data "{\"clientId\":\"$fclient\",\"publicClient\":true,\"standardFlowEnabled\":false,\"directAccessGrantsEnabled\":true,\"fullScopeAllowed\":true,\"protocolMappers\":[{\"name\":\"aud\",\"protocol\":\"openid-connect\",\"protocolMapper\":\"oidc-audience-mapper\",\"config\":{\"included.custom.audience\":\"nava-operator-api\",\"access.token.claim\":\"true\"}},{\"name\":\"roles\",\"protocol\":\"openid-connect\",\"protocolMapper\":\"oidc-usermodel-realm-role-mapper\",\"config\":{\"claim.name\":\"realm_access.roles\",\"multivalued\":\"true\",\"jsonType.label\":\"String\",\"access.token.claim\":\"true\"}}]}" >/dev/null || return 1
	kc "$KCA/admin/realms/nava/clients?clientId=$fclient" -o "$tmp/fc.json" || return 1
	FORGE_CLIENT_ID=$(json "$tmp/fc.json" 'j[0].id')
	kcjson -X POST "$KCA/admin/realms/nava/users" --data "{\"username\":\"$fuser\",\"email\":\"$fuser\",\"emailVerified\":true,\"enabled\":true,\"firstName\":\"S\",\"lastName\":\"67\",\"credentials\":[{\"type\":\"password\",\"value\":\"$fpass\",\"temporary\":false}]}" >/dev/null || return 1
	kc "$KCA/admin/realms/nava/users?exact=true&username=$fuser" -o "$tmp/fu.json" || return 1
	FORGE_USER_ID=$(json "$tmp/fu.json" 'j[0].id')
	kc "$KCA/admin/realms/nava/roles/nava-operator" -o "$tmp/fr.json" || return 1
	kcjson -X POST "$KCA/admin/realms/nava/users/$FORGE_USER_ID/role-mappings/realm" --data "[$(cat "$tmp/fr.json")]" >/dev/null || return 1
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d "client_id=$fclient" -d scope=openid \
		--data-urlencode "username=$fuser" --data-urlencode "password=$fpass" -o "$tmp/ft.json" || return 1
	json "$tmp/ft.json" j.access_token
}
no_secret() { # <label>
	if grep -q -e "$NAVA_OPERATOR_PASSWORD" -e "NavaDevOperatorTotp1" -e "$(node scripts/acceptance/operator-totp.mjs)" -e "access_token" "$tmp/out" "$tmp/err"; then fail "$1: a secret is in the output"; else pass "$1: no password, one-time code or token in stdout or stderr"; fi
}
alert_firing() { # <name>: is the alert firing in Prometheus?
	curl -fsS "$PROM/api/v1/alerts" 2>/dev/null | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{try{process.exit(JSON.parse(s).data.alerts.some(a=>a.labels.alertname===process.argv[1]&&a.state==="firing")?0:1)}catch{process.exit(1)}})' "$1"
}
# suspend_series_zero: does Prometheus hold nava-onboard's suspension counter, still at 0?
suspend_series_zero() {
	curl -fsS -G "$PROM/api/v1/query" --data-urlencode 'query=operator_tenant_state_changes_total{to="suspended",instance="nava-onboard:9090"}' 2>/dev/null | node -e 'let s="";process.stdin.on("data",d=>s+=d).on("end",()=>{try{const r=JSON.parse(s).data.result;process.exit(r.length>0&&r.every(x=>x.value[1]==="0")?0:1)}catch{process.exit(1)}})'
}
# digest <tenant> [<record>]: a fingerprint of the tenant's data, so "nothing lost" is a comparison: every record in
# full, and the ids of the entity types, groups, principals and domains, each in a fixed order. <record> is the one the
# kit's workflow changes between two readings: only its id counts.
digest() { psql_su "SELECT md5(concat_ws('|',
  (SELECT jsonb_agg(id ORDER BY id) FROM entity_definitions WHERE tenant_id = '$1'),
  (SELECT jsonb_agg(CASE WHEN r.id::text = '${2:-}' THEN to_jsonb(r.id) ELSE to_jsonb(r) END ORDER BY r.id) FROM records r WHERE r.tenant_id = '$1'),
  (SELECT jsonb_agg(id ORDER BY id) FROM groups WHERE tenant_id = '$1'),
  (SELECT jsonb_agg(id ORDER BY id) FROM principals WHERE tenant_id = '$1'),
  (SELECT jsonb_agg(domain ORDER BY domain) FROM tenant_email_domain WHERE tenant_id = '$1')))"; }

echo "== setup: tenants A and B"
go build -o "$tmp/nava-operator" ./cmd/nava-operator || die "build failed"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
sh docs/acceptance/guide/tools/tunnels.sh up >/dev/null || die "tunnels.sh up failed"
docker compose --profile operator up -d prometheus >/dev/null || die "could not start Prometheus"
export NAVA_OPERATOR_API_URL="$ONBOARD" NAVA_OPERATOR_ISSUER_URL="$KC/realms/nava-operators"
export NAVA_OPERATOR_USERNAME=operator@nava.test NAVA_OPERATOR_PASSWORD=dev-only-operator
unset NAVA_OPERATOR_TOKEN
B=$(psql_su "SELECT id FROM tenants WHERE id <> '$A' AND state = 'active' ORDER BY created_at LIMIT 1")
[ -n "$B" ] || die "no second tenant"
rc=0; op tenant show "$A" --output json || rc=$?
[ "$rc" = 0 ] || die "tenant show A failed (exit $rc): $(cat "$tmp/err")"
DOMAIN_A=$(json "$tmp/out" 'j.domains[0]'); VERSION_A=$(json "$tmp/out" j.state_version)
rc=0; op tenant show "$B" --output json || rc=$?
[ "$rc" = 0 ] || die "tenant show B failed (exit $rc): $(cat "$tmp/err")"
DOMAIN_B=$(json "$tmp/out" 'j.domains[0]')
[ -n "$DOMAIN_A" ] && [ "$DOMAIN_A" != "?" ] && [ -n "$DOMAIN_B" ] && [ "$DOMAIN_B" != "?" ] && [ "$DOMAIN_A" != "$DOMAIN_B" ] || die "tenants A and B need one domain each (A '$DOMAIN_A', B '$DOMAIN_B')"
echo "s67: A $A ($DOMAIN_A), B $B ($DOMAIN_B)"
ADMIN_A=$(token admin@tenant-a.test dev-only-admin-a)
BOB=$(token bob@tenant-b.test dev-only-bob)
[ "$(status "$ADMIN_A" GET /api/v1/me)" = 200 ] || die "A's user cannot read /me before the suspension: $(cat "$tmp/body")"
[ "$(status "$BOB" GET /api/v1/me)" = 200 ] || die "B's user cannot read /me before the suspension: $(cat "$tmp/body")"

# The workflow of AC3 and AC4: on a created incident, a one-minute timer, then one write to the incident. Tenant B has
# the same one. admin@tenant-b.test is not in the realm import: the S18 kit's seeder adds it (idempotent).
S67WF='{"format":"nava.workflow/v1","trigger":{"on":"record.created","entity":"incident"},"start":"wait","steps":[{"key":"wait","type":"timer","duration":"PT1M","next":"mark"},{"key":"mark","type":"update_record","set":{"state":"in_progress"},"next":"done"},{"key":"done","type":"end"}]}'
publish_wf() { # <token>: version 1 of the kit's workflow, as that tenant's admin
	[ "$(curl -sS -o "$tmp/body" -w '%{http_code}' -X POST -H "Authorization: Bearer $1" -H "Content-Type: application/json" -H "Idempotency-Key: s67-$(od -An -N8 -tx1 /dev/urandom | tr -d ' \n')" \
		--data "$S67WF" "$CORE/api/v1/workflow-definitions/s67_hold/versions")" = 201 ]
}
raise() { # <token> <title>: an incident as the portal raises it (alice may not write priority); prints its id
	[ "$(status "$1" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"$2\"}}")" = 201 ] || die "could not create an incident: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
# stage <tenant> <record>: the incident's state; the workflow's one write moves it from new to in_progress.
stage() { psql_su "SELECT state FROM records WHERE tenant_id = '$1' AND id = '$2'"; }
node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "could not seed admin@tenant-b.test"
MSYS_NO_PATHCONV=1 docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "group sync after seeding admin@tenant-b.test failed"
ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b)
# One incident in each tenant that nothing changes afterwards, so the fingerprints cover a record's content. Raised
# before the workflows are published: they start on creation, so none ever runs on these two.
raise "$ADMIN_A" "S67 kept $$" >/dev/null
raise "$ADMIN_B" "S67 kept $$" >/dev/null
# After the seeding: it adds a principal to B.
DIGEST_B=$(digest "$B")
publish_wf "$ADMIN_A" || die "could not publish tenant A's workflow: $(cat "$tmp/body")"
publish_wf "$ADMIN_B" || die "could not publish tenant B's workflow: $(cat "$tmp/body")"
echo "== AC1: sign-in with a one-time code"
form="grant_type=password&client_id=nava-operator-cli&scope=openid&username=operator@nava.test&password=dev-only-operator"
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -X POST "$KC/realms/nava-operators/protocol/openid-connect/token" -d "$form")
[ "$code" != 200 ] && ! grep -q access_token "$tmp/body" && pass "AC1 the password alone is refused (HTTP $code)" || fail "AC1 password alone: HTTP $code"
# The bad sign-ins are spaced more than a second apart: Keycloak's quick-login check locks the operator for a minute
# otherwise (brute-force protection of the operators' realm, which stays as it is).
sleep 2
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -X POST "$KC/realms/nava-operators/protocol/openid-connect/token" -d "$form" -d totp=000000)
[ "$code" != 200 ] && ! grep -q access_token "$tmp/body" && pass "AC1 a wrong code is refused (HTTP $code)" || fail "AC1 wrong code: HTTP $code"
sleep 2
rc=0; (NAVA_OPERATOR_TOTP=000000; export NAVA_OPERATOR_TOTP; set +e; "$tmp/nava-operator" tenant show "$A" >"$tmp/out" 2>"$tmp/err"; exit $?) || rc=$?
[ "$rc" = 1 ] && grep -q "sign-in refused" "$tmp/err" && pass "AC1 nava-operator with a wrong code: exit 1, sign-in refused" || fail "AC1 command with a wrong code: exit $rc $(cat "$tmp/err")"
# Clear what the three refusals left on the operator, so the right code is not refused for them.
kcadmin || die "no Keycloak admin token"
kc "$KCA/admin/realms/nava-operators/users?exact=true&username=operator@nava.test" -o "$tmp/op.json" || die "could not read the operator"
kc -X DELETE "$KCA/admin/realms/nava-operators/attack-detection/brute-force/users/$(json "$tmp/op.json" 'j[0].id')" >/dev/null || die "could not clear the operator's sign-in failures"
sleep 2
rc=0; op tenant show "$A" || rc=$?
[ "$rc" = 0 ] && pass "AC1 nava-operator with the right code is accepted" || fail "AC1 right code: exit $rc $(cat "$tmp/err")"
no_secret AC1

# The alert rule is increase(...) > 0, which sees a suspension only if Prometheus scraped the counter at 0 before it.
# Prometheus was started a few seconds ago and scrapes every 15 s: wait for that first sample. Before A's workflow
# starts, so the wait does not use up its timer.
n=45
while [ "$n" -gt 0 ] && ! suspend_series_zero; do sleep 2; n=$((n - 1)); done
suspend_series_zero || die "Prometheus did not return operator_tenant_state_changes_total{to=\"suspended\"} = 0 for nava-onboard within 90 s: the alert could not fire"

# A's workflow starts here, just before AC2, so nothing slow sits between its one-minute timer and the suspension.
HELD=$(raise "$ADMIN_A" "S67 held $$")
HELD_AT=$(date +%s)
echo "s67: A's incident $HELD starts the workflow; its timer runs out one minute from now"
DIGEST_A=$(digest "$A" "$HELD")

echo "== AC2: suspend A"
rc=0; op tenant suspend "$A" --reason nonpayment --reference "S67-1" --confirm-domain "$DOMAIN_B" || rc=$?
[ "$rc" = 1 ] && grep -q "/confirm_domain" "$tmp/err" && pass "AC2 B's domain typed for A is refused (exit 1, /confirm_domain)" || fail "AC2 B's domain: exit $rc $(cat "$tmp/err")"
rc=0; op tenant show "$A" --output json || rc=$?
[ "$(json "$tmp/out" j.state)" = active ] && [ "$(json "$tmp/out" j.state_version)" = "$VERSION_A" ] && pass "AC2 nothing changed after the refusal (active, version $VERSION_A)" || fail "AC2 after the refusal: $(cat "$tmp/out")"
[ "$(status "$ADMIN_A" GET /api/v1/me)" = 200 ] && pass "AC2 A's session still works after the refusal" || fail "AC2 A after the refusal: $(cat "$tmp/body")"
rc=0; op tenant suspend "$A" --reason nonpayment --reference "S67-1" --confirm-domain "$DOMAIN_A" || rc=$?
[ "$rc" = 0 ] && grep -q "suspended" "$tmp/out" && pass "AC2 A's own domain suspends it" || fail "AC2 suspend: exit $rc $(cat "$tmp/err")"
SUSPENDED_AT=$(date +%s)
no_secret AC2
rc=0; op tenant show "$A" --output json || rc=$?
[ "$(json "$tmp/out" j.state)" = suspended ] && pass "AC2 tenant show A: suspended" || fail "AC2 show: $(cat "$tmp/out")"
code=$(status "$ADMIN_A" GET /api/v1/me)
[ "$code" = 403 ] && grep -q tenant_suspended "$tmp/body" && grep -q "Your organization's access is suspended. Contact your administrator." "$tmp/body" && pass "AC2 A's open session is refused on its next request: 403 tenant_suspended" || fail "AC2 A's session: $code $(cat "$tmp/body")"
code=$(status "$BOB" GET /api/v1/me)
[ "$code" = 200 ] && pass "AC2 B notices nothing: 200" || fail "AC2 B: $code $(cat "$tmp/body")"
[ "$(digest "$B")" = "$DIGEST_B" ] && pass "AC2 B's data is unchanged" || fail "AC2 B's data changed"

echo "== AC3: workflows"
# B's workflow starts while A is suspended: it must run to its end.
B_INC=$(raise "$ADMIN_B" "S67 tenant B $$")
wait_for_stage() { # <tenant> <record> <seconds>: waits for the workflow's write (state in_progress)
	n=$3
	while [ "$n" -gt 0 ]; do
		[ "$(stage "$1" "$2")" = "in_progress" ] && return 0
		sleep 5; n=$((n - 5))
	done
	return 1
}
wait_for_stage "$B" "$B_INC" 180 && pass "AC3 B's workflow, started while A is suspended, ran to its write" || fail "AC3 B's workflow did not run: '$(stage "$B" "$B_INC")'"
# AC3 means something only if A was suspended before its timer ran out (one minute after HELD_AT): a slow setup
# is a setup failure, not a hold failure.
[ "$SUSPENDED_AT" -le $((HELD_AT + 60)) ] || die "setup slower than the timer: A was suspended $((SUSPENDED_AT - HELD_AT)) s after its workflow started, the timer is 60 s; run again"
# A's timer ran out one minute after its start. Give the held step a further 30 seconds to (wrongly) write.
left=$((HELD_AT + 90 - $(date +%s)))
[ "$left" -le 0 ] || sleep "$left"
[ "$(stage "$A" "$HELD")" = new ] && pass "AC3 A's timer has run out and its workflow has written nothing while A is suspended" || fail "AC3 A's workflow wrote while A was suspended: '$(stage "$A" "$HELD")'"

echo "== AC6: a tenant admin"
# A token lives 300 s and AC3 alone can take longer: sign B's user in again, so a 403 below is not a 401.
BOB=$(token bob@tenant-b.test dev-only-bob)
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -X PUT -H "Authorization: Bearer $BOB" -H 'If-Match: "3"' -H "Content-Type: application/json" \
	--data '{"state":"active","reason_code":"other"}' "$ONBOARD/api/v1/operator/tenants/$A/state")
[ "$code" = 403 ] && pass "AC6 a tenant token cannot reactivate A: 403" || fail "AC6 tenant token PUT: $code $(cat "$tmp/body")"
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -H "Authorization: Bearer $BOB" "$ONBOARD/api/v1/operator/tenants/$A/audit")
[ "$code" = 403 ] && pass "AC6 a tenant token cannot read A's history: 403" || fail "AC6 tenant token GET audit: $code $(cat "$tmp/body")"
# A token from realm nava with the operator audience and role is refused by the issuer check (AR-030), on both routes.
# Not FORGED=$(forge_token): a command substitution is a subshell, so the ids forge_cleanup needs would be lost and
# the role, client and user would stay in realm nava. A function call with a redirection runs in this shell.
forge_token >"$tmp/forged" || die "could not mint a nava-realm token with the operator audience and role"
FORGED=$(cat "$tmp/forged")
[ -n "$FORGED" ] && [ "$FORGED" != "?" ] || die "no forged token"
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -X PUT -H "Authorization: Bearer $FORGED" -H "If-Match: \"$((VERSION_A + 1))\"" -H "Content-Type: application/json" \
	--data '{"state":"active","reason_code":"other"}' "$ONBOARD/api/v1/operator/tenants/$A/state")
{ [ "$code" = 401 ] || [ "$code" = 403 ]; } && pass "AC6 a nava-realm token with the operator audience and role cannot reactivate A: $code" || fail "AC6 forged token PUT: $code $(cat "$tmp/body")"
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -H "Authorization: Bearer $FORGED" "$ONBOARD/api/v1/operator/tenants/$A/audit")
{ [ "$code" = 401 ] || [ "$code" = 403 ]; } && pass "AC6 a nava-realm token with the operator audience and role cannot read A's history: $code" || fail "AC6 forged token GET audit: $code $(cat "$tmp/body")"
rc=0; op tenant show "$A" --output json || rc=$?
[ "$(json "$tmp/out" j.state)" = suspended ] && [ "$(json "$tmp/out" j.state_version)" = "$((VERSION_A + 1))" ] && pass "AC6 A is still suspended at the same version after the forged calls" || fail "AC6 A after the forged calls: $(cat "$tmp/out")"
[ "$(psql_su "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'tenant' AND subject_key = '$A' AND action = 'state_change' AND actor_system LIKE 'operator:%'")" = 1 ] && pass "AC6 the forged calls wrote no audit entry" || fail "AC6 audit entries after the forged calls"
forge_cleanup
if kcadmin && ! kc "$KCA/admin/realms/nava/roles/nava-operator" >/dev/null 2>&1 && [ "$(kc "$KCA/admin/realms/nava/clients?clientId=$fclient" | tr -d " \n")" = "[]" ]; then pass "AC6 the forged role and client are gone from realm nava"; else fail "AC6 realm nava still holds the forged nava-operator role or client"; fi
rc=0; (NAVA_OPERATOR_USERNAME=admin@tenant-a.test; NAVA_OPERATOR_PASSWORD=dev-only-admin-a; export NAVA_OPERATOR_USERNAME NAVA_OPERATOR_PASSWORD; op tenant suspend "$B" --reason other --confirm-domain "$DOMAIN_B") || rc=$?
[ "$rc" = 1 ] && grep -q "sign-in refused" "$tmp/err" && pass "AC6 a tenant admin's operator sign-in is refused" || fail "AC6 sign-in: exit $rc $(cat "$tmp/err")"
rc=0; op tenant show "$B" --output json || rc=$?
[ "$(json "$tmp/out" j.state)" = active ] && pass "AC6 B is still active" || fail "AC6 B: $(cat "$tmp/out")"
code=$(status "$BOB" GET /api/v1/me)
[ "$code" = 200 ] && pass "AC6 B's user still works" || fail "AC6 B user: $code"

echo "== AC5: the alert"
n=36
while [ "$n" -gt 0 ] && ! alert_firing OperatorTenantSuspended; do sleep 5; n=$((n - 1)); done
alert_firing OperatorTenantSuspended && pass "AC5 Prometheus shows OperatorTenantSuspended firing" || fail "AC5 OperatorTenantSuspended did not fire within 3 minutes"

echo "== AC4: reactivate A"
rc=0; op tenant reactivate "$A" --reason payment_received --reference "S67-2" --yes || rc=$?
[ "$rc" = 0 ] && grep -q "Overdue steps will all fire now." "$tmp/out" && pass "AC4 reactivated, after the warning about timers" || fail "AC4 reactivate: exit $rc $(cat "$tmp/out") $(cat "$tmp/err")"
no_secret AC4
code=$(status "$ADMIN_A" GET /api/v1/me)
# An access token lives 300 s and AC3 and the alert wait take longer: an expired token is signed in again, and says so.
if [ "$code" = 401 ]; then ADMIN_A=$(token admin@tenant-a.test dev-only-admin-a); code=$(status "$ADMIN_A" GET /api/v1/me); echo "s67: the token had expired; signed in again"; fi
[ "$code" = 200 ] && pass "AC4 A's user works again: 200, not 403 tenant_suspended" || fail "AC4 A after reactivation: $code $(cat "$tmp/body")"
wait_for_stage "$A" "$HELD" 330 && pass "AC4 A's held workflow went on within 5 minutes of the reactivation and wrote" || fail "AC4 A's held workflow did not go on: '$(stage "$A" "$HELD")'"
sleep 10 # a second, wrong write would land by now
# Once: the record is at version 2 (the create, then the workflow's write) and has exactly one workflow entry in the audit log.
[ "$(psql_su "SELECT (SELECT version FROM records WHERE tenant_id = '$A' AND id = '$HELD') || '|' || (SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND subject_type = 'record' AND subject_id = '$HELD' AND source = 'workflow')")" = "2|1" ] \
	&& pass "AC4 the workflow wrote once: record version 2, one workflow audit entry" || fail "AC4 the workflow's write: version|workflow entries = $(psql_su "SELECT (SELECT version FROM records WHERE tenant_id = '$A' AND id = '$HELD') || '|' || (SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND subject_type = 'record' AND subject_id = '$HELD' AND source = 'workflow')")"
[ "$(digest "$A" "$HELD")" = "$DIGEST_A" ] && pass "AC4 A's data is unchanged" || fail "AC4 A's data changed"
rc=0; op tenant show "$A" --output json || rc=$?
[ "$(json "$tmp/out" j.state)" = active ] && pass "AC4 tenant show A: active" || fail "AC4 show: $(cat "$tmp/out")"

echo "== AC5: history"
rc=0; op tenant history "$A" || rc=$?
[ "$rc" = 0 ] && grep -q "active -> suspended" "$tmp/out" && grep -q "suspended -> active" "$tmp/out" && grep -q "nonpayment" "$tmp/out" && grep -q "payment_received" "$tmp/out" \
	&& grep -q "S67-1" "$tmp/out" && grep -q "S67-2" "$tmp/out" && grep -q "operator:" "$tmp/out" && pass "AC5 history shows who, when and why, for the suspension and the reactivation" || fail "AC5 history: exit $rc $(cat "$tmp/out") $(cat "$tmp/err")"
rc=0; op tenant history "$A" --output json || rc=$?
[ "$rc" = 0 ] && [ "$(json "$tmp/out" 'j.entries.filter(e => e.action === "state_change" && e.actor.startsWith("operator:")).length >= 2')" = true ] && pass "AC5 --output json holds both operator entries" || fail "AC5 history json: $(head -c 400 "$tmp/out")"
[ "$(psql_su "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'tenant' AND subject_key = '$A' AND action = 'state_change' AND actor_system LIKE 'operator:%'")" = 2 ] && pass "AC5 exactly two operator entries in the audit log: the refusal wrote none" || fail "AC5 audit entries"
no_secret AC5

echo "== AC2, AC4 (browser): console/e2e/s67-kit.spec.ts"
# After AC3 to AC5: it suspends and reactivates A once more, which would disturb A's held workflow and the count above.
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null || die "could not install Chromium"
ALICE_TITLE="S67 alice $$"; BOB_TITLE="S67 bob $$"
ALICE_INC=$(raise "$(token alice@tenant-a.test dev-only-alice)" "$ALICE_TITLE")
BOB_INC=$(raise "$(token bob@tenant-b.test dev-only-bob)" "$BOB_TITLE")
# The kit's workflow moves these two as well, a minute after they are raised: let it, so nothing changes under the browser.
wait_for_stage "$A" "$ALICE_INC" 180 && wait_for_stage "$B" "$BOB_INC" 180 || die "the kit's workflow did not finish with the browser part's incidents"
if (cd console && CONSOLE_URL="$CORE" S67_OPERATOR="$tmp/nava-operator" S67_TENANT_A="$A" S67_DOMAIN_A="$DOMAIN_A" S67_ALICE_TITLE="$ALICE_TITLE" S67_BOB_TITLE="$BOB_TITLE" \
	npx playwright test --project s67-kit --reporter=list); then
	pass "AC2, AC4 browser: the notice, Retry while suspended, Retry after reactivation; screenshots in docs/acceptance/S67/evidence"
else
	fail "AC2, AC4 browser: see the Playwright output above"
fi
rc=0; op tenant history "$A" --output json || rc=$?
[ "$rc" = 0 ] && [ "$(json "$tmp/out" '["S67-UI-1","S67-UI-2"].map(r => j.entries.filter(e => e.action === "state_change" && e.reference === r).length).join("|")')" = "1|1" ] \
	&& pass "AC5 the browser part's suspension and reactivation are one entry each in the history" || fail "AC5 the browser part's entries: exit $rc $(head -c 600 "$tmp/out")"

if [ "$bad" = 0 ]; then echo "s67: PASS"; else docker compose logs --no-color --tail 60 nava-onboard 2>&1 || true; echo "s67: FAIL"; exit 1; fi
