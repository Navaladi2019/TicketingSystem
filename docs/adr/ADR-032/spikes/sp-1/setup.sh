#!/bin/sh
# The container of SP-1: PostgreSQL 16.10 with the repo's own migrations in
# nava and nava_empty, and the runner. From the repo's root, needs Docker, Go:
#   sh docs/adr/ADR-032/spikes/sp-1/setup.sh nava-sp1-pg
# Then: load.sh <container> 800000, scored.sh, quietcells.sh. Remove it with
# docker rm -fv <container>.
set -eu
export MSYS_NO_PATHCONV=1
docker run -d --name "$1" --cpus 8 --memory 8g --shm-size=3g -p 127.0.0.1::5432 -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench \
    postgres:16.10 -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB -c max_connections=200 -c track_io_timing=on
until docker exec "$1" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
PGPORT=$(docker port "$1" 5432/tcp | head -n 1 | sed 's/.*://'); PGHOST=127.0.0.1; PGPASSWORD=bench
export PGPORT PGHOST PGPASSWORD
for r in NAVA_MIGRATOR NAVA_APP NAVA_WORKER NAVA_RELAY NAVA_PURGE NAVA_ONBOARD NAVA_GROUPSYNC NAVA_AUDIT_READER NAVA_TENANT_LIST \
    NAVA_PORTAL NAVA_ERASURE NAVA_BACKUP NAVA_REKEY KEYCLOAK TEMPORAL PGBOUNCER_AUTH; do export "DBROLES_PASSWORD_$r=bench"; done
go build -o bin/nava-db ./cmd/nava-db
PGUSER=pgadmin PGDATABASE=postgres ./bin/nava-db roles
PGUSER=nava_migrator ./bin/nava-db migrate
docker exec "$1" psql -X -q -U pgadmin -d postgres -c 'CREATE DATABASE nava_empty TEMPLATE nava STRATEGY file_copy'
CGO_ENABLED=0 GOOS=linux go build -tags perf -o bin/sp1-runner docs/adr/ADR-032/spikes/sp-1/runner/main.go
docker cp bin/sp1-runner "$1:/tmp/runner"
