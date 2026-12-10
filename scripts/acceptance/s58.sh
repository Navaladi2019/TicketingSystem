#!/bin/sh
# S58 acceptance kit (TICK-1450, ADR-013-A1): your own time zone, on a fresh stack.
# See docs/acceptance/S58/README.md.
#
#   setup   seed both tenants; tenant A's admin sets A's zone to Asia/Kolkata
#   AC1-4   (API) default, own zone, clear, refusals, as tenant A's fulfiller; the requester is unaffected
#   AC5     (API) a request aimed at tenant B changes only the caller's own row in tenant A
#   AC1-3   (browser) console/e2e/s58-kit.spec.ts in Chromium; screenshots into docs/acceptance/S58/evidence
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh):
#   sh scripts/acceptance/s58.sh | tee docs/acceptance/S58/fresh-stack-run.txt
# Exit 0 only when every check passes; 2 when a setup step fails.
set -eu
cd "$(dirname "$0")/../.."
if [ -f .env ]; then set -a; . ./.env; set +a; fi
CORE="http://localhost:${NAVA_CORE_PORT:-18080}"
KC="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
B=00000000-0000-4000-8000-0000000000b1
P=/api/v1/me/time-zone
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
pass() { echo "PASS $*"; }
fail() { echo "FAIL $*"; bad=1; }
die() { echo "s58: $*" >&2; exit 2; }
json() { node -e 'let v;try{const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));v=eval(process.argv[2])}catch{v="?"}process.stdout.write(typeof v==="string"?v:String(JSON.stringify(v)))' "$1" "$2"; }
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
token() { # <username> <password>
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
# get <token> <path>; put <token> <path> <etag> <json> [extra curl args]: write $tmp/body and $tmp/headers, print the status.
get() { curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -H "Authorization: Bearer $1" "$CORE$2"; }
put() {
	t=$1 p=$2 e=$3 b=$4; shift 4
	[ -z "$e" ] || set -- -H "If-Match: $e" "$@"
	[ -n "${NOKEY:-}" ] || set -- -H "Idempotency-Key: ${KEY:-s58-$(key)}" "$@"
	curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X PUT -H "Authorization: Bearer $t" -H "Content-Type: application/json" "$@" --data "$b" "$CORE$p"
}
hdr_etag() { sed -n 's/^[Ee][Tt][Aa][Gg]: *//p' "$tmp/headers" | tr -d '\r'; }
etag() { get "$1" "$2" >/dev/null; hdr_etag; }
own() { get "$1" "$P" >/dev/null; json "$tmp/body" j.time_zone; }        # null or the zone
me() { get "$1" /api/v1/me >/dev/null; json "$tmp/body" '[j.time_zone,j.tenant_time_zone].map(String).join("|")'; }
eq() { if [ "$2" = "$3" ]; then pass "$1: $2"; else fail "$1: got $2, want $3 ($(head -c 300 "$tmp/body"))"; fi; }

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
ALICE=$(token alice@tenant-a.test dev-only-alice)
REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea)
BOB=$(token bob@tenant-b.test dev-only-bob)
T=/api/v1/tenant/settings/time-zone
[ "$(put "$ADMIN" "$T" "$(etag "$ADMIN" "$T")" '{"time_zone":"Asia/Kolkata"}')" = 200 ] || die "set tenant A's zone: $(cat "$tmp/body")"

echo "== AC1 (API): no zone of one's own: the tenant's"
eq "AC1 alice /me own|tenant" "$(me "$ALICE")" "null|Asia/Kolkata"
E0=$(etag "$ALICE" "$P")

echo "== AC2 (API): set Europe/Berlin"
KEY=s58-$(key)
eq "AC2 PUT" "$(put "$ALICE" "$P" "$E0" '{"time_zone":"Europe/Berlin"}')" 200
eq "AC2 the same key again: the stored answer" "$(put "$ALICE" "$P" "$E0" '{"time_zone":"Europe/Berlin"}')" 200
KEY=
eq "AC2 alice /me" "$(me "$ALICE")" "Europe/Berlin|Asia/Kolkata"
eq "AC2 the requester's /me" "$(me "$REQ")" "null|Asia/Kolkata"

