#!/bin/sh
# S80 acceptance kit (TICK-1647) end to end: a fresh stack, then scripts/acceptance/s80.sh twice on it,
# without cleaning up in between, then the Bruno folder S80 once. Each runs even when one before it
# failed. The transcripts go to S80_OUT (default docs/acceptance/S80/fresh-stack-run.txt) and
# S80_BRUNO_OUT (default docs/acceptance/S80/bruno-run.txt). Exit 0 only when all three pass.
# Run with `make acceptance-s80` from the repository root (the GitHub workflow acceptance-s80 does).
# Deletes the stack's volumes first; about 25 minutes with the image build.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S80_OUT:-docs/acceptance/S80/fresh-stack-run.txt}
bruno_out=${S80_BRUNO_OUT:-docs/acceptance/S80/bruno-run.txt}
mkdir -p "$(dirname "$out")" "$(dirname "$bruno_out")"

sh scripts/acceptance/fresh-stack.sh

echo "S80 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
bad=0
for run in 1 2; do
	echo "==== run $run of 2 on the same stack" | tee -a "$out"
	st=0
	sh scripts/acceptance/s80.sh >"$out.part" 2>&1 || st=$?
	tee -a "$out" <"$out.part"
	rm -f "$out.part"
	[ "$st" -eq 0 ] || { bad=1; echo "run $run: exit $st" | tee -a "$out"; }
done
if [ "$bad" -eq 0 ]; then echo "s80-kit: PASS (both runs)" | tee -a "$out"; else echo "s80-kit: FAIL" | tee -a "$out"; fi

echo "Bruno folder S80, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$bruno_out"
st=0
NO_COLOR=1 sh docs/acceptance/guide/tools/api-test.sh S80 >"$bruno_out.part" 2>&1 || st=$?
sed 's/\x1b\[[0-9;]*m//g' "$bruno_out.part" | tee -a "$bruno_out"
rm -f "$bruno_out.part"
if [ "$st" -eq 0 ]; then echo "s80-bruno: PASS" | tee -a "$bruno_out"; else echo "s80-bruno: FAIL (exit $st)" | tee -a "$bruno_out"; bad=1; fi
exit "$bad"
