#!/bin/sh
# S39 acceptance kit (TICK-1358) end to end: a fresh stack, then on it, without cleaning up in between, the API
# suite's folder S39, scripts/acceptance/s39.sh twice, and S80's kit, whose list of decisions S39 filters.
# All of them run even when one fails. The transcript goes to S39_OUT (default
# docs/acceptance/S39/fresh-stack-run.txt). Exit 0 only when all pass.
# Run with `make acceptance-s39` from the repository root (the GitHub workflow acceptance-s39 does).
# Deletes the stack's volumes first.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S39_OUT:-docs/acceptance/S39/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"

sh scripts/acceptance/fresh-stack.sh
sh docs/acceptance/guide/tools/seed.sh >/dev/null

echo "S39 kit, images $NAVA_IMAGE_TAG, $(date -u +%FT%TZ)" | tee "$out"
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
run "API suite, folder S39" sh docs/acceptance/guide/tools/api-test.sh S39
run "S39, run 1 of 2 on the same stack" sh scripts/acceptance/s39.sh
run "S39, run 2 of 2 on the same stack" sh scripts/acceptance/s39.sh
run "S80" sh scripts/acceptance/s80.sh
if [ "$bad" -eq 0 ]; then echo "s39-kit: PASS (all four)" | tee -a "$out"; else echo "s39-kit: FAIL" | tee -a "$out"; exit 1; fi
