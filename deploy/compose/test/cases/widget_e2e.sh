#!/bin/sh
# stack-case: job=stack order=31 mode=serial
# The <nava-records> widget against the running stack (TICK-836, PLAN-008 P8-31; ADR-007 D9, I7,
# RFC-017 CI-E8 for the widget; D-8-14: same-origin through the dev proxy widget/e2e/server.mjs).
#   1. tools/seed.sh: tenants A and B (idempotent; run alone, the case needs no earlier case).
#   2. make widget-e2e-stack: Playwright in Chromium, as tenant A's requester-none (dev-only seed
#      password, password-grant token; widget/e2e/stack/requester.ts, TICK-1550). The view="create" form for incident is submitted; the
#      first POST reaches nava-core but the browser loses the answer; the widget's retry of the
#      same data sends the same Idempotency-Key. The page runs under the CI-E9 CSP.
#      Also e2e/stack/writable.spec.ts (ADR-010-A7, TICK-1550): as requester-none@tenant-a.test, a
#      requester and nothing else under the default incident ACL, the create form, from
#      /capabilities, shows only Short description and Description.
#   3. In Postgres: exactly one incident with this run's marker, and that record has exactly one
#      audit_log row (CI-E8).
# Serial: it writes a record. Full tier, like sdk_ts: the daily run on main, ci:full and a manual
# run (TICK-652); a story-branch pull request runs the smoke tier. Needs Node.js, the version in widget/.nvmrc (the
# stack job sets up sdk/ts/.nvmrc, the same version), and installs Playwright's Chromium.
set -eu
. "$(dirname "$0")/../case-env.sh"
A=00000000-0000-4000-8000-0000000000a1

command -v npm >/dev/null 2>&1 || fail "npm not found: install Node.js $(cat widget/.nvmrc)"

sh docs/acceptance/guide/tools/seed.sh || fail "tools/seed.sh failed"
pass "seeded"

run=$(od -An -N4 -tx1 /dev/urandom | tr -d ' \n')
marker="widget-it $run replay"
out=$(mktemp)
trap 'rm -f "$out"' EXIT
NAVA_CORE_URL="http://127.0.0.1:${NAVA_CORE_PORT:-18080}" \
NAVA_KEYCLOAK_URL="http://127.0.0.1:${KEYCLOAK_PORT:-18081}" \
WIDGET_IT_MARKER="$marker" \
WIDGET_IT_OUT="$out" \
    make --no-print-directory widget-e2e-stack || fail "widget Playwright tests against the stack failed; see the output above"
pass "widget create replayed through the browser (same Idempotency-Key)"
pass "ADR-010-A7: the requester's create form shows only Short description and Description"

id=$(tr -d '\r\n ' <"$out")
printf '%s\n' "$id" | grep -Eq '^[0-9a-f-]{36}$' || fail "CI-E8: the widget test wrote no record id (got '$id')"
n=$(psql_super nava "SELECT count(*) FROM records WHERE tenant_id = '$A' AND data->>'short_description' = '$marker'" | tr -d '\r ')
[ "$n" = 1 ] || fail "CI-E8: $n records carry the marker '$marker', want 1"
pass "CI-E8: the replayed widget create wrote one record"
n=$(psql_super nava "SELECT count(*) FROM audit_log WHERE tenant_id = '$A' AND subject_type = 'record' AND subject_id = '$id'" | tr -d '\r ')
[ "$n" = 1 ] || fail "CI-E8: the replayed widget create has $n audit_log rows, want 1"
pass "CI-E8: the replayed widget create has one audit_log row"
