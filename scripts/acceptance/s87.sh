#!/bin/sh
# S87 acceptance kit (TICK-1961, ADR-024): the workflow builder in a browser, on the real API. See
# docs/acceptance/S87/README.md. The browser part (console/e2e/s87-kit.spec.ts) walks the story's six checks and the
# isolation check; between its tests this script creates tickets and reads from the database what no screen shows:
#   1  the ticket is in the team Network and its run waits two days (the kit doesn't)
#   2  the workflow built by keyboard does the same as the one drawn
#   3  nothing was published
#   4  the colleague's version is current, and the draft is kept
#   5  a ticket created while the workflow was off started nothing; after switching on, a new one does
#   isolation  tenant B has nothing of it
#
# Usage, from the repository root, with a fresh stack up (scripts/acceptance/fresh-stack.sh) whose nava-core embeds
# this branch's console, and Chromium installed (make console-browsers CONSOLE_BROWSERS=chromium):
#   sh scripts/acceptance/s87.sh
# It adds admin2@tenant-a.test, admin@tenant-b.test and tenant A's team Network. Screenshots: S87_EVIDENCE (default
# docs/acceptance/S87/evidence). Exit 0 only when every check passes; 2 when a setup step fails. New names each run:
# it can run twice.
set -eu
cd "$(dirname "$0")/../.."
. docs/acceptance/S87/tools/lib.sh
trap 'rm -rf "$tmp"' EXIT

echo "== setup: run $RUN, two administrators and the team Network in tenant A, one administrator in tenant B, a ticket type per check"
node docs/acceptance/S87/tools/kit.mjs team || die "could not create the team Network"
setup
eq "setup: tenant A has the team Network, once" "$(psql_su "SELECT count(*) FROM groups WHERE tenant_id = '$A' AND path = '/t/$A/Network'")" 1
node docs/acceptance/S87/tools/kit.mjs types "$RUN" || die "could not create the ticket types"

echo "== check 1: draw it on the canvas"
kit "check 1: drawn, checked and published on the screen" @draw
T=$(raise draw "drawn")
wait_for 90 "SELECT ($(position_sql "$T")) LIKE '%|timer|%'" || true
eq "check 1: a new ticket is in the network team, and its run waits (team|priority|open|step|days)" "$(position "$T")" "Network|3|true|timer|2"

echo "== check 2: the same by keyboard alone"
kit "check 2: built and published by keyboard; a shared step appears once, and no loop is offered" @keys
eq "check 2: the published steps equal those of check 1" "$(steps_of keys)" "$(steps_of draw)"
T=$(raise keys "by keyboard")
wait_for 90 "SELECT ($(position_sql "$T")) LIKE '%|timer|%'" || true
eq "check 2: it runs the same (team|priority|open|step|days)" "$(position "$T")" "Network|3|true|timer|2"

echo "== check 3: a team left out"
kit "check 3: the problem is shown at its step, and Publish is refused" @problems
eq "check 3: nothing published, the draft is kept (published workflows|drafts)" "$(published problems)|$(drafts problems)" "|1"

echo "== check 4: another computer, a reload, a colleague"
kit "check 4: the draft is there, the browser warns, the publish is refused" @shared
eq "check 4: the colleague's version 2 is current, the draft is kept, on (versions|current|drafts|on)" "$(stored "$A" "$(published shared)")" "2|2|1|true"

echo "== check 5: off, discard, on"
kit "check 5: switched off in the list" @off
OFF=$(raise switch "while off")
eq "check 5: a ticket created while it is off starts nothing (starts|runs)" "$(starts "$A" "$OFF")" "0|0"
kit "check 5: an edit makes a draft, which is discarded" @discard
eq "check 5: the published version stays, and it is still off (versions|current|drafts|on)" "$(stored "$A" "$(published switch)")" "1|1|0|false"
kit "check 5: switched on again" @on
T=$(raise switch "on again")
wait_closed "$T"
eq "check 5: a ticket after switching on starts it (starts|runs)" "$(starts "$A" "$T")" "1|1"
eq "check 5: the ticket from before still started nothing (starts|runs)" "$(starts "$A" "$OFF")" "0|0"

echo "== check 6: a phone"
kit "check 6: the list opens, without New workflow and Edit draft" @phone

echo "== isolation: tenant B"
kit "isolation: tenant B sees nothing of tenant A's workflow" @tenant-b
KEY=$(published isolation)
eq "isolation: tenant A has one (versions|current|drafts|on)" "$(stored "$A" "$KEY")" "1|1|1|true"
eq "isolation: tenant B has no version, workflow or draft under its key" "$(stored "$B" "$KEY")" "0||0|"

[ "$bad" = 0 ] && echo "s87: PASS" || { echo "s87: FAIL"; exit 1; }
