T=00000000-0000-0000-0000-00000000000a
q(){ psql -U ${ROLE:-nava_app} -d postgres -qAtX -v VERBOSITY=terse -c "SET app.tenant_id='${TEN:-$T}'" -c "$1" 2>&1; }
echo 0 >/tmp/n; uid(){ printf '00000000-0000-0000-0000-%012d' $1; }
new(){ n=$(( $(cat /tmp/n)+1 )); echo $n >/tmp/n; R=$(uid $((1000+n))); Q=$(uid $((2000+n))); Q2=$(uid $((5000+n))); W=$(uid $((3000+n))); S=$(uid $((4000+n)))
 q "INSERT INTO records(tenant_id,id,state,data) VALUES('$T','$R','draft','{\"amount\":100}'); INSERT INTO workflow_ref VALUES('$T','$W','$R','ask')"; }
req(){ q "INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,run,signal_id,content,fields) SELECT '$T','$Q','$R','draft','approved','$W','$S',content(data,ARRAY['amount'],'{}'),ARRAY['amount'] FROM records WHERE id='$R'"; }
P="SELECT 1 FROM pg_sleep(0.4);"
SAVE="BEGIN; UPDATE records SET data=data||'{\"amount\":5}',state=state,version=version+1 WHERE id='@R'; $P SELECT 1 FROM records WHERE id='@R' FOR UPDATE; UPDATE workflow_ref SET signal_seq=signal_seq+1 WHERE outbox_id='@W'; COMMIT; SELECT 'save ok'"
LATE="BEGIN; SELECT 1 FROM records WHERE id='@R' FOR KEY SHARE; $P SELECT 1 FROM workflow_ref WHERE outbox_id='@W' FOR SHARE; COMMIT; SELECT 'late attempt ok'"
RUN="SELECT 1 FROM workflow_ref WHERE outbox_id='@W' FOR NO KEY UPDATE;"; INS="INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,run,signal_id) VALUES('$T','@N','@R','draft','approved','@W','@S');"
RQ="SELECT 1 FROM approval_request WHERE id='@Q' FOR UPDATE;"; SIG="SELECT 1 FROM records WHERE id='@R' FOR UPDATE; UPDATE workflow_ref SET signal_seq=signal_seq+1 WHERE outbox_id='@W';"
MOVE="UPDATE approval_request SET state='approved',closed_at=now(),applied_version=(SELECT version+1 FROM records WHERE id='@R') WHERE id='@Q'; UPDATE records SET state='approved',version=version+1 WHERE id='@R'; $SIG"
sub(){ echo "$1" | sed "s/@R/$R/g;s/@W/$W/g;s/@Q/$Q/g;s/@N/$Q2/g;s/@S/$S/g"; }
# pair <label> <with request?> <A> <B>: both orders, 5 rounds each
pair(){ for o in 1 2; do for i in 1 2 3 4 5; do new; [ $2 = 1 ] && req
  X=$(sub "$3"); Y=$(sub "$4"); [ $o = 2 ] && { Z=$X; X=$Y; Y=$Z; }
  (q "$X" >/tmp/a) & (sleep 0.15; q "$Y" >/tmp/b) & wait
  cat /tmp/a /tmp/b | grep -E "ok$|ERROR" | sed 's/"[^"]*"//g' | sort | paste -sd'|'; done; done | sort | uniq -c | sed "s/^/  /"; }
