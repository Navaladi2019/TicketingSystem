#!/usr/bin/env bash
# Two booking attempts at once. Run from this folder: bash concurrent.sh > concurrent.output.txt 2>&1
# Attempt 1 books and holds its transaction open for 1 s; attempt 2 starts meanwhile.
set -u
N=adr024e2-$$; docker run -d --rm --name $N -e POSTGRES_PASSWORD=x postgres:16.10 >/dev/null
trap 'docker stop $N >/dev/null' EXIT
q() { docker exec -i $N psql -h 127.0.0.1 -U postgres -X -q -A -t "$@"; }
for i in $(seq 40); do q -c 'SELECT 1' >/dev/null 2>&1 && break; sleep 1; done
q < booking.sql >/dev/null
# the same function, but it reads the old step without the lock
q -c "SELECT pg_get_functiondef('book'::regproc)" | sed -e 's/public.book(/public.book_nolock(/' -e 's/ FOR UPDATE//' | q
for f in book book_nolock; do for from in NULL "'P'"; do
  id="$f-$from"; id=${id//\'/}
  q -c "INSERT INTO workflow_ref (id, step_id, walk_step_id, walk_scheduled_at, walk_attempt) SELECT '$id', $from, $from, 1, 1"
  { echo "BEGIN; SELECT 'attempt 1: ' || $f('$id', $from, 'S', 10, 1, true); SELECT pg_sleep(1); COMMIT;" | q | grep attempt; } & sleep 0.4
  echo "== $id"; q -c "SELECT 'attempt 2: ' || $f('$id', $from, 'S', 10, 2, true)"; wait
  q -c "SELECT 'executions: ' || count(*) FROM app_execution WHERE run_id = '$id'"
done; done
