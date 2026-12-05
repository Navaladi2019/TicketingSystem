#!/bin/sh
# S33 acceptance kit (TICK-1271; story TICK-1268, ADR-004-A3 A3-6, A3-15).
# On a fresh compose stack it onboards tenant "Kit P" through nava-onboard,
# replays it, runs the auditors reconcile, and prints Kit P's
# platform_audit_log rows read as nava_onboard. Then it shows SELECT refused
# with 42501 as nava_app and nava_audit_reader, Kit P's auditor's audit read
# and export holding no platform entry, and a group-sync deletion of Kit P's
# admins group pointer writing no entry. One PASS or FAIL line per criterion
# (AC1 to AC4) and a closing "platform-audit: PASS" or "FAIL".
#
# Run from the repository root, in the shell that started the stack (same
# COMPOSE_PROJECT_NAME and ports), on a stack where Kit P was never onboarded:
#   export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
#   sh scripts/acceptance/fresh-stack.sh
#   sh scripts/acceptance/platform-audit.sh | tee platform-audit.txt
# Needs Docker and Go. Prints no token or password; the passwords it sets are
# dev-stack values only.
set -eu
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
: >"$tmp/log"
status=0
NAVA_PLATFORM_AUDIT_LOG="$tmp/log" \
    go test -tags 'identitystack acceptance' -count=1 -v -run '^TestPlatformAudit$' ./tools/acceptance/kittenants \
    >"$tmp/test" 2>&1 || status=$?
cat "$tmp/log"
if [ "$status" -ne 0 ]; then
    grep -E -- '--- FAIL|_test.go:[0-9]+:' "$tmp/test" >&2 || cat "$tmp/test" >&2
    grep -q 'platform-audit: FAIL' "$tmp/log" || echo "platform-audit: FAIL" >&2
    exit 1
fi
