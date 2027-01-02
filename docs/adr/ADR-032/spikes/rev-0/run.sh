C=rfc066-pg
T=00000000-0000-0000-0000-00000000000a; U=00000000-0000-0000-0000-00000000000b
q(){ docker exec -i $C psql -U nava_app -d postgres -qAtX -v ON_ERROR_STOP=0 -c "SET app.tenant_id='${TEN:-$T}'" -c "$1" 2>&1; }
id(){ printf '00000000-0000-0000-0000-%012d' $1; }
echo 0 > n
new(){ N=$(( $(cat n)+1 )); echo $N > n; R=$(id $((1000+N))); Q=$(id $((2000+N))); W=$(id $((3000+N)))
 q "INSERT INTO records VALUES('$T','$R','draft',100,'ann',1); INSERT INTO workflow_ref VALUES('$T','$W','$R'); INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,need,content,opened_by,workflow_ref_id) VALUES('$T','$Q','$R','draft','approved',$1,content(100),'ann',$2)"; }
show(){ q "SELECT r.state,'v'||r.version,a.state,a.applied_version,(SELECT count(*) FROM approval_decision d WHERE d.request_id=a.id) AS votes FROM records r JOIN approval_request a ON a.record_id=r.id WHERE r.id='$R' ORDER BY a.id"; }
echo "1 gate: a guarded move without approval, edit that leaves the state alone"
new 1 NULL; q "SELECT save('$R',1,'approved',100,NULL)"; q "SELECT save('$R',1,'draft',100,NULL)"
echo "2 two-of-three, two approvers at once (20 rounds): each round's answers, sorted"
for i in $(seq 20); do new 2 NULL; (q "SELECT decide('$Q','bob','approve',0.05)" & q "SELECT decide('$Q','cat','approve',0.05)" & wait) | sort | xargs; show; done | sort | uniq -c
echo "3 need 1, two approvers at once (20 rounds)"
for i in $(seq 20); do new 1 NULL; (q "SELECT decide('$Q','bob','approve',0.05)" & q "SELECT decide('$Q','cat','approve',0.05)" & wait) | sort | xargs; show; done | sort | uniq -c
echo "4 an edit of a watched field against the last approval, at once (30 rounds)"
for i in $(seq 30); do new 1 NULL; (q "SELECT pg_sleep($((i%3))*0.04)" >/dev/null; q "SELECT decide('$Q','bob','approve',0.05)") > a & sleep 0; wait_a=$!; new_r=$R; (q "SELECT pg_sleep($(((i+1)%3))*0.04)" >/dev/null; q "SELECT 'edit:'||save('$new_r',1,'draft',999,NULL)") > b & wait; cat a b | sort | xargs; done | sort | uniq -c
echo "5 edit first, then approve; then the value is put back"
new 1 NULL; q "SELECT save('$R',1,'draft',999,NULL)"; q "SELECT decide('$Q','bob','approve')"; q "SELECT save('$R',2,'draft',100,NULL)"; q "SELECT decide('$Q','bob','approve')"; show
echo "6 the approval works once: back to draft, then the same approval again"
q "UPDATE records SET state='draft',version=version+1 WHERE id='$R'"; V=$(q "SELECT version FROM records WHERE id='$R'"); q "SELECT save('$R',$V,'approved',100,'$Q')"
echo "7 a closed request can't be changed; a decision can't be changed"
q "UPDATE approval_request SET state='pending',applied_version=NULL WHERE id='$Q'"; q "UPDATE approval_decision SET decision='refuse'"
echo "8 same person twice"
new 2 NULL; q "SELECT decide('$Q','bob','approve')"; q "SELECT decide('$Q','bob','approve')"; show
echo "9 stop of the run against the approval, at once (30 rounds)"
for i in $(seq 30); do X=$(( $(cat n)+1 )); new 1 "'$(id $((3000+X)))'"; (q "SELECT pg_sleep($((i%3))*0.04)" >/dev/null; q "SELECT decide('$Q','bob','approve',0.05)") > a & (q "SELECT pg_sleep($(((i+1)%3))*0.04)" >/dev/null; q "UPDATE workflow_ref SET closed_at=now() WHERE outbox_id='$W' AND closed_at IS NULL RETURNING 'stopped'") > b & wait; cat a b | sort | xargs; done | sort | uniq -c
echo "10 another tenant: reads, decides, opens on a foreign ticket"
new 1 NULL; TEN=$U; q "SELECT count(*) FROM approval_request"; q "SELECT decide('$Q','eve','approve')"; q "INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,need,content) VALUES('$U','$(id 9999)','$R','draft','approved',1,content(100))"; q "INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,need,content) VALUES('$T','$(id 9998)','$R','draft','approved',1,content(100))"; TEN=$T
echo "11 a second open request on one ticket"
q "INSERT INTO approval_request(tenant_id,id,record_id,from_state,to_state,need,content) VALUES('$T','$(id 9997)','$R','draft','approved',1,content(100))"
