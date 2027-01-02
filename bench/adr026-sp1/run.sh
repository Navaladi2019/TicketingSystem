#!/bin/sh
# SP-1 of ADR-026 (TICK-1748): what apps add to saving a ticket. Method: README.md.
#   sh bench/adr026-sp1/run.sh check    correctness tests on small data
#   sh bench/adr026-sp1/run.sh trial    the whole slot on small data; its times mean nothing
#   sh bench/adr026-sp1/run.sh pack F   the patched code as F.tar.gz, without git or any login
#   sh bench/adr026-sp1/run.sh build    test binary and relay images, before the slot
#   sh bench/adr026-sp1/run.sh slot     THE MEASUREMENT, in this shell. Only in the slot
#   sh bench/adr026-sp1/run.sh start    the same in the background, so a lost login doesn't end it
#   sh bench/adr026-sp1/run.sh status   what is running and what is missing
#   sh bench/adr026-sp1/run.sh report   tables from the raw output
# After a cut, run slot or start again: only what is missing in NAVA_SP1_OUT runs.
# Env: NAVA_SP1_ONLY (a regexp over table names, '^create' in the slot),
# NAVA_SP1_OUT (bin/sp1/slot, or bin/sp1/trial), SP1_RELAY=0 leaves out the relay
# run. Needs Docker and, for report, Python 3.
set -eu
cd "$(dirname "$0")/../.."
root=$(pwd)
here=$root/bench/adr026-sp1
base=$(cat "$here/BASE")
src=$root/bin/sp1/src
binary=$root/bin/sp1/sp1.test.exe
pg=nava-sp1-pg
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
golang=$(sed -n 's/^FROM \([^ ]*golang:[^ ]*\) AS build$/\1/p' temporal-server/Dockerfile)
[ -n "$pgtag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
# A packed copy has no .git: it is on a machine of its own.
packed=0
[ -e "$root/.git" ] || packed=1
native() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else echo "$1"; fi; }
py() { if python -c '' >/dev/null 2>&1; then python "$@"; else python3 "$@"; fi; }

source_tree() {
    # The base commit with the patches, never this checkout: nothing in
    # internal/ changes here.
    [ "$packed" = 0 ] || return 0
    [ -d "$src" ] || git worktree add --detach "$src" "$base" >&2
    git -C "$src" checkout -q -f "$base" -- .
    git -C "$src" clean -qfd internal
    git -C "$src" apply --whitespace=nowarn "$here/save-path.patch" "$here/harness.patch"
}
compile() {
    source_tree
    # In the pinned Go image, so the host's own Go doesn't matter.
    case "$(uname -s)" in MINGW* | MSYS* | CYGWIN*) goos=windows ;; Darwin) goos=darwin ;; *) goos=linux ;; esac
    MSYS_NO_PATHCONV=1 docker run --rm --cpus=4 -e GOOS=$goos -e CGO_ENABLED=0 -e GOFLAGS=-buildvcs=false -e GOTOOLCHAIN=local \
        -v nava-sp1-gomod:/go/pkg/mod -v nava-sp1-gocache:/root/.cache/go-build -v "$(native "$root/bin/sp1"):/sp1" -w /sp1/src \
        "$golang" sh -c "go vet -tags 'integration perf' ./internal/server ./internal/records/pipeline/... \
            && go test -c -tags 'integration perf' -o /sp1/sp1.test.exe ./internal/server"
}
pack() { # file name without .tar.gz
    out=$(native "$(cd "$(dirname "$1")" && pwd)/$(basename "$1")")
    index=$(native "$root/bin/sp1/pack.index")
    mkdir -p bin/sp1
    # The tree of a commit with changes, without touching the checkout's index.
    tree() { GIT_INDEX_FILE=$index git read-tree "$1"; shift; GIT_INDEX_FILE=$index git "$@"; GIT_INDEX_FILE=$index git write-tree; rm -f "$index"; }
    patched=$(tree "$base" apply --cached --whitespace=nowarn "$here/save-path.patch" "$here/harness.patch")
    bench=$(tree HEAD add bench/adr026-sp1)
    git -c core.autocrlf=false archive --prefix=sp1/bin/sp1/src/ -o "$out.tar" "$patched" .dockerignore go.mod go.sum compose.yaml \
        api cmd db deploy internal temporal-server ':(exclude)*.pem' ':(exclude)*.key' ':(exclude)*.env*'
    git -c core.autocrlf=false archive --prefix=sp1/bin/sp1/src/ -o "$out.1.tar" "$patched" docs/pins.md docs/budgets.md
    git -c core.autocrlf=false archive --prefix=sp1/ -o "$out.2.tar" "$bench" bench/adr026-sp1 docs/pins.md temporal-server/Dockerfile
    (cd "$(dirname "$1")" && f=$(basename "$1") && tar -A -f "$f.tar" "$f.1.tar" && tar -A -f "$f.tar" "$f.2.tar" && rm "$f.1.tar" "$f.2.tar" && gzip -f "$f.tar" && ls -l "$f.tar.gz")
}

