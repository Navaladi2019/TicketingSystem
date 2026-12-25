#!/bin/sh
# SP-3 (TICK-1654, RFC-050 section 9): which board index do we take, and do the
# walk log and the counts stay within the limits at 800,000 records? A
# throwaway postgres (docs/pins.md) with the repo's own migrations, then the
# RFC's columns, log and indexes. Needs Docker and Go. Not in CI.
#
#   sh bench/tick1563-sp3/run.sh [step...]
#
# Steps (default: setup seed check explain purge restoretime):
#   setup    container, roles, migrations
#   seed     SP3_N records and runs in three databases that every repeat starts
#            from: sp3_today (today's schema), sp3_free and sp3_step (the RFC's,
#            open-run index without and with step_id)
#   check    the fence, case by case; tenant isolation
#   explain  EXPLAIN (ANALYZE, BUFFERS, WAL) of every statement, HOT updates
#            and WAL per walk, runs read and visible in the capped count
#   cells    the 15 scored cells and 3 reported ones (CPU slot only); the table
#            comes from table.sh
#   purge    one day's purge with its cascade, both index variants
#   restoretime  a restore with 2 GB of filler, to size the 800,000 run
# Without a CPU slot: SP3_N=20000 SP3_CPUS=2 sh bench/tick1563-sp3/run.sh
#
# Env: SP3_N (800000), SP3_CPUS (8), SP3_MEM (8g), SP3_CLIENTS (8), SP3_WARMUP
# (10 s), SP3_SECONDS (20 s a cell), SP3_REPEATS (3), SP3_ID (container suffix;
# with BENCH_KEEP=1 a later call reuses the seeded container), SP3_OUT. For a
# small disk: SP3_DATA and SP3_WAL (empty host directories for the databases and
# the write-ahead log), SP3_MAX_WAL (8GB).
set -eu
cd "$(dirname "$0")/../.."
dir=bench/tick1563-sp3
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$pgtag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
id=${SP3_ID:-$$}
pg=nava-sp3-pg-$id
n=${SP3_N:-800000}
clients=${SP3_CLIENTS:-8}
warm=${SP3_WARMUP:-10}
secs=${SP3_SECONDS:-20}
repeats=${SP3_REPEATS:-3}
out=${SP3_OUT:-bin/tick1563-sp3-output-$n.txt}
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV

cleanup() {
    if [ "${BENCH_KEEP:-0}" = 1 ]; then echo "kept: $pg"; return; fi
    docker rm -fv "$pg" >/dev/null 2>&1 || true
}
trap cleanup EXIT


setup() {
    docker run -d --name "$pg" --cpus "${SP3_CPUS:-8}" --memory "${SP3_MEM:-8g}" --shm-size=3g -p 127.0.0.1::5432 \
        ${SP3_DATA:+-v "$SP3_DATA:/var/lib/postgresql/data"} ${SP3_WAL:+-v "$SP3_WAL:/wal" -e POSTGRES_INITDB_WALDIR=/wal/pg} \
        -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench "postgres:$pgtag" \
        -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size="${SP3_MAX_WAL:-8GB}" \
        -c max_connections=200 -c track_io_timing=on >/dev/null
    until docker exec "$pg" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
    port=$(docker port "$pg" 5432/tcp | head -n 1 | sed 's/.*://')
    go build -o bin/nava-db ./cmd/nava-db
    for r in NAVA_MIGRATOR NAVA_APP NAVA_WORKER NAVA_RELAY NAVA_PURGE NAVA_ONBOARD NAVA_GROUPSYNC \
        NAVA_AUDIT_READER NAVA_TENANT_LIST NAVA_PORTAL NAVA_ERASURE NAVA_BACKUP KEYCLOAK TEMPORAL PGBOUNCER_AUTH; do
        export "DBROLES_PASSWORD_$r=bench"
    done
    PGHOST=127.0.0.1 PGPORT=$port PGUSER=pgadmin PGPASSWORD=bench PGDATABASE=postgres ./bin/nava-db roles >bin/sp3-nava-db.log || { tail -n 1 bin/sp3-nava-db.log; exit 1; }
    PGHOST=127.0.0.1 PGPORT=$port PGUSER=nava_migrator PGPASSWORD=bench ./bin/nava-db migrate >bin/sp3-nava-db.log || { tail -n 1 bin/sp3-nava-db.log; exit 1; }
    docker exec "$pg" psql -X -q -U pgadmin -d nava -c 'CREATE EXTENSION IF NOT EXISTS pg_prewarm'
    docker exec "$pg" psql -X -At -U pgadmin -d nava -c 'SELECT version()' -c "SELECT '### migrations: ' || count(*) FROM goose_db_version WHERE version_id > 0"
    docker exec "$pg" psql -X -q -U pgadmin -d postgres -c 'CREATE DATABASE sp3_empty TEMPLATE nava STRATEGY file_copy'
    # The readers' predicates, from authz.CompileRead.
    go build -tags perf -o bin/sp3-acl "./$dir/acl"
    docker exec "$pg" mkdir -p /bench/gen
    mkdir -p bin/sp3-gen
    for k in 1 2; do for who in admin limited; do ./bin/sp3-acl "$k" "$who" > "bin/sp3-gen/pred-$k-$who"; done; done
    docker cp bin/sp3-gen/. "$pg:/bench/gen" >/dev/null
}

# Two runs in one container share its CPU, its rows and /tmp/sp3.*.
if docker exec "$pg" pgrep -f /bench/steps.sh >/dev/null 2>&1; then echo "steps already run in $pg" >&2; exit 1; fi
[ $# -eq 0 ] && set -- setup seed check explain purge restoretime
mkdir -p bin "$(dirname "$out")"
rm -f "$out.ok" # the pipe below hides a failed step's exit code
{
    echo "### $(date -u +%Y-%m-%dT%H:%M:%SZ) steps: $*; n=$n; $clients clients, ${warm}s warm-up, ${secs}s a cell, $repeats repeats, ${SP3_CPUS:-8} CPUs, ${SP3_MEM:-8g}"
    docker info --format '### docker {{.ServerVersion}}: {{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}'
    echo "### other containers at start: $(docker ps --format '{{.Names}}' | grep -v "^$pg\$" | tr '\n' ' ')"
    if [ "$1" = setup ]; then setup; shift; fi
    if [ $# -gt 0 ]; then
        docker cp "$dir/." "$pg:/bench" >/dev/null
        docker exec -e SP3_N="$n" -e SP3_CLIENTS="$clients" -e SP3_WARMUP="$warm" -e SP3_SECONDS="$secs" -e SP3_REPEATS="$repeats" \
            "$pg" sh /bench/steps.sh "$@"
    fi
    : > "$out.ok"
} 2>&1 | tee -a "$out"
[ -f "$out.ok" ] || { echo "a step failed: see $out" >&2; exit 1; }
rm -f "$out.ok"
echo "wrote $out"
