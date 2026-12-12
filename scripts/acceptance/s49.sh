#!/bin/sh
# S49 acceptance kit (TICK-1388, PLAN-014 P14-16): the admin console on a fresh stack, as tenant A's seeded admin.
# See docs/acceptance/S49/README.md.
#
#   setup  seed both tenants; as the admin create an incident (record entries) and publish the incident access policy
#          unchanged (a configuration entry)
#   AC1    (browser) the types list and the Incident page open
#   AC2    (browser) a rule saved after the same policy was published again through the API shows the conflict. The
#          explainer yes/no is a PLACEHOLDER until TICK-1387's second PR.
#   AC3    (API, browser) the audit API lists record and config entries; the browser opens the log, expands an entry,
#          downloads 31 days (non-empty, no token in a URL) and refuses 32
#   AC4    the canary walk with every console screen and the export download (console `canary` project, stub stack).
#          The full real-stack walk and the negative fixtures are TICK-1389.
#   AC5    (browser) a requester opening /admin sees the permission-denied page
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core embeds
# this branch's console:  sh scripts/acceptance/s49.sh | tee s49.txt
# Exit 0 only when every check passes (the explainer placeholder is reported as SKIP).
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
die() { echo "s49: $*" >&2; exit 2; }
json() { node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));const v=eval(process.argv[2]);process.stdout.write(typeof v==="string"?v:JSON.stringify(v))' "$1" "$2"; }
token() {
	curl -fsS -X POST "$KC/realms/nava/protocol/openid-connect/token" -d grant_type=password -d client_id=nava-test \
		-d scope=openid --data-urlencode "username=$1" --data-urlencode "password=$2" -o "$tmp/tok.json" || die "no token for $1 from $KC"
	json "$tmp/tok.json" j.access_token
}
key() { od -An -N8 -tx1 /dev/urandom | tr -d ' \n'; }
call() {
	set -- "$@" ""
	curl -sS -o "$tmp/body" -w '%{http_code}' -X "$2" -H "Authorization: Bearer $1" -H "Content-Type: application/json" \
		-H "Idempotency-Key: s49-$RUN-$(key)" ${5:+-H "If-Match: $5"} ${4:+--data "$4"} "$CORE$3"
}

echo "== setup"
curl -fsS -o /dev/null "$CORE/health/ready" || die "nava-core is not ready at $CORE: start a fresh stack first"
sh docs/acceptance/guide/tools/seed.sh >/dev/null || die "seed.sh failed"
ADMIN=$(token admin@tenant-a.test dev-only-admin-a)
[ "$(call "$ADMIN" POST /api/v1/records/incident "{\"data\":{\"short_description\":\"S49 kit $RUN\",\"state\":\"new\"}}")" = 201 ] || die "the admin could not create an incident: $(cat "$tmp/body")"
[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || die "access policy: $(cat "$tmp/body")"
ACCESS_VERSION=$(json "$tmp/body" j.version)
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));process.stdout.write(JSON.stringify({rules:j.rules,masks:j.masks??[]}))' "$tmp/body" >"$tmp/access.json"
[ "$(call "$ADMIN" PUT /api/v1/entity-types/incident/access "$(cat "$tmp/access.json")" "W/\"$ACCESS_VERSION\"")" = 200 ] || die "republishing the access policy: $(cat "$tmp/body")"

echo "== AC3 (API): the audit log lists record and configuration entries"
[ "$(call "$ADMIN" GET "/api/v1/audit/entries?limit=100")" = 200 ] || die "audit entries: $(cat "$tmp/body")"
DOMAINS=$(json "$tmp/body" '[...new Set(j.items.map((e) => e.domain))].sort().join(",")')
case "$DOMAINS" in *config*record* | *record*config*) pass "AC3 api: domains $DOMAINS";; *) fail "AC3 api: wanted record and config entries, got $DOMAINS";; esac

echo "== AC1, AC2, AC3, AC5 (browser): console/e2e/s49-kit.spec.ts"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium >/dev/null
if (cd console && CONSOLE_URL="$CORE" npx playwright test --project s49-kit --reporter=list -g "AC1|AC2:|AC3|AC5"); then
	pass "AC1, AC2, AC3, AC5 browser: screenshots in docs/acceptance/S49/evidence"
else
	fail "AC1, AC2, AC3, AC5 browser: see the Playwright output above"
fi

echo "== AC2 explainer"
echo "SKIP AC2 explainer yes/no: PLACEHOLDER, needs TICK-1387's second PR (the copy-id button)"

echo "== AC4: the canary walk with every console screen and the export download"
if (cd console && npx vite build >/dev/null && npx vite build --mode canary >/dev/null && npx playwright test --project canary --reporter=list); then pass "AC4 canary walk green"; else fail "AC4 canary walk"; fi

[ "$bad" = 0 ] && echo "s49: PASS (explainer placeholder skipped)" || { echo "s49: FAIL"; exit 1; }
