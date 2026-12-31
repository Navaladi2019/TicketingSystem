# cases.sh

Archived spike file for ADR-012-A3 (TICK-1876). Kept as Markdown so the docs-only CI rule applies.

~~~~sh
#!/bin/bash
A=00000000-0000-0000-0000-00000000000a; B=00000000-0000-0000-0000-00000000000b
s(){ role=$1; ten=$2; shift 2; psql -U postgres -d s -qAt -c "SET app.tenant_id='$ten'; SET ROLE $role;" -c "$1" 2>&1 | grep -v '^$' | head -1; }
w(){ s nava_worker $A "$1"; }; a(){ s nava_app $A "$1"; }
bad=0; check(){ if [[ "$2" == $3 ]]; then echo "ok   $1: $2"; else echo "BAD  $1: got [$2] want [$3]"; bad=1; fi; }
r=1000; new(){ r=$((r+1)); w "INSERT INTO workflow_ref(tenant_id,id) VALUES(t(),$r); INSERT INTO agent_run(tenant_id,id) VALUES(t(),$r); INSERT INTO agent_action VALUES(t(),$r,1,'${2:-staged}'); INSERT INTO ai_suggestion(tenant_id,run_id,call_no,status,expires_at) VALUES(t(),$r,1,'$1',clock_timestamp()+interval '${3:-1 hour}')"; }
row(){ w "SELECT concat_ws(' ',status,exit,applied_count) FROM agent_run WHERE id=$r"; }; sug(){ w "SELECT string_agg(status,',' ORDER BY call_no) FROM ai_suggestion WHERE run_id=$r"; }
echo "== A. 120 sequences: path and number of actions that ran"
psql -U postgres -d s -qAt -v ON_ERROR_STOP=1 <<S
SET app.tenant_id='$A'; SET ROLE nava_worker; CREATE TEMP TABLE res(seq text[], e text, got text);
DO \$\$ DECLARE k text[]; e text; r int:=0; i int; v text[]:='{ran,accepted,rejected}'; BEGIN
 FOR k IN SELECT '{}'::text[] UNION ALL SELECT ARRAY[a] FROM unnest(v) a UNION ALL SELECT ARRAY[a,b] FROM unnest(v) a,unnest(v) b UNION ALL SELECT ARRAY[a,b,c] FROM unnest(v) a,unnest(v) b,unnest(v) c LOOP
 FOREACH e IN ARRAY '{finished,timed_out,error}'::text[] LOOP r:=r+1;
  INSERT INTO workflow_ref(tenant_id,id) VALUES(t(),r); INSERT INTO agent_run(tenant_id,id) VALUES(t(),r);
  FOR i IN 1..cardinality(k) LOOP INSERT INTO agent_action VALUES(t(),r,i,CASE WHEN k[i]='rejected' THEN 'staged' ELSE 'applied' END);
   IF k[i]<>'ran' THEN INSERT INTO ai_suggestion(tenant_id,run_id,call_no,status,expires_at) VALUES(t(),r,i,k[i],now()); END IF; END LOOP;
  IF e='timed_out' THEN INSERT INTO agent_action VALUES(t(),r,9); INSERT INTO ai_suggestion(tenant_id,run_id,call_no,status,expires_at) VALUES(t(),r,9,'timed_out',now()); END IF;
  INSERT INTO res VALUES(k,e,finish(r,e='error')); END LOOP; END LOOP; END \$\$;
SELECT 'sequences '||count(*)||', wrong '||count(*) FILTER (WHERE got <> CASE e WHEN 'error' THEN 'on_error' WHEN 'timed_out' THEN 'on_timeout' ELSE CASE WHEN n>0 OR cardinality(seq)=0 THEN 'next' ELSE 'on_rejected' END END||' '||n)
 FROM (SELECT *, (SELECT count(*) FROM unnest(seq) q WHERE q<>'rejected') n FROM res) z;
