#!/bin/sh
# SP-F2 of ADR-033 (TICK-2021): do 32 file transfers at once slow down creating
# tickets? Method: README.md.
#   sh bench/adr033-spf2/run.sh check   correctness tests on small data
#   sh bench/adr033-spf2/run.sh break   breaks the routes in five ways; each time a test must fail. break TEXT: only those named so
#   sh bench/adr033-spf2/run.sh trial   the whole slot, smoke run included, on small data; its times mean nothing
#   sh bench/adr033-spf2/run.sh build   test binary and images, before the slot
#   sh bench/adr033-spf2/run.sh slot    THE MEASUREMENT. Only in the slot, with NAVA_SPF2_SLOT=1
#   sh bench/adr033-spf2/run.sh probe NAME  after the slot's run, in the slot: one cause changed, not scored
#   sh bench/adr033-spf2/run.sh status  what is missing
#   sh bench/adr033-spf2/run.sh report  tables from the raw output
# After a cut, run slot again: only what is missing in NAVA_SPF2_OUT runs.
# Env: NAVA_SPF2_OUT (bin/spf2/slot, or bin/spf2/trial). Needs Docker and, for
# report, Python 3.
set -eu
cd "$(dirname "$0")/../.."
root=$(pwd)
here=$root/bench/adr033-spf2
base=$(cat "$here/BASE")
src=$root/bin/spf2/src
name=nava-spf2
store=versity/versitygw:v1.12.0
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
golang=$(sed -n 's/^FROM \([^ ]*golang:[^ ]*\) AS build$/\1/p' temporal-server/Dockerfile)
[ -n "$pgtag" ] && [ -n "$golang" ] || { echo "no postgres or golang pin found" >&2; exit 1; }
docker() { MSYS_NO_PATHCONV=1 command docker "$@"; }
native() { if command -v cygpath >/dev/null 2>&1; then cygpath -m "$1"; else echo "$1"; fi; }
py() { if python -c '' >/dev/null 2>&1; then python "$@"; else python3 "$@"; fi; }

compile() {
    # The base commit with the patches, never this checkout: nothing in
    # internal/ changes here.
    [ -d "$src" ] || git worktree add --detach "$src" "$base" >&2
    # A virus scanner on Windows can hide a file git has just written, and git
    # then fails although the file is right. So the content decides.
    git -C "$src" checkout -q -f "$base" -- . 2>/dev/null || sleep 2
    git -C "$src" update-index -q --refresh || true
    git -C "$src" diff --quiet "$base" -- || { echo "$src isn't at $base" >&2; exit 1; }
    git -C "$src" clean -qfd internal
    git -C "$src" apply --whitespace=nowarn "$(native "$here")/nava-core.patch" "$(native "$here")/harness.patch"
    docker run --rm --cpus=4 -e CGO_ENABLED=0 -e GOFLAGS=-buildvcs=false -e GOTOOLCHAIN=local \
        -v nava-spf2-gomod:/go/pkg/mod -v nava-spf2-gocache:/root/.cache/go-build -v "$(native "$root/bin/spf2"):/spf2" -w /spf2/src \
        "$golang" sh -c "go vet -tags 'integration perf' ./internal/server ./internal/spf2store \
            && go test -c -tags 'integration perf' -o /spf2/spf2.test ./internal/server"
}

