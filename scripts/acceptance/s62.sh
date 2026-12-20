#!/bin/sh
# S62 acceptance kit (TICK-1476): `nava-operator tenant create` on a fresh stack.
# See docs/acceptance/S62/README.md.
#
#   AC1  create a tenant: "created", the tenant id, state active; no password or secret in the output
#   AC2  the invited admin of the command's own tenant signs in and sees only that tenant (TestS62Acceptance)
#   AC3  the same key and request again: "already done, nothing new created", same tenant id
#   AC4  a domain another tenant owns: domain_claimed, exit 1; a reused key with another body: idempotency_key_reuse
#   AC5  not an operator: sign-in refused, and a tenant token is refused by the API (exit 1)
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s62.sh | tee docs/acceptance/S62/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
ONBOARD="http://127.0.0.1:${ACCEPT_ONBOARD_PORT:-18082}"
tmp=$(mktemp -d)
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s62: $*" >&2; exit 2; }
cleanup() { sh docs/acceptance/guide/tools/tunnels.sh down >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
rand() { od -An -N6 -tx1 /dev/urandom | tr -d ' \n'; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }

# otp_run: the one-time code is time-bound, so each command gets a fresh one (ADR-016 D12).
otp_run() { NAVA_OPERATOR_TOTP="$(node scripts/acceptance/operator-totp.mjs)" "$@"; }

echo "== setup"
go build -o "$tmp/nava-operator" ./cmd/nava-operator || die "build failed"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
sh docs/acceptance/guide/tools/tunnels.sh up >/dev/null || die "tunnels.sh up failed"

# Secrets come from the environment, never from a flag.
export NAVA_OPERATOR_API_URL="$ONBOARD" NAVA_OPERATOR_ISSUER_URL="$KC/realms/nava-operators"
export NAVA_OPERATOR_USERNAME=operator@nava.test NAVA_OPERATOR_PASSWORD=dev-only-operator
export NAVA_IDP_CLIENT_SECRET="s62-idp-secret-$(rand)"
unset NAVA_OPERATOR_TOKEN

SUFFIX=$(rand)
DOMAIN="s62-$SUFFIX.test"
ADMIN="admin@$DOMAIN"
KEY="s62-$SUFFIX"
# create <key> <domain> <admin email> [extra args]: leaves stdout in $tmp/out, stderr in $tmp/err, returns the exit code.
create() {
	k=$1 d=$2 a=$3; shift 3
	set +e
	otp_run "$tmp/nava-operator" tenant create --idempotency-key "$k" --output json \
		--admin-email "$a" --domain "$d" --provider oidc --display-name "S62 $SUFFIX" \
		--setting clientId=s62 --setting authorizationUrl=https://93.184.216.34/auth \
		--setting tokenUrl=https://93.184.216.34/token --setting jwksUrl=https://93.184.216.34/jwks \
		"$@" >"$tmp/out" 2>"$tmp/err"
	rc=$?
	set -e
	return $rc
}
no_secret() { # <label>
	if grep -q -e "$NAVA_IDP_CLIENT_SECRET" -e "$NAVA_OPERATOR_PASSWORD" -e "NavaDevOperatorTotp1" -e "$(node scripts/acceptance/operator-totp.mjs)" -e "access_token" "$tmp/out" "$tmp/err"; then fail "$1: a secret is in the output"; else pass "$1: no password, one-time code, token or client secret in stdout or stderr"; fi
}

echo "== AC1: create"
rc=0; create "$KEY" "$DOMAIN" "$ADMIN" || rc=$?
[ "$rc" = 0 ] && pass "AC1 exit 0" || fail "AC1 exit $rc: $(cat "$tmp/err")"
[ "$(json "$tmp/out" j.result)" = created ] && pass "AC1 result created" || fail "AC1 result: $(cat "$tmp/out")"
[ "$(json "$tmp/out" j.state)" = active ] && pass "AC1 state active" || fail "AC1 state: $(cat "$tmp/out")"
TENANT=$(json "$tmp/out" j.tenant_id)
case $TENANT in ????????-????-????-????-????????????) pass "AC1 tenant id $TENANT" ;; *) fail "AC1 tenant id: $TENANT" ;; esac
grep -q "Idempotency key: $KEY" "$tmp/err" && pass "AC1 the key was printed before the call" || fail "AC1 key line missing: $(cat "$tmp/err")"
no_secret AC1

if [ "$bad" != 0 ]; then
	echo "s62: AC1 failed; stopping, the later steps need the tenant it creates"
	docker compose logs --no-color --tail 80 nava-onboard 2>&1 || true
	echo "s62: FAIL"
	exit 1
fi

