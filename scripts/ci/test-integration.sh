#!/bin/sh
# Integration stage (T05): every package with `//go:build integration` tests,
# against throwaway PostgreSQL clusters the script starts and removes. The same
# on a laptop and in CI; needs Docker. Extra arguments go to `go test`
# (e.g. -run TestCICanary) and run every package one after another on one
# cluster, as before TICK-153.
set -eu
cd "$(dirname "$0")/../.."

# The image tag comes from the `postgres` row of docs/pins.md, never from here
# (TICK-94 item 16); tests that start their own container read it too.
tag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$tag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
NAVA_TEST_PG_IMAGE="postgres:$tag"
export NAVA_TEST_PG_IMAGE
# The PgBouncer load test (T06, internal/db/pooltest) uses the compose pin.
bouncer_tag=$(sed -n 's/^| `edoburu\/pgbouncer` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$bouncer_tag" ] || { echo "no edoburu/pgbouncer row in docs/pins.md" >&2; exit 1; }
bouncer_image="edoburu/pgbouncer:$bouncer_tag"
# TestAlertRules (internal/audit/lineage) runs promtool from this image with a
# plain docker run, which would ask Docker Hub for it (TICK-1472).
prom_tag=$(sed -n 's/^| `prom\/prometheus` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$prom_tag" ] || { echo "no prom/prometheus row in docs/pins.md" >&2; exit 1; }
prom_image="prom/prometheus:$prom_tag"
# TestAlertmanagerConfig, in the same package, runs amtool from this one.
am_tag=$(sed -n 's/^| `prom\/alertmanager` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$am_tag" ] || { echo "no prom/alertmanager row in docs/pins.md" >&2; exit 1; }
am_image="prom/alertmanager:$am_tag"
# Git Bash would rewrite the container paths given to docker cp.
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV

# NAVA_IT_ID (digits) names this run's containers and network; make
# test-integration-cleanup sets it to find them. The default is this shell's
# pid plus a random suffix: a pid alone repeats across PID namespaces (Git
# Bash, WSL, a container on the host's Docker), and two runs of one name
# remove each other's clusters (TICK-182).
id=${NAVA_IT_ID:-$$$(od -An -N2 -tu2 /dev/urandom | awk '{printf "%05d", $1}')}
case $id in '' | *[!0-9]*) echo "NAVA_IT_ID=$id: digits only" >&2; exit 2 ;; esac
# Labels on every container and the network: nava.ci.run is this run,
# nava.ci.owner the ci-isolated project (COMPOSE_PROJECT_NAME, nava-<id>)
# that started it, whose teardown removes and checks them
# (scripts/ci/ci-isolated.sh); "none" outside ci-isolated. Not the compose
# project label: compose down and make reap-integration treat that as a stack.
owner=${COMPOSE_PROJECT_NAME:-none}
labels="--label nava.ci.run=nava-it-$id --label nava.ci.owner=$owner"
name="nava-it-pg-$id"
net="nava-it-net-$id"
pooled="nava-it-pgb-pooled-$id"
noprep="nava-it-pgb-noprep-$id"
bouncers="$pooled $noprep"
# dbtest runs as DBTEST_SHARDS processes, each on a cluster of its own
# (TICK-153 O3): its tests drop and create cluster-wide roles, so no two of
# them may share a cluster.
shards=${DBTEST_SHARDS:-3}
[ $# -eq 0 ] || shards=0
# NAVA_IT_PART (TICK-1228): which half of the groups this run starts. Empty
# or "all" (a laptop): every group. "solo": only the NAVA_IT_SOLO groups.
# "solo-1", "solo-2" (TICK-1890): one half of them each, $solo_half_1 and
# $solo_half_2 below. "rest": dbtest, shared and own, with the NAVA_IT_SOLO
# packages left out.
# ci.yml runs them as the jobs integration-solo (two runners) and integration,
# each on a runner of its own: one hosted runner is CPU-bound at about eight
# clusters, and twelve made every group 1.6 to 2.2 times slower (run
# 46298426767). Ignored on a run with go test arguments.
part=${NAVA_IT_PART:-all}
half=""
case $part in
    all | solo | rest) ;;
    solo-1 | solo-2) half=${part#solo-}; part=solo ;;
    *) echo "NAVA_IT_PART=$part: all, solo, solo-1, solo-2 or rest" >&2; exit 2 ;;
esac
shard_pgs=""
i=1
if [ "$part" != solo ]; then
    while [ "$i" -le "$shards" ]; do shard_pgs="$shard_pgs nava-it-pg-$id-s$i"; i=$((i + 1)); done
else
    i=$((shards + 1))
fi
# NAVA_IT_SOLO: packages that run as their own group on a cluster of their
# own, beside the shared group, instead of inside its -p 1 chain (TICK-1021).
# The shared group was the critical path: on run 44760743332 it took 696 s
# one package after another, 348 s of it internal/server and 130 s
# internal/records/pipeline, while the dbtest shards were done after 145 s.
# A solo package must not need the PgBouncers, which front the shared
# cluster only. Its cluster is named after the shards (-s<n>), so make
# reap-integration finds it. None on a run with go test arguments.
# internal/groupsync joined internal/server (TICK-1199): with the story
# branches' new packages the shared chain took about 700 s of a 15-minute job
# (run 46051156428: records/pipeline 299 s, groupsync 175 s) and run
# 46064898762 was cancelled at the bound with every group ok. groupsync uses
# only NAVA_TEST_PG_URL; records/pipeline needs the PgBouncer, so it stays.
# NAVA_IT_SOLO_SHARDS (default 2): each solo package runs as that many
# go test processes, its top-level tests dealt round-robin over them, each on
# a cluster of its own and under its own -timeout (TICK-1102). One process of
# internal/server took 277 s to over 480 s on the same head (run 45024439126,
# attempts 1 and 2): the runner's swing was larger than the headroom under 8m.
# Each NAVA_IT_SOLO entry may carry its own shard count, <package>:<n>
# (TICK-1228); an entry without one gets NAVA_IT_SOLO_SHARDS. A solo package
# whose tests read NAVA_TEST_PGBOUNCER_URL gets a pooled PgBouncer of its own
# in front of each of its clusters (scripts/ci/pgbouncer/pooled.ini, pointed
# at that cluster); one that reads NAVA_TEST_PGBOUNCER_NOPREP_URL cannot go
# solo. TICK-1228: on run 46214209728 (PR #997, TICK-740/search-finish) the
# shared chain took about 750 s of a 15m10s job, 331 s of it
# internal/records/pipeline, and each internal/server shard 532 s, over the
# 70 % line (460 s) of the 11m -timeout below. So pipeline (it needs the
# pooled PgBouncer) leaves the shared chain and internal/server goes to three
# shards; with NAVA_IT_PART the solo groups run on a runner of their own.
# TICK-1890: by 2026-12-27 the solo groups had grown about 50 % in 11 days, and on a
# slow runner an internal/server shard hit the 20m -timeout (run 52139260517).
# So CI runs them on two runners, about half of the work on each, and
# internal/server and pipeline go to more shards. <package>:<n>:<a>-<b> is
# shards a to b of n. Every shard must be in exactly one half
# (TestSoloHalvesRunEveryShardOnce in deploy/compose).
# TICK-1354: the agent host's tests (194 s) left the shared chain, which hit the
# job's 20 minutes on run 53165866834. They go to half 1, the one with fewer clusters.
solo_all="./internal/server:3 ./internal/groupsync:2 ./internal/records/pipeline:1 ./internal/ai/agent/adkhost:1"
solo_half_1="./internal/server:6:1-4 ./internal/ai/agent/adkhost:1"
solo_half_2="./internal/server:6:5-6 ./internal/groupsync:2 ./internal/records/pipeline:2"
if [ -n "$half" ] && [ -n "${NAVA_IT_SOLO:-}" ]; then
    echo "NAVA_IT_SOLO does not go with NAVA_IT_PART=solo-$half, which names its own groups" >&2
    exit 2
fi
case $half in
    1) solo_list=$solo_half_1 ;;
    2) solo_list=$solo_half_2 ;;
    *) solo_list=${NAVA_IT_SOLO-$solo_all} ;;
