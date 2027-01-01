#!/bin/sh
# stack-case: job=stack-stories order=75 mode=serial
# Story S90's six acceptance checks (TICK-1885, ADR-024) on the running stack: step types, check,
# publish, a draft on an old version, results and on_rejected, on and off, 403 and 404 on every
# new route. scripts/acceptance/s90.sh says what is asserted where. About 1 minute.
# Order 75, after the other cases of its job but s87_workflow_builder (76), s89_workflow_runs (77) and s88_workflow_retry (78): it gives tenant A a second administrator, and earlier cases rely on there being
# one (two-person.sh). Serial: it publishes and writes. Needs Node.js and npm (the locked Bruno
# CLI, tools/bruno, TICK-1003).
set -eu
. "$(dirname "$0")/../case-env.sh"
sh scripts/acceptance/s90.sh || fail "S90 kit failed; see its output above"
pass "S90 kit: all six checks"
