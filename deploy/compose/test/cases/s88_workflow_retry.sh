#!/bin/sh
# stack-case: job=stack-stories order=78 mode=serial
# Story S88's acceptance checks 1 to 4, 6 and 7 (TICK-1971, ADR-024) on the running stack: the workflow board, retry a
# failed run, as requests and in Chromium, two retries at once, and a run as a diagram.
# scripts/acceptance/s88.sh says what is asserted where. About 2 minutes.
# Not here: check 5, a worker killed right after a change was saved. It waits six minutes, too long for a job that
# should stay under 40 (TICK-1979). The GitHub workflow acceptance-s88 runs all seven checks.
# Order 78: last in its job, after s90_workflow_drafts (75), s87_workflow_builder (76) and s89_workflow_runs (77), which are as late for the same reason: they give tenant A a second
# administrator, and earlier cases rely on there being one (two-person.sh). Serial: it publishes and writes, and
# makes an account a program's until it is removed at the end.
# Needs Node.js and npm, and installs Playwright's Chromium. Full tier, as console_e2e.
set -eu
. "$(dirname "$0")/../case-env.sh"
make --no-print-directory console-browsers CONSOLE_BROWSERS=chromium || fail "could not install Chromium"
S88_SKIP_CHECK_5=1 sh scripts/acceptance/s88.sh || fail "S88 kit failed; see its output above"
pass "S88 kit: checks 1 to 4, 6 and 7; check 5 skipped, acceptance-s88 runs it"
