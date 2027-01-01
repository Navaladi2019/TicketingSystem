#!/bin/sh
# stack-case: job=stack order=33 mode=serial
# Story S37's checks (TICK-1351, ADR-012 D7) on the running stack: the AI configuration and the fake
# model, then the Bruno folder S37 as the administrators of tenants A and B, then the database.
# scripts/acceptance/s37.sh says what is asserted where. About 1 minute.
# Runs once per stack: a model can't be deleted yet (TICK-1671). To run it again, `make stack-down
# stack-up`. Serial: it writes, and adds admin@tenant-b.test. Needs Node.js and npm (the locked Bruno
# CLI, tools/bruno, TICK-1003).
set -eu
. "$(dirname "$0")/../case-env.sh"
sh scripts/acceptance/s37.sh || fail "S37 kit failed; see its output above"
pass "S37 kit: every check"
