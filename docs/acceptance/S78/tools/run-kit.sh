#!/bin/sh
# S78 acceptance kit (TICK-1581) end to end: a fresh stack, then scripts/acceptance/s78.sh twice on it,
# without cleaning up in between. Both runs happen even when the first fails. The transcript goes to
# S78_OUT (default docs/acceptance/S78/fresh-stack-run.txt). Exit 0 only when both pass.
# Run with `make acceptance-s78` from the repository root (the GitHub workflow acceptance-s78 does).
# Deletes the stack's volumes first; about 25 minutes with the image build.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S78_OUT:-docs/acceptance/S78/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh

echo "S78 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
bad=0
for run in 1 2; do
	echo "==== run $run of 2 on the same stack" | tee -a "$out"
	st=0
	sh scripts/acceptance/s78.sh >"$out.part" 2>&1 || st=$?
	tee -a "$out" <"$out.part"
	rm -f "$out.part"
	[ "$st" -eq 0 ] || { bad=1; echo "run $run: exit $st" | tee -a "$out"; }
done
if [ "$bad" -eq 0 ]; then echo "s78-kit: PASS (both runs)" | tee -a "$out"; else echo "s78-kit: FAIL" | tee -a "$out"; exit 1; fi
