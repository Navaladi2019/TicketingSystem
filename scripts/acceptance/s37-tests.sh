#!/bin/sh
# S37 acceptance kit (TICK-1351): runs by name the tests of what no request of S37 can show yet, and of
# the refusals. See docs/acceptance/S37/README.md. Needs Go and Docker (one throwaway PostgreSQL).
#
#   sh scripts/acceptance/s37-tests.sh
#
# Exit 0 only when every test named here ran and passed: a renamed or deleted
# test fails, where `go test -run` alone would pass with nothing to run.
set -eu
cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
check() { # <unit|integration> <check> <package> <tests, space separated>
	kind=$1 what=$2 pkg=$3
	shift 3
	for t in "$@"; do echo "$what $pkg $t"; done >>"$tmp/$kind"
}
check unit 2 ./internal/ai/model/openaicompat TestTenantURLRefused TestTenantURLRebindingRefused TestRedirectNotFollowed
check unit 2 ./internal/platform/telemetry TestEgressRefusesNonPublicURL TestEgressRefusesNameResolvingToNonPublic TestEgressRedirectToNonPublicRefused
check integration 1 ./internal/server TestAIModelVersions TestAIModelIfMatch TestAIReplayWritesOnce
check integration 2,3 ./internal/server TestAIModelRefusedWritesNothing TestAIModelRefusedAddressesLookTheSame
check integration 4,6 ./internal/ai/settings TestResolve
check integration 5 ./internal/server TestAITenantsAreIndependent
check integration 6 ./internal/server TestAIModelOptions TestAIModelOfTheInstallation TestAISettingsRefusedWritesNothing

names() { cut -d' ' -f3 "$1" | sort -u | paste -sd'|' -; }
report() { # <kind> <go test's exit status>
	while read -r what pkg t; do
		if grep -q "^--- PASS: $t " "$tmp/$1.log"; then echo "PASS check $what: $t ($pkg)"; else echo "FAIL check $what: $t ($pkg)"; bad=1; fi
	done <"$tmp/$1"
	[ "$2" = 0 ] || { bad=1; echo "== $1 tests: exit $2"; tail -n 80 "$tmp/$1.log"; }
}
rc=0
# shellcheck disable=SC2046 # package paths have no spaces
go test -count=1 -v -run "^($(names "$tmp/unit"))\$" $(cut -d' ' -f2 "$tmp/unit" | sort -u) >"$tmp/unit.log" 2>&1 || rc=$?
report unit "$rc"
rc=0
sh scripts/ci/test-integration.sh -run "^($(names "$tmp/integration"))\$" >"$tmp/integration.log" 2>&1 || rc=$?
report integration "$rc"
if [ "$bad" = 0 ]; then echo "s37-tests: PASS"; else echo "s37-tests: FAIL"; exit 1; fi