echo "== AC3: the same key and request again"
rc=0; create "$KEY" "$DOMAIN" "$ADMIN" || rc=$?
[ "$rc" = 0 ] && pass "AC3 exit 0" || fail "AC3 exit $rc: $(cat "$tmp/err")"
[ "$(json "$tmp/out" j.result)" = already_done ] && pass "AC3 already done, nothing new created" || fail "AC3 result: $(cat "$tmp/out")"
[ "$(json "$tmp/out" j.tenant_id)" = "$TENANT" ] && pass "AC3 same tenant id" || fail "AC3 tenant id: $(cat "$tmp/out")"
# The text form says it in words.
set +e; otp_run "$tmp/nava-operator" tenant create --idempotency-key "$KEY" --admin-email "$ADMIN" --domain "$DOMAIN" --provider oidc --display-name "S62 $SUFFIX" \
	--setting clientId=s62 --setting authorizationUrl=https://93.184.216.34/auth --setting tokenUrl=https://93.184.216.34/token --setting jwksUrl=https://93.184.216.34/jwks >"$tmp/out" 2>"$tmp/err"; set -e
grep -q "already done, nothing new created" "$tmp/out" && pass "AC3 text output" || fail "AC3 text output: $(cat "$tmp/out")"
no_secret AC3

echo "== AC4: a domain another tenant owns; a reused key"
rc=0; create "s62-other-$SUFFIX" "$DOMAIN" "other@$DOMAIN" || rc=$?
[ "$rc" = 1 ] && pass "AC4 exit 1 (refused)" || fail "AC4 exit $rc: $(cat "$tmp/err")"
[ "$(json "$tmp/out" j.code)" = domain_claimed ] && pass "AC4 domain_claimed" || fail "AC4 code: $(cat "$tmp/out")"
grep -q "owns one of these email domains" "$tmp/err" && pass "AC4 a clear message" || fail "AC4 message: $(cat "$tmp/err")"
rc=0; create "s62-other-$SUFFIX" "$DOMAIN" "other@$DOMAIN" || rc=$?
[ "$rc" = 1 ] && [ "$(json "$tmp/out" j.code)" = domain_claimed ] && pass "AC4 still refused on a second try: nothing was created" || fail "AC4 second try: exit $rc $(cat "$tmp/out")"
rc=0; create "$KEY" "other-$DOMAIN" "other@other-$DOMAIN" || rc=$?
[ "$rc" = 1 ] && [ "$(json "$tmp/out" j.code)" = idempotency_key_reuse ] && pass "AC4 the same key with another body: idempotency_key_reuse" || fail "AC4 key reuse: exit $rc $(cat "$tmp/out")"

echo "== AC5: not an operator"
rc=0; (NAVA_OPERATOR_USERNAME=admin@tenant-a.test; NAVA_OPERATOR_PASSWORD=dev-only-admin-a; export NAVA_OPERATOR_USERNAME NAVA_OPERATOR_PASSWORD; create "s62-no-$SUFFIX" "no-$DOMAIN" "a@no-$DOMAIN") || rc=$?
[ "$rc" = 1 ] && pass "AC5 a tenant admin's sign-in: exit 1" || fail "AC5 sign-in exit $rc: $(cat "$tmp/err")"
grep -q "sign-in refused" "$tmp/err" && pass "AC5 sign-in refused" || fail "AC5 message: $(cat "$tmp/err")"
no_secret AC5
TENANT_TOKEN=$(curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test -d scope=openid \
	--data-urlencode username=admin@tenant-a.test --data-urlencode password=dev-only-admin-a -o "$tmp/tok.json" && json "$tmp/tok.json" j.access_token) || die "no tenant token"
rc=0; (NAVA_OPERATOR_TOKEN=$TENANT_TOKEN; export NAVA_OPERATOR_TOKEN; create "s62-tok-$SUFFIX" "tok-$DOMAIN" "a@tok-$DOMAIN") || rc=$?
[ "$rc" = 1 ] && pass "AC5 a tenant token: exit 1" || fail "AC5 token exit $rc: $(cat "$tmp/err")"
grep -q -e "HTTP 403" -e "HTTP 401" "$tmp/err" && pass "AC5 refused by the API (401 or 403)" || fail "AC5 message: $(cat "$tmp/err")"

echo "== AC2: the invited admin of the tenant the command made signs in and sees only their tenant"
# TestS62Acceptance onboards through the command (NAVA_OPERATOR_API_URL), repoints the IdP at a test realm as the S4 harness does, signs the admin in and reads /me.
# A skipped test exits 0, so the run counts only when the output says PASS.
if go test -tags 'identitystack acceptance' -count=1 -v -run '^TestS62Acceptance$' ./internal/identitystack >"$tmp/s62.txt" 2>&1 && grep -q -e '^--- PASS: TestS62Acceptance' "$tmp/s62.txt"; then
	pass "AC2 TestS62Acceptance: the command's tenant, its admin signs in through the IdP, /me names only that tenant"
else
	tail -n 40 "$tmp/s62.txt"; fail "AC2 TestS62Acceptance did not pass (a skip is not a pass)"
fi

if [ "$bad" = 0 ]; then echo "s62: PASS"; else docker compose logs --no-color --tail 60 nava-onboard 2>&1 || true; echo "s62: FAIL"; exit 1; fi