parts="pg store core core16 files driver"
cleanup() {
    for p in $parts; do docker rm -f -v "$name-$p" >/dev/null 2>&1 || true; done
    docker volume rm "$name-files" >/dev/null 2>&1 || true
    docker network rm "$name" >/dev/null 2>&1 || true
}
# program NAME CPUS [docker flags --] TEST: the one test binary in a container.
program() {
    part=$1 limit=$2 # not "cpus": sh has no local variables, and that one is stack's
    shift 2
    flags=""
    while [ "$1" != -- ]; do flags="$flags $1"; shift; done
    shift
    # shellcheck disable=SC2086 # words on purpose
    docker run --name "$name-$part" --network "$name" --cpus "$limit" $flags --env-file "$(native "$root/bin/spf2/run/env")" \
        -v "$(native "$root/bin/spf2"):/spf2" -v "$(native "$here"):/bench:ro" -v "$(native "$out"):/out" \
        -v /var/run/docker.sock:/var/run/docker.sock -w /spf2/src/internal/server \
        "$golang" /spf2/spf2.test -test.v -test.count=1 -test.timeout 8h -test.run "$1"
}
# A probe limits only what carries the transfers.
cpus_of() { case "$1" in store|files) echo "${probe_cpus:-$cpus}" ;; *) echo "$cpus" ;; esac; }
stack() { # CPUs of a container (0: no limit), then postgres flags
    cpus=$1
    shift
    trap cleanup EXIT
    cleanup
    rm -rf "$root/bin/spf2/run"
    mkdir -p "$root/bin/spf2/run/tls"
    cat > "$root/bin/spf2/run/env" <<ENV
NAVA_TEST_PG_URL=postgres://pgadmin:bench@$name-pg:5432/postgres
NAVA_SPF2_NAME=$name
NAVA_SPF2_TLS=/spf2/run/tls
NAVA_SPF2_STORE=https://store:7070
NAVA_SPF2_DIR=/bench
NAVA_SPF2_CONFIG=/spf2/run/serve.json
NAVA_SPF2_OUT=/out
ENV
    env | grep -E '^(NAVA_PERF_|NAVA_SPF2_(FILE_BYTES|DRY|SMOKE|SLOT)=)' >> "$root/bin/spf2/run/env" || true
    docker network create "$name" >/dev/null
    docker volume create "$name-files" >/dev/null
    program driver 2 --rm -- '^TestSPF2Cert$' >/dev/null
    docker run -d --name "$name-pg" --network "$name" --cpus "$cpus" --shm-size=3g -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench \
        "postgres:$pgtag" -c track_io_timing=on -c track_wal_io_timing=on "$@" >/dev/null
    # shellcheck disable=SC2086 # words on purpose
    docker run -d --name "$name-store" --network "$name" --network-alias store --cpus "$(cpus_of store)" ${probe_data:--v $name-files:/data} \
        -v "$(native "$root/bin/spf2/run/tls"):/tls:ro" -e ROOT_ACCESS_KEY=spf2root -e ROOT_SECRET_KEY=spf2-throwaway \
        "$store" --port :7070 --cert /tls/store.pem --key /tls/store.key --quiet posix ${probe_posix:---fsync} /data >/dev/null
    until docker exec "$name-pg" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
}
serve() { # the same program three times; only two of them work in any state
    program core "$cpus" -d -e NAVA_SPF2_SERVE=/spf2/run/serve.json -e NAVA_SPF2_POOL=20 -- '^TestSPF2Serve$' >/dev/null
    program core16 "$cpus" -d -e NAVA_SPF2_SERVE=/spf2/run/serve.json -e NAVA_SPF2_POOL=16 -- '^TestSPF2Serve$' >/dev/null
    program files "$(cpus_of files)" -d -e NAVA_SPF2_SERVE=/spf2/run/serve.json -e NAVA_SPF2_POOL=4 -- '^TestSPF2Serve$' >/dev/null
}
limits() { # the CPUs each container really may use, on record; stops if one isn't as asked
    for p in pg store core core16 files; do
        got=$(docker inspect -f '{{.HostConfig.NanoCpus}}' "$name-$p")
        echo "CPU limit of $p: $((got / 1000000000)) (0: none)"
        [ "$got" = "$(($(cpus_of "$p") * 1000000000))" ] || { echo "$name-$p has a limit of $got ns, not $(cpus_of "$p") CPUs" >&2; exit 1; }
    done
}
small() { # small data, for check and trial
    NAVA_SPF2_DRY=1 NAVA_PERF_SMALL_TENANTS=5 NAVA_PERF_LARGE_RECORDS=6000 NAVA_PERF_LARGE_USERS=20
    export NAVA_SPF2_DRY NAVA_PERF_SMALL_TENANTS NAVA_PERF_LARGE_RECORDS NAVA_PERF_LARGE_USERS
}
outdir() { # always the same by default, so that a second start goes on
    out=${NAVA_SPF2_OUT:-$root/bin/spf2/$1}
    mkdir -p "$out"
    out=$(cd "$out" && pwd)
}
missing() {
    docker run --rm -e NAVA_SPF2_OUT=/out -v "$(native "$root/bin/spf2"):/spf2" -v "$(native "$out"):/out" "$golang" \
        /spf2/spf2.test -test.v -test.run '^TestSPF2Todo$' | sed -n 's/^todo: //p'
}

