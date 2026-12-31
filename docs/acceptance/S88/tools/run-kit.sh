#!/bin/sh
# S88 acceptance kit (TICK-1971) end to end: a fresh stack, then on it, without cleaning up in between,
# scripts/acceptance/s88.sh twice, and the kits of the stories S88 must not break: S36, S87, S89 and S90.
# All of them run even when one fails. The transcript goes to S88_OUT (default
# docs/acceptance/S88/fresh-stack-run.txt), the screenshots to S88_EVIDENCE (default
# docs/acceptance/S88/evidence). Exit 0 only when all pass.
# Run with `make acceptance-s88` from the repository root (the GitHub workflow acceptance-s88 does), after
# `make console-browsers CONSOLE_BROWSERS=chromium`.
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
# S89's kit needs a check for dead runs every minute, booked so from the start.
NAVA_RUN_CHECK_INTERVAL=1m
export NAVA_IMAGE_TAG NAVA_RUN_CHECK_INTERVAL
out=${S88_OUT:-docs/acceptance/S88/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"
# Before the stack: without the browser the kit can only fail, half an hour later.
[ -d node_modules/@playwright/test ] || { echo "s88-kit: run make console-browsers CONSOLE_BROWSERS=chromium first" >&2; exit 2; }

sh scripts/acceptance/fresh-stack.sh
sh docs/acceptance/guide/tools/seed.sh >/dev/null

echo "S88 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
bad=0
run() { # <what> <command...>
	what=$1
	shift
	echo "==== $what" | tee -a "$out"
	st=0
	NO_COLOR=1 "$@" >"$out.part" 2>&1 || st=$?
	sed 's/\x1b\[[0-9;]*m//g' "$out.part" | tee -a "$out"
	rm -f "$out.part"
	[ "$st" -eq 0 ] || { bad=1; echo "$what: exit $st" | tee -a "$out"; }
}
run "S88, run 1 of 2 on the same stack" sh scripts/acceptance/s88.sh
run "S88, run 2 of 2 on the same stack" sh scripts/acceptance/s88.sh
run "S36" sh scripts/acceptance/s36.sh
run "S87" sh scripts/acceptance/s87.sh
run "S89" sh scripts/acceptance/s89.sh
run "S90" sh scripts/acceptance/s90.sh
if [ "$bad" -eq 0 ]; then echo "s88-kit: PASS (all six)" | tee -a "$out"; else echo "s88-kit: FAIL" | tee -a "$out"; exit 1; fi
