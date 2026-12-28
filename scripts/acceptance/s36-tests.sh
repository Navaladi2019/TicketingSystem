#!/bin/sh
# S36 acceptance kit (TICK-1346): runs by name the tests that prove the story's
# CI checks, which the ci workflow reports per package only.
#   ADR-012 CI-17                signals numbered per run and delivered in order
#   ADR-021 CI-16                a number is never repeated
#   ADR-024 CI-5                 a failed run closes with its step and code
#   ADR-024 CI-6                 every recorded history replays
#   ADR-024 CI-11                a late attempt can't move a saved position back
#   ADR-024 CI-13, write half    a closed run writes nothing
#   ADR-021 CI-13, purge half    purge keeps a signal until its run has taken it
#   Position                     what a run saves about where it is (TICK-1589)
#
#   sh scripts/acceptance/s36-tests.sh          every test (Docker, two throwaway PostgreSQL in turn)
#   sh scripts/acceptance/s36-tests.sh unit     only those that need no Docker
#
# Exit 0 only when every test named here ran and passed: a renamed or deleted
# test fails, where `go test -run` alone would pass with nothing to run.
set -eu
cd "$(dirname "$0")/../.."
part=${1:-all}
case $part in all | unit) ;; *) echo "usage: s36-tests.sh [unit]" >&2; exit 2 ;; esac
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
bad=0
: >"$tmp/unit"
: >"$tmp/integration"
check() { # <unit|integration> <what> <package> <tests, space separated>
	kind=$1 what=$2 pkg=$3
	shift 3
	for t in "$@"; do echo "$what $pkg $t"; done >>"$tmp/$kind"
}
check unit ADR-024/CI-5 ./internal/workerguard TestCloseCodesAreFixed TestFailureCode TestCloseInputPassesTheGuardOnlyAsUUIDs
check unit ADR-024/CI-5 ./internal/workflow/interp TestRefusedApplyStepClosesTheRun TestFailedNextStepClosesTheRun TestBadInputClosesTheRun TestBadDirectiveClosesTheRunAtItsStep TestTimedOutStepClosesTheRunAsTimeout TestRunThatFailsWhileSuspendedStillCloses TestRunFailsWithItsOwnErrorWhenTheCloseFailsToo TestFailedCloseAtTheEndIsNotAFailedRun TestCancelledHoldCloses TestContinueAsNewDoesNotClose
check unit ADR-024/CI-6 ./internal/workflow/interp TestReplayRecordedHistories TestReplayAcceptanceHistories TestReplayCatchesNonDeterminism TestFailedHistoriesNeedTheirGetVersion
check unit Position ./internal/workflow/interp TestExitIDs TestNextStepIsToldWhatTheRunLeftAndTook TestACarriedDeliveryCountsWhenItIsTaken TestNextStepSavesThePosition
check integration ADR-024/CI-11 ./internal/workerguard TestCI11_FenceCases TestPosition_ClosedRun
check integration ADR-024/CI-11 ./internal/records/pipeline TestCI11_LateAttemptCannotMoveThePositionBack TestCI11_ARunWhoseSavesAreRefusedFailsWithItsOwnCode
check integration ADR-021/CI-13 ./internal/db/dbtest TestCI13_PurgeKeepsASignalUntilItIsTaken TestTICK1589PurgeNeverLeavesASignalWithoutItsRun TestTICK1589PurgeSeesRunsButDeletesOnlyClosedOnes
check integration Position ./internal/records/pipeline TestPosition_AfterEachStep TestPosition_CountsEverySignalTaken TestCI12_ContinueAsNewKeepsThePosition
check integration Position ./internal/workerguard TestPosition_WaitEnd TestPosition_SignalTaken TestPosition_ClearedAfterARollback TestPosition_DefinitionOfARunFromBefore TestPosition_IsTenantScoped
check integration Position ./internal/db/dbtest TestTICK1589PositionUpDownUp TestTICK1589StopBetweenTheMigrationsFailsTheCheck
check integration ADR-012/CI-17 ./internal/outbox TestCI17_StartIsZeroAndSignalsFollowTheCounter TestCI17_RefOnlyProducerLeavesTheRecordAlone TestCI17_ConcurrentProducersNeverShareANumber TestCI17_LockOrderDoesNotDeadlock TestCI17_RunClosedWhileWaitingIsNotSignalled TestCI17_SignalNumbersAreTheTenantsOwn
check integration ADR-012/CI-17 ./internal/relay TestCI17_SaveAndDirectSignalsAreFIFO TestCI17_SignalRightAfterStartIsNotDead TestCI17_SeededRunKeepsItsPendingSignalFirst TestCI17_OldServiceBetweenTwoNewSaves
check integration ADR-012/CI-17 ./internal/db/dbtest TestTICK1345SeedUpDownUp TestTICK1345SignalSeqGrants
check integration ADR-021/CI-16 ./internal/outbox TestCI16_TwoSignalsFromOneSaveGetDifferentNumbers
check integration ADR-021/CI-16 ./internal/db/dbtest TestTICK1345RepeatedNumberIsRefused TestTICK1345IndexStopsOnRepeatsAndReplacesInvalid
check integration ADR-024/CI-5 ./internal/workerguard TestCloseWritesTheOutcome TestFirstCloseWins TestCloseReachesOnlyItsOwnTenantsRow TestSuspendedTenantsRunCloses TestCloseIsRetriedAfterADatabaseError
check integration ADR-024/CI-5 ./internal/db/dbtest TestTICK1676OutcomeUpDownUp TestTICK1676OutcomeChecks
check integration ADR-024/CI-13 ./internal/records/pipeline TestApplyStepWritesNothingOnceItsRunIsClosed TestCloseWaitsForAWriteThatCameFirst TestSavedStepRepeatsAfterItsRunClosed TestApplyStepDoesNotTakeAnotherTenantsRunForItsOwn

names() { cut -d' ' -f3 "$1" | sort -u | paste -sd'|' -; }
report() { # <kind> <go test's exit status>
	while read -r what pkg t; do
		if grep -q "^--- PASS: $t " "$tmp/$1.log"; then echo "PASS $what $t ($pkg)"; else echo "FAIL $what $t ($pkg)"; bad=1; fi
	done <"$tmp/$1"
	[ "$2" = 0 ] || { bad=1; echo "== $1 tests: exit $2"; tail -n 80 "$tmp/$1.log"; }
}

rc=0
# shellcheck disable=SC2046 # package paths have no spaces
go test -count=1 -v -run "^($(names "$tmp/unit"))\$" $(cut -d' ' -f2 "$tmp/unit" | sort -u) >"$tmp/unit.log" 2>&1 || rc=$?
report unit "$rc"
if [ "$part" = all ]; then
	# internal/db/dbtest leaves databases behind that hold the platform's roles, so the other
	# packages can't recreate those on its cluster. The ci workflow keeps it apart too.
	grep ' ./internal/db/dbtest ' "$tmp/integration" >"$tmp/dbtest"
	grep -v ' ./internal/db/dbtest ' "$tmp/integration" >"$tmp/shared"
	for group in dbtest shared; do
		rc=0
		sh scripts/ci/test-integration.sh -run "^($(names "$tmp/$group"))\$" >"$tmp/$group.log" 2>&1 || rc=$?
		report "$group" "$rc"
	done
fi
if [ "$bad" = 0 ]; then echo "s36-tests: PASS ($part)"; else echo "s36-tests: FAIL ($part)"; exit 1; fi
