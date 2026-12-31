#!/bin/sh
# stack-case: job=stack-stories order=32 mode=serial
# The browser console against the running stack (TICK-1377, PLAN-014 P14-05; ADR-013 D3, D4):
# nava-core serves the embedded console, real Keycloak signs in the seeded tenant A user. Playwright
# in Chromium, Firefox and WebKit (TICK-1378, P14-06): sign in, reload with no prompt, sign out, sign
# out in another tab, the reference 404, a keyboard-only sign-in, the CI-C8 cross-role journey (TICK-1616:
# the requester raises in the portal, the fulfiller resolves it in the workspace), each through the guards (the HAR
# contract CI-C1, storage CI-C3, axe CI-C7). Needs Node.js (the stack job sets up the version of
# sdk/ts/.nvmrc) and installs Playwright's three browsers. Full tier, like widget_e2e and sdk_ts.
# The canary's red path (e2e/canary/real-stack.spec.ts) removes a mask on tenant A, a widening version that one
# admin cannot publish while the two-person rule is on (S53, A1-12): two-person.sh turns it off around the run
# and back on after, passed or failed (TICK-1598).
set -eu
. "$(dirname "$0")/../case-env.sh"
. "$(dirname "$0")/../two-person.sh"

command -v npm >/dev/null 2>&1 || fail "npm not found: install Node.js $(cat widget/.nvmrc)"

sh docs/acceptance/guide/tools/seed.sh || fail "tools/seed.sh failed"
pass "seeded"

# The portal journey (TICK-1382) reads the role label next to the tenant name, and the console shows that label
# only for a tenant with a display name; the seed sets none. Set tenant A's, as scripts/acceptance/s46.sh does.
CORE_URL="http://localhost:${NAVA_CORE_PORT:-18080}"
KC_URL="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
ADMIN_TOKEN=$(curl -fsS -X POST "$KC_URL/realms/nava/protocol/openid-connect/token" \
    -d grant_type=password -d client_id=nava-test -d scope=openid \
    -d username=admin@tenant-a.test -d password=dev-only-admin-a |
    sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
[ -n "$ADMIN_TOKEN" ] || fail "no token for admin@tenant-a.test"
ETAG=$(curl -fsS -D - -o /dev/null -H "Authorization: Bearer $ADMIN_TOKEN" "$CORE_URL/api/v1/tenant/settings/display-name" |
    sed -n 's/^[Ee][Tt][Aa][Gg]: *\(.*\)\r*$/\1/p' | tr -d '\r')
code=$(curl -sS -o /dev/null -w '%{http_code}' -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" -H "Content-Type: application/json" \
    -H "If-Match: $ETAG" -H "Idempotency-Key: console-e2e-display-name-$(date +%s)" \
    --data '{"display_name":"Acme Corp"}' "$CORE_URL/api/v1/tenant/settings/display-name")
[ "$code" = 200 ] || fail "setting tenant A's display name answered HTTP $code"
pass "tenant A's display name is set"

two_person_off_a
e2e=0
CONSOLE_URL="http://localhost:${NAVA_CORE_PORT:-18080}" \
    make --no-print-directory console-e2e-stack || e2e=$?
two_person_restore_a
[ "$e2e" -eq 0 ] || fail "console Playwright tests against the stack failed; see the output above"
pass "console sign-in, reload, sign-out, the guards, the CI-C8 cross-role journey (the requester raises, the fulfiller resolves, the requester sees it resolved) and the CI-C5 canary walk of every screen against the real stack in three engines"
