#!/bin/sh
# make isolation (T11, TICK-67): the tenant isolation suite
# (internal/tenancy/isolation) against a throwaway PostgreSQL and a PgBouncer
# in transaction mode that logs the runtime roles in with the real auth_query
# (scripts/ci/pgbouncer/isolation.ini). The suite rebuilds the roles and the
# platform database itself, seeds tenants A and B, and writes its report to
# ISOLATION_REPORT (default isolation-report.md at the repository root), the
# CI artifact, after every row, so a red or killed run still leaves one. Needs Docker. Extra arguments go to `go test`.
set -eu
cd "$(dirname "$0")/../.."

# Images from docs/pins.md, as scripts/ci/test-integration.sh reads them.
tag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$tag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
bouncer_tag=$(sed -n 's/^| `edoburu\/pgbouncer` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$bouncer_tag" ] || { echo "no edoburu/pgbouncer row in docs/pins.md" >&2; exit 1; }
# Git Bash would rewrite the container paths given to docker cp.
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV

# Pid plus a random suffix, and the labels, as test-integration.sh (TICK-182).
id=$$$(od -An -N2 -tu2 /dev/urandom | awk '{printf "%05d", $1}')
pg="nava-iso-pg-$id"
bouncer="nava-iso-pgb-$id"
net="nava-iso-net-$id"
labels="--label nava.ci.run=nava-iso-$id --label nava.ci.owner=${COMPOSE_PROJECT_NAME:-none}"
# INT and TERM stop the running go command and exit through the EXIT trap.
# Never `exec` the last command: exec drops the EXIT trap (TICK-185).
fgpid=""
# pwd -W: a path Go on Windows (Git Bash) can open.
NAVA_ISOLATION_REPORT="${ISOLATION_REPORT:-$(pwd -W 2>/dev/null || pwd)/isolation-report.md}"
export NAVA_ISOLATION_REPORT
# The suite rewrites the report after every row, so even a panic or a
# -timeout leaves one (TICK-1180). Remove a stale one first; if this run
# stops before the suite writes its own (vet, the containers), leave one
# that says so, so the artifact never silently shows an older run.
rm -f "$NAVA_ISOLATION_REPORT"
cleanup() {
    rc=$?
    # rm -v: the cluster's anonymous data volume too (TICK-641).
    docker rm -fv "$pg" "$bouncer" >/dev/null 2>&1 || true
    docker network rm "$net" >/dev/null 2>&1 || true
    if [ ! -s "$NAVA_ISOLATION_REPORT" ]; then
        printf '# Tenant isolation suite (T11)\n\nResult: **FAIL**. make isolation exited %s before the suite wrote a report (go vet, the containers or the go command failed); see the job log.\n' \
            "$rc" >"$NAVA_ISOLATION_REPORT" || true
    fi
}
trap cleanup EXIT
trap '[ -z "$fgpid" ] || kill "$fgpid" 2>/dev/null; exit 130' INT
trap '[ -z "$fgpid" ] || kill "$fgpid" 2>/dev/null; exit 143' TERM
# fgrun <command>: as in test-integration.sh, so a signal reaches the trap at once.
fgrun() { "$@" & fgpid=$!; wait "$fgpid"; }

# As test-integration.sh: pull with a bounded retry first (TICK-1233).
fgrun sh scripts/ci/pull-images.sh "postgres:$tag" "edoburu/pgbouncer:$bouncer_tag"
# shellcheck disable=SC2086
docker network create $labels "$net" >/dev/null
# Throwaway cluster, so no durability (as test-integration.sh).
# shellcheck disable=SC2086
docker run -d --name "$pg" --network "$net" --network-alias pg $labels \
    -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=test-only -e POSTGRES_INITDB_ARGS=--no-sync \
    --health-cmd 'pg_isready -h 127.0.0.1 -U pgadmin -d postgres' \
    --health-interval 1s --health-timeout 5s --health-retries 90 \
    -p 127.0.0.1::5432 "postgres:$tag" \
    -c fsync=off -c synchronous_commit=off -c full_page_writes=off >/dev/null
# shellcheck disable=SC2086
docker create --name "$bouncer" --network "$net" $labels \
    --health-cmd 'pg_isready -h 127.0.0.1 -p 5432' \
    --health-interval 1s --health-timeout 5s --health-retries 90 \
    -p 127.0.0.1::5432 "edoburu/pgbouncer:$bouncer_tag" >/dev/null
docker cp scripts/ci/pgbouncer/isolation.ini "$bouncer:/etc/pgbouncer/pgbouncer.ini"
docker cp scripts/ci/pgbouncer/isolation-userlist.txt "$bouncer:/etc/pgbouncer/userlist.txt"
docker start "$bouncer" >/dev/null

# Compile while the containers start (TestMain needs the cluster, so not
# go test -run '^$').
fgrun go vet -tags integration ./internal/tenancy/isolation

deadline=$(( $(date +%s) + 120 ))
for c in "$pg" "$bouncer"; do
    while :; do
        # Gone: fail at once, not after 120 s of "No such object" (TICK-182).
        st=$(docker inspect -f '{{.State.Health.Status}}' "$c" 2>/dev/null) ||
            { echo "isolation: container $c vanished: something outside this run removed it" >&2; exit 1; }
        [ "$st" != healthy ] || break
        [ "$(date +%s)" -lt "$deadline" ] || { docker logs "$c"; echo "$c not healthy within 120s" >&2; exit 1; }
        sleep 1
    done
done
hostport() { docker port "$1" 5432/tcp | head -n 1 | sed 's/.*://'; }
NAVA_TEST_PG_URL="postgres://pgadmin:test-only@127.0.0.1:$(hostport "$pg")/postgres"
NAVA_ISOLATION_PGBOUNCER_ADDR="127.0.0.1:$(hostport "$bouncer")"
export NAVA_TEST_PG_URL NAVA_ISOLATION_PGBOUNCER_ADDR

# With no extra arguments, tools/ci/suiteran (TICK-230) also fails the run
# when a registered isolation suite ran zero tests. Extra arguments (a -run
# filter) may leave a suite out on purpose, so they skip that check.
if [ $# -eq 0 ]; then
    fgrun go run ./tools/ci/suiteran -tags integration -v -- go test -tags integration -count=1 -json ./internal/tenancy/isolation
    exit 0
fi
fgrun go test -tags integration -count=1 -v ./internal/tenancy/isolation "$@"
