#!/bin/sh
# TICK-1236 (ADR-006-E4 E4-8, Performance pending): the two unscored E4-5
# equality cells on the shipped slot indexes, and TICK-1248's post-ready
# window, on the TICK-992 harness: run.sh with NAVA_PERF_PHASES=e48. See the
# header of internal/server/records_fieldindex_e48_perf_integration_test.go.
# Run only inside an owner-granted CPU slot, on an idle host (no nava-* or
# bench containers). About 40 minutes at the default 20 s per cell.
#   sh scratch/field-index-measured/e48.sh
# Env: NAVA_PERF_LIST_SECONDS (20); NAVA_PERF_OUT (bin/field-index-e48-raw.md).
set -eu
cd "$(dirname "$0")/../.."
busy=$(docker ps --format '{{.Names}}' | grep -E '^(nava($|-)|bench)' || true)
if [ -n "$busy" ]; then
    echo "host is not idle: $busy" >&2
    exit 1
fi
NAVA_PERF_PHASES=e48
NAVA_PERF_OUT=${NAVA_PERF_OUT:-$(pwd)/bin/field-index-e48-raw.md}
export NAVA_PERF_PHASES NAVA_PERF_OUT
exec sh scratch/field-index-measured/run.sh
