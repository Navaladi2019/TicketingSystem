#!/bin/sh
# SP-1: how many waiting rows of ONE tenant nava-relay starts in Temporal per
# second. The real nava-relay, PgBouncer and Temporal of compose.yaml, in a
# project of their own; no nava-worker, so nothing runs what it starts.
#   sh relay.sh build            the images and dev certificates, before the slot
#   sh relay.sh ROWS OUTDIR      ROWS over 100 only in the CPU slot (NAVA_SP1_SLOT=1)
# The rows are of kind nava.interpreter, because Temporal's authorizer doesn't
# know nava.app yet. The relay does the same for both: claim, check, start, settle.
# Env: SP1_SRC (this checkout), SP1_REPS (3), NAVA_IMAGE_TAG (sp1), BENCH_KEEP=1.
set -eu
here=$(cd "$(dirname "$0")" && pwd)
rows=$1
if [ "$rows" = build ]; then rows=0; else out=$(cd "$2" && pwd); fi
[ "$rows" -le 100 ] || [ "${NAVA_SP1_SLOT:-}" = 1 ] || { echo "more than 100 rows need the CPU slot" >&2; exit 1; }
cd "${SP1_SRC:-$here/../..}"
NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-sp1}
COMPOSE_PROJECT_NAME=nava-sp1-relay
MSYS_NO_PATHCONV=1
export NAVA_IMAGE_TAG COMPOSE_PROJECT_NAME MSYS_NO_PATHCONV
overlay=$here/compose.relay.yaml
if command -v cygpath >/dev/null 2>&1; then overlay=$(cygpath -m "$overlay"); fi
dc() { docker compose -f compose.yaml -f "$overlay" "$@"; }
# shellcheck disable=SC2016 # expands in the container
sql() { dc exec -T postgres sh -c 'PGPASSWORD=$(cat "$POSTGRES_PASSWORD_FILE") exec psql -X -qAt -v ON_ERROR_STOP=1 -U pgadmin -d nava "$@"' psql "$@"; }
if [ "$1" = build ]; then
    # One after the other: together they need more memory than 8 GB may have.
    for image in db-roles temporal-server otel-collector nava-relay; do
        dc build "$image"
        # A packed copy has a machine of its own, with little disk.
        if [ "${SP1_PACKED:-0}" = 1 ]; then docker builder prune -af >/dev/null; fi
    done
    dc pull -q postgres pgbouncer # not a download in the slot
    if [ ! -f deploy/compose/certs/ca.pem ]; then
        golang=$(sed -n 's/^FROM \([^ ]*golang:[^ ]*\) AS build$/\1/p' temporal-server/Dockerfile)
        dir=$(pwd)
        if command -v cygpath >/dev/null 2>&1; then dir=$(cygpath -m "$dir"); fi
        docker run --rm --cpus=4 -e GOFLAGS=-buildvcs=false -e GOTOOLCHAIN=local -v nava-sp1-gomod:/go/pkg/mod -v nava-sp1-gocache:/root/.cache/go-build \
            -v "$dir:/src" -w /src/temporal-server "$golang" \
            sh -c "go run ./cmd/devcerts -installation -unlisted -out ../deploy/compose/certs && chmod 755 ../deploy/compose/certs" # root made the folder; this user must see into it
    fi
    exit 0
fi
done_with() {
    if [ "${BENCH_KEEP:-0}" = 1 ]; then echo "kept: $COMPOSE_PROJECT_NAME"; else dc down -v --remove-orphans >/dev/null 2>&1 || true; fi
}
trap done_with EXIT
dc down -v --remove-orphans >/dev/null 2>&1 || true # what a cut left
: > "$out/relay.part"
[ -f deploy/compose/certs/ca.pem ] || { echo "run 'run.sh build' first" >&2; exit 1; }
dc --progress quiet up -d --wait --wait-timeout 600 nava-relay

# Superuser over the socket. One transaction, so the rows start waiting together.
insert() {
    sql -v rows="$1" -v tag="$2" <<'SQL'
INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, causation_id, payload)
SELECT x.id, md5('sp1 relay')::uuid, 'nava.interpreter', 'sp1:' || :'tag' || ':' || x.id, 'nava.interpreter:' || x.id, 1, x.id,
       jsonb_build_object('definition_version_id', gen_random_uuid(), 'record_id', gen_random_uuid())
FROM (SELECT (lpad(to_hex((extract(epoch FROM clock_timestamp()) * 1000)::bigint), 12, '0') || '7'
              || substr(replace(gen_random_uuid()::text, '-', ''), 14))::uuid AS id FROM generate_series(1, :rows)) x;
SQL
}
wait_for() { # tag, seconds
    end=$(($(date +%s) + $2))
    while [ "$(sql -c "SELECT count(*) FROM outbox WHERE dedupe_key LIKE 'sp1:$1:%' AND dispatched_at IS NULL AND dead_at IS NULL")" -gt 0 ]; do
        [ "$(date +%s)" -lt "$end" ] || { echo "stopped waiting after $2 s: the line below counts what was started" >&2; return 0; }
        sleep 2
    done
}
insert 10 warm
wait_for warm 120
rep=1
while [ "$rep" -le "${SP1_REPS:-3}" ]; do
    insert "$rows" "r$rep"
    wait_for "r$rep" 1800
    # Rate: rows started after the first, over the time between first and last.
    sql -c "SELECT json_build_object('rep', $rep, 'rows', count(*), 'started', count(dispatched_at), 'dead', count(dead_at),
        'retried', count(*) FILTER (WHERE attempts > 1),
        'seconds', round(extract(epoch FROM max(dispatched_at) - min(dispatched_at)), 3),
        'rows_per_second', round((count(dispatched_at) - 1) / nullif(extract(epoch FROM max(dispatched_at) - min(dispatched_at)), 0), 1))
        FROM outbox WHERE dedupe_key LIKE 'sp1:r$rep:%'" | tee -a "$out/relay.part"
    rep=$((rep + 1))
done
mv "$out/relay.part" "$out/relay.jsonl"
