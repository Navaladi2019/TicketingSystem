#!/bin/sh
# S77 acceptance kit (TICK-1566) end to end: a fresh stack, then all five steps.
#   steps 1-4  scripts/acceptance/s77.sh (restarts nava-worker with NAVA_DATE_SWEEP_INTERVAL=1m,
#              starts Prometheus)
#   step 5     the S11b regression: deploy/compose/test/cases/s11b_workflows.sh, the same case the
#              ci stack job runs (tools/seed.sh, the Bruno folder S11b, the database checks)
# Both run even when the first fails, so one run reports every criterion. The transcript goes to
# S77_OUT (default docs/acceptance/S77/fresh-stack-run.txt). Exit 0 only when both pass.
# Run with `make acceptance-s77` from the repository root (the GitHub workflow acceptance-s77 does).
# Deletes the stack's volumes first; about 20 minutes with the image build.
set -eu
# The Makefile exports NAVA_IMAGE_TAG=dev, which fresh-stack.sh refuses: use this checkout's tag then.
case ${NAVA_IMAGE_TAG:-dev} in dev) NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh) ;; esac
export NAVA_IMAGE_TAG
out=${S77_OUT:-docs/acceptance/S77/fresh-stack-run.txt}
mkdir -p "$(dirname "$out")"
: >"$out"

sh scripts/acceptance/fresh-stack.sh

kit=0
echo "== S77 steps 1-4: scripts/acceptance/s77.sh" | tee -a "$out"
sh scripts/acceptance/s77.sh >"$out.part" 2>&1 || kit=$?
cat "$out.part"; cat "$out.part" >>"$out"; rm -f "$out.part"

s11b=0
echo "== S77 step 5: the S11b kit (deploy/compose/test/cases/s11b_workflows.sh)" | tee -a "$out"
sh deploy/compose/test/cases/s11b_workflows.sh >"$out.part" 2>&1 || s11b=$?
cat "$out.part"; cat "$out.part" >>"$out"; rm -f "$out.part"

if [ "$s11b" -eq 0 ]; then echo "PASS step 5: the S11b kit passes" | tee -a "$out"; else echo "FAIL step 5: the S11b kit failed (exit $s11b)" | tee -a "$out"; fi
if [ "$kit" -eq 0 ] && [ "$s11b" -eq 0 ]; then
    echo "s77-kit: PASS (steps 1-5)" | tee -a "$out"
    exit 0
fi
echo "s77-kit: FAIL (s77.sh exit $kit, S11b exit $s11b)" | tee -a "$out"
exit 1