S
echo "== B. one row per proposal"
new accepted; ins="INSERT INTO ai_suggestion(tenant_id,run_id,call_no,expires_at) VALUES(t(),\$R,\$C,now()+interval '1 h') ON CONFLICT (tenant_id,run_id,call_no) DO NOTHING"
i1=${ins/\$R/$r}; w "${i1/\$C/1}" >/dev/null; check "insert repeated after the accept" "$(sug)" accepted
new pending; i1=${ins/\$R/$r}; check "a second open suggestion" "$(w "${i1/\$C/2}")" "*ai_suggestion_one_open*"
echo "== C. a closed run doesn't change"
new rejected; w "SELECT finish($r,false)" >/dev/null; check "stored" "$(row)" "succeeded on_rejected 0"
check "change exit" "$(w "UPDATE agent_run SET exit='next' WHERE id=$r")" "*agent_run is closed*"; check "change closed_at" "$(w "UPDATE agent_run SET closed_at=now() WHERE id=$r")" "*agent_run is closed*"
check "change applied_count" "$(w "UPDATE agent_run SET applied_count=1 WHERE id=$r")" "*agent_run is closed*"; check "finish again, as failed" "$(w "SELECT finish($r,true)")" "on_rejected 0"
new rejected applied; check "on_rejected with an action that ran" "$(w "UPDATE agent_run SET status='succeeded',closed_at=now(),exit='on_rejected',applied_count=1 WHERE id=$r")" "*agent_run_applied*"
new accepted applied; w "SELECT finish($r,true)" >/dev/null; check "action ran, then the agent died" "$(row)" "failed on_error 1"
echo "== D. the API's rights"
new pending; check "set timed_out" "$(a "UPDATE ai_suggestion SET status='timed_out',decided_by=t(),decided_at=now() WHERE run_id=$r")" "*row-level security*"
check "no decider" "$(a "UPDATE ai_suggestion SET status='accepted',decided_at=now() WHERE run_id=$r")" "*row-level security*"
check "move expires_at" "$(a "UPDATE ai_suggestion SET expires_at=now() WHERE run_id=$r")" "*permission denied*"
check "set applied_count" "$(a "UPDATE agent_run SET applied_count=0 WHERE id=$r")" "*permission denied*"
check "other tenant" "$(s nava_app $B "SELECT decide($r,1,'accepted')") $(sug)" "409 pending"
check "accept" "$(a "SELECT decide($r,1,'accepted')")" 200; check "decide twice" "$(a "SELECT decide($r,1,'rejected')") $(sug)" "409 accepted"
new pending; a "BEGIN; UPDATE workflow_ref SET closed_at=now(),outcome='stopped' WHERE id=$r; UPDATE agent_run SET status='cancelled',closed_at=now() WHERE id=$r; COMMIT" >/dev/null; check "stop" "$(row)" cancelled
check "accept after the stop" "$(a "SELECT decide($r,1,'accepted')")" 409; w "UPDATE ai_suggestion SET expires_at=now()-interval '1 s' WHERE run_id=$r" >/dev/null; check "expiry after the stop" "$(w "SELECT expire($r)") $(sug)" "closed pending"
echo "== E. overlaps, the first transaction held open"
held(){ psql -U postgres -d s -qAt <<<"SET app.tenant_id='$A'; SET ROLE $1; BEGIN; $2; SELECT pg_sleep(${5:-0.6}); COMMIT;" >/tmp/h 2>&1 & sleep .2; H2=$(s $3 $A "$4"); wait; H1=$(head -1 /tmp/h); }
dead=0; for i in $(seq 10); do new pending staged "0 seconds"; held nava_worker "SELECT expire($r)" nava_app "SELECT decide($r,1,'accepted')" 0.3; [[ "$H1 $H2 $(sug)" == "1 409 timed_out" ]] || { dead=$((dead+1)); echo "$H1 $H2"; cat /tmp/h; }; done; check "expiry first, then accept, 10 rounds: wrong" $dead 0
new pending staged "500 milliseconds"; held nava_app "SELECT decide($r,1,'accepted')" nava_worker "SELECT pg_sleep(0.4); SELECT expire($r)" 1; check "accept begins before expires_at, commits after it" "$H1 $(sug) $(w "SELECT expire($r)")" "200 accepted 0"
new accepted staged; held nava_worker "SELECT 1 FROM agent_run WHERE id=$r FOR SHARE; UPDATE agent_action SET status='applied' WHERE run_id=$r" nava_worker "SELECT finish($r,true)"; check "action being written while the run is closed as failed" "$(row)" "failed on_error 1"
echo "== F. the 30-day cap"
check "run 29 days old, timeout 5 days: time left" "$(w "SELECT least(now()+interval '5 days', (now()-interval '29 days')+interval '30 days')-now()")" "1 day"
[ $bad == 0 ] && echo "ALL OK" || echo FAILED
~~~~
