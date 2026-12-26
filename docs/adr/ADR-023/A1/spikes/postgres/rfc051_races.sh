P="docker exec -i rfc051pg psql -U postgres -qAt"
T=00000000-0000-0000-0000-0000000000aa; I=00000000-0000-0000-0000-0000000000bb
S="SET ROLE nava_app; SET LOCAL app.tenant_id='$T';"
run(){ # $1 = lock clause
$P -c "DELETE FROM app_connection; DELETE FROM app_installation; INSERT INTO app_installation VALUES('$T','$I')"
( echo "BEGIN; $S SELECT 'create sees', state FROM app_installation WHERE id='$I' $1; SELECT pg_sleep(3); INSERT INTO app_connection(tenant_id,installation_id,connection_key) VALUES('$T','$I','jira'); COMMIT;" | $P ) &
sleep 1
echo "BEGIN; $S UPDATE app_installation SET state='uninstalled',version=version+1 WHERE id='$I'; DELETE FROM app_connection WHERE installation_id='$I'; COMMIT;" | $P
wait
$P -c "SELECT 'final', i.state, 'connections left', count(c.id) FROM app_installation i LEFT JOIN app_connection c ON c.installation_id=i.id GROUP BY i.state"
}
echo "== create reads state without a lock"; run ""
echo "== create locks the installation row"; run "FOR NO KEY UPDATE"
echo "== two attempts, same call"
Q="BEGIN; SET ROLE nava_worker; SET LOCAL app.tenant_id='$T'; WITH x AS (INSERT INTO app_connection_call(tenant_id,installation_id,execution_id,call_key,operation,request_hash) VALUES('$T','$I','$I','k','o','\x00') ON CONFLICT DO NOTHING RETURNING 1) SELECT 'inserted', count(*) FROM x; SELECT pg_sleep(2); COMMIT; SELECT 'done';"
(echo "$Q" | $P)& (echo "$Q" | $P)& wait
$P -c "SELECT 'rows', count(*) FROM app_connection_call WHERE execution_id='$I'"
echo "== HOT: update a few rows after insert, by fillfactor"
for f in 100 90 80; do $P <<X
DROP TABLE IF EXISTS h; CREATE TABLE h (LIKE app_connection_call INCLUDING ALL) WITH (fillfactor=$f, autovacuum_enabled=off);
CREATE PROCEDURE pg_temp.g() LANGUAGE plpgsql AS \$\$ BEGIN FOR n IN 1..20000 LOOP
INSERT INTO h VALUES('$T','$I',md5(n::text)::uuid,'create-issue-1','create_issue',sha256(n::text::bytea),'started',NULL,clock_timestamp()); COMMIT;
IF n>5 THEN UPDATE h SET state='done',status=201 WHERE tenant_id='$T' AND installation_id='$I' AND execution_id=md5((n-5)::text)::uuid AND call_key='create-issue-1'; COMMIT; END IF; END LOOP; END \$\$;
CALL pg_temp.g(); SELECT pg_stat_force_next_flush(); SELECT 'fillfactor $f', 'updates', n_tup_upd, 'hot', n_tup_hot_upd, 'heap', pg_relation_size('h'), 'idx', pg_indexes_size('h') FROM pg_stat_user_tables WHERE relname='h';
X
done
