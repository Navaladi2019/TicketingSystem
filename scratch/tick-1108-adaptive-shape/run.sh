#!/bin/sh
# TICK-1108 (R-006, ADR-006-A1-6): does the adaptive shape bound the list page
# and the capped count with a row ACL? Starts a throwaway PostgreSQL with
# P3-01's memory settings (as bench/acl-perf/run.sh does) and runs
# TestAdaptiveShapeSpike (internal/server, tags integration perf) on P7-07's
# 800k seed. Report: bin/tick-1108-adaptive-shape.md, -explain.md, .host and
# .contention. Needs Docker and Go. Not part of CI. CPU-heavy: run only in a
# CPU slot the owner allots. About 60-75 minutes at the defaults
# (seed about 20 min; 22 cells x 2 states x (6 shapes x 6 runs + 2 x 20 s)).
#   sh scratch/tick-1108-adaptive-shape/run.sh
# Env: see the test's header (NAVA_SPIKE_STATES, NAVA_SPIKE_CELLS,
# NAVA_SPIKE_T, NAVA_SPIKE_REPS, NAVA_PERF_CLIENTS, NAVA_PERF_LIST_SECONDS,
# NAVA_PERF_OUT); BENCH_KEEP=1 keeps the container.
set -eu
cd "$(dirname "$0")/../.."
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$pgtag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
pg=nava-t1108-pg-$$
NAVA_PERF_OUT=${NAVA_PERF_OUT:-$(pwd)/bin/tick-1108-adaptive-shape.md}
if command -v cygpath >/dev/null 2>&1; then NAVA_PERF_OUT=$(cygpath -m "$NAVA_PERF_OUT"); fi
export NAVA_PERF_OUT
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV

sampler=""
cleanup() {
    [ -n "$sampler" ] && kill "$sampler" 2>/dev/null || true
    if [ "${BENCH_KEEP:-0}" = 1 ]; then echo "kept: $pg"; return; fi
    docker rm -f "$pg" >/dev/null 2>&1 || true
}
trap cleanup EXIT

# P3-01's server: defaults except memory, warm cache, fsync on.
# BENCH_PGDATA (a host directory) holds the data directory off the Docker
# root, and PG_MAX_WAL_SIZE (8GB) caps the WAL: both for a small-disk host
# such as a 20 GiB InstaBox. Neither changes a read plan.
vol=""
if [ -n "${BENCH_PGDATA:-}" ]; then mkdir -p "$BENCH_PGDATA"; vol="-v $BENCH_PGDATA:/var/lib/postgresql/data"; fi
# shellcheck disable=SC2086
docker run -d --name "$pg" --shm-size=3g -p 127.0.0.1::5432 $vol \
    -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench "postgres:$pgtag" \
    -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size="${PG_MAX_WAL_SIZE:-8GB}" \
    -c track_io_timing=on >/dev/null
until docker exec "$pg" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
port=$(docker port "$pg" 5432/tcp | head -n 1 | sed 's/.*://')
NAVA_TEST_PG_URL="postgres://pgadmin:bench@127.0.0.1:$port/postgres"
export NAVA_TEST_PG_URL
NAVA_PERF_PG_CONTAINER=$pg
export NAVA_PERF_PG_CONTAINER
mkdir -p "$(dirname "$NAVA_PERF_OUT")"
{
    echo "### $(date -u +%Y-%m-%dT%H:%M:%SZ) postgres:$pgtag, commit ${BENCH_COMMIT:-$(git rev-parse --short HEAD 2>/dev/null)}"
    echo "### cpu: $(lscpu 2>/dev/null | sed -n 's/^Model name: *//p' | head -n 1); max_wal_size ${PG_MAX_WAL_SIZE:-8GB}; data ${BENCH_PGDATA:-container}"
    echo "### host: $(uname -s); docker $(docker version --format '{{.Server.Version}}')"
    docker info --format '### docker VM: {{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}'
    echo "### other containers at start: $(docker ps --format '{{.Names}}' | grep -v "^$pg\$" | tr '\n' ' ')"
} | tee "$NAVA_PERF_OUT.host"
# Every 10 s, the other containers on the Docker VM and their CPU: a phase
# that ran beside a busy one is contended.
(
    while :; do
        echo "$(date -u +%H:%M:%S) $(docker stats --no-stream --format '{{.Name}}={{.CPUPerc}}' | grep -v "^$pg=" | tr '\n' ' ')"
        sleep 10
    done
) > "$NAVA_PERF_OUT.contention" 2>/dev/null &
sampler=$!
go test -tags 'integration perf' -count=1 -timeout 150m -v -run '^TestAdaptiveShapeSpike$' ./internal/server
