#!/bin/sh
# stack-case: job=stack order=27 mode=serial
# Story S10 (TICK-336, follow-up TICK-643) on the running stack, on the default
# incident ACL:
#   1. tools/seed.sh: tenants A and B, tenant A's admins group, and the default
#      incident ACL (nava-onboard reconcile-default-acl).
#   2. The Bruno folder "S10 access" (S10.1 to S10.66), headless, with the pinned
#      Bruno CLI: the record list under the ACL (P3-34), the access policy
#      GET/PUT and the explainer (P3-35), then the story criteria as agent,
#      requester and admin under a masked ACL (P3-38, TICK-623). Reports go to
#      docs/acceptance/guide/reports/S10.{junit.xml,html,json}; CI uploads them.
# Order 27, after s9_records (26): s10_access sorts before s14_audit (27) by name.
# The folder needs no incident from S9: S10.17 creates its own.
# Serial: it publishes an ACL version and creates records. Needs Node.js and npm (the locked Bruno CLI, tools/bruno, TICK-1003).
#
# The two-person rule (S53, ADR-012-A1 A1-12; TICK-1598): S10.66 removes the
# masks, a widening version, which tenant A's one admin cannot publish while
# tenants.access_two_person is on (409). two-person.sh turns it off around the
# folder when it is on, and back on after, passed or failed.
set -eu
. "$(dirname "$0")/../case-env.sh"
GUIDE=docs/acceptance/guide
. "$(dirname "$0")/../two-person.sh"

command -v npm >/dev/null 2>&1 || fail "npm not found: install Node.js (verified with 20 and 22)"

sh "$GUIDE/tools/seed.sh" || fail "tools/seed.sh failed"
pass "seeded (default incident ACL published)"

two_person_off_a

bruno=0
sh "$GUIDE/tools/api-test.sh" S10 || bruno=$?

# Restore the setting whatever the folder did, before reporting the folder.
two_person_restore_a

[ "$bruno" -eq 0 ] || fail "Bruno folder S10 access failed (bru exit $bruno); see the bru output above and the s10-access-report artifact"
pass "Bruno folder S10 access: every check passed (S10.1-S10.66)"
