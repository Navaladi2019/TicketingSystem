# cases.sh

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~sh
#!/bin/bash
# Runs inside the postgres:16.10 container, after schema.sql in a new database.
q(){ psql -U postgres -d s -qAt -v ON_ERROR_STOP=1 -c "$1" 2>&1 | tail -1; }
bad=0
check(){ if [ "$2" == "$3" ]; then echo "ok   $1: $2"; else echo "BAD  $1: got [$2] want [$3]"; bad=1; fi; }
r=1000
new(){ # $1 = suggestion status, $2 = action status, $3 = expiry
  r=$((r+1)); psql -U postgres -d s -q -c "INSERT INTO workflow_ref(id) VALUES($r); INSERT INTO agent_run(id) VALUES($r); INSERT INTO agent_action VALUES($r,1,'${2:-staged}'); INSERT INTO ai_suggestion VALUES($r,1,'$1',clock_timestamp()+interval '${3:-1 hour}');"; }
echo "== A. every sequence of up to 3 proposals, times how the step ends"
psql -U postgres -d s -qAt -F ' | ' -v ON_ERROR_STOP=1 <<'S'
CREATE TABLE res(seq text[], ending text, got text);
DO $$
DECLARE k text[]; e text; r int := 0; i int; g text;
BEGIN
 FOR k IN SELECT '{}'::text[] UNION ALL SELECT ARRAY[a] FROM unnest('{ran,accepted,rejected}'::text[]) a
   UNION ALL SELECT ARRAY[a,b] FROM unnest('{ran,accepted,rejected}'::text[]) a, unnest('{ran,accepted,rejected}'::text[]) b
   UNION ALL SELECT ARRAY[a,b,c] FROM unnest('{ran,accepted,rejected}'::text[]) a, unnest('{ran,accepted,rejected}'::text[]) b, unnest('{ran,accepted,rejected}'::text[]) c
 LOOP FOREACH e IN ARRAY '{finished,timed_out,error}'::text[] LOOP
   r := r+1; INSERT INTO workflow_ref(id) VALUES(r); INSERT INTO agent_run(id) VALUES(r);
   FOR i IN 1..cardinality(k) LOOP
     INSERT INTO agent_action VALUES(r,i,CASE WHEN k[i]='rejected' THEN 'staged' ELSE 'applied' END);
     IF k[i]<>'ran' THEN INSERT INTO ai_suggestion VALUES(r,i,k[i],now()); END IF;
   END LOOP;
   IF e='timed_out' THEN INSERT INTO agent_action VALUES(r,9); INSERT INTO ai_suggestion VALUES(r,9,'timed_out',now()); END IF;
   g := finish(r, e='error'); INSERT INTO res VALUES(k,e,g);
 END LOOP; END LOOP;
END $$;
SELECT 'sequences tried: '||count(*) FROM res;
SELECT 'a proposal ran: '||('ran'=ANY(seq) OR 'accepted'=ANY(seq))||', one rejected: '||('rejected'=ANY(seq)), ending, string_agg(DISTINCT got,',') paths, count(*) FROM res GROUP BY 1,2 ORDER BY 2,1;
S
echo "== B. a repeat, and a decision after the path was saved"
new rejected; a=$(q "SELECT finish($r,false)"); b=$(q "SELECT finish($r,true)")
check "finish, then a repeat that would now choose on_error" "$a $b" "on_rejected on_rejected"
new timed_out; q "SELECT finish($r,false)" >/dev/null; a=$(q "SELECT decide($r,1,'accepted')")
check "accept after on_timeout was saved (answer, signals, path)" "$a $(q "SELECT count(*) FROM outbox WHERE run_id=$r") $(q "SELECT exit FROM agent_run WHERE id=$r")" "409 0 on_timeout"
new pending; q "SELECT finish($r,true)" >/dev/null; a=$(q "SELECT decide($r,1,'accepted')")
check "accept a still-pending suggestion after on_error was saved" "$a $(q "SELECT count(*) FROM outbox WHERE run_id=$r")" "409 0"
new pending; check "finish while a suggestion is undecided" "$(q "SELECT finish($r,false)")" "refused: undecided"
new accepted; check "finish while an accepted action hasn't run" "$(q "SELECT finish($r,false)")" "refused: undecided"
new pending; check "a second open suggestion" "$(q "INSERT INTO ai_suggestion VALUES($r,2,'pending',now())" | grep -c '')$(q "SELECT count(*) FROM ai_suggestion WHERE run_id=$r")" "11"
echo "== C. statuses and paths that the table refuses"
for p in "cancelled:'next'" "succeeded:NULL" "succeeded:'on_error'" "failed:'next'" "failed:NULL" "running:'next'"; do
  st=${p%%:*}; x=${p#*:}; new rejected; c="now()"; [ $st == running ] && c=NULL
  q "UPDATE agent_run SET status='$st',exit=$x,closed_at=$c WHERE id=$r" >/dev/null
  check "$st with $x leaves the row as" "$(q "SELECT status FROM agent_run WHERE id=$r AND exit IS NULL AND closed_at IS NULL")" running
done
echo "== D. two transactions, the first held open for 1 s"
held(){ psql -U postgres -d s -qAt >/tmp/a <<<"BEGIN; SELECT $1; SELECT pg_sleep(1); COMMIT;" & sleep .3; H2=$(q "SELECT $2"); wait; H1=$(head -1 /tmp/a); }
new pending; held "finish($r,true)" "decide($r,1,'accepted')"; check "failure first, then accept" "$H1 $H2 $(q "SELECT count(*) FROM outbox WHERE run_id=$r")" "on_error 409 0"
new pending; held "decide($r,1,'accepted')" "finish($r,false)"; check "accept first: finish must not leave yet" "$H1 / $H2" "200 / refused: undecided"
new pending; held "decide($r,1,'rejected')" "finish($r,false)"; check "reject first: finish sees it" "$H1 $H2" "200 on_rejected"
echo "== E. accept and expire at once, 60 rounds"
wrong=0; acc=0; tim=0
for i in $(seq 60); do
  new pending staged "150 milliseconds"
  q "SELECT pg_sleep($(printf '0.%03d' $((60+i*2)))); SELECT decide($r,1,'accepted')" >/tmp/d &
  psql -U postgres -d s -q -c "DO \$\$ BEGIN FOR i IN 1..200 LOOP EXIT WHEN expire($r)=1; PERFORM 1 FROM ai_suggestion WHERE run_id=$r AND status<>'pending'; EXIT WHEN FOUND; COMMIT; PERFORM pg_sleep(0.002); END LOOP; END \$\$" 2>/tmp/err & wait
  s="$(cat /tmp/d) $(q "SELECT status FROM ai_suggestion WHERE run_id=$r") $(q "SELECT count(*) FROM outbox WHERE run_id=$r")"
  case "$s" in "200 accepted 1") acc=$((acc+1));; "409 timed_out 0") tim=$((tim+1));; *) wrong=$((wrong+1)); echo "  $s $(cat /tmp/err)";; esac
done
check "rounds where both or neither won" $wrong 0; echo "     accepted $acc, timed out $tim"
[ $bad == 0 ] && echo "ALL OK" || echo "FAILED"
~~~~
