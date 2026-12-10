#!/bin/sh
# S48 acceptance kit (TICK-1385, PLAN-014 P14-13): the fulfiller workspace on a fresh stack, as tenant A's seeded
# fulfiller (admin@tenant-a.test holds `internal`) and requester. See docs/acceptance/S48/README.md.
#
#   setup  seed both tenants; as the requester create two incidents (one to work to resolved, one for the conflict)
#   AC3    (API) two PATCHes with the same If-Match: the second is 412 and changes nothing
#   AC1-6  (browser) console/e2e/s48-kit.spec.ts in Chromium with the HAR, storage and axe guards; screenshots
#          into docs/acceptance/S48/evidence
#   AC5    (API) after the browser run the requester's comment list holds the public reply and no work note
#   AC4    the canary walk with the queue, New ticket and ticket screens (console `canary` project; stub stack)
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
trap 'rm -rf "$tmp"' EXIT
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
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
		-H "Idempotency-Key: s48-$RUN-$(key)" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
REQ=$(token requester-emea@tenant-a.test dev-only-requester-emea)
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
make_incident() {
	[ "$(call "$REQ" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"$1\",\"state\":\"new\"}}")" = 201 ] || die "the requester could not create an incident: $(cat "$tmp/body")"
	json "$tmp/body" j.id
}
RECORD=$(make_incident "S48 kit $RUN")
RECORD2=$(make_incident "S48 conflict $RUN")
echo "  incidents: $RECORD, $RECORD2"

echo "== AC3 (API): a stale If-Match is 412 and changes nothing"
[ "$(call "$ADMIN" GET "/api/v1/records/incident/$RECORD2")" = 200 ] || die "admin could not read the incident: $(cat "$tmp/body")"
V=$(json "$tmp/body" j.version)
[ "$(call "$ADMIN" PATCH "/api/v1/records/incident/$RECORD2" '{"data":{"priority":2}}' "W/\"$V\"")" = 200 ] || die "first PATCH: $(cat "$tmp/body")"
STATUS=$(call "$ADMIN" PATCH "/api/v1/records/incident/$RECORD2" '{"data":{"priority":1}}' "W/\"$V\"")
call "$ADMIN" GET "/api/v1/records/incident/$RECORD2" >/dev/null
if [ "$STATUS" = 412 ] && [ "$(json "$tmp/body" j.data.priority)" = 2 ]; then pass "AC3 api: the second PATCH with the same If-Match is 412 and the first value stays"; else fail "AC3 api: $STATUS $(cat "$tmp/body")"; fi

echo "== AC1-AC6 (browser): console/e2e/s48-kit.spec.ts"
PUBLIC="S48 public reply $RUN"
NOTE="S48 work note $RUN"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null
if (cd console && CONSOLE_URL="$CORE" S48_RECORD_ID="$RECORD" S48_RECORD2_ID="$RECORD2" S48_WORKNOTE="$NOTE" S48_REPLY="$PUBLIC" npx playwright test --project s48-kit --reporter=list); then
	pass "AC1-AC6 browser: screenshots in docs/acceptance/S48/evidence"
else
	fail "AC1-AC6 browser: see the Playwright output above"
fi

echo "== AC5 (API): the requester's comments hold the public reply and no work note"
[ "$(call "$REQ" GET "/api/v1/records/incident/$RECORD/comments")" = 200 ] || die "requester comments: $(cat "$tmp/body")"
if grep -q "$PUBLIC" "$tmp/body" && ! grep -q "$NOTE" "$tmp/body"; then pass "AC5 api: public reply listed, no work note"; else fail "AC5 api: $(cat "$tmp/body")"; fi

echo "== AC4: the canary walk with every workspace screen"
if (cd console && npx vite build >/dev/null && npx vite build --mode canary >/dev/null && npx playwright test --project canary --reporter=list); then pass "AC4 canary walk green"; else fail "AC4 canary walk"; fi

[ "$bad" = 0 ] && echo "s48: PASS" || { echo "s48: FAIL"; exit 1; }
