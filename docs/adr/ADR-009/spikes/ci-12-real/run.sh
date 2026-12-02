#!/bin/sh
# CI-12 on the real stack (TICK-927, ADR-009 R1/R5/R9). Runs the perf-tagged
# TestCI12RealBackfill twice against a running `docker compose` stack: the
# pause controller at its start value, then at 0. Needs a CPU slot: about
# 4-6 cores for 45-60 min. Never part of task test or CI.
#
#   sh docs/adr/ADR-009/spikes/ci-12-real/run.sh            # both runs, 100k
#   CI12_N=20000 sh docs/adr/ADR-009/spikes/ci-12-real/run.sh   # a smaller dry run
#
# Results: docs/adr/ADR-009/spikes/ci-12-real/out/ci12-<label>.json and .log.
set -eu
cd "$(git rev-parse --show-toplevel)"
# Git Bash: keep container paths as written, and give docker a host path it
# can mount.
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
host=$(pwd -W 2>/dev/null || pwd)
out=docs/adr/ADR-009/spikes/ci-12-real/out
mkdir -p "$out"
project=${COMPOSE_PROJECT_NAME:-nava}
start_value=${CI12_PAUSE_START:-500ms}

CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go test -c -tags perf -o "$out/ci12.test" ./internal/schemabackfill/
git rev-parse HEAD > "$out/commit.txt"
docker compose ps --format '{{.Service}} {{.Image}} {{.Status}}' > "$out/stack.txt"
replicas=$(docker compose ps -q nava-worker | wc -l)
echo "nava-worker replicas: $replicas" >> "$out/stack.txt"

run() { # label pause
	NAVA_SCHEMA_BACKFILL_PAUSE_START=$2 docker compose up -d --no-deps --wait nava-worker
	docker run --rm --user 999:999 --network "${project}_internal" \
		-v "${project}_pgsocket:/var/run/postgresql" \
		-v "$host/$out:/out" \
		-v "$host/deploy/compose/certs:/certs:ro" \
		-e CI12_PG_URL="postgres://pgadmin:${PG_SUPERUSER_PASSWORD:-dev-only-superuser}@/nava?host=/var/run/postgresql" \
		-e CI12_APP_URL="postgres://nava_app:${NAVA_APP_DB_PASSWORD:-dev-only-app}@pgbouncer:5432/nava?sslmode=disable" \
		-e CI12_WORKER_URL="postgres://nava_worker:${NAVA_WORKER_DB_PASSWORD:-dev-only-worker}@pgbouncer:5432/nava?sslmode=disable" \
		-e CI12_TEMPORAL=temporal:7233 -e CI12_TEMPORAL_NAMESPACE=nava \
		-e CI12_TEMPORAL_CERT=/certs/nava-operator.pem -e CI12_TEMPORAL_KEY=/certs/nava-operator.key \
		-e CI12_TEMPORAL_CA=/certs/ca.pem \
		-e CI12_N="${CI12_N:-100000}" -e CI12_WRITERS="${CI12_WRITERS:-4}" \
		-e CI12_LABEL="$1" -e CI12_OUT=/out \
		-e CI12_TENANT="${CI12_TENANT:-}" -e CI12_BASELINE="${CI12_BASELINE:-2m}" -e CI12_AFTER="${CI12_AFTER:-1m}" \
		alpine:3.20 /out/ci12.test -test.run TestCI12RealBackfill -test.v -test.timeout 3h \
		2>&1 | tee "$out/ci12-$1.log"
}

if [ "${CI12_ONLY:-}" != "0" ]; then run "pause-$start_value" "$start_value"; fi
if [ "${CI12_ONLY:-}" != "start" ]; then run pause-0 0s; fi
# Leave the worker on its default again.
docker compose up -d --no-deps --wait nava-worker
