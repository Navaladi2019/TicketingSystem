#!/bin/sh
# S65 acceptance kit (TICK-1482, TICK-1499): the operator web app, on a fresh stack with tenants A and B.
# See docs/acceptance/S65/README.md. The story's steps:
#   AC1  sign in as the operator with the one-time code: the tenant list shows. Without the code, or as a customer's
#        admin: refused (token endpoint, and the browser)
#   AC2  onboard a tenant from the form; the same email domain again: the error shows at the domain field
#   AC3  suspend A (the dialog asks for its domain and a reason); reactivate it (the dialog warns that overdue steps fire)
#   AC4  A's page shows who did both, when and why
#   Isolation (AC1, AC3): a customer's admin is refused by the operator app; while A is suspended from the browser, B's
#        open session still works and A's is refused (403 tenant_suspended); afterwards B was never touched
# The browser part is operator-console/e2e/s65-kit.spec.ts in Chromium; screenshots go to docs/acceptance/S65/evidence.
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s65.sh | tee docs/acceptance/S65/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails. It runs once per fresh stack.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
ONBOARD="http://127.0.0.1:${ACCEPT_ONBOARD_PORT:-${NAVA_OPERATOR_PORT:-18082}}"
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
A=00000000-0000-4000-8000-0000000000a1
B=00000000-0000-4000-8000-0000000000b1
tmp=$(mktemp -d)
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s65: $*" >&2; exit 2; }
cleanup() { sh docs/acceptance/guide/tools/tunnels.sh down >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
psql_su() { printf '%s\n' "$1" | MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava'; }

echo "== setup: tenants A and B, the operator app"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
sh docs/acceptance/guide/tools/tunnels.sh up >/dev/null || die "tunnels.sh up failed"
DOMAIN_A=$(psql_su "SELECT domain FROM tenant_email_domain WHERE tenant_id = '$A' ORDER BY domain LIMIT 1")
[ -n "$DOMAIN_A" ] || die "tenant A has no email domain"
NEW_DOMAIN="s65-$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n').example"
echo "s65: A $A ($DOMAIN_A); the new customer's domain will be $NEW_DOMAIN"

echo "== AC1: the operator app is served, and the sign-in needs the code"
code=$(curl -sS -o "$tmp/page" -w '%{http_code}' "$ONBOARD/") || die "no answer from $ONBOARD"
[ "$code" = 200 ] && grep -q 'id="root"' "$tmp/page" && pass "AC1 nava-onboard serves the operator app at $ONBOARD" || fail "AC1 the app page: HTTP $code"
code=$(curl -sS -o "$tmp/cfg" -w '%{http_code}' "$ONBOARD/operator-console/config.json")
[ "$code" = 200 ] && [ "$(json "$tmp/cfg" j.client_id)" = nava-operator-web ] && pass "AC1 the app's configuration names the nava-operator-web client" || fail "AC1 config: HTTP $code $(cat "$tmp/cfg")"
form="grant_type=password&client_id=nava-operator-cli&scope=openid&username=operator@nava.test&password=dev-only-operator"
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -X POST "$KC/realms/nava-operators/protocol/openid-connect/token" -d "$form")
[ "$code" != 200 ] && ! grep -q access_token "$tmp/body" && pass "AC1 the password alone is refused (HTTP $code)" || fail "AC1 password alone: HTTP $code"
# The bad sign-ins are spaced apart: Keycloak's quick-login check locks the operator for a minute otherwise.
sleep 2
code=$(curl -sS -o "$tmp/body" -w '%{http_code}' -X POST "$KC/realms/nava-operators/protocol/openid-connect/token" -d "$form" -d totp=000000)
[ "$code" != 200 ] && ! grep -q access_token "$tmp/body" && pass "AC1 a wrong code is refused (HTTP $code)" || fail "AC1 wrong code: HTTP $code"
# Clear what the refusals left on the operator, so the browser's right code is not refused for them.
KCA="http://127.0.0.1:${KEYCLOAK_PORT:-18081}"
curl -fsS -X POST "$KCA/realms/master/protocol/openid-connect/token" -d grant_type=password -d client_id=admin-cli --data-urlencode "username=${KEYCLOAK_ADMIN:-admin}" --data-urlencode "password=${KEYCLOAK_ADMIN_PASSWORD:-dev-only-admin}" -o "$tmp/kc.json" || die "no Keycloak admin token"
kcget() { curl -fsS -H "Authorization: Bearer $(json "$tmp/kc.json" j.access_token)" "$@"; }
kcget "$KCA/admin/realms/nava-operators/users?exact=true&username=operator@nava.test" -o "$tmp/op.json" || die "could not read the operator"
kcget -X DELETE "$KCA/admin/realms/nava-operators/attack-detection/brute-force/users/$(json "$tmp/op.json" 'j[0].id')" >/dev/null || die "could not clear the operator's sign-in failures"

echo "== AC1 to AC4 in the browser (Chromium)"
B_BEFORE=$(psql_su "SELECT state || ':' || state_version FROM tenants WHERE id = '$B'") || die "could not read tenant B"
case "$B_BEFORE" in active:*) ;; *) die "tenant B is not active before the walk: $B_BEFORE" ;; esac
( cd operator-console && OPERATOR_URL="$ONBOARD" S65_DOMAIN_A="$DOMAIN_A" S65_NEW_DOMAIN="$NEW_DOMAIN" S65_CORE_URL="$CORE" S65_KC_URL="$KC" \
	S65_TOTP_SECRET="${NAVA_DEV_OPERATOR_TOTP_SECRET:-NavaDevOperatorTotp1}" npx playwright test --project kit ) \
	&& pass "AC1-AC4 the browser walk: sign-in with the code, refusals (incl. a customer's admin), onboarding and its domain error, suspend (A's session 403 tenant_suspended, B's 200), reactivate, history" \
	|| fail "AC1-AC4 the browser walk (see operator-console/test-results)"

