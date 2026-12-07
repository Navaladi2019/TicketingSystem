#!/bin/sh
# TICK-1291 harness, reused by TICK-1292: run-kit.sh steps 1-3 only (fresh stack, setup, 400k seed), then
# flag priority and due_at (S21.8) and wait until both filters answer 200.
# Run from the repository root. No Bruno folder, no p95 cells.
set -eu
MSYS_NO_PATHCONV=1; export MSYS_NO_PATHCONV
set -a; . ./.env; set +a
export COMPOSE_PROJECT_NAME NAVA_IMAGE_TAG=${NAVA_IMAGE_TAG:-s21}
OUT=$1; mkdir -p "$OUT"
T=docs/acceptance/S21/tools
psqlf() { docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"; }
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }
echo "1. fresh stack $(git rev-parse HEAD) $(stamp)"
make dev-ca
docker compose down -v
docker compose up -d --build --wait
env -u MSYS_NO_PATHCONV sh docs/acceptance/guide/tools/seed.sh
echo "2. setup $(stamp)"
node "$T/kit.mjs" setup "$OUT"
i=0
until [ "$(psqlf -At -c "SELECT count(*) FROM record_index_fields f JOIN entity_definitions d ON d.tenant_id = f.tenant_id AND d.id = f.entity_definition_id WHERE f.tenant_id = '00000000-0000-4000-8000-0000000000a1' AND d.key = 'incident'" < /dev/null | tr -d '\r ')" = 0 ]; do
  i=$((i+1)); [ $i -gt 120 ] && { echo "unflag not done" >&2; exit 1; }; sleep 2; done
echo "3. seed $(stamp)"
psqlf < "$T/seed.sql" > "$OUT/seed.txt"
psqlf < "$T/expect.sql" | grep '^s21_' > "$OUT/expect.txt"
echo "4. flag + backfill $(stamp)"
node "$(dirname "$0")/flag.mjs"
echo "ready $(stamp)"
psqlf -c "VACUUM (ANALYZE) rfv_num" -c "VACUUM (ANALYZE) rfv_ts" -c "ANALYZE records" < /dev/null
{ git rev-parse HEAD; docker compose exec -T postgres postgres --version; docker info --format 'docker: {{.NCPU}} CPUs, {{.MemTotal}} bytes, {{.ServerVersion}}'; } > "$OUT/build.txt"
