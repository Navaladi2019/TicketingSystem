#!/bin/sh
# S75 acceptance kit (TICK-1521, TICK-1525): cancel a setup that failed halfway, and set the customer up again, on a
# fresh stack with a live tenant A. See docs/acceptance/S75/README.md. The story's steps:
#   AC0  (setup) tenant B's setup fails: Keycloak refuses its sign-in settings
#   AC1  B again with the right settings and a new key: refused, the domain is taken
#   AC2  the list finds B; cancelling it typing A's domain: refused, nothing changes; typing B's: cancelled, and the
#        list shows `abandoned`
#   AC3  the same cancel again succeeds and changes nothing
#   AC4  B set up with the same domain and the new key works and its admin signs in; the old key is refused
#   AC5  cancelling A is refused, and A's user still signs in
#   AC6  someone who is not an operator is refused
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s75.sh | tee docs/acceptance/S75/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
KCA="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
ONBOARD="http://127.0.0.1:${ACCEPT_ONBOARD_PORT:-18082}"
A=00000000-0000-4000-8000-0000000000a1
tmp=$(mktemp -d)
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s75: $*" >&2; exit 2; }
cleanup() { sh docs/acceptance/guide/tools/tunnels.sh down >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
rand() { od -An -N6 -tx1 /dev/urandom | tr -d ' \n'; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
psql_su() { printf '%s\n' "$1" | MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava'; }
# op <args>: runs nava-operator with a fresh one-time code (ADR-016 D12); stdout in $tmp/out, stderr in $tmp/err;
# returns its exit code.
op() {
	set +e
	NAVA_OPERATOR_TOTP="$(node scripts/acceptance/operator-totp.mjs)" "$tmp/nava-operator" "$@" >"$tmp/out" 2>"$tmp/err"
	rc=$?
	set -e
	return $rc
}
# create <key> [extra args]: sets tenant B up. Its sign-in provider has a public address, as the API requires.
create() {
	k=$1; shift
	op tenant create --idempotency-key "$k" --output json --admin-email "$ADMIN" --domain "$DOMAIN" --provider oidc --display-name "S75 $SUFFIX" \
		--setting clientId=nava-broker --setting authorizationUrl=https://93.184.216.34/auth \
		--setting tokenUrl=https://93.184.216.34/token --setting jwksUrl=https://93.184.216.34/jwks "$@"
}
me_a() { # A's user: the HTTP status of GET /me with a fresh sign-in
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test -d scope=openid \
		--data-urlencode username=admin@tenant-a.test --data-urlencode password=dev-only-admin-a -o "$tmp/tok.json" || die "A's user cannot sign in"
	curl -sS -o "$tmp/body" -w '%{http_code}' -H "Authorization: Bearer $(json "$tmp/tok.json" j.access_token)" "$CORE/api/v1/me"
}
# row <tenant>: state|version|bindings|domains|audit entries
row() { psql_su "SELECT concat_ws('|', state, state_version, (SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = t.id), (SELECT count(*) FROM tenant_email_domain WHERE tenant_id = t.id), (SELECT count(*) FROM platform_audit_log WHERE subject_type = 'tenant' AND subject_key = t.id::text)) FROM tenants t WHERE id = '$1'"; }
kc_left() { # <tenant>: how many organizations and identity providers Keycloak holds for it
	curl -fsS -X POST "$KCA/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli --data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" \
		--data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" -o "$tmp/kc.json" || die "no Keycloak admin token"
	H="Authorization: Bearer $(json "$tmp/kc.json" j.access_token)"
	curl -fsS -H "$H" "$KCA/admin/realms/nava/organizations?exact=true&search=t-$1" -o "$tmp/orgs.json" || die "could not list organizations"
	curl -fsS -H "$H" "$KCA/admin/realms/nava/identity-provider/instances?max=1000" -o "$tmp/idps.json" || die "could not list identity providers"
	echo "$(json "$tmp/orgs.json" j.length)|$(json "$tmp/idps.json" "j.filter(i => i.alias.includes('$1')).length")"
}
no_secret() { # <label>
	if grep -q -e "$NAVA_IDP_CLIENT_SECRET" -e "$NAVA_OPERATOR_PASSWORD" -e "NavaDevOperatorTotp1" -e "$(node scripts/acceptance/operator-totp.mjs)" -e "access_token" "$tmp/out" "$tmp/err"; then fail "$1: a secret is in the output"; else pass "$1: no password, one-time code, token or client secret in stdout or stderr"; fi
}

echo "== setup: a live tenant A, and tenant B whose setup fails"
go build -o "$tmp/nava-operator" ./cmd/nava-operator || die "build failed"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
sh docs/acceptance/guide/tools/tunnels.sh up >/dev/null || die "tunnels.sh up failed"
export NAVA_OPERATOR_API_URL="$ONBOARD" NAVA_OPERATOR_ISSUER_URL="$KC/realms/nava-operators"
export NAVA_OPERATOR_USERNAME=operator@nava.test NAVA_OPERATOR_PASSWORD=dev-only-operator
# The secret the test sign-in provider of AC4 has (internal/identitystack, createIdPRealm).
export NAVA_IDP_CLIENT_SECRET=dev-only-broker-secret
unset NAVA_OPERATOR_TOKEN
SUFFIX=$(rand); DOMAIN="s75-$SUFFIX.test"; ADMIN="admin@$DOMAIN"; OLD="s75-$SUFFIX-1"; NEW="s75-$SUFFIX-2"
[ "$(me_a)" = 200 ] || die "A's user cannot read /me: $(cat "$tmp/body")"
ROW_A=$(row "$A")
case $ROW_A in active\|*) ;; *) die "A is not active: $ROW_A" ;; esac
rc=0; op tenant show "$A" --output json || rc=$?
DOMAIN_A=$(json "$tmp/out" 'j.domains[0]')
[ "$rc" = 0 ] && [ "$DOMAIN_A" != "?" ] || die "tenant show A failed (exit $rc): $(cat "$tmp/err")"
# PKCE switched on with no method: the platform's own checks let it through, and Keycloak refuses it.
rc=0; create "$OLD" --setting pkceEnabled=true || rc=$?
[ "$rc" = 1 ] && [ "$(json "$tmp/out" j.code)" = invalid_idp_config ] || die "B's first setup should have been refused by Keycloak: exit $rc $(cat "$tmp/out" "$tmp/err")"
echo "s75: A $A ($DOMAIN_A); B's setup ($DOMAIN) was refused by Keycloak: invalid_idp_config"

echo "== AC1: B again with the right settings and a new key"
rc=0; create "$NEW" || rc=$?
[ "$rc" = 1 ] && [ "$(json "$tmp/out" j.code)" = domain_claimed ] && pass "AC1 refused: the domain is taken by the failed setup" || fail "AC1 exit $rc: $(cat "$tmp/out" "$tmp/err")"
no_secret AC1

echo "== AC2: find B and cancel it"
rc=0; op tenant list --domain "$DOMAIN" --output json || rc=$?
B=$(json "$tmp/out" 'j.tenants[0].id')
[ "$rc" = 0 ] && [ "$(json "$tmp/out" 'j.tenants.map(t => t.state).join()')" = provisioning ] && pass "AC2 tenant list finds B: $B, provisioning" || die "AC2 list: exit $rc $(cat "$tmp/out" "$tmp/err")"
rc=0; op tenant list --state provisioning --limit 200 || rc=$?
[ "$rc" = 0 ] && grep -q "$B.*provisioning" "$tmp/out" && pass "AC2 tenant list --state provisioning shows it" || fail "AC2 list --state provisioning: exit $rc $(cat "$tmp/out" "$tmp/err")"
ROW_B=$(row "$B")
rc=0; op tenant abandon "$B" --reason wrong_details --reference S75-1 --confirm-domain "$DOMAIN_A" || rc=$?
[ "$rc" = 1 ] && grep -q "/confirm_domain" "$tmp/err" && pass "AC2 A's domain typed for B is refused (exit 1, /confirm_domain)" || fail "AC2 A's domain: exit $rc $(cat "$tmp/out" "$tmp/err")"
[ "$(row "$B")" = "$ROW_B" ] && [ "$(row "$A")" = "$ROW_A" ] && pass "AC2 nothing changed after the refusal, in B or in A" || fail "AC2 after the refusal: B $(row "$B"), was $ROW_B; A $(row "$A"), was $ROW_A"
rc=0; op tenant abandon "$B" --reason wrong_details --reference S75-1 --confirm-domain "$DOMAIN" || rc=$?
[ "$rc" = 0 ] && grep -q "cancelled" "$tmp/out" && grep -q "cannot be undone" "$tmp/out" && pass "AC2 B's own domain cancels it, after the warning" || fail "AC2 cancel: exit $rc $(cat "$tmp/out" "$tmp/err")"
no_secret AC2
rc=0; op tenant list --state abandoned --limit 200 || rc=$?
[ "$rc" = 0 ] && grep "$B" "$tmp/out" | grep -q abandoned && ! grep "$B" "$tmp/out" | grep -q "clean-up pending" && pass "AC2 the list shows B as abandoned, with no clean-up pending" || fail "AC2 list --state abandoned: exit $rc $(cat "$tmp/out" "$tmp/err")"
case $(row "$B") in "abandoned|2|0|0|"*) pass "AC2 no sign-in binding and no email domain is left" ;; *) fail "AC2 B's rows: $(row "$B")" ;; esac
left=$(kc_left "$B")
[ "$left" = "0|0" ] && pass "AC2 nothing of B is left in Keycloak" || fail "AC2 organizations|identity providers left in Keycloak: $left"
rc=0; op tenant history "$B" || rc=$?
[ "$rc" = 0 ] && grep -q "provisioning -> abandoned" "$tmp/out" && grep -q wrong_details "$tmp/out" && grep -q "S75-1" "$tmp/out" && grep -q "operator:" "$tmp/out" && pass "AC2 the history shows who cancelled it, when and why" || fail "AC2 history: exit $rc $(cat "$tmp/out" "$tmp/err")"

