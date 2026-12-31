#!/bin/sh
# S87 acceptance kit (TICK-1961) end to end: a fresh stack, then on it, without cleaning up in between,
# scripts/acceptance/s87.sh twice and S90's kit once (the API under these screens). Then the offline check
# (CI-10) on the console's normal build, which must contain the builder. All of them run even when one fails.
# The transcript goes to S87_OUT (default docs/acceptance/S87/fresh-stack-run.txt), the screenshots to
# S87_EVIDENCE. Exit 0 only when all pass.
# Run with `make acceptance-s87` from the repository root (the GitHub workflow acceptance-s87 does), after
# `make console-browsers CONSOLE_BROWSERS=chromium`. Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S87_OUT:-docs/acceptance/S87/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"
# Before the stack: without the browser the kit can only fail, half an hour later.
[ -d node_modules/@playwright/test ] || { echo "s87-kit: run make console-browsers CONSOLE_BROWSERS=chromium first" >&2; exit 2; }

sh scripts/acceptance/fresh-stack.sh

echo "S87 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
bad=0
run() { # <what> <command...>
	what=$1
	shift
	echo "==== $what" | tee -a "$out"
	st=0
	"$@" >"$out.part" 2>&1 || st=$?
	tee -a "$out" <"$out.part"
	rm -f "$out.part"
	[ "$st" -eq 0 ] || { bad=1; echo "$what: exit $st" | tee -a "$out"; }
}
offline() {
	npm run build -w @nava/console >/dev/null || return 1
	# React Flow draws the canvas and nothing else in the console does: without it the check below proves nothing.
	grep -rlq "react-flow__" console/dist/assets || { echo "the console's normal build has no workflow builder"; return 1; }
	npm run airgap -w @nava/console
}
run "S87, run 1 of 2 on the same stack" sh scripts/acceptance/s87.sh
run "S87, run 2 of 2 on the same stack" sh scripts/acceptance/s87.sh
run "S90" sh scripts/acceptance/s90.sh
run "Offline: the console's normal build, with the builder in it, loads nothing from another host" offline
if [ "$bad" -eq 0 ]; then echo "s87-kit: PASS (all four)" | tee -a "$out"; else echo "s87-kit: FAIL" | tee -a "$out"; exit 1; fi
