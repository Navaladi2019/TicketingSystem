#!/bin/sh
# Embedding kits' tenant fixture (PLAN-008 P8-36, TICK-853; ADR-007-A1
# "Fixtures: seeded vs onboarded tenants"). On a running compose stack it
# onboards "Kit A" and "Kit B" through nava-onboard, creates their upstream
# IdP realms kit-idp-a and kit-idp-b with an admin and an agent user, points
# each tenant's idp-<uuid> at its realm, places both users in the tenant and
# runs nava-groupsync --once. Then it prints one JSON object per tenant on
# stdout:
#   {"tenant_id":..,"admin_user":..,"agent_user":..,"password":..,
#    "organization_alias":"t-<tenant_id>","idp_hint":"idp-<tenant_id>"}
# organization_alias and idp_hint are derived as D1-A1.3 does. A second run on
# the same stack creates nothing and prints the same lines. Progress goes to
# stderr. The seed tenants and realm-nava.json are not touched.
#
# Run from the repository root, in the shell that started the stack (same
# COMPOSE_PROJECT_NAME and ports):
#   sh scripts/acceptance/embedding-tenants.sh > kit-tenants.jsonl
#   sh scripts/acceptance/embedding-tenants.sh --check   # also sign each agent in
# --check signs each tenant's agent in with PKCE, organization:<alias> and
# kc_idp_hint=<idp_hint>, and requires the token's organization claim to be
# exactly the alias and GET /api/v1/me to answer 200 for the tenant.
# Needs Docker and Go. The passwords are dev-stack values only.
set -eu
check=0
case ${1:-} in
    "") ;;
    --check) check=1 ;;
    *) echo "usage: $0 [--check]" >&2; exit 2 ;;
esac

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
: >"$tmp/log"
status=0
NAVA_KIT_TENANTS_OUT="$tmp/out" NAVA_KIT_TENANTS_LOG="$tmp/log" NAVA_KIT_TENANTS_CHECK=$check \
    go test -tags 'identitystack acceptance' -count=1 -v -run '^TestKitTenants$' ./tools/acceptance/kittenants \
    >"$tmp/test" 2>&1 || status=$?
cat "$tmp/log" >&2
if [ "$status" -ne 0 ] || [ ! -s "$tmp/out" ]; then
    cat "$tmp/test" >&2
    echo "embedding-tenants: FAIL" >&2
    exit 1
fi
cat "$tmp/out"
