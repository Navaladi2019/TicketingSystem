#!/bin/sh
# stack-case: job=stack order=27 mode=serial
# Story S10 (TICK-336, follow-up TICK-643) on the running stack, on the default
# incident ACL:
#   1. tools/seed.sh: tenants A and B, tenant A's admins group, and the default
#      incident ACL (nava-onboard reconcile-default-acl).
#   2. The Bruno folder "S10 access" (S10.1 to S10.66), headless, with the pinned
#      Bruno CLI: the record list under the ACL (P3-34), the access policy
#      GET/PUT and the explainer (P3-35), then the story criteria as agent,
#      requester and admin under a masked ACL (P3-38, TICK-623). Reports go to
#      docs/acceptance/guide/reports/S10.{junit.xml,html,json}; CI uploads them.
# Order 27, after s9_records (26): s10_access sorts before s14_audit (27) by name.
# The folder needs no incident from S9: S10.17 creates its own.
# Serial: it publishes an ACL version and creates records. Needs Node.js and npm (the locked Bruno CLI, tools/bruno, TICK-1003).
#
# The two-person rule (S53, ADR-012-A1 A1-12; TICK-1598): S10.66 removes the
# masks, a widening version, which tenant A's admin cannot publish alone while
# tenants.access_two_person is on (409). On the CI stack it is on: the identity
# stack tests (order 14) insert tenant A with the column default, true, and
# seed.sh's ON CONFLICT DO NOTHING keeps it. S10 tests access rules, not the
# two-person rule (S53's own tests do), so when the rule is on, this case turns
# it off the way A1-12 allows, the audited operator override for a one-admin
# tenant (nava-onboard two-person-off), and after the folder, passed or failed,
# turns it back on as the tenant admin (PUT /api/v1/tenant/settings/
# access-two-person) and checks it is on. A rule that was off stays off.
set -eu
. "$(dirname "$0")/../case-env.sh"
GUIDE=docs/acceptance/guide
A=00000000-0000-4000-8000-0000000000a1
CORE_URL="http://localhost:${NAVA_CORE_PORT:-18080}"
KC_URL="${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}"
SETTING="$CORE_URL/api/v1/tenant/settings/access-two-person"

command -v npm >/dev/null 2>&1 || fail "npm not found: install Node.js (verified with 20 and 22)"

sh "$GUIDE/tools/seed.sh" || fail "tools/seed.sh failed"
pass "seeded (default incident ACL published)"

ADMIN_TOKEN=$(curl -fsS -X POST "$KC_URL/realms/nava/protocol/openid-connect/token" \
    -d grant_type=password -d client_id=nava-test -d scope=openid \
    -d username=admin@tenant-a.test -d password=dev-only-admin-a |
    sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
[ -n "$ADMIN_TOKEN" ] || fail "no token for admin@tenant-a.test"

# read_two_person: tenant A's setting as the admin reads it, into TP ("true" or
# "false") and its ETAG. Not in a subshell, so ETAG reaches the caller.
read_two_person() {
    TP= ETAG=
    hdr=$(mktemp)
    body=$(curl -fsS -D "$hdr" -H "Authorization: Bearer $ADMIN_TOKEN" "$SETTING") || { rm -f "$hdr"; return 1; }
    ETAG=$(sed -n 's/^[Ee][Tt][Aa][Gg]: *\(.*\)$/\1/p' "$hdr" | tr -d '\r')
    rm -f "$hdr"
    case "$body" in
    *'"enabled":true'* | *'"enabled": true'*) TP=true ;;
    *'"enabled":false'* | *'"enabled": false'*) TP=false ;;
    *) return 1 ;;
    esac
}

read_two_person || fail "GET access-two-person as tenant A's admin failed or had no enabled flag"
was=$TP
if [ "$was" = true ]; then
    compose exec -T nava-onboard nava-onboard two-person-off --tenant "$A" \
        --reason "stack case s10_access: S10 tests access rules, not two-person approval (TICK-1598)" ||
        fail "nava-onboard two-person-off refused tenant A (A1-12 needs exactly one admin user)"
    read_two_person && [ "$TP" = false ] || fail "the two-person rule is still on after the operator override"
    pass "two-person rule off for tenant A (operator override, audited)"
fi

bruno=0
sh "$GUIDE/tools/api-test.sh" S10 || bruno=$?

# Restore the setting whatever the folder did, before reporting the folder.
if [ "$was" = true ]; then
    restored=0
    if read_two_person && [ "$TP" = false ]; then
        code=$(curl -sS -o /dev/null -w '%{http_code}' -X PUT -H "Authorization: Bearer $ADMIN_TOKEN" \
            -H "Content-Type: application/json" -H "If-Match: $ETAG" \
            -H "Idempotency-Key: s10-access-two-person-on-$(date +%s)" \
            --data '{"enabled":true}' "$SETTING") || code=000
        [ "$code" = 200 ] || restored=$code
    fi
    now=unknown
    read_two_person && now=$TP
    [ "$now" = true ] || fail "tenant A's two-person rule was not turned back on (PUT HTTP $restored, now $now); later cases would see it off"
    pass "two-person rule on again for tenant A (PUT as the tenant admin)"
fi

[ "$bruno" -eq 0 ] || fail "Bruno folder S10 access failed (bru exit $bruno); see the bru output above and the s10-access-report artifact"
pass "Bruno folder S10 access: every check passed (S10.1-S10.66)"
