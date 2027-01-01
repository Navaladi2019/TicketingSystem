#!/bin/sh
# S36 acceptance kit (TICK-1346) end to end: a fresh stack, then scripts/acceptance/s36.sh twice on it,
# without cleaning up in between. Both runs happen even when the first fails. The transcript goes to
# S36_OUT (default docs/acceptance/S36/fresh-stack-run.txt). Exit 0 only when both pass.
# Run with `make acceptance-s36` from the repository root (the GitHub workflow acceptance-s36 does).
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S36_OUT:-docs/acceptance/S36/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh

echo "S36 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
bad=0
for run in 1 2; do
	echo "==== run $run of 2 on the same stack" | tee -a "$out"
	st=0
	sh scripts/acceptance/s36.sh >"$out.part" 2>&1 || st=$?
	tee -a "$out" <"$out.part"
	rm -f "$out.part"
	[ "$st" -eq 0 ] || { bad=1; echo "run $run: exit $st" | tee -a "$out"; }
done
if [ "$bad" -eq 0 ]; then echo "s36-kit: PASS (both runs)" | tee -a "$out"; else echo "s36-kit: FAIL" | tee -a "$out"; exit 1; fi
