#!/bin/sh
# S69 acceptance kit (TICK-1504), criterion 1: runs by name the unit halves of
# the outside-user tests, which the ci workflow's unit job reports per package
# only. No stack and no Docker. The database halves are named in the ci run's
# integration log and isolation report (docs/acceptance/S69/README.md).
# Exit 0 only when every test named here ran and passed.
set -eu
cd "$(dirname "$0")/../.."
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
check() { # <what> <package> <tests, space separated>
	what=$1 pkg=$2; shift 2
	for t in "$@"; do echo "$what $pkg $t"; done >>"$tmp/want"
}
check CI-X2 ./internal/authz TestUnknownKindPlansNothing
check CI-X2 ./internal/identity/keycloak TestResolveRefusals TestResolveCarriesTheKind
check CI-X3 ./internal/authz TestFloorHoldsForEveryPolicy TestFloorMutantsAreCaught TestFloorRendersOneBranch TestFloorOnEveryOp TestUnderBindingIsPerKind TestStaffSQLGolden
check CI-X3 ./internal/tenancy/isolation TestI5FloorAllowsMatchesTheReference TestI5FloorListIsOneTerm TestI5ReferenceKnowsTheFloor
check CI-X4 ./internal/authz TestExternalFieldsNeedTheListAndTheMasks TestExternalUnboundSeesNothingAndStaffIsUnchanged TestExternalShapeQueryAndWriteFollowTheLists TestExternalSystemColumnsAreReadable TestExternalReadMasksHideEveryUnlistedProperty TestExternalReadMasksFailClosed TestExternalHiddenTypeIsNotVisible
check CI-X4 ./internal/server TestExternalMarkedOperationsAreExactlyE16 TestExternalCallerIsRefusedEveryUnmarkedOperation TestExternalGateRefusesEveryOtherKind
check CI-X13 ./internal/externalaccess TestUniqueAndWritableIsRefused TestUniqueReadableOnlyOrNotExposedIsAllowed TestAppliesWhileAccessIsOff TestListedTypeNeedsARequesterColumn
check CI-X15 ./internal/identity/keycloak TestVerifyMatrix
check CI-X15 ./internal/platform/clientgate TestPortalClientIDPairings TestOnlyPortalsessionAssignsThePortalClientID
check CI-X15 ./internal/platform/config TestFirstPartyClientsRefusesThePortalClientID
check CI-X15 ./internal/server TestValidateRegistrationRefusesThePortalClientID
check CI-X15 ./cmd/nava-core TestRunRefusesThePortalClientIDAsFirstParty

# One go test for all of them, so packages build and run side by side.
rc=0
# shellcheck disable=SC2046 # package paths have no spaces
go test -count=1 -v -run "^($(cut -d' ' -f3 "$tmp/want" | sort -u | paste -sd'|' -))\$" $(cut -d' ' -f2 "$tmp/want" | sort -u) >"$tmp/log" 2>&1 || rc=$?
while read -r what pkg t; do
	if grep -q "^--- PASS: $t " "$tmp/log"; then echo "PASS $what $t ($pkg)"; else echo "FAIL $what $t ($pkg)"; bad=1; fi
done <"$tmp/want"
grep -E "^(ok|FAIL|panic)" "$tmp/log" || true
[ "$rc" = 0 ] || { bad=1; grep -vE "WARN authz" "$tmp/log" | tail -60; }
if [ "$bad" = 0 ]; then echo "s69-tests: PASS"; else echo "s69-tests: FAIL"; exit 1; fi
