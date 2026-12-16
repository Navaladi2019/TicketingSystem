#!/bin/sh
# make temporal-server-test-integration (TICK-1587, ADR-020): the temporal-server
# module's `//go:build integration` tests against a throwaway PostgreSQL that
# this script starts and removes, also on failure. Needs Docker. Its own script
# because the module has its own go.mod, so test-integration.sh cannot run it.
# Extra arguments go to `go test`.
set -eu
cd "$(dirname "$0")/../.."

# The image tag comes from the `postgres` row of docs/pins.md, never from here.
tag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$tag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
image="postgres:$tag"

# The name and labels of test-integration.sh, so make reap-integration and the
# self-hosted cleanup find a container that a killed run left.
id=$$$(od -An -N2 -tu2 /dev/urandom | awk '{printf "%05d", $1}')
name="nava-it-pg-$id"
gopid=""
trap 'docker rm -fv "$name" >/dev/null 2>&1 || true' EXIT
trap '[ -z "$gopid" ] || kill "$gopid" 2>/dev/null || true; exit 130' INT
trap '[ -z "$gopid" ] || kill "$gopid" 2>/dev/null || true; exit 143' TERM

sh scripts/ci/pull-images.sh "$image"
# max_connections: one server opens up to 4 x (20 + 10) connections.
docker run -d --name "$name" \
    --label "nava.ci.run=nava-it-$id" --label "nava.ci.owner=${COMPOSE_PROJECT_NAME:-none}" \
    -e POSTGRES_USER=temporal -e POSTGRES_PASSWORD=test-only -e POSTGRES_DB=postgres \
    -p 127.0.0.1::5432 "$image" \
    -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=300 >/dev/null
deadline=$(($(date +%s) + 120))
# Over TCP: the image's init server listens on the socket only.
until docker exec "$name" pg_isready -q -h 127.0.0.1 -U temporal -d postgres; do
    [ "$(date +%s)" -lt "$deadline" ] || { docker logs "$name" >&2; echo "$name not ready within 120s" >&2; exit 1; }
    sleep 1
done

NAVA_TEST_TEMPORAL_PG_ADDR=$(docker port "$name" 5432/tcp | head -n 1)
TEMPORAL_DB_PASSWORD=test-only
export NAVA_TEST_TEMPORAL_PG_ADDR TEMPORAL_DB_PASSWORD
# Only the tests of the tagged files: temporal-server-test runs the others.
run=$(sed -n 's/^func \(Test[A-Za-z0-9_]*\)(.*/\1/p' temporal-server/cmd/server/*_integration_test.go | paste -s -d '|' -)
[ -n "$run" ] || { echo "no integration tests in temporal-server/cmd/server" >&2; exit 1; }
# In the background, so a signal reaches the trap at once.
go run ./tools/ci/suiteran -tags integration -run "^($run)\$" -- \
    go -C temporal-server test -json -tags integration -count=1 -timeout 8m -run "^($run)\$" "$@" ./cmd/server &
gopid=$!
wait "$gopid"
