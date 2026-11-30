#!/bin/sh
# TICK-1213 (ADR-006-A3 §3 SP-4, condition §9.1): the slot order key
# px_list_at (P-1), the plain partial index (P-2), the shape rule (P-3) and
# RFC-025 §7 lines 1a and 3, on the TICK-1205 harness: run.sh with
# NAVA_PERF_PHASES=sp4. See the header of
# internal/server/records_fieldindex_sp4_perf_integration_test.go.
#
# Host gate (no waiver): no nava, nava-*, nava-it-* or bench containers, a
# CTO-granted bench window, the queue held; the report prints the transport
# floor, the no-filter controls and the other containers before and after.
# About 2 hours at the defaults.
#   sh scratch/field-index-measured/sp4.sh
# Env: NAVA_PERF_LIST_SECONDS (20), NAVA_PERF_SLOT_WRITE_SECONDS (30),
# NAVA_PERF_SLOT_LIVE_SECONDS (60), NAVA_PERF_SP4_REPS (3),
# NAVA_PERF_SP4_DELETES (800), NAVA_PERF_SP4_AV_WAIT (300),
# NAVA_PERF_SLOT_COPIES (4); NAVA_PERF_SP4_QUICK=1 for an unscored smoke;
# NAVA_PERF_OUT (bin/sp4-raw.md).
set -eu
cd "$(dirname "$0")/../.."
busy=$(docker ps --format '{{.Names}}' | grep -E '^(nava($|-)|bench)' || true)
if [ -n "$busy" ] && [ "${SPIKES_SMOKE:-0}" != 1 ]; then
    echo "host is not idle: $busy (set SPIKES_SMOKE=1 for an unscored smoke run)" >&2
    exit 1
fi
NAVA_PERF_PHASES=sp4
NAVA_PERF_OUT=${NAVA_PERF_OUT:-$(pwd)/bin/sp4-raw.md}
export NAVA_PERF_PHASES NAVA_PERF_OUT
exec sh scratch/field-index-measured/run.sh
