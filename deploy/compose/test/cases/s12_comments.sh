#!/bin/sh
# stack-case: job=stack order=63 mode=serial
# Story S12 (TICK-338), kit TICK-907, on the running stack: the Bruno folder
# "S12 comments" (S12.1 to S12.51) and tools/verify.sql, as
# docs/acceptance/S12/tools/run-kit.sh runs them minus the fresh stack
# (docs/acceptance/S12/README.md). Reports go to
# docs/acceptance/guide/reports/S12.{junit.xml,html,json}; CI uploads them.
#
# Order 63: after every read-only and story case up to dbroles (62), before
# s22_s29_acceptance (70). It writes two tenant A incidents, two comments and
# a link per run, and nothing those cases read. Serial.
#
# Until the S12 feature tasks (TICK-905: tables, pipeline and routes) are on
# the branch, the case prints SKIP naming what is missing and passes, so it
# does not turn their PRs on TICK-338/comments-notes-links red before the code
# it checks exists. Once every marker is present it always runs.
# Needs Node.js and npm (the locked Bruno CLI, tools/bruno, TICK-1003).
set -eu
. "$(dirname "$0")/../case-env.sh"
GUIDE=docs/acceptance/guide

missing=
grep -lq 'CREATE TABLE comments' db/migrations/*.sql 2>/dev/null || missing="$missing comments-table(TICK-902)"
grep -lq 'CREATE TABLE record_links' db/migrations/*.sql 2>/dev/null || missing="$missing record_links-table(TICK-902)"
grep -q '/records/{entity}/{id}/comments' api/paths/records.yaml 2>/dev/null || missing="$missing comments-routes(TICK-905)"
grep -q '/records/{entity}/{id}/links' api/paths/records.yaml 2>/dev/null || missing="$missing links-routes(TICK-905)"
if [ -n "$missing" ]; then
  printf 'SKIP: s12_comments: not every S12 feature is on this branch yet:%s\n' "$missing"
  exit 0
fi

command -v npm >/dev/null 2>&1 || fail "npm not found: install Node.js (verified with 20 and 22)"
export COMPOSE_PROJECT_NAME="$PROJECT"

sh "$GUIDE/tools/seed.sh" || fail "tools/seed.sh failed"
pass "seeded (default incident ACL published)"

S12_KEEP_STACK=1 sh docs/acceptance/S12/tools/run-kit.sh || fail "S12 kit failed; see docs/acceptance/S12/evidence/ and the s12-comments-report artifact"
pass "S12 kit: criteria 1 to 4 and the tenant B 404 (S12.1-S12.51, verify.sql)"
