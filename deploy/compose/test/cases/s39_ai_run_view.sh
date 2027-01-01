#!/bin/sh
# stack-case: job=stack-stories order=79 mode=serial
# Story S39's five acceptance checks (TICK-1358, ADR-012-A3) on the running stack: what an AI run read, said, did and
# cost, by who reads it. The AI runs are written into the database. scripts/acceptance/s39.sh says what is asserted
# where. About a minute.
# Order 79, after s88_workflow_retry (78), which is as late for the same reason: it gives tenant A more administrators,
# and earlier cases rely on there being one (two-person.sh). Serial: it writes. Needs Go, Node.js and npm.
set -eu
. "$(dirname "$0")/../case-env.sh"
sh scripts/acceptance/s39.sh || fail "S39 kit failed; see its output above"
pass "S39 kit: all five checks"