echo "1 rev 0 order, run opens a request (run, then ticket by foreign key) against a save"
pair a 0 "BEGIN; $RUN $P $INS COMMIT; SELECT 'open ok'" "$SAVE"
echo "2 rev 0 order, approve (ticket FOR NO KEY UPDATE, signal FOR UPDATE) against a late attempt"
pair a 1 "BEGIN; SELECT 1 FROM records WHERE id='@R' FOR NO KEY UPDATE; $RUN $P $RQ $MOVE COMMIT; SELECT 'approve ok'" "$LATE"
echo "3 rev 1 order, each writer against a save, then against a late attempt (10 rounds each)"
L="SELECT 1 FROM records WHERE id='@R' FOR UPDATE;"; SH="SELECT 1 FROM records WHERE id='@R' FOR SHARE;"
t(){ echo " $1"; pair a $2 "BEGIN; $3 COMMIT; SELECT '$1 ok'" "$SAVE"; pair a $2 "BEGIN; $3 COMMIT; SELECT '$1 ok'" "$LATE"; }
t "run opens" 0 "$SH $RUN $P $INS"
t "approve" 1 "$L $RUN $P $RQ $MOVE"
t "refuse" 1 "$L $RUN $P $RQ UPDATE approval_request SET state='refused',closed_at=now() WHERE id='@Q'; $SIG"
t "withdraw" 1 "$L $RUN $P $RQ UPDATE approval_request SET state='withdrawn',closed_at=now() WHERE id='@Q'; $SIG"
t "ask again" 1 "$L $RUN $P $RQ UPDATE approval_request SET state='replaced',closed_at=now() WHERE id='@Q'; $INS $SIG"
t "run expires" 1 "$SH $RUN $P $RQ UPDATE approval_request SET state='expired',closed_at=now() WHERE id='@Q' AND state='pending';"
q "INSERT INTO approval_guard VALUES('$T','00000000-0000-0000-0000-0000000000d1','approved')"
echo "4 trigger: service without the gate code"
new; req; echo -n " plain move, app: "; q "UPDATE records SET state='approved',version=version+1 WHERE id='$R'"; echo -n " plain move, worker: "; ROLE=nava_worker q "UPDATE records SET state='approved',version=version+1 WHERE id='$R'"
echo -n " edit that keeps the state: "; q "UPDATE records SET state=state,data=data,version=version+1 WHERE id='$R' RETURNING 'saved'"; echo -n " move to an unguarded state: "; q "UPDATE records SET state='review',version=version+1 WHERE id='$R' RETURNING 'saved'"
echo "5 trigger: the last approval, then reuse"
new; req; echo -n " approve: "; q "$(sub "BEGIN; $L $RUN $RQ $MOVE COMMIT; SELECT state FROM records WHERE id='@R'")" | tail -1
q "UPDATE records SET state='draft',version=version+1 WHERE id='$R'"; echo -n " same approval again: "; q "UPDATE records SET state='approved',version=version+1 WHERE id='$R'"
new; req; echo -n " approved in an earlier transaction: "; q "UPDATE approval_request SET state='approved',closed_at=now(),applied_version=2 WHERE id='$Q'"; q "UPDATE records SET state='approved',version=2 WHERE id='$R'"
new; req; echo -n " approval for another version: "; q "BEGIN; UPDATE approval_request SET state='approved',closed_at=now(),applied_version=9 WHERE id='$Q'; UPDATE records SET state='approved',version=2 WHERE id='$R'; COMMIT" | head -1
echo "6 policies"; new
echo -n " insert an approved request, app: "; q "INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,state,applied_version) VALUES('$T','$Q','$R','draft','approved','approved',2)"
echo -n " same, worker: "; ROLE=nava_worker q "INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,state,applied_version) VALUES('$T','$Q','$R','draft','approved','approved',2)"
req; echo -n " worker approves: "; ROLE=nava_worker q "UPDATE approval_request SET state='approved',applied_version=2 WHERE id='$Q'"
echo -n " another tenant sees guards, requests: "; TEN=00000000-0000-0000-0000-00000000000b q "SELECT (SELECT count(*) FROM approval_guard),(SELECT count(*) FROM approval_request)"
echo "7 content check; known field amount, current default priority=3"
c(){ echo -n " $1: "; q "SELECT CASE WHEN content('$2',ARRAY['amount'],'{\"priority\":3}')=content('{\"amount\":100}',ARRAY['amount'],'{}') THEN 'still valid' ELSE 'outdated' END"; }
c "default filled in" '{"amount":100,"priority":3}'; c "new field, other value" '{"amount":100,"priority":1}'; c "amount changed" '{"amount":5,"priority":3}'; c "reassigned" '{"amount":100,"assignee":"bob"}'; c "amount removed" '{"priority":3}'; c "100.0 for 100" '{"amount":100.0}'
