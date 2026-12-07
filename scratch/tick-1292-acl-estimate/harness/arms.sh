#!/bin/sh
# TICK-1292: on one seeded stack, measure the AND cell with records_acl_group_mcv
# (arm "with") and after DROP STATISTICS + ANALYZE (arm "without"), then put it back.
# Per arm: EXPLAIN (ANALYZE, BUFFERS) of the captured page statements (10 reps),
# then the kit's cell loop (8 clients, 40 req/s, 15 s, 3 reps) and the kit order.
set -eu
MSYS_NO_PATHCONV=1; export MSYS_NO_PATHCONV
set -a; . ./.env; set +a
OUT=$1; H=$(dirname "$0"); mkdir -p "$OUT"
psqlf() { docker compose exec -T postgres sh -c 'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@"; }
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }
host() { echo "== host $(stamp)"; docker stats --no-stream --format '{{.Name}} {{.CPUPerc}}' | sort -t' ' -k2 -rn | head -6; tasklist 2>/dev/null | grep -iE "^(go|golangci-lint|node)\.exe" | awk '{print $1}' | sort | uniq -c || true; }
# Capture the statements once (with the statistic present): the SQL text is the same in both arms.
sh "$H/capture.sh" "$OUT"
python "$H/parse.py" "$OUT/statements.log" > "$OUT/statements.txt"
python "$H/mkexplain.py" "$OUT/statements.log.samples.json" 10 > "$OUT/explain.sql"
arm() {
  A=$1; echo "== arm $A $(stamp)"
  host > "$OUT/host-$A.txt"
  psqlf -At -c "SELECT stxname FROM pg_statistic_ext WHERE stxname = 'records_acl_group_mcv'" < /dev/null > "$OUT/stat-$A.txt"
  psqlf < "$OUT/explain.sql" > "$OUT/explain-$A.txt" 2>&1
  python "$H/times.py" "$OUT/explain-$A.txt" > "$OUT/times-$A.txt"
  node "$H/load.mjs" > "$OUT/load-$A.txt"
  node "$H/kitorder.mjs" > "$OUT/kitorder-$A.txt"
  host >> "$OUT/host-$A.txt"
}
arm with
psqlf -c "DROP STATISTICS records_acl_group_mcv" -c "ANALYZE records" < /dev/null
arm without
psqlf -c "CREATE STATISTICS records_acl_group_mcv (mcv) ON tenant_id, entity_definition_id, assignment_group_id FROM records" -c "ANALYZE records" < /dev/null
arm with2
echo "done $(stamp)"
