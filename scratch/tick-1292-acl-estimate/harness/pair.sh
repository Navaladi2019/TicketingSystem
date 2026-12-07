#!/bin/sh
# TICK-1292: one more without/with pair on the same stack (EXPLAIN 10 reps + cell loop), after arms.sh.
set -eu
MSYS_NO_PATHCONV=1; export MSYS_NO_PATHCONV
set -a; . ./.env; set +a
OUT=$1; H=$(dirname "$0")
psqlf() { docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"; }
host() { echo "== host $(date -u +%Y-%m-%dT%H:%M:%SZ)"; docker stats --no-stream --format '{{.Name}} {{.CPUPerc}}' | sort -t' ' -k2 -rn | head -6; }
arm() { A=$1; host > "$OUT/host-$A.txt"; psqlf < "$OUT/explain.sql" > "$OUT/explain-$A.txt" 2>&1; python "$H/times.py" "$OUT/explain-$A.txt" > "$OUT/times-$A.txt"; node "$H/load.mjs" > "$OUT/load-$A.txt"; host >> "$OUT/host-$A.txt"; }
psqlf -c "DROP STATISTICS records_acl_group_mcv" -c "ANALYZE records" < /dev/null
arm without3
psqlf -c "CREATE STATISTICS records_acl_group_mcv (mcv) ON tenant_id, entity_definition_id, assignment_group_id FROM records" -c "ANALYZE records" < /dev/null
arm with3
