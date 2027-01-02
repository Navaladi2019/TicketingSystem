#!/bin/bash
# Runs inside the container. Correctness only; no timings.
cd "$(dirname "$0")"; export PGUSER=postgres PGDATABASE=postgres
load() { psql -qAt -c 'DROP SCHEMA public CASCADE; CREATE SCHEMA public' 2>/dev/null; psql -qAt -f schema.sql; }
spread() { psql -qAt -c "SELECT 'asks per person: ' || string_agg(n::text, ' ' ORDER BY n DESC) FROM (SELECT p.id, count(a.request_id) n FROM person p LEFT JOIN approval_asked a ON a.principal_id = p.id AND a.ended_at IS NULL GROUP BY p.id) s"; }
burst() { echo "SELECT ask('$1', $2, $3);" > ask.sql; pgbench -n -c 10 -j 2 -t $4 -f ask.sql > out.txt 2> err.txt; echo "$1, $2 per request, lock $3, $((10 * $4)) requests from 10 sessions: $(grep 'failed transactions' out.txt | head -1)"; spread; }
load; burst least_busy 1 false 5
load; burst least_busy 1 true 5
load; burst least_busy 2 true 5
load; burst take_turns 1 false 5
load; burst take_turns 1 true 5
load; echo "SELECT ask('least_busy', 1, true);" > ask.sql; echo "SELECT decide();" > decide.sql; echo "SELECT ask('take_turns', 1, true);" > turn.sql
pgbench -n -c 10 -j 2 -t 50 --verbose-errors -f ask.sql@2 -f turn.sql@1 -f decide.sql@2 > out.txt 2> err.txt
echo "asks and decisions together, 500 transactions: $(grep 'failed transactions' out.txt | head -1), $(grep -c deadlock err.txt) deadlocks"
load; psql -qAt -f list.sql
