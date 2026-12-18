#!/bin/sh
# P22-00 (TICK-1604, ADR-022 D2, ADR-021 D7): create-ticket p95 with the
# tenant fence (arm B) against without it (arm A), through the real create
# handler, 1,000 tenants x 1,000 records, 32 clients, 5 alternating runs of
# 60 s per arm after a 30 s warm-up per arm. Pass: p95 at most 5% slower.
# Starts a throwaway PostgreSQL with P3-01's memory settings (as
# bench/acl-perf/run.sh) and runs TestFenceOverheadCreate (internal/server,
# tags integration perf). Needs Docker and Go. Not part of CI.
#   sh bench/fence/run.sh                          # scored: about 8 cores, 40 min
#   NAVA_FENCE_TENANTS=3 NAVA_FENCE_RECORDS=10 NAVA_FENCE_SECONDS=0 sh bench/fence/run.sh
#                                                  # functional proof + plan, no timing
#   NAVA_FENCE_RUNS=1 NAVA_FENCE_SECONDS=10 NAVA_FENCE_WARMUP=5 sh bench/fence/run.sh
#                                                  # smoke run (inside the CPU slot)
# Env: NAVA_FENCE_TENANTS (1000), NAVA_FENCE_RECORDS (1000), NAVA_FENCE_CLIENTS
# (32), NAVA_FENCE_RUNS (5), NAVA_FENCE_SECONDS (60), NAVA_FENCE_WARMUP (30),
# NAVA_FENCE_OUT (bin/fence-raw.md), BENCH_KEEP=1 keeps the container.
set -eu
cd "$(dirname "$0")/../.."
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$pgtag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
pg=nava-fence-pg-$$
NAVA_FENCE_OUT=${NAVA_FENCE_OUT:-$(pwd)/bin/fence-raw.md}
if command -v cygpath >/dev/null 2>&1; then NAVA_FENCE_OUT=$(cygpath -m "$NAVA_FENCE_OUT"); fi
export NAVA_FENCE_OUT
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
cleanup() {
    if [ "${BENCH_KEEP:-0}" = 1 ]; then echo "kept: $pg"; return; fi
    docker rm -f "$pg" >/dev/null 2>&1 || true
}
trap cleanup EXIT
docker run -d --name "$pg" --shm-size=3g -p 127.0.0.1::5432 \
    -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench "postgres:$pgtag" \
    -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB \
    -c max_connections=200 -c track_io_timing=on >/dev/null
until docker exec "$pg" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
port=$(docker port "$pg" 5432/tcp | head -n 1 | sed 's/.*://')
NAVA_TEST_PG_URL="postgres://pgadmin:bench@127.0.0.1:$port/postgres"
export NAVA_TEST_PG_URL
mkdir -p "$(dirname "$NAVA_FENCE_OUT")"
{
    echo "### $(date -u +%Y-%m-%dT%H:%M:%SZ) postgres:$pgtag"
    echo "### host: $(uname -s); docker $(docker version --format '{{.Server.Version}}')"
    docker info --format '### docker VM: {{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}'
    echo "### other containers at start: $(docker ps --format '{{.Names}}' | grep -v "^$pg\$" | tr '\n' ' ')"
} | tee "$NAVA_FENCE_OUT.host"
go test -tags 'integration perf' -count=1 -timeout 120m -v -run '^TestFenceOverheadCreate$' ./internal/server
