#!/bin/sh
# S46 acceptance kit (TICK-1378, PLAN-014 P14-06): the console foundation on a fresh stack, as tenant A's
# seeded users (fulfiller, requester, tenant admin) and tenant B's. See docs/acceptance/S46/README.md.
#
#   setup  seed both tenants; as tenant A's admin set A's display name to "Acme Corp" through
#          PUT /api/v1/tenant/settings/display-name (If-Match from a GET, ADR-013-E1); check that tenant B
#          has none (bob's GET /api/v1/me; a fresh stack never set one); create one tenant A incident
#          (its id is tenant A's record for AC3)
#   AC3    (API) tenant B reading that record gets the same 404 as an id that does not exist
#   AC4    GET /api/v1/principals?id=<own>,<tenant B's> returns only the caller's;
#          GET /api/v1/entity-types/incident/capabilities matches what the API lets the caller do
#   AC1-3  (browser) console/e2e/s46-kit.spec.ts in Chromium with the HAR, storage and axe guards;
#          screenshots into docs/acceptance/S46/evidence
#   AC5    not here: the console job of the story PR's ci run (gh pr checks)
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose
# nava-core embeds this branch's console:  sh scripts/acceptance/s46.sh | tee s46.txt
# Needs curl and Node.js (widget/.nvmrc); installs Playwright's Chromium. Exit 0 only when every check passes.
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
die() { echo "s46: $*" >&2; exit 2; }
# json <file> <js expression over `j`>: prints the value (strings raw, the rest as JSON).
json() { node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));const v=eval(process.argv[2]);process.stdout.write(typeof v==="string"?v:JSON.stringify(v))' "$1" "$2"; }

