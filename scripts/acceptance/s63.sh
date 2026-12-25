#!/bin/sh
# S63 acceptance kit (TICK-1480): `nava-operator tenant list` and `tenant show` on a fresh stack.
# See docs/acceptance/S63/README.md.
#
#   AC1  list shows the two tenants made with the command and one left half set up, newest first, with
#        id, name, state, domains and creation date; the half-finished one says provisioning and its age
#   AC2  --state provisioning shows only that one; --domain shows only its owner
#   AC3  tenant show prints one tenant; an unknown id is refused
#   AC4  a tenant admin who calls the list is refused, and sees nothing
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s63.sh | tee docs/acceptance/S63/fresh-stack-run.txt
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
die() { echo "s63: $*" >&2; exit 2; }
cleanup() { sh docs/acceptance/guide/tools/tunnels.sh down >/dev/null 2>&1 || true; rm -rf "$tmp"; }
trap cleanup EXIT
rand() { od -An -N6 -tx1 /dev/urandom | tr -d ' \n'; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
psql_su() { printf '%s\n' "$1" | MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) exec psql -q -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava'; }

# otp_run: the one-time code is time-bound, so each command gets a fresh one (ADR-016 D12).
otp_run() { NAVA_OPERATOR_TOTP="$(node scripts/acceptance/operator-totp.mjs)" "$@"; }

echo "== setup"
go build -o "$tmp/nava-operator" ./cmd/nava-operator || die "build failed"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
sh docs/acceptance/guide/tools/tunnels.sh up >/dev/null || die "tunnels.sh up failed"

# Secrets come from the environment, never from a flag.
export NAVA_OPERATOR_API_URL="$ONBOARD" NAVA_OPERATOR_ISSUER_URL="$KC/realms/nava-operators"
export NAVA_OPERATOR_USERNAME=operator@nava.test NAVA_OPERATOR_PASSWORD=dev-only-operator
export NAVA_IDP_CLIENT_SECRET="s63-idp-secret-$(rand)"
unset NAVA_OPERATOR_TOKEN

SUFFIX=$(rand)
# create <name> <domain>: onboards a tenant with the command; its id is left in $TENANT.
create() {
	set +e
	otp_run "$tmp/nava-operator" tenant create --idempotency-key "s63-$SUFFIX-$1" --output json \
		--admin-email "admin@$2" --domain "$2" --provider oidc --display-name "S63 $1 $SUFFIX" \
		--setting clientId=s63 --setting authorizationUrl=https://93.184.216.34/auth \
		--setting tokenUrl=https://93.184.216.34/token --setting jwksUrl=https://93.184.216.34/jwks \
		>"$tmp/out" 2>"$tmp/err"
	rc=$?
	set -e
	[ "$rc" = 0 ] || die "create $1 failed (exit $rc): $(cat "$tmp/err")"
	TENANT=$(json "$tmp/out" j.tenant_id)
}
# list <args>: leaves stdout in $tmp/out and stderr in $tmp/err; returns the exit code.
op() {
	set +e
	otp_run "$tmp/nava-operator" "$@" >"$tmp/out" 2>"$tmp/err"
	rc=$?
	set -e
	return $rc
}
no_secret() { # <label>
	if grep -q -e "$NAVA_IDP_CLIENT_SECRET" -e "$NAVA_OPERATOR_PASSWORD" -e "NavaDevOperatorTotp1" -e "$(node scripts/acceptance/operator-totp.mjs)" -e "access_token" "$tmp/out" "$tmp/err"; then fail "$1: a secret is in the output"; else pass "$1: no password, one-time code, token or client secret in stdout or stderr"; fi
}

D1="s63-one-$SUFFIX.test"; D2="s63-two-$SUFFIX.test"; DH="s63-half-$SUFFIX.test"
create one "$D1"; T1=$TENANT
create two "$D2"; T2=$TENANT
# The half set-up tenant is the newest: a provisioning row, as an onboarding that stopped part way leaves it.
TH=$(psql_su "SELECT gen_random_uuid()")
psql_su "BEGIN;
SET LOCAL ROLE nava_onboard;
INSERT INTO platform_audit_log (id, action, subject_type, subject_key, actor_system, source)
  VALUES (gen_random_uuid(), 'create', 'tenant', '$TH', 'operator:fixture', 'onboarding') ON CONFLICT ON CONSTRAINT platform_audit_log_commit_key DO NOTHING;
RESET ROLE;
INSERT INTO tenants (id, state, display_name, created_at) VALUES ('$TH', 'provisioning', 'S63 half $SUFFIX', now() + interval '1 second');
INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ('$TH', '$DH');
COMMIT;" >/dev/null || die "could not make the half set-up tenant"
echo "s63: tenants $T1 (one), $T2 (two), $TH (half set up)"

echo "== AC1: list"
rc=0; op tenant list --all || rc=$?
[ "$rc" = 0 ] && pass "AC1 exit 0" || fail "AC1 exit $rc: $(cat "$tmp/err")"
for t in "$T1" "$T2" "$TH"; do grep -q "$t" "$tmp/out" && pass "AC1 lists $t" || fail "AC1 $t is missing: $(cat "$tmp/out")"; done
grep -q "^ID .*NAME .*STATE .*DOMAINS .*CREATED" "$tmp/out" && pass "AC1 columns: id, name, state, domains, creation date" || fail "AC1 header: $(head -1 "$tmp/out")"
grep "$T1" "$tmp/out" | grep -q "S63 one $SUFFIX" && grep "$T1" "$tmp/out" | grep -q "active" && grep "$T1" "$tmp/out" | grep -q "$D1" && pass "AC1 a row shows name, state and domain" || fail "AC1 row: $(grep "$T1" "$tmp/out")"
grep "$TH" "$tmp/out" | grep -q "provisioning (" && pass "AC1 the half set-up tenant says provisioning and its age" || fail "AC1 age: $(grep "$TH" "$tmp/out")"
l1=$(grep -n "$T1" "$tmp/out" | cut -d: -f1); l2=$(grep -n "$T2" "$tmp/out" | cut -d: -f1); lh=$(grep -n "$TH" "$tmp/out" | cut -d: -f1)
[ "$lh" -lt "$l2" ] && [ "$l2" -lt "$l1" ] && pass "AC1 newest first" || fail "AC1 order: half $lh, two $l2, one $l1"
no_secret AC1
rc=0; op tenant list --all --output json || rc=$?
[ "$rc" = 0 ] && [ "$(json "$tmp/out" 'j.tenants.length >= 5')" = true ] && pass "AC1 --output json lists every tenant (the seeded ones too)" || fail "AC1 json: exit $rc $(head -c 300 "$tmp/out")"

echo "== AC2: filters"
rc=0; op tenant list --state provisioning || rc=$?
[ "$rc" = 0 ] && grep -q "$TH" "$tmp/out" && ! grep -q -e "$T1" -e "$T2" "$tmp/out" && pass "AC2 --state provisioning shows only the half set-up tenant" || fail "AC2 state: exit $rc $(cat "$tmp/out")"
rc=0; op tenant list --domain "$D2" || rc=$?
[ "$rc" = 0 ] && grep -q "$T2" "$tmp/out" && ! grep -q -e "$T1" -e "$TH" "$tmp/out" && pass "AC2 --domain shows only its owner" || fail "AC2 domain: exit $rc $(cat "$tmp/out")"
rc=0; op tenant list --domain "nobody-$SUFFIX.example" || rc=$?
[ "$rc" = 0 ] && grep -q "No tenants" "$tmp/out" && pass "AC2 a domain nobody owns: an empty list" || fail "AC2 unowned: exit $rc $(cat "$tmp/out")"

echo "== AC3: show"
rc=0; op tenant show "$T1" --output json || rc=$?
[ "$rc" = 0 ] && [ "$(json "$tmp/out" j.id)" = "$T1" ] && [ "$(json "$tmp/out" j.state)" = active ] && pass "AC3 tenant show prints one tenant" || fail "AC3 show: exit $rc $(cat "$tmp/out")"
rc=0; op tenant show "$TH" || rc=$?
[ "$rc" = 0 ] && grep -q "provisioning (" "$tmp/out" && pass "AC3 show says provisioning and its age" || fail "AC3 show half: exit $rc $(cat "$tmp/out")"
rc=0; op tenant show 00000000-0000-4000-8000-0000000000ff || rc=$?
[ "$rc" = 1 ] && grep -q "HTTP 404" "$tmp/err" && pass "AC3 an unknown id is refused (exit 1, HTTP 404)" || fail "AC3 unknown: exit $rc $(cat "$tmp/err")"

echo "== AC4: a tenant admin"
rc=0; (NAVA_OPERATOR_USERNAME=admin@tenant-a.test; NAVA_OPERATOR_PASSWORD=dev-only-admin-a; export NAVA_OPERATOR_USERNAME NAVA_OPERATOR_PASSWORD; op tenant list) || rc=$?
[ "$rc" = 1 ] && grep -q "sign-in refused" "$tmp/err" && [ ! -s "$tmp/out" ] && pass "AC4 a tenant admin's sign-in is refused; nothing is shown" || fail "AC4 sign-in: exit $rc $(cat "$tmp/err")"
TENANT_TOKEN=$(curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test -d scope=openid \
	--data-urlencode username=admin@tenant-a.test --data-urlencode password=dev-only-admin-a -o "$tmp/tok.json" && json "$tmp/tok.json" j.access_token) || die "no tenant token"
rc=0; (NAVA_OPERATOR_TOKEN=$TENANT_TOKEN; export NAVA_OPERATOR_TOKEN; op tenant list) || rc=$?
[ "$rc" = 1 ] && grep -q "HTTP 403" "$tmp/err" && [ ! -s "$tmp/out" ] && ! grep -q -e "$T1" -e "$T2" -e "$TH" "$tmp/out" "$tmp/err" && pass "AC4 a tenant token is refused by the API (403) and sees nothing" || fail "AC4 token: exit $rc $(cat "$tmp/err")"
no_secret AC4

if [ "$bad" = 0 ]; then echo "s63: PASS"; else docker compose logs --no-color --tail 60 nava-onboard 2>&1 || true; echo "s63: FAIL"; exit 1; fi
