#!/bin/sh
# make agent-temporal-test (TICK-1354): the agent host's tests that a fake
# Temporal server can't decide (internal/ai/agent/adkhost/*server_test.go), on a
# real server of the pinned version. Starts a throwaway PostgreSQL for the tests,
# a second one for Temporal, because the tests recreate every database of
# theirs, and Temporal; removes them, also on failure. Needs Docker.
# With NAVA_TEST_PG_URL and NAVA_TEST_TEMPORAL_ADDR set it uses those servers
# and starts nothing (docs/architecture/agent-host.md says how they must be set up).
# Extra arguments go to `go test`.
set -eu
cd "$(dirname "$0")/../.."

gopid=""
tests() {
    # In the background, so a signal reaches the trap at once.
    go run ./tools/ci/suiteran -tags integration,temporalserver -run '^TestServer' -- \
        go test -json -tags integration,temporalserver -run '^TestServer' -count=1 -timeout 12m "$@" ./internal/ai/agent/adkhost &
    gopid=$!
    wait "$gopid"
}
if [ -n "${NAVA_TEST_PG_URL:-}" ] && [ -n "${NAVA_TEST_TEMPORAL_ADDR:-}" ]; then
    tests "$@"
    exit
fi

# The image tags come from docs/pins.md, never from here.
pin() {
    tag=$(sed -n "s|^. \`$1\` . \([^ |]*\) .*|\1|p" docs/pins.md | head -n 1)
    [ -n "$tag" ] || { echo "no $1 row in docs/pins.md" >&2; exit 1; }
    echo "$1:$tag"
}
pg=$(pin postgres)
temporal=$(pin temporalio/auto-setup)

# The name and labels of test-integration.sh, so make reap-integration and the
# self-hosted cleanup find what a killed run left.
id=$$$(od -An -N2 -tu2 /dev/urandom | awk '{printf "%05d", $1}')
name="nava-it-agent-$id"
trap 'docker rm -fv "$name-temporal" "$name-tpg" "$name-pg" >/dev/null 2>&1 || true; docker network rm "$name" >/dev/null 2>&1 || true' EXIT
trap '[ -z "$gopid" ] || kill "$gopid" 2>/dev/null || true; exit 130' INT
trap '[ -z "$gopid" ] || kill "$gopid" 2>/dev/null || true; exit 143' TERM
run="nava.ci.run=nava-it-$id"
owner="nava.ci.owner=${COMPOSE_PROJECT_NAME:-none}"

# until_ok <container> <command...> repeats the command until it succeeds.
until_ok() {
    c=$1
    shift
    deadline=$(($(date +%s) + 120))
    until "$@" >/dev/null 2>&1; do
        [ "$(date +%s)" -lt "$deadline" ] || { docker logs --tail 50 "$c" >&2; echo "$c not ready within 120s" >&2; exit 1; }
        sleep 1
    done
}

sh scripts/ci/pull-images.sh "$pg" "$temporal"
docker network create --label "$run" --label "$owner" "$name" >/dev/null
for p in pg tpg; do
    docker run -d --name "$name-$p" --network "$name" --label "$run" --label "$owner" \
        -e POSTGRES_PASSWORD=test-only -p 127.0.0.1::5432 "$pg" \
        -c fsync=off -c synchronous_commit=off -c full_page_writes=off -c max_connections=200 >/dev/null
done
for p in pg tpg; do
    # Over TCP: the image's init server listens on the socket only.
    until_ok "$name-$p" docker exec "$name-$p" pg_isready -q -h 127.0.0.1 -U postgres
done

# A run of the interpreter continues as new soon: the default is 4096 events. The
# path is relative to /etc/temporal, because Git Bash would rewrite a full one.
docker create --name "$name-temporal" --network "$name" --label "$run" --label "$owner" -p 127.0.0.1::7233 \
    -e DB=postgres12 -e DB_PORT=5432 -e POSTGRES_SEEDS="$name-tpg" -e POSTGRES_USER=postgres -e POSTGRES_PWD=test-only \
    -e DEFAULT_NAMESPACE=nava -e SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES=true \
    -e DYNAMIC_CONFIG_FILE_PATH=agent-temporal-test.yaml "$temporal" >/dev/null
docker cp scripts/ci/agent-temporal-test.yaml "$name-temporal:/etc/temporal/agent-temporal-test.yaml" >/dev/null
docker start "$name-temporal" >/dev/null
# The server listens on the container's own address.
operator() {
    docker exec "$name-temporal" sh -c 'temporal operator "$@" --address "$(hostname -i):7233"' sh "$@"
}
attribute_is_there() { operator search-attribute list --namespace nava | grep -q NavaTenantId; }
until_ok "$name-temporal" operator namespace describe --namespace nava
until_ok "$name-temporal" operator search-attribute create --namespace nava --name NavaTenantId --type Keyword
until_ok "$name-temporal" attribute_is_there

NAVA_TEST_PG_URL="postgres://postgres:test-only@$(docker port "$name-pg" 5432/tcp | head -n 1)/postgres?sslmode=disable"
NAVA_TEST_TEMPORAL_ADDR=$(docker port "$name-temporal" 7233/tcp | head -n 1)
export NAVA_TEST_PG_URL NAVA_TEST_TEMPORAL_ADDR
tests "$@"
