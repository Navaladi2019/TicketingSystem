#!/bin/sh
# stack-case: job=stack-stories order=77 mode=serial profile=operator
# Story S89's six acceptance checks (TICK-1959, ADR-024) on the running stack: the workflow runs of a ticket, one run
# with its steps, and stopping it, as requests and in Chromium; and a run ended in Temporal.
# scripts/acceptance/s89.sh says what is asserted where. About 4 minutes.
# Order 77, after s87_workflow_builder (76) and before s88_workflow_retry (78), which are as late for the same reason: it gives tenant A a second
# administrator, and earlier cases rely on there being one (two-person.sh). It also restarts nava-worker with a run check
# every minute and leaves it so. Serial: it publishes and writes. Profile operator: it ends a run through temporal-ui.
# Needs Node.js and npm, and installs Playwright's Chromium. Full tier, as console_e2e.
set -eu
. "$(dirname "$0")/../case-env.sh"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium || fail "could not install Chromium"
sh scripts/acceptance/s89.sh || fail "S89 kit failed; see its output above"
pass "S89 kit: all six checks"