esac
solo=""
solo_pgs=""
solo_bouncers=""
solo_shards=${NAVA_IT_SOLO_SHARDS:-2}
case $solo_shards in '' | 0 | *[!0-9]*) echo "NAVA_IT_SOLO_SHARDS=$solo_shards: a positive number" >&2; exit 2 ;; esac
if [ "$shards" -gt 0 ]; then
    for e in $solo_list; do
        p=${e%%:*}
        n=$solo_shards
        [ "$p" = "$e" ] || n=${e#*:}
        # Only a half may name a range: elsewhere the other shards never run.
        r=""
        [ -z "$half" ] || case $n in *:*) r=${n#*:}; n=${n%%:*} ;; esac
        case $n in '' | 0 | *[!0-9]*) echo "NAVA_IT_SOLO=$e: <package>:<positive number>" >&2; exit 2 ;; esac
        [ -n "$r" ] || r="1-$n"
        if grep -q NAVA_TEST_PGBOUNCER_NOPREP "$p"/*_test.go 2>/dev/null; then
            echo "NAVA_IT_SOLO: $p uses the noprep PgBouncer, which fronts the shared cluster only" >&2
            exit 2
        fi
        b=""
        grep -q NAVA_TEST_PGBOUNCER_URL "$p"/*_test.go 2>/dev/null && b=yes
        solo="$solo $p:$n:$r"
        # NAVA_IT_PART=rest leaves the package out but starts no cluster.
        [ "$part" != rest ] || continue
        k=${r%-*}
        while [ "$k" -le "${r#*-}" ]; do
            solo_pgs="$solo_pgs nava-it-pg-$id-s$i"
            [ -z "$b" ] || solo_bouncers="$solo_bouncers nava-it-pgb-pooled-$id-s$i"
            i=$((i + 1))
            k=$((k + 1))
        done
    done
fi
# Every go test gets a -timeout well below the integration job's
# timeout-minutes (20, TICK-1199), so a hung test panics with Go's goroutine dump, which
# names it, before GitHub cancels the step with an empty log (TICK-225). The
# tests start about 1.5 minutes into the job; the slowest package,
# internal/server, took 348 s on run 44760743332, so 6m left it 12 s
# (TICK-1021). 8m was then raised to 11m (TICK-1100): green hosted runs of
# internal/server took 241 to 347 s, and run 45012776252 attempts 1 and 2
# ran 1.57x slower on westus2 runners and hit 8m with no test failing. 14m
# since TICK-1451: the same solo groups took 345 s (run 48411690770), 578 s
# and 632 s (run 48421659650) on green hosted runs, by runner speed alone, and
# run 48427996186 hit 11m in two of them with no test failing. More shards on
# that CPU-bound runner would not help (TICK-1228). 14m panics at about 15.5
# minutes, leaving about 4.5 for teardown and the dump. The integration-solo
# job sets 20m and has 28 minutes (TICK-1472): a slow runner needs 750 to 840 s
# for what a fast one does in about half the time.
# Rule: when green runs of the slowest package on a fast runner go over about
# 460 s (55 % of 14m), split the package (NAVA_IT_SOLO) rather than
# raise the limit again. A later -timeout in the script's arguments wins.
# NAVA_IT_GO_TIMEOUT: a slower host sets more (the self-hosted runner, whose
# integration job has 30 minutes and shares the host with other jobs, TICK-641).
timeout=${NAVA_IT_GO_TIMEOUT:-14m}
# NAVA_IT_COVERAGE (a path, make test-integration sets it): every go test
# below writes an atomic profile over ./... into $covdir, and the script merges
# them there at the end, the integration half of make check-coverage
# (TICK-518). Under the checkout, not mktemp: go test on Windows cannot write
# to Git Bash's /tmp path.
cover=""
covdir=""
if [ -n "${NAVA_IT_COVERAGE:-}" ]; then
    covdir=".coverage-it-$id"
    rm -rf "$covdir"
    mkdir -p "$covdir"
    cover="-covermode=atomic -coverpkg=./..."
    rm -f "$NAVA_IT_COVERAGE"
fi
# covmerge: merges the group profiles into $NAVA_IT_COVERAGE, when asked for.
covmerge() {
    [ -n "$covdir" ] || return 0
    # shellcheck disable=SC2086
    go run ./tools/ci/coverage merge -o "$NAVA_IT_COVERAGE" "$covdir"/*.out
}
logs=$(mktemp -d)
pipes=$(mktemp -d)
# This script owns the clusters, the network and the logs: remove them on any
# exit. INT and TERM exit through the EXIT trap, which dash skips on a bare
# signal, after stopping the go commands still running. Never `exec` the last
# command: exec drops the EXIT trap, and every `ARGS=...` run left its
# clusters and network behind (TICK-185). Only SIGKILL skips the trap; make
# reap-integration removes what such a run left.
fgpid=""
procs=""
printers=""
stop() { for j in $fgpid $procs; do kill "${j%%:*}" 2>/dev/null || true; done; }
# rm -v: the postgres image declares a data VOLUME, and an anonymous volume
# outlives its container unless removed with it (TICK-641, self-hosted runner).
# shellcheck disable=SC2086
trap 'docker rm -fv "$name" $shard_pgs $solo_pgs $bouncers $solo_bouncers >/dev/null 2>&1 || true; docker network rm "$net" >/dev/null 2>&1 || true; rm -rf "$logs" "$pipes" ${covdir:+"$covdir"}' EXIT
trap 'stop; exit 130' INT
trap 'stop; exit 143' TERM
# fgrun <command>: runs it in the background and waits, so INT and TERM reach the
# trap at once; the shell runs a trap only after a foreground command ends.
fgrun() { "$@" & fgpid=$!; wait "$fgpid"; }

# Pull every image first, with a bounded retry: a reset connection to the
# registry otherwise fails the job before any test runs (TICK-1233). Exit 3
# with the registry and image named when the registry stays down.
fgrun sh scripts/ci/pull-images.sh "$NAVA_TEST_PG_IMAGE" "$bouncer_image" "$prom_image" "$am_image"
t0=$(date +%s)
# shellcheck disable=SC2086
docker network create $labels "$net" >/dev/null
# Throwaway clusters, so no durability (TICK-153 O1): a crash loses nothing
# that matters, and fsync dominates the dbtest suites' time. Never set these
# on the dev or production compose stack.
start_pg() { # start_pg <name> [docker run options]
    n=$1
    shift
    # shellcheck disable=SC2086
    docker run -d --name "$n" --network "$net" $labels "$@" \
        -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=test-only -e POSTGRES_INITDB_ARGS=--no-sync \
        --health-cmd 'pg_isready -h 127.0.0.1 -U pgadmin -d postgres' \
        --health-interval 1s --health-timeout 5s --health-retries 90 \
        -p 127.0.0.1::5432 "$NAVA_TEST_PG_IMAGE" \
        -c fsync=off -c synchronous_commit=off -c full_page_writes=off >/dev/null
}
start_pg "$name" --network-alias pg
for c in $shard_pgs $solo_pgs; do start_pg "$c"; done

# Two PgBouncers in front of the shared cluster (T06): pooled.ini is the
# setting under test, noprep.ini the same with max_prepared_statements = 0
# (the negative case).
start_bouncer() { # start_bouncer <name> <ini> <cluster>
    # shellcheck disable=SC2086
    docker create --name "$1" --network "$net" $labels         --health-cmd 'pg_isready -h 127.0.0.1 -p 5432'         --health-interval 1s --health-timeout 5s --health-retries 90         -p 127.0.0.1::5432 "$bouncer_image" >/dev/null
    # Under the checkout, not $pipes: Git Bash's /tmp path means nothing to
    # docker cp with MSYS_NO_PATHCONV set.
    sed "s/host=pg /host=$3 /" "scripts/ci/pgbouncer/$2" >".nava-it-$1.ini"
    docker cp ".nava-it-$1.ini" "$1:/etc/pgbouncer/pgbouncer.ini"
    rm -f ".nava-it-$1.ini"
    docker cp scripts/ci/pgbouncer/userlist.txt "$1:/etc/pgbouncer/userlist.txt"
    docker start "$1" >/dev/null
}
start_bouncer "$pooled" pooled.ini pg
start_bouncer "$noprep" noprep.ini pg
# A solo cluster's PgBouncer is named after it: nava-it-pgb-pooled-<id>-s<n>
# fronts nava-it-pg-<id>-s<n> (TICK-1228).
for b in $solo_bouncers; do start_bouncer "$b" pooled.ini "nava-it-pg-${b#nava-it-pgb-pooled-}"; done

pkgs=$(grep -rl --include='*_test.go' '^//go:build integration' cmd internal tools 2>/dev/null |
    xargs -n 1 dirname | sort -u | sed 's|^|./|' |
    # The isolation suite needs its own cluster and PgBouncer: make isolation.
    grep -v '^\./internal/tenancy/isolation$')
echo "integration packages ($NAVA_TEST_PG_IMAGE):" $pkgs
# The limit in force, so a timeout can be read against it (TICK-1100).
echo "integration: go test -timeout $timeout"
# Compile every test binary, and the log printer, while the clusters start;
# -run '^$' runs nothing.
# shellcheck disable=SC2086
fgrun go test -tags integration -count=1 $cover -run '^$' $pkgs >/dev/null
fgrun go run ./tools/ci/testlog warm-up </dev/null

# Gate on each container's health check (postgres: TCP, since the image's
# init server listens on the socket only, so a TCP answer means the real
# server is up). A container that is gone, has exited or is unhealthy fails
# at once: polling a removed one only repeats "No such object" until the
# deadline (TICK-182).
deadline=$(( $(date +%s) + 120 ))
for c in "$name" $shard_pgs $solo_pgs $bouncers $solo_bouncers; do
    while :; do
        st=$(docker inspect -f '{{.State.Status}} {{.State.Health.Status}}' "$c" 2>/dev/null) || {
            echo "integration: container $c of run $id vanished: something outside this run removed it" \
                "(a run with the same NAVA_IT_ID, make reap-integration, or a manual docker rm)" >&2
            exit 1
        }
        case $st in
            "running healthy") break ;;
            "running unhealthy" | exited* | dead*)
                docker logs "$c" 2>&1 | tail -n 50
                echo "integration: container $c is $st" >&2
                exit 1 ;;
        esac
        [ "$(date +%s)" -lt "$deadline" ] || { docker logs "$c"; echo "$c not healthy within 120s" >&2; exit 1; }
        sleep 1
    done
done
echo "integration: clusters healthy after $(( $(date +%s) - t0 ))s"
hostport() { docker port "$1" 5432/tcp | head -n 1 | sed 's/.*://'; }
pg_url() { echo "postgres://pgadmin:test-only@127.0.0.1:$(hostport "$1")/postgres"; }
NAVA_TEST_PG_URL=$(pg_url "$name")
# The role and database nava_it_pool are created by the load test itself.
NAVA_TEST_PGBOUNCER_URL="postgres://nava_it_pool:test-only-pool@127.0.0.1:$(hostport "$pooled")/nava_it_pool"
NAVA_TEST_PGBOUNCER_NOPREP_URL="postgres://nava_it_pool:test-only-pool@127.0.0.1:$(hostport "$noprep")/nava_it_pool"
export NAVA_TEST_PG_URL NAVA_TEST_PGBOUNCER_URL NAVA_TEST_PGBOUNCER_NOPREP_URL

# -v: the PgBouncer load test logs its SHOW POOLS / SHOW STATS evidence (T06).
if [ "$shards" -eq 0 ]; then
    # -p 1: the packages share the cluster's roles.
    # shellcheck disable=SC2086
    fgrun go test -tags integration -p 1 -count=1 -timeout "$timeout" $cover ${covdir:+"-coverprofile=$covdir/all.out"} -v "$@" $pkgs
    covmerge
    exit 0
fi

# Three groups run at the same time:
#   dbtest  its top-level tests dealt round-robin over the shard clusters
#   shared  the other packages that use the shared cluster or its PgBouncers,
#           -p 1 since they create the same roles; aitest.Migrated reads
#           NAVA_TEST_PG_URL for its callers
#   own     the packages that use neither (health starts its own container).
#           They run without the URLs, so a package that is sorted wrongly
#           fails instead of dropping the shared group's roles (TICK-1354)
# and one group per NAVA_IT_SOLO package, on its own cluster.
shared=""
own=""
for p in $pkgs; do
    [ "$p" = ./internal/db/dbtest ] && continue
    case " $solo " in *" $p:"*) continue ;; esac
    if grep -q -e NAVA_TEST_PG_URL -e NAVA_TEST_PGBOUNCER -e 'aitest\.Migrated(' "$p"/*_test.go; then shared="$shared $p"; else own="$own $p"; fi
done
# TestCommitCheckBudget is not dealt to a shard: it measures absolute µs
# (report-only review thresholds, ADR-004-E4) and wants a runner with
# nothing beside it, so the ci.yml job
# commit-check-budget runs it alone (scripts/ci/commit-check-budget.sh,
# TICK-509). A run with go test arguments (no shards) still runs it if -run
# names it. TestP511CommitCheckPooledSession goes there too (TICK-641): a
# timing ratio, not meaningful on a saturated shared host.
tests=$(go test -tags integration -list . ./internal/db/dbtest | grep '^Test' | grep -vx -e 'TestCommitCheckBudget' -e 'TestP511CommitCheckPooledSession')
total=$(echo "$tests" | wc -l | tr -d ' ')
echo "part $part; dbtest: $total tests over $(echo $shard_pgs | wc -w | tr -d " ") clusters; shared cluster:$shared; solo clusters:$solo; own cluster:$own"

# run <group> <go test arguments>: in the background. The output streams to
# the log as it arrives, each line prefixed with [<group>] (tools/ci/testlog),
# so a cancelled step still shows it (TICK-225), and the -json stream is kept
# in $logs/<group> for the checks below. go test writes into a FIFO the
# printer reads, so $! is go test itself: wait gets its exit code and stop
# kills it, after which the printer reads EOF and ends.
run() {
    l=$1
    shift
    mkfifo "$pipes/$l"
    tee "$logs/$l" <"$pipes/$l" | go run ./tools/ci/testlog "$l" &
    printers="$printers $!:$l"
    # shellcheck disable=SC2086
    go test -tags integration -count=1 -timeout "$timeout" $cover ${covdir:+"-coverprofile=$covdir/$l.out"} -json "$@" >"$pipes/$l" 2>&1 &
    procs="$procs $!:$l"
}
i=1
for c in $shard_pgs; do
    # Tests i, i+shards, i+2*shards, ... of the sorted list.
    sel=$(echo "$tests" | awk -v n="$shards" -v i="$i" 'NR % n == i % n' | paste -s -d '|' -)
    NAVA_TEST_PG_URL=$(pg_url "$c") run "dbtest-$i" -run "^($sel)\$" ./internal/db/dbtest
    i=$((i + 1))
done
# solo_env <cluster> <command>: runs it with NAVA_TEST_PG_URL on that cluster
# and, when the cluster has a PgBouncer of its own, NAVA_TEST_PGBOUNCER_URL on
# that PgBouncer; otherwise the shared PgBouncer URLs are unset, so a solo
# package can never reach the shared cluster's roles (TICK-1228).
solo_env() {
    c=$1
    shift
    sb="nava-it-pgb-pooled-${c#nava-it-pg-}"
    # Set and restore rather than a VAR=value prefix: whether a prefix on a
    # function call outlives it differs between dash and bash's POSIX mode.
    keep_pg=$NAVA_TEST_PG_URL keep_b=$NAVA_TEST_PGBOUNCER_URL keep_n=$NAVA_TEST_PGBOUNCER_NOPREP_URL
    NAVA_TEST_PG_URL=$(pg_url "$c")
    NAVA_TEST_PGBOUNCER_URL=""
    NAVA_TEST_PGBOUNCER_NOPREP_URL=""
    case " $solo_bouncers " in *" $sb "*)
        NAVA_TEST_PGBOUNCER_URL="postgres://nava_it_pool:test-only-pool@127.0.0.1:$(hostport "$sb")/nava_it_pool" ;;
    esac
    "$@"
    NAVA_TEST_PG_URL=$keep_pg NAVA_TEST_PGBOUNCER_URL=$keep_b NAVA_TEST_PGBOUNCER_NOPREP_URL=$keep_n
}
# shellcheck disable=SC2086
set -- $solo_pgs
solo_groups=""
# elsewhere: the tests of a split package that the other half runs, for
# suiteran below.
elsewhere=""
[ "$part" = rest ] || for e in $solo; do
    p=${e%%:*}
    r=${e##*:}
    n=${e#*:}
    n=${n%:*}
    echo "$pkgs" | grep -qx "$p" || { echo "NAVA_IT_SOLO: $p has no integration tests" >&2; exit 1; }
    # The groups are named after the package's last element: solo-server-1,
    # solo-server-2, ..., or solo-schemabackfill alone with one shard.
    g="solo-${p##*/}"
    if [ "$n" -eq 1 ]; then
        solo_env "$1" run "$g" "$p"
        shift
        continue
    fi
    ptests=$(go test -tags integration -list . "$p" | grep -E '^(Test|Fuzz|Example)')
    echo "$g: $(echo "$ptests" | wc -l | tr -d ' ') tests in $n shards, this run has $r"
    ptotal=0
    k=1
    while [ "$k" -le "$n" ]; do
        sel=$(echo "$ptests" | awk -v n="$n" -v i="$k" 'NR % n == i % n')
        count=$(echo "$sel" | wc -l)
        sel=$(echo "$sel" | paste -s -d '|' -)
        if [ "$k" -lt "${r%-*}" ] || [ "$k" -gt "${r#*-}" ]; then
            elsewhere="$elsewhere${elsewhere:+|}$sel"
            k=$((k + 1))
            continue
        fi
        ptotal=$((ptotal + count))
        solo_env "$1" run "$g-$k" -run "^($sel)\$" "$p"
        shift
        k=$((k + 1))
    done
    solo_groups="$solo_groups $g:$ptotal"
