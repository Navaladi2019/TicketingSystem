# in the container: $1 = order (old|new)
set -e; cd /tmp; T=00000000-0000-4000-8000-0000000000
H="BEGIN; SELECT set_config('app.tenant_id','${T}a1',true);"
S="pg_advisory_xact_lock_shared(hashtextextended('external_sharing:${T}a1',0))"; X="pg_advisory_xact_lock(hashtextextended('external_sharing:${T}a1',0))"; E="pg_advisory_xact_lock(hashtextextended('external_access:${T}a1',0))"
[ $1 = nolock ] && S="1"
[ $1 = old ] && L="SELECT $E; SELECT $X;" || L="SELECT $X; SELECT $E;"
P="(array['${T}b0','${T}c0','${T}d0']::uuid[])[:p]"; Q="(array['${T}b0','${T}c0','${T}d0']::uuid[])[:q]"; K="(array['${T}ac','${T}eb']::uuid[])[:k]"
cat > create.sql <<Z
\set p random(1,3)
$H
SELECT $S;
SELECT coalesce(customer_id::text,'') AS co FROM external_identity WHERE principal_id=$P \gset
INSERT INTO records (tenant_id,id,version,entity_definition_id,schema_version,number,state,requester_id,created_by,data,shared_customer_id) VALUES ('${T}a1',gen_random_uuid(),1,'${T}e1',1,gen_random_uuid()::text,'new',$P,$P,'{}',NULLIF(':co','')::uuid);
COMMIT;
Z
cat > change.sql <<Z
\set p random(1,3)
$H
UPDATE records SET requester_id=$P, version=version+1, updated_at=now() WHERE id=(SELECT id FROM records WHERE shared_customer_id IS NOT NULL ORDER BY random() LIMIT 1);
COMMIT;
Z
cat > move.sql <<Z
\set p random(1,3)
\set k random(1,2)
$H
$L
WITH o AS (SELECT principal_id,customer_id FROM external_identity WHERE principal_id=$P AND customer_id<>$K AND NOT EXISTS (SELECT 1 FROM external_unshare WHERE principal_id=$P)), i AS (INSERT INTO external_unshare(tenant_id,customer_id,principal_id) SELECT '${T}a1',customer_id,principal_id FROM o) UPDATE external_identity e SET customer_id=$K FROM o WHERE e.tenant_id='${T}a1' AND e.principal_id=o.principal_id;
COMMIT;
\sleep 20 ms
Z
cat > work.sql <<Z
$H
UPDATE records r SET shared_customer_id=NULL, version=version+1 WHERE tenant_id='${T}a1' AND id IN (SELECT r2.id FROM records r2 JOIN external_unshare u ON r2.requester_id=u.principal_id AND r2.shared_customer_id=u.customer_id LIMIT 5);
COMMIT;
$H
SELECT $X;
DELETE FROM external_unshare u WHERE NOT EXISTS (SELECT 1 FROM records r WHERE r.tenant_id=u.tenant_id AND r.requester_id=u.principal_id AND r.shared_customer_id=u.customer_id);
COMMIT;
\sleep 5 ms
Z
cat > publish.sql <<Z
$H
SELECT 1 FROM entity_definitions WHERE key='incident' FOR UPDATE;
SELECT $E;
UPDATE entity_definitions SET updated_at=now() WHERE key='incident';
COMMIT;
\sleep 20 ms
Z
cat > check.sql <<Z
SELECT 1/(CASE WHEN count(*)=0 THEN 1 ELSE 0 END) FROM records r JOIN external_identity e ON e.tenant_id=r.tenant_id AND e.principal_id=r.requester_id WHERE r.shared_customer_id IS NOT NULL AND r.shared_customer_id IS DISTINCT FROM e.customer_id AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.principal_id=r.requester_id AND u.customer_id=r.shared_customer_id);
\sleep 20 ms
Z
D=$(psql -U postgres -d nava -XAtc "SELECT deadlocks FROM pg_stat_database WHERE datname='nava'")
run(){ pgbench -n -U $1 -f $2.sql -c $3 -j 1 -T 25 --max-tries=20 nava > $2.out 2>&1 & }
run nava_app create 3; run nava_app change 2; run nava_app move 1; run nava_worker work 1; run nava_app publish 1; run postgres check 1; wait
sleep 2
for f in create change move work publish check; do echo "$f: $(grep -E 'actually processed|failed|retried' $f.out | sed 's/number of transactions //' | tr '\n' ';') $(grep -c ERROR $f.out || true) error lines"; grep -m1 ERROR $f.out || true; done
psql -U postgres -d nava -XAt -c "SELECT 'deadlocks', deadlocks-$D FROM pg_stat_database WHERE datname='nava'" -c "SELECT 'moves seen: unshare rows left', count(*) FROM external_unshare" -c "SELECT coalesce(right(shared_customer_id::text,2),'empty'),count(*) FROM records GROUP BY 1"
