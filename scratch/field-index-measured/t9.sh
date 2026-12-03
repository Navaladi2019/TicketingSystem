#!/bin/sh
# TICK-1214 (ADR-006-A3 §8 T9, design spike): the A3-7 band reruns (bands
# (i), (i′), (i″)) and TICK-1039's 11 pk fixtures on A3-1's partial slot
# index (U1, U2, U5), on the TICK-992 harness: run.sh with
# NAVA_PERF_PHASES=t9. See the header of
# internal/server/records_fieldindex_t9_perf_integration_test.go.
#
# Host gate (no waiver): no nava, nava-*, nava-it-* or bench containers; the
# report prints the transport floor and the other containers before and
# after. Run only inside a CTO-granted window. About 60 minutes at the
# default 20 s per cell (seed included).
#   sh scratch/field-index-measured/t9.sh
# Env: NAVA_PERF_LIST_SECONDS (20), NAVA_PERF_T9_PLAN_SECONDS (2);
# NAVA_PERF_OUT (bin/field-index-t9-raw.md).
set -eu
cd "$(dirname "$0")/../.."
busy=$(docker ps --format '{{.Names}}' | grep -E '^(nava($|-)|bench)' || true)
if [ -n "$busy" ] && [ "${SPIKES_SMOKE:-0}" != 1 ]; then
    echo "host is not idle: $busy (set SPIKES_SMOKE=1 for an unscored smoke run)" >&2
    exit 1
fi
NAVA_PERF_PHASES=t9
NAVA_PERF_OUT=${NAVA_PERF_OUT:-$(pwd)/bin/field-index-t9-raw.md}
export NAVA_PERF_PHASES NAVA_PERF_OUT
exec sh scratch/field-index-measured/run.sh
