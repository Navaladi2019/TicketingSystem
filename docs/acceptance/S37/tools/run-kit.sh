#!/bin/sh
# S37 acceptance kit (TICK-1351) end to end: a fresh stack, then scripts/acceptance/s37.sh on it, once: a
# second run needs a new stack (TICK-1671). The transcript goes to S37_OUT (default
# docs/acceptance/S37/fresh-stack-run.txt). Exit 0 only when every check passes.
# Run with `make acceptance-s37` from the repository root (the GitHub workflow acceptance-s37 does).
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S37_OUT:-docs/acceptance/S37/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh

echo "S37 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
st=0
sh scripts/acceptance/s37.sh >"$out.part" 2>&1 || st=$?
tee -a "$out" <"$out.part"
rm -f "$out.part"
if [ "$st" -eq 0 ]; then echo "s37-kit: PASS" | tee -a "$out"; else echo "s37-kit: FAIL (exit $st)" | tee -a "$out"; exit 1; fi
