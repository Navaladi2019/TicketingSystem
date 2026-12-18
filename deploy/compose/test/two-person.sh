# The two-person rule around a stack case that publishes widening access as
# tenant A's one admin (S53, ADR-012-A1 A1-12; TICK-1598). Source it after
# case-env.sh, then:
#
#   two_person_off_a          # before: if the rule is on, the operator override turns it off
#   ...the case's own run...  # keep its exit code; do not fail before restoring
#   two_person_restore_a      # after, passed or failed: back on as the admin, checked
#
# Why: on the CI stack the rule is on for tenant A. The identity stack tests
# (order 14) insert tenant A with the column default, true, and seed.sh's
# ON CONFLICT DO NOTHING keeps it. Cases that test access rules or the console
# canary, not the two-person rule (S53's own tests do), would get 409
# second_approval_required on a widening version. The override is the audited
# operator command for a one-admin tenant (nava-onboard two-person-off); turning
# the rule back on is the tenant admin's PUT. A rule that was off stays off.

TP_A=00000000-0000-4000-8000-0000000000a1
TP_SETTING="http://localhost:${NAVA_CORE_PORT:-18080}/api/v1/tenant/settings/access-two-person"
TP_WAS=

# tp_token: a fresh token for admin@tenant-a.test (a case's run can outlast one).
tp_token() {
    TP_TOKEN=$(curl -fsS -X POST "${KEYCLOAK_PUBLIC_URL:-http://localhost:18081}/realms/nava/protocol/openid-connect/token" \
        -d grant_type=password -d client_id=nava-test -d scope=openid \
        -d username=admin@tenant-a.test -d password=dev-only-admin-a |
        sed -n 's/.*"access_token":"\([^"]*\)".*/\1/p')
    [ -n "$TP_TOKEN" ]
}

# tp_read: tenant A's setting as the admin reads it, into TP ("true" or
# "false") and TP_ETAG. Not in a subshell, so both reach the caller.
tp_read() {
    TP= TP_ETAG=
    tp_hdr=$(mktemp)
    tp_body=$(curl -fsS -D "$tp_hdr" -H "Authorization: Bearer $TP_TOKEN" "$TP_SETTING") || { rm -f "$tp_hdr"; return 1; }
    TP_ETAG=$(sed -n 's/^[Ee][Tt][Aa][Gg]: *\(.*\)$/\1/p' "$tp_hdr" | tr -d '\r')
    rm -f "$tp_hdr"
    case "$tp_body" in
    *'"enabled":true'* | *'"enabled": true'*) TP=true ;;
    *'"enabled":false'* | *'"enabled": false'*) TP=false ;;
    *) return 1 ;;
    esac
}

two_person_off_a() {
    tp_token || fail "no token for admin@tenant-a.test"
    tp_read || fail "GET access-two-person as tenant A's admin failed or had no enabled flag"
    TP_WAS=$TP
    [ "$TP_WAS" = true ] || return 0
    compose exec -T nava-onboard nava-onboard two-person-off --tenant "$TP_A" \
        --reason "stack case $(basename "$0" .sh): tests access rules, not two-person approval (TICK-1598)" ||
        fail "nava-onboard two-person-off refused tenant A (A1-12 needs exactly one admin user)"
    tp_read && [ "$TP" = false ] || fail "the two-person rule is still on after the operator override"
    pass "two-person rule off for tenant A (operator override, audited)"
}

two_person_restore_a() {
    [ "$TP_WAS" = true ] || return 0
    tp_code=0
    if tp_token && tp_read && [ "$TP" = false ]; then
        tp_code=$(curl -sS -o /dev/null -w '%{http_code}' -X PUT -H "Authorization: Bearer $TP_TOKEN" \
            -H "Content-Type: application/json" -H "If-Match: $TP_ETAG" \
            -H "Idempotency-Key: $(basename "$0" .sh)-two-person-on-$(date +%s)" \
            --data '{"enabled":true}' "$TP_SETTING") || tp_code=000
    fi
    tp_now=unknown
    tp_read && tp_now=$TP
    [ "$tp_now" = true ] || fail "tenant A's two-person rule was not turned back on (PUT HTTP $tp_code, now $tp_now); later cases would see it off"
    pass "two-person rule on again for tenant A (PUT as the tenant admin)"
}
