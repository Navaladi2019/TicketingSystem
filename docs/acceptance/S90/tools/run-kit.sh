#!/bin/sh
# S90 acceptance kit (TICK-1885) end to end: a fresh stack, then on it, without cleaning up in between,
# scripts/acceptance/s90.sh twice, the API suite's folder S90, and the kits of the stories S90 must not
# break: S11b's requests, S36 and S78 (the last one: it leaves nava-worker sweeping every minute).
# All of them run even when one fails. The transcript goes to S90_OUT (default
# docs/acceptance/S90/fresh-stack-run.txt). Exit 0 only when all pass.
# Run with `make acceptance-s90` from the repository root (the GitHub workflow acceptance-s90 does).
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S90_OUT:-docs/acceptance/S90/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh

echo "S90 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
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
run "S90, run 1 of 2 on the same stack" sh scripts/acceptance/s90.sh
run "S90, run 2 of 2 on the same stack" sh scripts/acceptance/s90.sh
run "API suite, folder S90" sh docs/acceptance/guide/tools/api-test.sh S90
run "S11b" sh docs/acceptance/guide/tools/api-test.sh S11b
run "S36" sh scripts/acceptance/s36.sh
run "S78" sh scripts/acceptance/s78.sh
if [ "$bad" -eq 0 ]; then echo "s90-kit: PASS (all six)" | tee -a "$out"; else echo "s90-kit: FAIL" | tee -a "$out"; exit 1; fi
