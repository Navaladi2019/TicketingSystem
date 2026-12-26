# runs inside the container, so start order doesn't depend on docker exec
P="psql -U postgres -qAt"
$P <<'S'
DROP TABLE IF EXISTS d_state,d_fin,b,item;
CREATE TABLE d_state(app_id int, tenant_id bigint, id bigint, state text not null, due_at timestamptz not null default now(), attempts int not null default 1, finished_at timestamptz, PRIMARY KEY(app_id,tenant_id,id)) WITH (fillfactor=70, autovacuum_enabled=off);
CREATE TABLE d_fin(LIKE d_state INCLUDING ALL) WITH (fillfactor=70, autovacuum_enabled=off);
CREATE INDEX ON d_state(app_id,tenant_id,due_at,id) WHERE state IN ('waiting','claimed','committing');
CREATE INDEX ON d_fin(app_id,tenant_id,due_at,id) WHERE finished_at IS NULL;
INSERT INTO d_state SELECT 1,1,g,'claimed' FROM generate_series(1,1000) g; INSERT INTO d_fin SELECT 1,1,g,'claimed' FROM generate_series(1,1000) g;
\echo == F1 claimed to committing: updates, of which HOT
UPDATE d_state SET state='committing' WHERE id%4=0; UPDATE d_fin SET state='committing' WHERE id%4=0;
SELECT pg_stat_force_next_flush(); SELECT pg_sleep(1);
SELECT relname,n_tup_upd,n_tup_hot_upd FROM pg_stat_user_tables WHERE relname IN('d_state','d_fin') ORDER BY 1;
\echo == F1b same update that also moves due_at
UPDATE d_fin SET state='committing', due_at=now()+interval '11 min' WHERE id%4=1;
SELECT pg_stat_force_next_flush(); SELECT pg_sleep(1);
SELECT relname,n_tup_upd,n_tup_hot_upd FROM pg_stat_user_tables WHERE relname='d_fin';
CREATE TABLE b(id int generated always as identity primary key, sub int, state text not null default 'open'); CREATE UNIQUE INDEX b_open ON b(sub) WHERE state='open';
CREATE TABLE item(b int, ev text); INSERT INTO b(sub) VALUES(1),(2);
S
hold(){ $P -c "$1" >/dev/null 2>&1 & sleep 1; echo "holder active: $($P -c "select count(*) from pg_stat_activity where state='active' and query like '%pg_sleep%' and pid<>pg_backend_pid()")"; }
echo "== R3 RFC add: second add while the first is open"
U="INSERT INTO b(sub) VALUES(1) ON CONFLICT(sub) WHERE state='open' DO UPDATE SET state=b.state RETURNING id"
hold "BEGIN; $U; SELECT pg_sleep(4); COMMIT;"
$P -c "SET lock_timeout='500ms'" -c "$U" 2>&1; wait
echo "== R4 FOR SHARE add: second add, then close, while the first is open"
S="SELECT id FROM b WHERE sub=2 AND state='open' FOR SHARE"
hold "BEGIN; $S; INSERT INTO item VALUES(2,'n1'); SELECT pg_sleep(4); COMMIT;"
$P -c "SET lock_timeout='500ms'" -c "BEGIN; $S; INSERT INTO item VALUES(2,'n2'); COMMIT; SELECT 'second add not blocked'" 2>&1
$P -c "SET lock_timeout='500ms'" -c "UPDATE b SET state='closed' WHERE id=2" 2>&1
$P <<'S'
BEGIN; UPDATE b SET state='closed' WHERE id=2; SELECT 'close waited, reads '||string_agg(ev,',' order by ev) FROM item WHERE b=2; COMMIT;
S
wait