done
if [ "$part" != solo ]; then
    # shellcheck disable=SC2086
    [ -z "$shared" ] || run shared -p 1 $shared
    # Last, so nothing after it needs the URLs.
    NAVA_TEST_PG_URL="" NAVA_TEST_PGBOUNCER_URL="" NAVA_TEST_PGBOUNCER_NOPREP_URL=""
    # shellcheck disable=SC2086
    [ -z "$own" ] || run own $own
fi

status=0
failed=""
for j in $procs; do
    wait "${j%%:*}" || { status=1; failed="$failed ${j#*:}"; }
done
for j in $printers; do
    wait "${j%%:*}" || { echo "integration: testlog failed for ${j#*:}" >&2; status=1; }
done
el=$(( $(date +%s) - t0 ))
echo "integration: tests done after ${el}s"
# Budget (TICK-1199, docs/quality/ci-pipeline.md "integration budget"): the
# job's alert line is 80 % of its 20 minutes, 960 s; the job spends about 45 s
# outside this script, so tests done after 900 s raise a warning on the run.
# Not a failure: the run is green, and the warning asks for a Performance
# pending issue to rebalance the groups. NAVA_IT_WARN_S: another job's line
# when its budget differs.
warn=${NAVA_IT_WARN_S:-900}
[ "$el" -le "$warn" ] || echo "::warning title=integration over budget::tests done after ${el}s, over the ${warn}s alert line; open a Performance pending issue, see docs/quality/ci-pipeline.md (TICK-1199)"
# The groups' output was streamed above; this repeats, per group, the package
# results and the output of every failed test, then checks that every
# registered isolation suite in these packages ran a test (tools/ci/suiteran,
# TICK-230): the groups are checked together, since a dbtest shard runs only
# some of the package's tests. A half has only some shards of a package, so it
# names the tests the other half runs (-skip, TICK-1890). Never its own tests
# with -run: a suite missing from go test -list would be expected by neither.
fgrun go run ./tools/ci/suiteran -tags integration ${elsewhere:+-skip "^($elsewhere)\$"} -in "$logs"/* || status=1
# Every dbtest test ran, exactly once over the shards.
if [ "$part" != solo ]; then
    ran=$(grep -h '"Action":"run"' "$logs"/dbtest-* | grep -vc '"Test":"[^"]*/' || true)
    echo "dbtest: $ran of $total top-level tests ran"
    [ "$ran" -eq "$total" ] || { echo "dbtest: the shards ran $ran tests, want $total" >&2; status=1; }
fi
# Every sharded solo package's test ran, exactly once over its shards, and
# each shard's package time, so the headroom under -timeout is in the log.
for gt in $solo_groups; do
    g=${gt%:*}
    ran=$(grep -h '"Action":"run"' "$logs/$g"-* | grep -vc '"Test":"[^"]*/' || true)
    echo "$g: $ran of ${gt#*:} top-level tests ran"
    [ "$ran" -eq "${gt#*:}" ] || { echo "$g: the shards ran $ran tests, want ${gt#*:}" >&2; status=1; }
    for f in "$logs/$g"-*; do
        el=$(grep -h '"Action":"\(pass\|fail\)"' "$f" | grep -v '"Test":' | sed -n 's/.*"Elapsed":\([0-9.]*\).*/\1/p' | tail -n 1)
        echo "${f##*/}: package time ${el:-unknown}s of $timeout"
    done
done
[ "$status" -eq 0 ] || echo "integration: failed groups:$failed" >&2
covmerge || status=1
exit "$status"