echo "== AC3: the same cancel again"
ROW_B=$(row "$B")
rc=0; op tenant abandon "$B" --reason wrong_details --reference S75-1 || rc=$?
[ "$rc" = 0 ] && pass "AC3 succeeds, and asks for nothing" || fail "AC3 exit $rc $(cat "$tmp/out" "$tmp/err")"
[ "$(row "$B")" = "$ROW_B" ] && pass "AC3 nothing changed: same version, no new audit entry" || fail "AC3 B $(row "$B"), was $ROW_B"

echo "== AC4: set B up again"
rc=0; create "$NEW" || rc=$?
TENANT=$(json "$tmp/out" j.tenant_id)
[ "$rc" = 0 ] && [ "$(json "$tmp/out" j.state)" = active ] && [ "$TENANT" != "$B" ] && pass "AC4 the same domain with the new key: active, a new tenant $TENANT" || fail "AC4 exit $rc: $(cat "$tmp/out" "$tmp/err")"
no_secret AC4
rc=0; create "$OLD" || rc=$?
[ "$rc" = 1 ] && [ "$(json "$tmp/out" j.code)" = onboarding_abandoned ] && pass "AC4 the old key with the right settings is refused: onboarding_abandoned" || fail "AC4 old key, corrected: exit $rc $(cat "$tmp/out" "$tmp/err")"
rc=0; create "$OLD" --setting pkceEnabled=true || rc=$?
[ "$rc" = 1 ] && [ "$(json "$tmp/out" j.code)" = onboarding_abandoned ] && pass "AC4 the old key with the old settings is refused: onboarding_abandoned" || fail "AC4 old key, same body: exit $rc $(cat "$tmp/out" "$tmp/err")"
[ "$(row "$B")" = "$ROW_B" ] && pass "AC4 the cancelled setup is unchanged" || fail "AC4 B $(row "$B"), was $ROW_B"
ROW_NEW=$(row "$TENANT")
rc=0; op tenant abandon "$B" --reason wrong_details || rc=$?
[ "$rc" = 0 ] && [ "$(row "$TENANT")" = "$ROW_NEW" ] && [ "$(kc_left "$TENANT")" = "1|1" ] && pass "AC4 repeating the old cancel does not touch the new tenant" || fail "AC4 repeat: exit $rc; the new tenant $(row "$TENANT"), was $ROW_NEW; in Keycloak $(kc_left "$TENANT")"
# A skipped test exits 0, so the run counts only when the output says PASS.
if S75_TENANT="$TENANT" S75_ADMIN="$ADMIN" go test -tags 'identitystack acceptance' -count=1 -v -run '^TestS75Acceptance$' ./internal/identitystack >"$tmp/s75.txt" 2>&1 && grep -q -e '^--- PASS: TestS75Acceptance' "$tmp/s75.txt"; then
	pass "AC4 the new tenant's admin signs in and /me names the new tenant (TestS75Acceptance)"