token() { # <username> <password>
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
# A fresh key per request. call runs in $(...), so a shell counter would not survive between calls,
# and date +%N prints a literal N on macOS.
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
# call <token> <method> <path> [body]: writes $tmp/body and $tmp/headers, prints the status.
call() {
	set -- "$@" ""
	curl -sS -o "$tmp/body" -D "$tmp/headers" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" \
		-H "Content-Type: application/json" -H "Idempotency-Key: s46-$RUN-$(key)" ${IFMATCH:+-H "If-Match: $IFMATCH"} \
		${4:+--data "$4"} "$CORE$3"
}

echo "== setup"
# The public listener's readiness probe (internal/platform/health); /readyz is on the unpublished admin port.
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
ADMIN_A=$(token admin@tenant-a.test dev-only-admin-a)
ALICE=$(token alice@tenant-a.test dev-only-alice)
BOB=$(token bob@tenant-b.test dev-only-bob)

set_name() { # <admin token> <json value> <label>
	[ "$(call "$1" GET /api/v1/tenant/settings/display-name)" = 200 ] || die "GET display-name as $3: $(cat "$tmp/body")"
	etag=$(sed -n 's/^[Ee][Tt][Aa][Gg]: *\(.*\)\r*$/\1/p' "$tmp/headers" | tr -d '\r')
	code=$(IFMATCH=$etag call "$1" PUT /api/v1/tenant/settings/display-name "{\"display_name\":$2}")
	[ "$code" = 200 ] || die "PUT display-name $2 as $3: $code $(cat "$tmp/body")"
	[ "$(call "$1" GET /api/v1/tenant/settings/display-name)" = 200 ] && echo "  $3 display_name: $(json "$tmp/body" j.display_name)"
}
set_name "$ADMIN_A" '"Acme Corp"' "tenant A"
# Tenant B has no display name on a fresh stack (the realm has no tenant B admin to set one). AC1 relies on it.
[ "$(call "$BOB" GET /api/v1/me)" = 200 ] || die "bob /me: $(cat "$tmp/body")"
[ "$(json "$tmp/body" 'String(j.tenant_display_name ?? null)')" = null ] ||
	die "tenant B already has a display name: AC1 needs a fresh stack"
echo "  tenant B display_name: null"

[ "$(call "$ADMIN_A" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"S46 kit $RUN\",\"state\":\"new\"}}")" = 201 ] ||
	die "create a tenant A incident: $(cat "$tmp/body")"
RECORD=$(json "$tmp/body" 'j.id')
echo "  tenant A incident: $RECORD"

echo "== AC3 (API): tenant A's record id is the reference 404 for tenant B"
c1=$(call "$BOB" GET "/api/v1/records/incident/$RECORD"); p1=$(json "$tmp/body" 'j.code' 2>/dev/null || true)
c2=$(call "$BOB" GET /api/v1/records/incident/00000000-0000-4000-8000-00000000dead); p2=$(json "$tmp/body" 'j.code' 2>/dev/null || true)
if [ "$c1" = 404 ] && [ "$c1" = "$c2" ] && [ "$p1" = "$p2" ]; then pass "AC3 api: $c1 $p1, the same as an id that does not exist"; else fail "AC3 api: tenant A's record $c1 $p1, missing id $c2 $p2"; fi

echo "== AC4: principals and capabilities"
[ "$(call "$ALICE" GET /api/v1/me)" = 200 ] || die "alice /me"
ALICE_ID=$(json "$tmp/body" j.user_id)
[ "$(call "$BOB" GET /api/v1/me)" = 200 ] || die "bob /me"
BOB_ID=$(json "$tmp/body" j.user_id)
code=$(call "$ALICE" GET "/api/v1/principals?id=$ALICE_ID,$BOB_ID")
ids=$(json "$tmp/body" 'JSON.stringify((j.items ?? j.principals ?? j).map((p) => p.id).sort())' 2>/dev/null || echo "?")
if [ "$code" = 200 ] && [ "$ids" = "[\"$ALICE_ID\"]" ]; then pass "AC4 principals: only the caller's own id ($ALICE_ID), not tenant B's"; else fail "AC4 principals: $code ids=$ids body=$(cat "$tmp/body")"; fi

for who in ALICE ADMIN_A; do
	eval "tok=\$$who"
	[ "$(call "$tok" GET /api/v1/entity-types/incident/capabilities)" = 200 ] || { fail "AC4 capabilities $who: $(cat "$tmp/body")"; continue; }
	ops=$(json "$tmp/body" 'JSON.stringify(j.ops)')
	can_create=$(json "$tmp/body" 'String((j.ops ?? []).includes("create"))')
	can_read=$(json "$tmp/body" 'String((j.ops ?? []).includes("read"))')
	cc=$(call "$tok" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"S46 capability probe $RUN\",\"state\":\"new\"}}")
	probe=""
	[ "$cc" = 201 ] && probe=$(json "$tmp/body" j.id)
	# ops lists what the caller has on at least one record (api/openapi.bundled.yaml, capabilities): a
	# type-level hint, every record request is still authorized on its own. So `read` is checked on a
	# record the caller can see (the probe it just created), and only its absence on admin-a's record.
	if [ "$can_read" = true ] && [ -n "$probe" ]; then
		what="read its own probe"
		cr=$(call "$tok" GET "/api/v1/records/incident/$probe")
	elif [ "$can_read" = true ]; then
		what="list incidents (no probe to read)"
		cr=$(call "$tok" GET /api/v1/records/incident)
	else
		what="read admin-a's incident"
		cr=$(call "$tok" GET "/api/v1/records/incident/$RECORD")
	fi
	ok=1
	{ [ "$can_create" = true ] && [ "$cc" = 201 ]; } || { [ "$can_create" = false ] && [ "$cc" = 403 ]; } || ok=0
	{ [ "$can_read" = true ] && [ "$cr" = 200 ]; } || { [ "$can_read" = false ] && { [ "$cr" = 403 ] || [ "$cr" = 404 ]; }; } || ok=0
	if [ "$ok" = 1 ]; then pass "AC4 capabilities $who: ops=$ops; create -> $cc, $what -> $cr"; else fail "AC4 capabilities $who: ops=$ops but create -> $cc, $what -> $cr"; fi
done

echo "== AC1-AC3 (browser): console/e2e/s46-kit.spec.ts"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null
if (cd console && CONSOLE_URL="$CORE" S46_RECORD_ID="$RECORD" npx playwright test --project s46-kit --reporter=list); then
	pass "AC1-AC3 browser: screenshots in docs/acceptance/S46/evidence, HARs in console/test-results"
else
	fail "AC1-AC3 browser: see the Playwright output above and console/playwright-report"
fi

echo "== AC5: the console job of the story PR's ci run (not run here): gh pr checks <story PR>"
[ "$bad" = 0 ] && echo "s46: PASS" || { echo "s46: FAIL"; exit 1; }
