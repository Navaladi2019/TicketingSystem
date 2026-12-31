#!/bin/sh
# S89 acceptance kit (TICK-1959) end to end: a fresh stack, then on it, without cleaning up in between,
# the API suite's folder S89 (22 requests), scripts/acceptance/s89.sh twice, and the kits of the stories
# S89 must not break: S36 and S90. All of them run even when one fails. The transcript goes to S89_OUT
# (default docs/acceptance/S89/fresh-stack-run.txt). Exit 0 only when all pass.
# The screenshots go to S89_EVIDENCE (default docs/acceptance/S89/evidence).
# Run with `make acceptance-s89` from the repository root (the GitHub workflow acceptance-s89 does), after
# `make console-browsers CONSOLE_BROWSERS=chromium`.
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
# From the start, so that the checks for dead runs book each other a minute ahead, not an hour.
NAVA_RUN_CHECK_INTERVAL=1m
export NAVA_IMAGE_TAG NAVA_RUN_CHECK_INTERVAL
out=${S89_OUT:-docs/acceptance/S89/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"
# Before the stack: without the browser the kit can only fail, half an hour later.
[ -d node_modules/@playwright/test ] || { echo "s89-kit: run make console-browsers CONSOLE_BROWSERS=chromium first" >&2; exit 2; }

sh scripts/acceptance/fresh-stack.sh
sh docs/acceptance/guide/tools/seed.sh >/dev/null

echo "S89 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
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
run "API suite, folder S89" sh docs/acceptance/guide/tools/api-test.sh S89
run "S89, run 1 of 2 on the same stack" sh scripts/acceptance/s89.sh
run "S89, run 2 of 2 on the same stack" sh scripts/acceptance/s89.sh
run "S36" sh scripts/acceptance/s36.sh
run "S90" sh scripts/acceptance/s90.sh
if [ "$bad" -eq 0 ]; then echo "s89-kit: PASS (all five)" | tee -a "$out"; else echo "s89-kit: FAIL" | tee -a "$out"; exit 1; fi