else
	tail -n 40 "$tmp/s75.txt"; fail "AC4 TestS75Acceptance did not pass (a skip is not a pass)"
fi

echo "== AC5: a live tenant"
rc=0; op tenant abandon "$A" --reason other --confirm-domain "$DOMAIN_A" || rc=$?
[ "$rc" = 1 ] && grep -q "cannot be cancelled" "$tmp/err" && pass "AC5 the command refuses to cancel A" || fail "AC5 cancel A: exit $rc $(cat "$tmp/out" "$tmp/err")"
# The command stops on its own reading of A, so ask the API as well.
OP_TOKEN=$(curl -fsS -X POST "$KC/realms/nava-operators/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-operator-cli -d scope=openid \
	--data-urlencode "username=$NAVA_OPERATOR_USERNAME" --data-urlencode "password=$NAVA_OPERATOR_PASSWORD" -d "totp=$(node scripts/acceptance/operator-totp.mjs)" -o "$tmp/op.json" && json "$tmp/op.json" j.access_token) || die "no operator token"
abandon_api() { # <token> <tenant> <domain>: the HTTP status; the body is left in $tmp/body
	curl -sS -o "$tmp/body" -w '%{http_code}' -X POST -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
		--data "{\"confirm_domain\":\"$3\",\"reason_code\":\"other\"}" "$ONBOARD/api/v1/operator/tenants/$2/abandon"
}
code=$(abandon_api "$OP_TOKEN" "$A" "$DOMAIN_A")
[ "$code" = 409 ] && grep -q tenant_not_abandonable "$tmp/body" && pass "AC5 the API refuses it too: 409 tenant_not_abandonable" || fail "AC5 API: $code $(cat "$tmp/body")"
[ "$(row "$A")" = "$ROW_A" ] && pass "AC5 A is unchanged" || fail "AC5 A $(row "$A"), was $ROW_A"
code=$(me_a)
[ "$code" = 200 ] && pass "AC5 A's user still signs in: 200" || fail "AC5 A's user: $code $(cat "$tmp/body")"

echo "== AC6: not an operator"
code=$(abandon_api "$(json "$tmp/tok.json" j.access_token)" "$B" "$DOMAIN") # the token me_a just took
[ "$code" = 403 ] && pass "AC6 a tenant admin's token is refused: 403" || fail "AC6 tenant token: $code $(cat "$tmp/body")"

if [ "$bad" = 0 ]; then echo "s75: PASS"; else docker compose logs --no-color --tail 60 nava-onboard 2>&1 || true; echo "s75: FAIL"; exit 1; fi
