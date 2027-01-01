# `recheck.txt`

````text
######## 08_rev1.sh (uses 01_schema.sql from round 1)
C=tick1998-recheck-pg
S() { docker exec -i $C psql -U "$1" -d postgres -qXAt 2>&1; }
S postgres < 01_schema.sql
cat <<'Q' | S postgres
ALTER TABLE file_objects ADD outside_principal_id uuid;
DROP INDEX attachments_record; CREATE INDEX attachments_record ON attachments(tenant_id,record_id,created_at,id);
CREATE POLICY a_t ON tenants FOR SELECT TO app USING (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
GRANT SELECT ON file_objects TO purge; GRANT UPDATE(state) ON file_objects TO purge; GRANT DELETE ON file_objects TO purge;
CREATE FUNCTION pol(extra text, cmd text, chk text) RETURNS void LANGUAGE plpgsql AS $$ DECLARE h text := $x$EXISTS(SELECT 1 FROM tenants t WHERE t.id=tenant_id AND NOT t.legal_hold AND t.state IN ('provisioning','active','suspended','abandoned'))$x$; BEGIN
 EXECUTE format('CREATE POLICY p_%s ON file_objects FOR %s TO purge USING ((%s) AND %s) %s',cmd,cmd,extra,h,CASE WHEN chk<>'' THEN format('WITH CHECK (%s AND %s)',chk,h) ELSE '' END); END $$;
SELECT pol($$state='doomed' OR (state='reserved' AND expires_at<=now())$$,'SELECT','');
SELECT pol($$state='reserved' AND expires_at<=now()$$,'UPDATE',$$state='doomed'$$);
SELECT pol($$state='doomed'$$,'DELETE','');
UPDATE tenants SET legal_hold=true WHERE id=tid(5);
INSERT INTO file_objects(tenant_id,id,size_bytes,state,expires_at) SELECT tid(t),rid(t,900+n),1,s,now()-interval '1 min' FROM unnest(ARRAY[5,6]) t,(VALUES(1,'reserved'),(2,'doomed'),(3,'stored')) v(n,s);
Q
P="WITH u AS (UPDATE file_objects SET state='doomed' WHERE state='reserved' AND expires_at<=now() RETURNING 1) SELECT 'claimed '||count(*) FROM u; WITH d AS (DELETE FROM file_objects WHERE state='doomed' RETURNING 1) SELECT 'deleted '||count(*) FROM d;"
echo "== P3 rev 1 policies. 3 rows each (reserved-expired, doomed, stored) in held tenant 5 and free tenant 6"
echo "-- no right on tenants:"; echo "$P" | S purge
echo "GRANT SELECT(id,state,legal_hold) ON tenants TO purge;" | S postgres
echo "-- right, no policy:"; echo "$P" | S purge
echo "CREATE POLICY t_p ON tenants FOR SELECT TO purge USING (true);" | S postgres
echo "-- right and policy:"; echo "$P" | S purge
echo "SELECT 'left: tenant '||right(tenant_id::text,1)||' '||string_agg(state,',' ORDER BY state) FROM file_objects GROUP BY tenant_id ORDER BY 1;" | S postgres
echo "== N1 loop: 200 uploads of 25 MiB, each deleted, tenant 5 under hold; quota rule of rev 1; limit 10 GiB"
cat > loop.sql <<'Q'
SELECT set_config('app.tenant_id',tid(:t)::text,false) \g /dev/null
DO $$ DECLARE i int; o uuid; used bigint; BEGIN FOR i IN 1..200 LOOP
 SELECT coalesce(sum(size_bytes),0) INTO used FROM file_objects WHERE tenant_id=current_setting('app.tenant_id')::uuid AND state<>'doomed' AND (expires_at IS NULL OR expires_at>now());
 IF used+26214400>10737418240 THEN RAISE EXCEPTION 'refused at %',i; END IF;
 o:=gen_random_uuid(); INSERT INTO file_objects(tenant_id,id,size_bytes,state) VALUES(current_setting('app.tenant_id')::uuid,o,26214400,'stored');
 UPDATE file_objects SET state='doomed',expires_at=now() WHERE id=o; END LOOP; RAISE NOTICE 'all 200 accepted'; END $$;
Q
for t in 5 6; do sed "s/:t/$t/" loop.sql | S app; done; echo "$P" | S purge
echo "SELECT 'tenant '||right(tenant_id::text,1)||': still stored '||pg_size_pretty(sum(size_bytes)) FROM file_objects GROUP BY tenant_id;" | S postgres
echo "== expired reservation, purge has run, then PUT starts: rule 'state=reserved' only, then with expires_at>now()"
echo "INSERT INTO file_objects(tenant_id,id,size_bytes,state,expires_at) SELECT tid(t),rid(t,950),1,'reserved',now()-interval '2 hours' FROM unnest(ARRAY[5,6]) t;" | S postgres; echo "$P" | S purge
for c in "" "AND expires_at>now()"; do for t in 5 6; do printf "BEGIN;SELECT set_config('app.tenant_id',tid($t)::text,true) \\\\g /dev/null\nWITH u AS (UPDATE file_objects SET expires_at=now()+interval '11 min' WHERE tenant_id=tid($t) AND id=rid($t,950) AND state='reserved' $c RETURNING 1) SELECT 'tenant $t [$c]: rows '||count(*) FROM u;\nROLLBACK;\n" | S app; done; done
echo "== finished file whose expires_at was not cleared, 12 min later: counted bytes"
cat <<'Q' | S postgres
INSERT INTO file_objects(tenant_id,id,size_bytes,state,expires_at) VALUES(tid(8),rid(8,1),26214400,'stored',now()-interval '1 min');
SELECT 'as written: '||coalesce(sum(size_bytes) FILTER (WHERE state<>'doomed' AND (expires_at IS NULL OR expires_at>now())),0)||', expiry applied to reserved only: '||coalesce(sum(size_bytes) FILTER (WHERE state='stored' OR (state='reserved' AND expires_at>now())),0) FROM file_objects WHERE tenant_id=tid(8);
Q
echo "== ticket removal with the full index"
cat <<'Q' | S postgres | grep -E 'Trigger|Execution|ERROR'
INSERT INTO attachments SELECT tid(1),gen_random_uuid(),gen_random_uuid(),rid(1,1+g%5000),NULL,'public','f',1,'ready',rid(0,1) FROM generate_series(1,5000) g;
INSERT INTO attachments SELECT tid(t),gen_random_uuid(),gen_random_uuid(),rid(t,g),NULL,'public','f',1,'ready',rid(0,t) FROM generate_series(2,20) t,generate_series(1,250) g;
VACUUM ANALYZE; DELETE FROM attachments WHERE tenant_id=tid(1);
EXPLAIN (ANALYZE,COSTS OFF) DELETE FROM records WHERE tenant_id=tid(1);
Q
######## out6.txt



== P3 rev 1 policies. 3 rows each (reserved-expired, doomed, stored) in held tenant 5 and free tenant 6
-- no right on tenants:
ERROR:  permission denied for table tenants
ERROR:  permission denied for table tenants
-- right, no policy:
claimed 0
deleted 0
-- right and policy:
claimed 1
deleted 2
left: tenant 5 doomed,reserved,stored
left: tenant 6 stored
== N1 loop: 200 uploads of 25 MiB, each deleted, tenant 5 under hold; quota rule of rev 1; limit 10 GiB
NOTICE:  all 200 accepted
NOTICE:  all 200 accepted
claimed 0
deleted 200
tenant 5: still stored 5000 MB
tenant 6: still stored 1 bytes
== expired reservation, purge has run, then PUT starts: rule 'state=reserved' only, then with expires_at>now()
claimed 1
deleted 1
tenant 5 []: rows 1
tenant 6 []: rows 0
tenant 5 [AND expires_at>now()]: rows 0
tenant 6 [AND expires_at>now()]: rows 0
== finished file whose expires_at was not cleared, 12 min later: counted bytes
as written: 0, expiry applied to reserved only: 26214400
== ticket removal with the full index
Trigger for constraint comments_tenant_id_record_id_fkey: time=123.770 calls=5000
Trigger for constraint attachment_uploads_tenant_id_record_id_fkey: time=110.621 calls=5000
Trigger for constraint attachments_tenant_id_record_id_fkey: time=157.329 calls=5000
Execution Time: 403.687 ms
````
