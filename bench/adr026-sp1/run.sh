#!/bin/sh
# SP-1 of ADR-026 (TICK-1748): what apps add to saving a ticket. Method: README.md.
#   sh bench/adr026-sp1/run.sh build    patched source, test binary and relay images, no database
#   sh bench/adr026-sp1/run.sh check    correctness tests, every state with 16
#                                       untimed saves, short trial pairs, on a small seed
#   sh bench/adr026-sp1/run.sh slot     THE MEASUREMENT. Only in a CPU slot from the owner
#   sh bench/adr026-sp1/run.sh report DIR   tables from the raw output
# Env: NAVA_PERF_SECONDS (60) and NAVA_SP1_ROUNDS (5, the least) per state,
# NAVA_SP1_ONLY (a regexp over table names, e.g. '^create, gaps, large'),
# NAVA_SP1_OUT (bin/sp1/<time>), BENCH_KEEP=1 keeps the database, SP1_RELAY=0
# leaves out the relay run. Needs Docker and, for report, Python 3.
set -eu
cd "$(dirname "$0")/../.."
root=$(pwd)
here=$root/bench/adr026-sp1
base=$(cat "$here/BASE")
src=$root/bin/sp1/src
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
golang=$(sed -n 's/^FROM \([^ ]*golang:[^ ]*\) AS build$/\1/p' temporal-server/Dockerfile)
[ -n "$pgtag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
native() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else echo "$1"; fi; }

build() {
    # The base commit with the patches, never this checkout: nothing in
    # internal/ changes here.
    [ -d "$src" ] || git worktree add --detach "$src" "$base" >&2
    git -C "$src" checkout -q -f "$base" -- .
    git -C "$src" clean -qfd internal
    git -C "$src" apply --whitespace=nowarn "$here/save-path.patch" "$here/harness.patch"
    # In the pinned Go image, so the host's own Go doesn't matter.
    case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) goos=windows ;; Darwin) goos=darwin ;; *) goos=linux ;; esac
    MSYS_NO_PATHCONV=1 docker run --rm --cpus=4 -e GOOS=$goos -e CGO_ENABLED=0 -e GOFLAGS=-buildvcs=false -e GOTOOLCHAIN=local \
        -v nava-sp1-gomod:/go/pkg/mod -v nava-sp1-gocache:/root/.cache/go-build -v "$(native "$root/bin/sp1"):/sp1" -w /sp1/src \
        "$golang" sh -c "go vet -tags 'integration perf' ./internal/server ./internal/records/pipeline/... \
            && go test -c -tags 'integration perf' -o /sp1/sp1.test.exe ./internal/server"
}

pg=nava-sp1-pg-$$
cleanup() {
    if [ "${BENCH_KEEP:-0}" = 1 ]; then echo "kept: $pg"; return; fi
    docker rm -f "$pg" >/dev/null 2>&1 || true
}
database() { # docker flags, then --, then postgres flags
    trap cleanup EXIT
    flags=""
    while [ "$1" != -- ]; do flags="$flags $1"; shift; done
    shift
    # shellcheck disable=SC2086 # words on purpose
    docker run -d --name "$pg" $flags -p 127.0.0.1::5432 -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench "postgres:$pgtag" "$@" >/dev/null
    until docker exec "$pg" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
    port=$(docker port "$pg" 5432/tcp | head -n 1 | sed 's/.*://')
    NAVA_TEST_PG_URL="postgres://pgadmin:bench@127.0.0.1:$port/postgres"
    NAVA_PERF_PG_CONTAINER=$pg
    NAVA_SP1_DIR=$(native "$here")
    export NAVA_TEST_PG_URL NAVA_PERF_PG_CONTAINER NAVA_SP1_DIR
}
harness() { (cd "$src/internal/server" && "$root/bin/sp1/sp1.test.exe" -test.v -test.count=1 -test.timeout "$1" -test.run "$2"); }

case "${1:-}" in
build)
    build
    SP1_SRC=$src sh "$here/relay.sh" build
    ;;
check)
    build
    database --cpus=3 --shm-size=512m -- -c shared_buffers=512MB -c fsync=off
    out=$root/bin/sp1/check
    mkdir -p "$out"
    NAVA_SP1_OUT=$(native "$out")
    GOMAXPROCS=3 NAVA_SP1_DRY=1 NAVA_PERF_SMALL_TENANTS=5 NAVA_PERF_LARGE_RECORDS=6000 NAVA_PERF_LARGE_USERS=20
    NAVA_SP1_TENANTS=1000 NAVA_SP1_ROWS=20000 NAVA_SP1_BIG=2000
    export NAVA_SP1_OUT GOMAXPROCS NAVA_SP1_DRY NAVA_PERF_SMALL_TENANTS NAVA_PERF_LARGE_RECORDS NAVA_PERF_LARGE_USERS \
        NAVA_SP1_TENANTS NAVA_SP1_ROWS NAVA_SP1_BIG
    harness 40m '^TestSP1(Order|Correct)?$'
    ;;
slot)
    [ "${NAVA_SP1_SLOT:-}" = 1 ] || { echo "needs a CPU slot from the owner; then set NAVA_SP1_SLOT=1" >&2; exit 1; }
    [ -x "$root/bin/sp1/sp1.test.exe" ] || { echo "run 'build' first: compiling isn't part of the slot" >&2; exit 1; }
    out=${NAVA_SP1_OUT:-$root/bin/sp1/$(date -u +%Y%m%dT%H%M%SZ)}
    mkdir -p "$out"
    # The budget row's server (bench/acl-perf/run.sh): defaults except memory, fsync on.
    database --shm-size=3g -- -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB -c track_io_timing=on
    {
        date -u +%Y-%m-%dT%H:%M:%SZ
        echo "base $base, postgres:$pgtag, docker $(docker version --format '{{.Server.Version}}')"
        docker info --format 'docker VM: {{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}'
        echo "other containers at the start: $(docker ps --format '{{.Names}}' | grep -v "^$pg\$" | tr '\n' ' ')"
    } | tee "$out/machine.txt"
    NAVA_SP1_OUT=$(native "$out")
    export NAVA_SP1_OUT
    status=0
    harness 8h '^TestSP1$' > "$out/test.log" 2>&1 || status=$?
    tail -n 5 "$out/test.log"
    # The relay has a stack of its own, so this database goes first.
    cleanup
    trap - EXIT
    if [ "${SP1_RELAY:-1}" = 1 ]; then SP1_SRC=$src sh "$here/relay.sh" 10000 "$out" || status=$?; fi
    python "$here/report.py" "$out" | tee "$out/tables.md"
    exit "$status"
    ;;
report) python "$here/report.py" "$2" ;;
*) sed -n '2,13p' "$0"; exit 2 ;;
esac
