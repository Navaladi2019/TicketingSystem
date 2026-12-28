# review-locks.sh

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~sh
p="psql -U postgres -d postgres -qAt"
Z="tenant_id='00000000-0000-0000-0000-000000000000'"
# expiry and accept overlap; the accept began just before expires_at
round(){ id=$1; mode=$2
 $p -c "UPDATE ai_suggestion SET expires_at=clock_timestamp()+interval '700 ms' WHERE $Z AND id=$id" 
 LOCK="SELECT 1 FROM workflow_ref WHERE $Z AND id=$id FOR UPDATE; SELECT 1 FROM agent_run WHERE $Z AND id=$id AND closed_at IS NULL FOR UPDATE;"
 EXP="UPDATE ai_suggestion SET status='timed_out' WHERE $Z AND run_id=$id AND status='pending' AND expires_at<=now() RETURNING 'expired';"
 $p >/tmp/a 2>&1 <<<"BEGIN; $LOCK SELECT pg_sleep(1.6); UPDATE ai_suggestion SET status='accepted' WHERE $Z AND run_id=$id AND status='pending' AND expires_at>now() RETURNING 'accepted'; COMMIT;" &
 sleep 1
 if [ $mode = row_first ]; then $p >/tmp/b 2>&1 <<<"BEGIN; $EXP $LOCK COMMIT;"; else $p >/tmp/b 2>&1 <<<"BEGIN; $LOCK $EXP COMMIT;"; fi
 wait; echo "$mode: accept=[$(grep -oE 'accepted|deadlock detected' /tmp/a|tail -1)] expiry=[$(grep -oE 'expired|deadlock detected' /tmp/b|tail -1)] row=$($p -c "SELECT status FROM ai_suggestion WHERE $Z AND id=$id")"; }
for i in 10 12 14; do round $((i*1000)) row_first; done
for i in 16 18 20; do round $((i*1000)) run_first; done
# expiry holds the row, accept (in time by its own now()) holds the run and waits, then expiry wants the run
for i in 22 24 26; do id=$((i*1000)); $p -c "UPDATE ai_suggestion SET expires_at=clock_timestamp()+interval '500 ms' WHERE $Z AND id=$id"
L="SELECT 1 FROM workflow_ref WHERE $Z AND id=$id FOR UPDATE;"
$p >/tmp/a 2>&1 <<<"BEGIN; SELECT now(); SELECT pg_sleep(1.2); $L UPDATE ai_suggestion SET status='accepted' WHERE $Z AND id=$id AND status='pending' AND expires_at>now() RETURNING 'accepted'; COMMIT;" &
sleep .8; $p >/tmp/b 2>&1 <<<"BEGIN; UPDATE ai_suggestion SET status='timed_out' WHERE $Z AND id=$id AND status='pending' AND expires_at<=now() RETURNING 'expired'; SELECT pg_sleep(.9); $L COMMIT;"; wait
echo "expiry row first, accept 2nd: accept=[$(grep -oE 'accepted|deadlock detected' /tmp/a|tail -1)] expiry=[$(grep -oE 'expired|deadlock detected' /tmp/b|tail -1)]"; done
~~~~
