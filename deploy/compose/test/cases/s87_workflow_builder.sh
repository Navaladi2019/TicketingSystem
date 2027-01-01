#!/bin/sh
# stack-case: job=stack-stories order=76 mode=serial
# Story S87's six acceptance checks and its isolation check (TICK-1961, ADR-024) in Chromium on the running stack: the
# workflow builder on the real API. scripts/acceptance/s87.sh says what is asserted where.
# Order 76: after s90_workflow_drafts (75), for the same reason that one is last: it gives tenant A a second
# administrator, and earlier cases rely on there being one (two-person.sh). Serial: it publishes and writes.
# Needs Node.js and npm, and installs Playwright's Chromium. Full tier, as console_e2e.
set -eu
. "$(dirname "$0")/../case-env.sh"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium || fail "could not install Chromium"
sh scripts/acceptance/s87.sh || fail "S87 kit failed; see its output above"
pass "S87 kit: all six checks and the isolation check"
