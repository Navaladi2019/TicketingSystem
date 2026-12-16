#!/bin/sh
# S49 acceptance kit (TICK-1388, PLAN-014 P14-16): the admin console on a fresh stack, as tenant A's seeded admin.
# See docs/acceptance/S49/README.md.
#
#   setup  seed both tenants; as the admin create an incident (record entries) and publish the incident access policy
#          unchanged (a configuration entry)
#   AC1    (browser) the types list and the Incident page open; a field added and published (safe: no backfill banner)
#   AC2    (browser) a rule saved after the same policy was published again through the API shows the conflict. The
#          explainer says allow (with its rule) and deny for two ids copied from ticket histories.
#   AC3    (API, browser) the audit API lists record and config entries; the browser opens the log, expands an entry,
#          downloads 31 days (non-empty, no token in a URL) and refuses 32
#   AC4    the canary walk with every console screen and the export download (console `canary` project, stub stack).
#          The full real-stack walk in every engine is TICK-1389's ci:full run.
#   AC5    (browser) a requester opening /admin sees the permission-denied page
#   AC3 already running  (API, browser) with tenant A's export lease held as a running export holds it
#   isolation  (API) tenant B's administrator cannot read acme's record or explainer result, cannot move acme's access
#          policy, and sees no acme entry in its audit log or 31-day export
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core embeds
# this branch's console:  sh scripts/acceptance/s49.sh | tee s49.txt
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
A_RECORD=$(json "$tmp/body" j.id)
A_REQUESTER=$(json "$tmp/body" j.data.requester)
[ "$(call "$ADMIN" GET /api/v1/me)" = 200 ] || die "admin /me: $(cat "$tmp/body")"
A_TENANT=$(json "$tmp/body" j.tenant_id)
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
if (cd console && CONSOLE_URL="$CORE" npx playwright test --project s49-kit --grep-invert "already running" --reporter=list); then
	pass "AC1, AC2, AC3, AC5 browser: screenshots in docs/acceptance/S49/evidence"
else
	fail "AC1, AC2, AC3, AC5 browser: see the Playwright output above"
fi

# AC3 "already running" on the real stack: the tenant's export lease is held the way a running export holds it
# (audit_chain_head.export_lease_until in the future, internal/audit/export/lease.go), because a real export of a seeded
# tenant finishes before a second request can start. The API and the screen are then asked for a second export.
psql_su() { MSYS_NO_PATHCONV=1 docker compose exec -T postgres sh -c "PGPASSWORD=\$(cat /run/pg_superuser_password) psql -At -X -v ON_ERROR_STOP=1 -U pgadmin -d nava -c \"$1\""; }
echo "== AC3 (API, browser): a second export while one runs says already running"
psql_su "UPDATE audit_chain_head SET export_lease_until = now() + interval '10 minutes' WHERE tenant_id = '$A_TENANT' RETURNING 1" | grep -qx 1 || die "could not hold tenant A's export lease"
FROM=$(node -e 'process.stdout.write(new Date(Date.now()-30*864e5).toISOString())')
TO=$(node -e 'process.stdout.write(new Date().toISOString())')
code=$(call "$ADMIN" GET "/api/v1/audit/entries:export?from=$FROM&to=$TO")
if [ "$code" = 409 ] && grep -q export_in_progress "$tmp/body"; then pass "AC3 api: second export answered 409 export_in_progress"; else fail "AC3 api: second export answered $code $(cat "$tmp/body")"; fi
if (cd console && CONSOLE_URL="$CORE" S49_LEASE_HELD=1 npx playwright test --project s49-kit --grep "already running" --reporter=list); then
	pass "AC3 browser: already running shown (ac3-export-already-running.png)"
else
	fail "AC3 browser: already running, see the Playwright output above"
fi
psql_su "UPDATE audit_chain_head SET export_lease_until = NULL WHERE tenant_id = '$A_TENANT'" >/dev/null || die "could not release tenant A's export lease"

