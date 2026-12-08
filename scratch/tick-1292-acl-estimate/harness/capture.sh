#!/bin/sh
# TICK-1291 harness, reused by TICK-1292: statement log of the AND cell (50 requests each, one client).
set -eu
MSYS_NO_PATHCONV=1; export MSYS_NO_PATHCONV
set -a; . ./.env; set +a
OUT=$1
psqlf() { docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"; }
node "$(dirname "$0")/probe.mjs" 20 > "$OUT/warm.txt"
psqlf -c "ALTER SYSTEM SET log_min_duration_statement = 0" -c "SELECT pg_reload_conf()" < /dev/null
sleep 2
since=$(date -u +%Y-%m-%dT%H:%M:%SZ)
node "$(dirname "$0")/probe.mjs" 50 | tee "$OUT/probe-logged.txt"
psqlf -c "ALTER SYSTEM RESET log_min_duration_statement" -c "SELECT pg_reload_conf()" < /dev/null
docker compose logs --no-log-prefix --since "$since" postgres > "$OUT/statements.log" 2>&1
node "$(dirname "$0")/probe.mjs" 50 | tee "$OUT/probe-unlogged.txt"