cleanup() { docker rm -f -v "$pg" >/dev/null 2>&1 || true; }
database() { # docker flags, then --, then postgres flags
    trap cleanup EXIT
    cleanup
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
harness() { (cd "$src/internal/server" && "$binary" -test.v -test.count=1 -test.timeout "$1" -test.run "$2"); }
small() { # small data, for check and trial
    GOMAXPROCS=3 NAVA_SP1_DRY=1 NAVA_PERF_SMALL_TENANTS=5 NAVA_PERF_LARGE_RECORDS=6000 NAVA_PERF_LARGE_USERS=20
    NAVA_SP1_ROWS=20000 NAVA_SP1_BIG=2000
    export GOMAXPROCS NAVA_SP1_DRY NAVA_PERF_SMALL_TENANTS NAVA_PERF_LARGE_RECORDS NAVA_PERF_LARGE_USERS NAVA_SP1_ROWS NAVA_SP1_BIG
}

outdir() { # the default folder; always the same, so that a second start goes on
    out=${NAVA_SP1_OUT:-$root/bin/sp1/$1}
    mkdir -p "$out"
    out=$(cd "$out" && pwd)
    NAVA_SP1_OUT=$(native "$out")
    export NAVA_SP1_OUT
}
missing() {
    harness 1m '^TestSP1Todo$' | sed -n 's/^todo: //p'
    if [ "${SP1_RELAY:-1}" = 1 ] && [ ! -f "$out/relay.jsonl" ]; then echo relay.jsonl; fi
}
running() { # is the process that wrote $out/pid still ours and alive?
    [ -f "$out/pid" ] && [ "$(cat "$out/pid")" != $$ ] && kill -0 "$(cat "$out/pid")" 2>/dev/null && tr '\0' ' ' < "/proc/$(cat "$out/pid")/cmdline" 2>/dev/null | grep -q run.sh
}

measure() { # rows for the relay; then docker flags, --, postgres flags
    rows=$1
    shift
    [ -x "$binary" ] || { echo "run 'build' first: compiling isn't part of the slot" >&2; exit 1; }
    if running; then echo "already running, process $(cat "$out/pid"); see 'status'" >&2; exit 3; fi
    echo $$ > "$out/pid"
    {
        date -u +%Y-%m-%dT%H:%M:%SZ
        echo "base $base, postgres:$pgtag, docker $(docker version --format '{{.Server.Version}}')"
        docker info --format '{{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}, cgroup v{{.CgroupVersion}}'
        sed -n 's/^model name[^:]*: /CPU: /p' /proc/cpuinfo 2>/dev/null | head -n 1
        echo "disk: $(df -Pk "$root" | awk 'NR == 2 {printf "%.1f of %.1f GB free", $4 / 1048576, $2 / 1048576}')"
        echo "other containers: $(docker ps --format '{{.Names}}' | grep -v "^$pg\$" | tr '\n' ' ')"
    } | tee -a "$out/machine.txt"
    before=""
    while :; do
        left=$(missing)
        tables=$(echo "$left" | grep -v '^relay.jsonl$' || true)
        [ -n "$tables" ] || break
        [ "$left" != "$before" ] || { echo "no progress, still missing:" "$left" >&2; exit 1; }
        before=$left
        # A new database for each table: all start at the same size, and the disk stays small.
        database "$@"
        harness 8h '^TestSP1$' >> "$out/test.log" 2>&1 || { tail -n 20 "$out/test.log" >&2; exit 1; }
        cleanup
        echo "$(date -u +%H:%M:%SZ) complete: $(cd "$out" && ls ./*.jsonl | tr '\n' ' ')"
    done
    if [ "${SP1_RELAY:-1}" = 1 ] && [ ! -f "$out/relay.jsonl" ]; then SP1_SRC=$src sh "$here/relay.sh" "$rows" "$out"; fi
    rm -f "$out/pid"
    py "$here/report.py" "$out" > "$out/tables.md" || echo "no Python 3 here: run 'report' elsewhere on a copy" >&2
    echo "finished: $out"
}

case "${1:-}" in
check)
    compile
    small
    database --cpus=3 --shm-size=512m -- -c shared_buffers=512MB -c fsync=off
    harness 20m '^TestSP1(Order|Resume|Correct)$'
    ;;
