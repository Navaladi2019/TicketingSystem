#!/bin/sh
# S21d criterion 1 settle step (TICK-1248). Criterion 1 is scored on a settled
# table: the side-table cells (S21d.7) run on one, so the slot cells (S21d.13)
# must too. Right after the 400k-row promote sweep reaches `ready`, autovacuum
# cleans up the sweep's dead tuples, and a cell timed then measures that
# clean-up, not the read path (run 3: no-filter control p95 89 ms against 47).
#
# S21d.13 calls this script after its unscored at-ready readings and before the
# scored cells:
#   1. records' n_live_tup / n_dead_tup before;
#   2. VACUUM (ANALYZE) records;
#   3. waits until pg_stat_activity has shown no autovacuum worker for
#      S21D_SETTLE_QUIET_SECONDS (60) in a row, at most S21D_SETTLE_CAP_SECONDS
#      (900) from the start of this step;
#   4. n_live_tup / n_dead_tup after, and the time it took.
# Writes $EV/settle.txt. Its last line, also the last stdout line, is
# "settle: settled ..." or "settle: contended ..." (cap hit: the scored cells
# still run, but criterion 1 is not scored and run-kit.sh marks the run VOID).
# Exit 0 in both cases; non-zero only when the database cannot be reached.
#
# Usage, from anywhere, with the kit's stack up:
#   sh docs/acceptance/S21d/tools/settle.sh
set -eu
cd "$(dirname "$0")/../../../.."
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV
if [ -f .env ]; then set -a; . ./.env; set +a; fi
COMPOSE_PROJECT_NAME=${COMPOSE_PROJECT_NAME:-nava-s21d}
export COMPOSE_PROJECT_NAME
EV=${S21D_EVIDENCE:-docs/acceptance/S21d/evidence}
QUIET=${S21D_SETTLE_QUIET_SECONDS:-60}
CAP=${S21D_SETTLE_CAP_SECONDS:-900}
STEP=5
mkdir -p "$EV"
OUT="$EV/settle.txt"

psqlf() {
  docker compose exec -T postgres sh -c \
    'PGPASSWORD=$(cat /run/pg_superuser_password) psql -X -U pgadmin -d nava -v ON_ERROR_STOP=1 "$@"' sh "$@" < /dev/null
}
stamp() { date -u +%Y-%m-%dT%H:%M:%SZ; }
tuples() {
  psqlf -At -c "SELECT 'n_live_tup ' || n_live_tup || ', n_dead_tup ' || n_dead_tup
                       || ', last_autovacuum ' || coalesce(to_char(last_autovacuum AT TIME ZONE 'UTC', 'HH24:MI:SS'), '-')
                       || ', autovacuum_count ' || autovacuum_count
                  FROM pg_stat_user_tables WHERE relname = 'records'" | tr -d '\r'
}
workers() { # autovacuum workers now, one per line: "pid|query"
  psqlf -At -c "SELECT pid || '|' || left(query, 120) FROM pg_stat_activity WHERE backend_type = 'autovacuum worker' OR query LIKE 'autovacuum:%'" | tr -d '\r'
}

start=$(date +%s)
{
  echo "settle_started_at: $(stamp)"
  echo "quiet_needed_s: $QUIET, cap_s: $CAP"
  echo "records before: $(tuples)"
} > "$OUT"

t0=$(date +%s)
psqlf -q -c "VACUUM (ANALYZE) records" >/dev/null
echo "vacuum_analyze_s: $(( $(date +%s) - t0 ))" >> "$OUT"

# Wall-clock quiet window: it restarts whenever a sample shows a worker.
quiet_since=$(date +%s)
seen=0
state=contended
while :; do
  w=$(workers)
  if [ -n "$w" ]; then
    quiet_since=$(date +%s)
    seen=$((seen + 1))
    printf '%s\n' "$w" | sed "s/^/autovacuum at $(stamp): /" >> "$OUT"
  elif [ $(( $(date +%s) - quiet_since )) -ge "$QUIET" ]; then
    state=settled
    break
  fi
  if [ $(( $(date +%s) - start )) -ge "$CAP" ]; then break; fi
  sleep "$STEP"
done
took=$(( $(date +%s) - start ))
{
  echo "autovacuum_samples_busy: $seen"
  echo "records after: $(tuples)"
  echo "settle_ended_at: $(stamp)"
  echo "settle_s: $took"
  if [ "$state" = settled ]; then
    echo "settle: settled in $took s (no autovacuum worker for $QUIET s)"
  else
    echo "settle: contended (cap $CAP s hit; criterion 1 not scored)"
  fi
} >> "$OUT"
cat "$OUT"
