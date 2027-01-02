#!/bin/sh
# S38 acceptance kit (TICK-1355) end to end: a fresh stack with the kit's nava-worker, then
# scripts/acceptance/s38.sh on it. The transcript goes to S38_OUT (default
# docs/acceptance/S38/fresh-stack-run.txt). Exit 0 only when every check passes.
# Run with `make acceptance-s38` from the repository root (the GitHub workflow acceptance-s38 does).
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
COMPOSE_PATH_SEPARATOR=:
COMPOSE_FILE=compose.yaml:docs/acceptance/S38/compose.kit.yaml
export NAVA_IMAGE_TAG COMPOSE_PATH_SEPARATOR COMPOSE_FILE
out=${S38_OUT:-docs/acceptance/S38/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh

echo "S38 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
st=0
sh scripts/acceptance/s38.sh >"$out.part" 2>&1 || st=$?
tee -a "$out" <"$out.part"
rm -f "$out.part"
if [ "$st" -eq 0 ]; then echo "s38-kit: PASS" | tee -a "$out"; else echo "s38-kit: FAIL (exit $st)" | tee -a "$out"; exit 1; fi
