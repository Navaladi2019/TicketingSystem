#!/bin/sh
# stack-case: job=stack order=78 mode=serial
# Story S88's acceptance checks (TICK-1971, ADR-024) on the running stack: the workflow board, retry a failed run, as requests and
# in Chromium, two retries at once, a worker killed right after a change was saved, and a run as a diagram.
# scripts/acceptance/s88.sh says what is asserted where. About 13 minutes.
# Order 78: after s89_workflow_runs (77), which is as late for the same reason: both give tenant A a second
# administrator, and earlier cases rely on there being one (two-person.sh). Serial: for six minutes it lets nobody
# else save a record, and it kills nava-worker and Temporal's gateway and starts them again.
# Needs Node.js and npm, and installs Playwright's Chromium. Full tier, as console_e2e.
set -eu
. "$(dirname "$0")/../case-env.sh"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium || fail "could not install Chromium"
sh scripts/acceptance/s88.sh || fail "S88 kit failed; see its output above"
pass "S88 kit: checks 1 to 7"