echo "== AC4 (API): refusals change nothing"
E1=$(etag "$ALICE" "$P")
for z in Mars/Olympus Local; do
	eq "AC4 $z" "$(put "$ALICE" "$P" "$E1" "{\"time_zone\":\"$z\"}")" 422
	eq "AC4 $z names the field" "$(json "$tmp/body" '[j.code,j.errors[0].pointer].join(" ")')" "invalid_time_zone /time_zone"
	if grep -q "$z" "$tmp/body"; then fail "AC4 $z: the refusal echoes the value"; fi
done
eq "check: no If-Match" "$(put "$ALICE" "$P" "" '{"time_zone":"Asia/Tokyo"}')" 428
eq "check: stale If-Match" "$(put "$ALICE" "$P" "$E0" '{"time_zone":"Asia/Tokyo"}')" 412
eq "check: the 412 carries the current ETag" "$(hdr_etag)" "$E1"
NOKEY=1
eq "check: no Idempotency-Key" "$(put "$ALICE" "$P" "$E1" '{"time_zone":"Asia/Tokyo"}')" 400
NOKEY=
get "$REQ" /api/v1/me >/dev/null; RID=$(json "$tmp/body" j.user_id)
eq "check: a body naming another person" "$(put "$ALICE" "$P" "$E1" "{\"time_zone\":\"Asia/Tokyo\",\"principal_id\":\"$RID\"}")" 400
eq "check: its code" "$(json "$tmp/body" j.code)" unknown_field
eq "AC4 alice still has" "$(own "$ALICE")" Europe/Berlin
eq "check: the requester still has" "$(own "$REQ")" null

echo "== AC5 (API): tenant B is out of reach"
BE=$(etag "$BOB" "$P")
eq "AC5 a body naming tenant B" "$(put "$ALICE" "$P" "$E1" "{\"time_zone\":\"Asia/Tokyo\",\"tenant_id\":\"$B\"}")" 400
eq "AC5 its code" "$(json "$tmp/body" j.code)" unknown_field
s=$(put "$ALICE" "$P?tenant_id=$B" "$E1" '{"time_zone":"Asia/Tokyo"}' -H "X-Tenant-Id: $B")
case $s in 200) pass "AC5 header and query naming B: 200, ignored"; want=Asia/Tokyo ;; 4??) pass "AC5 header and query naming B: refused $s"; want=Europe/Berlin ;; *) fail "AC5 header and query naming B: $s"; want=? ;; esac
eq "AC5 alice's own zone in A" "$(own "$ALICE")" "$want"
eq "AC5 bob (tenant B) zone" "$(own "$BOB")" null
eq "AC5 bob's ETag unchanged" "$(etag "$BOB" "$P")" "$BE"

echo "== AC3 (API): clear it"
eq "AC3 PUT null" "$(put "$ALICE" "$P" "$(etag "$ALICE" "$P")" '{"time_zone":null}')" 200
eq "AC3 alice /me" "$(me "$ALICE")" "null|Asia/Kolkata"
eq "AC3 the ETag is the one from before any zone" "$(etag "$ALICE" "$P")" "$E0"

echo "== AC1-AC3 (browser): console/e2e/s58-kit.spec.ts"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null
if (cd console && CONSOLE_URL="$CORE" npx playwright test --project s58-kit --reporter=list); then
	pass "AC1-AC3 browser: screenshots in docs/acceptance/S58/evidence"
else
	fail "AC1-AC3 browser: see the Playwright output above"
fi
[ "$bad" = 0 ] && echo "s58: PASS" || { echo "s58: FAIL"; exit 1; }
