#!/bin/sh
# stack-case: job=stack order=32 mode=serial
# The browser console against the running stack (TICK-1377, PLAN-014 P14-05; ADR-013 D3, D4):
# nava-core serves the embedded console, real Keycloak signs in the seeded tenant A user. Playwright
# in Chromium, Firefox and WebKit (TICK-1378, P14-06): sign in, reload with no prompt, sign out, sign
# out in another tab, the reference 404, a keyboard-only sign-in, each through the guards (the HAR
# contract CI-C1, storage CI-C3, axe CI-C7). Needs Node.js (the stack job sets up the version of
# sdk/ts/.nvmrc) and installs Playwright's three browsers. Full tier, like widget_e2e and sdk_ts.
set -eu
. "$(dirname "$0")/../case-env.sh"

command -v npm >/dev/null 2>&1 || fail "npm not found: install Node.js $(cat widget/.nvmrc)"

sh docs/acceptance/guide/tools/seed.sh || fail "tools/seed.sh failed"
pass "seeded"

CONSOLE_URL="http://localhost:${NAVA_CORE_PORT:-18080}" \
    make --no-print-directory console-e2e-stack || fail "console Playwright tests against the stack failed; see the output above"
pass "console sign-in, reload, sign-out and the guards against the real stack in three engines"
