# ADR-030 lock order: script and output

PostgreSQL 16.10, throwaway container, 1 CPU. Correctness only, one run of each fixed order. In L1 and L3 the `done` after `ERROR` is only the next statement of that session: its update was rolled back.

## Output
```
== L1 erase against a lapsed-lease update without SKIP LOCKED
  erase: ERROR:  deadlock detected
  erase: done
  sweep: done
== L2 same, sweep locks with SKIP LOCKED first
  sweep: done, rows 1
  erase: done
== L3 recall and erase touch the same two deliveries in different order
  erase: ERROR:  deadlock detected
  erase: done
  recall: done
== L4 same, both lock the deliveries by id first
  erase: done
  recall: done
== L5 finish of one delivery against erase
  finish: done
  erase: done
== S1 shared lock on tenant row held; delete waits; a later handover asks for the shared lock
  later handover: done, went ahead of the delete
  delete: done (row lock)
== S2 same with advisory locks
  later handover: ERROR:  canceling statement due to lock timeout
  delete: done (advisory)
== W1 address stored while the tenant is deleted: PUT reads the state without a lock
  delete reports left: 0
  people left afterwards: 1
== W2 same, PUT takes the shared lock first
  delete reports left: 0
  people left afterwards: 0
```
## Script, run inside the container
```bash
# ADR-030 lock order check, PostgreSQL 16.10, correctness only. RETURNING pg_sleep holds a statement between two rows.
P="psql -U postgres -qAt"
$P <<'S'
CREATE TABLE tenant(id int primary key, state text not null default 'active'); INSERT INTO tenant VALUES(1),(2),(3);
CREATE TABLE person(tenant_id int, id int, address text, primary key(tenant_id,id));
CREATE TABLE d(id int primary key, person int, subject text, state text not null default 'waiting', due_at timestamptz not null, attempt int not null default 1, cancelled_at timestamptz);
CREATE INDEX d_due ON d(due_at,id); CREATE INDEX d_person ON d(person,id);
S
reset(){ $P -c "TRUNCATE d" -c "INSERT INTO d SELECT g,1,'s1','$1',now()-g*interval '1 min' FROM generate_series(1,2) g"; }
run(){ n=$1; shift; $P "$@" 2>&1 | grep -E 'ERROR|UPDATE|done|open' | sed "s/^/  $n: /"; }
# erase goes by id (1,2); by due time the order is 2,1
ERASE="SET enable_seqscan=off; SET enable_sort=off; SET enable_bitmapscan=off; UPDATE d SET cancelled_at=now() WHERE person=1 AND id>0 RETURNING pg_sleep(1.5)"
BYDUE="SET enable_seqscan=off; SET enable_sort=off; SET enable_bitmapscan=off; UPDATE d SET state='waiting' WHERE due_at<=now() RETURNING pg_sleep(1.5)"
echo "== L1 erase against a lapsed-lease update without SKIP LOCKED"; reset claimed
run erase -c "$ERASE" -c "SELECT 'done'" & sleep 0.5; run sweep -c "$BYDUE" -c "SELECT 'done'" & wait
echo "== L2 same, sweep locks with SKIP LOCKED first"; reset claimed
run erase -c "$ERASE" -c "SELECT 'done'" & sleep 0.5
run sweep -c "WITH c AS (SELECT id FROM d WHERE due_at<=now() ORDER BY due_at FOR UPDATE SKIP LOCKED), u AS (UPDATE d SET state='waiting' FROM c WHERE d.id=c.id RETURNING d.id, pg_sleep(1.5)) SELECT 'done, rows '||count(*) FROM u" & wait
echo "== L3 recall and erase touch the same two deliveries in different order"; reset waiting
run erase -c "$ERASE" -c "SELECT 'done'" & sleep 0.5; run recall -c "SET enable_seqscan=off; SET enable_sort=off; SET enable_bitmapscan=off; UPDATE d SET cancelled_at=now() WHERE subject='s1' AND due_at<=now() RETURNING pg_sleep(1.5)" -c "SELECT 'done'" & wait
echo "== L4 same, both lock the deliveries by id first"; reset waiting
O="SELECT id FROM d WHERE X ORDER BY id FOR UPDATE"
run erase -c "BEGIN; ${O/X/person=1}; SELECT pg_sleep(1.5); UPDATE d SET cancelled_at=now() WHERE person=1; COMMIT; SELECT 'done'" & sleep 0.5; run recall -c "BEGIN; ${O/X/subject=\'s1\'}; UPDATE d SET cancelled_at=now() WHERE subject='s1'; COMMIT; SELECT 'done'" & wait
echo "== L5 finish of one delivery against erase"; reset committing
run erase -c "$ERASE" -c "SELECT 'done'" & sleep 0.5; run finish -c "UPDATE d SET state='accepted' WHERE id=2 AND attempt=1" -c "SELECT 'done'" & wait
echo "== S1 shared lock on tenant row held; delete waits; a later handover asks for the shared lock"
$P -c "BEGIN; SELECT 1 FROM tenant WHERE id=1 FOR SHARE; SELECT pg_sleep(4); COMMIT" >/dev/null & sleep 0.5
run delete -c "SELECT 'done (row lock)' FROM tenant WHERE id=1 FOR UPDATE" & sleep 0.5
run "later handover" -c "SET lock_timeout='700ms'" -c "SELECT 'done, went ahead of the delete' FROM tenant WHERE id=1 FOR SHARE"; wait
echo "== S2 same with advisory locks"
$P -c "BEGIN; SELECT pg_advisory_xact_lock_shared(7); SELECT pg_sleep(4); COMMIT" >/dev/null & sleep 0.5
run delete -c "SELECT 'done (advisory)' FROM pg_advisory_xact_lock(7)" & sleep 0.5
run "later handover" -c "SET lock_timeout='700ms'" -c "SELECT 'done, went ahead' FROM pg_advisory_xact_lock_shared(7)"; wait
echo "== W1 address stored while the tenant is deleted: PUT reads the state without a lock"
$P -c "BEGIN; INSERT INTO person SELECT 2,1,'a@x' FROM tenant WHERE id=2 AND state='active'; SELECT pg_sleep(2); COMMIT" >/dev/null & sleep 0.5
$P -c "BEGIN; SELECT 1 FROM tenant WHERE id=2 FOR UPDATE; UPDATE tenant SET state='deleted' WHERE id=2; DELETE FROM person WHERE tenant_id=2; SELECT '  delete reports left: '||count(*) FROM person WHERE tenant_id=2; COMMIT" | grep left; wait
$P -c "SELECT '  people left afterwards: '||count(*) FROM person WHERE tenant_id=2"
echo "== W2 same, PUT takes the shared lock first"
$P -c "BEGIN; SELECT 1 FROM tenant WHERE id=3 FOR SHARE; INSERT INTO person SELECT 3,1,'a@x' FROM tenant WHERE id=3 AND state='active'; SELECT pg_sleep(2); COMMIT" >/dev/null & sleep 0.5
$P <<'S' | grep left
BEGIN; SELECT 1 FROM tenant WHERE id=3 FOR UPDATE; UPDATE tenant SET state='deleted' WHERE id=3; DELETE FROM person WHERE tenant_id=3; SELECT '  delete reports left: '||count(*) FROM person WHERE tenant_id=3; COMMIT;
S
wait; $P -c "SELECT '  people left afterwards: '||count(*) FROM person WHERE tenant_id=3"
```