measure() { # CPUs of a container, then postgres flags
    [ -f "$root/bin/spf2/spf2.test" ] || { echo "run 'build' first: compiling isn't part of the slot" >&2; exit 1; }
    ! docker ps --format '{{.Names}}' | grep -q "^$name-" || { echo "$name containers are running already" >&2; exit 3; }
    {
        date -u +%Y-%m-%dT%H:%M:%SZ
        echo "base $base, postgres:$pgtag, $store, docker $(docker version --format '{{.Server.Version}}')"
        docker info --format '{{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}, cgroup v{{.CgroupVersion}}'
        sed -n 's/^model name[^:]*: /CPU: /p' /proc/cpuinfo 2>/dev/null | head -n 1
        echo "other containers: $(docker ps --format '{{.Names}}' | tr '\n' ' ')"
    } | tee -a "$out/machine.txt"
    before=""
    while :; do
        left=$(missing)
        [ -n "$left" ] || break
        [ "$left" != "$before" ] || { echo "no progress, still missing:" "$left" >&2; exit 1; }
        before=$left
        # A new database and an empty store for each table: all start at the same size.
        stack "$@"
        serve
        limits >> "$out/machine.txt"
        program driver "$cpus" -- '^TestSPF2$' >> "$out/test.log" 2>&1 || {
            tail -n 20 "$out/test.log" >&2
            for p in core core16 files store; do echo "== $p"; docker logs --tail 10 "$name-$p" 2>&1; done >&2
            exit 1
        }
        for p in core core16 files; do docker logs "$name-$p" 2>&1 | sed "s/^/$p: /"; done >> "$out/servers.log"
        cleanup
        echo "$(date -u +%H:%M:%SZ) complete: $(cd "$out" && ls ./*.jsonl | tr '\n' ' ')"
    done
    py "$(native "$here")/report.py" "$(native "$out")" > "$out/tables.md" || echo "no Python 3 here: run 'report' elsewhere on a copy" >&2
    echo "finished: $out"
}

# smoke: small data and short rounds, but files of 25 MiB and the slot's own
# settings. Stops here if the harness is broken in any round (README.md); only the
# trial goes on, to show the rest.
smoke() {
    py -c '' || { echo "the smoke run is judged with Python 3, and there is none" >&2; exit 1; }
    (
        small
        NAVA_SPF2_SMOKE=1 NAVA_SPF2_FILE_BYTES=26214400
        export NAVA_SPF2_SMOKE NAVA_SPF2_FILE_BYTES
        out=$out/smoke
        mkdir -p "$out"
        measure "$@"
        py "$(native "$here")/report.py" --smoke "$(native "$out")" || {
            mv "$out" "$out.failed-$(date -u +%Y%m%dT%H%M%S)" # so that the next start runs it again
            [ "${1:-}" = 0 ] || { echo "capped at $1 CPUs a container, and only a trial: it goes on"; exit 0; }
            exit 1
        }
    )
}

case "${1:-}" in
check)
    compile
    small
    NAVA_SPF2_FILE_BYTES=${NAVA_SPF2_FILE_BYTES:-26214400}
    export NAVA_SPF2_FILE_BYTES
    outdir check
    stack 3 -c shared_buffers=512MB -c fsync=off
    program driver 3 --rm -- '^TestSPF2(Order|MedianActive|CutKeepsRows|Correct)$'
    ;;