# Cross-tenant (story-acceptance 2.3): tenant B's administrator cannot see or change acme's rules, explainer results
# or audit export.
echo "== isolation: tenant B's administrator against acme"
node docs/acceptance/S18/tools/kit.mjs admin-b >/dev/null || die "seeding admin@tenant-b.test failed"
docker compose run --rm --no-deps nava-groupsync --once >/dev/null 2>&1 || die "one group sync cycle failed"
ADMIN_B=$(token admin@tenant-b.test dev-only-admin-b)
[ "$(call "$ADMIN_B" GET /api/v1/me)" = 200 ] || die "admin-b /me: $(cat "$tmp/body")"
B_TENANT=$(json "$tmp/body" j.tenant_id)
[ "$B_TENANT" != "$A_TENANT" ] && pass "isolation: admin-b is in tenant $B_TENANT, not acme $A_TENANT" || fail "isolation: admin-b resolves to acme"
[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || die "A access policy: $(cat "$tmp/body")"
A_VERSION=$(json "$tmp/body" j.version)
code=$(call "$ADMIN_B" GET "/api/v1/access/explain?entity=incident&record=$A_RECORD&user=$A_REQUESTER")
[ "$code" = 404 ] && pass "isolation: explainer on acme's record and user answers 404 for admin-b" || fail "isolation: explainer answered $code $(cat "$tmp/body")"
code=$(call "$ADMIN_B" GET "/api/v1/records/incident/$A_RECORD")
[ "$code" = 404 ] && pass "isolation: acme's record answers 404 for admin-b" || fail "isolation: acme's record answered $code"
[ "$(call "$ADMIN_B" GET /api/v1/entity-types/incident/access)" = 200 ] || die "B access policy: $(cat "$tmp/body")"
B_VERSION=$(json "$tmp/body" j.version)
node -e 'const j=JSON.parse(require("fs").readFileSync(process.argv[1],"utf8"));process.stdout.write(JSON.stringify({rules:j.rules,masks:j.masks??[]}))' "$tmp/body" >"$tmp/access-b.json"
# B saves with acme's current version as If-Match: it must not touch acme's policy (B's own version decides).
code=$(call "$ADMIN_B" PUT /api/v1/entity-types/incident/access "$(cat "$tmp/access-b.json")" "W/\"$A_VERSION\"")
echo "isolation: admin-b PUT with acme's version $A_VERSION (B is at $B_VERSION) answered $code"
code=$(call "$ADMIN_B" PUT /api/v1/entity-types/incident/access "$(cat "$tmp/access-b.json")" "W/\"$B_VERSION\"")
[ "$code" = 200 ] || fail "isolation: admin-b could not save its own policy: $code $(cat "$tmp/body")"
[ "$(call "$ADMIN" GET /api/v1/entity-types/incident/access)" = 200 ] || die "A access policy: $(cat "$tmp/body")"
[ "$(json "$tmp/body" j.version)" = "$A_VERSION" ] && pass "isolation: acme's policy still at version $A_VERSION after admin-b's saves" || fail "isolation: acme's policy moved to $(json "$tmp/body" j.version)"
[ "$(call "$ADMIN_B" GET "/api/v1/audit/entries?limit=100")" = 200 ] || die "B audit entries: $(cat "$tmp/body")"
if grep -q -e "$A_RECORD" -e "$A_TENANT" "$tmp/body"; then fail "isolation: admin-b's audit log names acme's record or tenant"; else pass "isolation: admin-b's audit log has no acme record or tenant id"; fi
code=$(call "$ADMIN_B" GET "/api/v1/audit/entries:export?from=$FROM&to=$TO")
if [ "$code" != 200 ]; then fail "isolation: admin-b export answered $code $(cat "$tmp/body")"
elif grep -q -e "$A_RECORD" -e "$A_TENANT" -e "S49 kit $RUN" "$tmp/body"; then fail "isolation: admin-b's export carries acme data"
else pass "isolation: admin-b's 31-day export ($(wc -c <"$tmp/body") bytes) has no acme record, tenant id or text"; fi

echo "== AC4: the canary walk with every console screen and the export download"
if (cd console && npx vite build >/dev/null && npx playwright test --project canary --reporter=list); then pass "AC4 canary walk green"; else fail "AC4 canary walk"; fi

[ "$bad" = 0 ] && echo "s49: PASS" || { echo "s49: FAIL"; exit 1; }