echo "== the platform's own record of what the browser did"
audit_n() { psql_su "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'tenant' AND subject_key = '$A' AND action = 'state_change' AND actor_system LIKE 'operator:%' $1" || echo error; }
n=$(audit_n "") || n=error
r1=$(audit_n "AND detail::text LIKE '%S65-1%'") || r1=error
r2=$(audit_n "AND detail::text LIKE '%S65-2%'") || r2=error
[ "$n" = 2 ] && [ "$r1" = 1 ] && [ "$r2" = 1 ] && pass "AC4 two state_change entries for A, one carrying each of the kit's references (S65-1, S65-2)" || fail "AC4 audit entries for A: $n (reference S65-1: $r1, S65-2: $r2)"
state=$(psql_su "SELECT state FROM tenants WHERE id = '$A'") || state=error
[ "$state" = active ] && pass "AC3 A is active again" || fail "AC3 A's state: $state"
b_after=$(psql_su "SELECT state || ':' || state_version FROM tenants WHERE id = '$B'") || b_after=error
b_audit=$(psql_su "SELECT count(*) FROM platform_audit_log WHERE subject_type = 'tenant' AND subject_key = '$B' AND action = 'state_change'") || b_audit=error
[ "$b_after" = "$B_BEFORE" ] && [ "$b_audit" = 0 ] && pass "AC3 B was never touched by A's suspend and reactivate ($b_after, no state_change entry)" || fail "AC3 B: before $B_BEFORE, after $b_after, state_change entries $b_audit"
c=$(psql_su "SELECT count(*) FROM tenant_email_domain WHERE domain = '$NEW_DOMAIN'") || c=error
[ "$c" = 1 ] && pass "AC2 the new customer's domain is held by exactly one tenant" || fail "AC2 the domain is held by $c tenants"

[ "$bad" = 0 ] && { echo "s65: PASS"; exit 0; }
echo "s65: FAIL"
exit 1