break)
    compile
    small
    NAVA_SPF2_FILE_BYTES=26214400
    export NAVA_SPF2_FILE_BYTES
    outdir check
    stack 3 -c shared_buffers=512MB -c fsync=off
    dir=$root/bin/spf2/broken
    mkdir -p "$dir"
    echo '{"Replace": {"/spf2/src/internal/server/spf2_content.go": "/spf2/broken/spf2_content.go"}}' > "$dir/overlay.json"
    mv "$root/bin/spf2/spf2.test" "$dir/good.test"
    bad=0 only=${2:-}
    broken() { # what is broken, the test that must fail, a sed program
        case "$1" in *"$only"*) ;; *) return 0 ;; esac
        sed "$3" "$src/internal/server/spf2_content.go" > "$dir/spf2_content.go"
        ! cmp -s "$src/internal/server/spf2_content.go" "$dir/spf2_content.go" || { echo "nothing changed: $1" >&2; exit 1; }
        docker run --rm --cpus=4 -e CGO_ENABLED=0 -e GOFLAGS=-buildvcs=false -e GOTOOLCHAIN=local \
            -v nava-spf2-gomod:/go/pkg/mod -v nava-spf2-gocache:/root/.cache/go-build -v "$(native "$root/bin/spf2"):/spf2" -w /spf2/src \
            "$golang" go test -c -overlay /spf2/broken/overlay.json -tags 'integration perf' -o /spf2/spf2.test ./internal/server
        program driver 3 --rm -- '^TestSPF2Correct$' > "$dir/out.txt" 2>&1 || true
        failed=$(sed -n 's/^ *--- FAIL: TestSPF2Correct\/\(.*\) (.*/\1/p' "$dir/out.txt" | tr '\n' ' ')
        case "$failed" in *"$2"*) echo "ok: $1 -> fails: $failed" ;; *) echo "NOT CAUGHT: $1 -> fails: $failed"; bad=1 ;; esac
    }
    broken "a download doesn't compare a block with its hash" one_changed_byte 's/; !bytes.Equal(sum\[:\], /; len(sum) == 0 \&\& !bytes.Equal(sum[:], /'
    broken "an upload holds a database connection" held_during_an_upload 's/^\terr = h.spf2.Store.Put(.*/\tc, _ := h.pool.Acquire(ctx)\n&\n\tc.Release()/'
    broken "a download holds a database connection" held_during_a_download 's/^\tsrc, err := h.spf2.Store.Get(.*/\tc, _ := h.pool.Acquire(ctx)\n\tdefer c.Release()\n&/'
    broken "a download writes no audit entry" upload,_scan,_download 's/return h.spf2Audit(ctx, tx, t, rec, audit.ActionRead, nil)/_ = rec; return nil/'
    broken "anyone who sees the ticket can use a reservation" sign-in_and_visibility 's/AND created_by = \$4 /AND $4::uuid IS NOT NULL /'
    mv "$dir/good.test" "$root/bin/spf2/spf2.test"
    exit "$bad"
    ;;
build)
    compile
    docker pull -q "$store" >/dev/null
    docker pull -q "postgres:$pgtag" >/dev/null
    ;;
trial)
    outdir trial
    (NAVA_PERF_CLIENTS=2; export NAVA_PERF_CLIENTS; smoke 2 -c shared_buffers=512MB -c fsync=off)
    small
    NAVA_SPF2_FILE_BYTES=2621440
    export NAVA_SPF2_FILE_BYTES
    measure 2 -c shared_buffers=512MB -c fsync=off
    ;;
slot)
    [ "${NAVA_SPF2_SLOT:-}" = 1 ] || { echo "only in the slot; then set NAVA_SPF2_SLOT=1" >&2; exit 1; }
    outdir slot
    # The budget row's server; fsync on.
    set -- 0 -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB
    smoke "$@"
    measure "$@"
    ;;
probe)
    [ "${NAVA_SPF2_SLOT:-}" = 1 ] || { echo "only in the slot; then set NAVA_SPF2_SLOT=1" >&2; exit 1; }
    case "${2:-}" in
    nofsync) probe_posix=" " ;;                # the store doesn't flush its files
    memory) probe_data="--tmpfs /data:size=8g --tmpfs /meta" probe_posix="--sidecar /meta" ;; # files never reach the disk
    cap) probe_cpus=2 ;;                       # 2 CPUs for the store, 2 for the second process
    memory-cap) probe_cpus=2 probe_data="--tmpfs /data:size=8g --tmpfs /meta" probe_posix="--sidecar /meta" ;;
    *) echo "probe nofsync | memory | cap | memory-cap" >&2; exit 2 ;;
    esac
    outdir "probe-$2"
    NAVA_PERF_SECONDS=${NAVA_PERF_SECONDS:-20}
    export NAVA_PERF_SECONDS
    # Only the large tenant's rounds: the other units count as done.
    touch "$out/sums.jsonl" "$out/pair-create-gaps-large-tenant.jsonl" "$out/pair-create-gaps-small-tenants.jsonl" "$out/rounds-create-gaps-small-tenants.jsonl"
    measure 0 -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB
    ;;
status)
    outdir slot
    docker ps --format '{{.Names}} {{.Status}}' | grep "^$name-" || echo "not running"
    echo "missing: $(missing | tr '\n' ' ')"
    tail -n 3 "$out/test.log" 2>/dev/null | cut -c1-250
    ;;
report)
    outdir slot
    py "$(native "$here")/report.py" "$(native "${2:-$out}")"
    ;;
*) sed -n '2,16p' "$0"; exit 2 ;;
esac