pack) pack "$2" ;;
build)
    compile
    if [ "$packed" = 1 ]; then # 20 GB of disk: nothing of the Go build is needed again
        docker volume rm nava-sp1-gocache >/dev/null
    fi
    SP1_SRC=$src SP1_PACKED=$packed sh "$here/relay.sh" build
    if [ "$packed" = 1 ]; then docker volume rm nava-sp1-gomod nava-sp1-gocache >/dev/null; docker image rm "$golang" >/dev/null; fi
    ;;
trial)
    small
    outdir trial
    export SP1_REPS=1
    measure 20 --cpus=3 --shm-size=512m -- -c shared_buffers=512MB -c fsync=off
    ;;
slot)
    [ "${NAVA_SP1_SLOT:-}" = 1 ] || { echo "only in the slot; then set NAVA_SP1_SLOT=1" >&2; exit 1; }
    # One pod: a large tenant and 19 small ones, on 4 cores and 8 GB.
    NAVA_PERF_SMALL_TENANTS=19 NAVA_SP1_TENANTS=20
    export NAVA_PERF_SMALL_TENANTS NAVA_SP1_TENANTS
    [ "$(df -Pk "$root" | awk 'NR == 2 {print int($4 / 1048576)}')" -ge 10 ] || { echo "less than 10 GB of disk free" >&2; exit 1; }
    outdir slot
    # The budget row's server with less memory and WAL, for 8 GB and 20 GB of disk; fsync on.
    measure 10000 --shm-size=1g -- -c shared_buffers=2GB -c effective_cache_size=4GB -c max_wal_size=2GB -c track_io_timing=on
    ;;
start)
    [ "${NAVA_SP1_SLOT:-}" = 1 ] || { echo "only in the slot; then set NAVA_SP1_SLOT=1" >&2; exit 1; }
    outdir slot
    if running; then echo "already running, process $(cat "$out/pid")" >&2; exit 3; fi
    nohup sh "$here/run.sh" slot >> "$out/slot.log" 2>&1 < /dev/null &
    echo "started; 'status' shows how far it is, $out has the results"
    ;;
status)
    outdir slot
    if running; then echo "running, process $(cat "$out/pid")"; else echo "not running"; fi
    echo "missing: $(missing | tr '\n' ' ')"
    tail -n 3 "$out/slot.log" "$out/test.log" 2>/dev/null | cut -c1-250
    ;;
report)
    outdir slot
    py "$here/report.py" "${2:-$out}"
    ;;
*) sed -n '2,16p' "$0"; exit 2 ;;
esac
