# rfc-044-postgres-checks: script and output

Copied unchanged from the review attachment on TICK-1585.

````text
-- ===== setup.sql
\set ON_ERROR_STOP 1
-- as superuser on scratch
ALTER TABLE tenants DROP CONSTRAINT tenants_state_check;
ALTER TABLE tenants DISABLE TRIGGER USER;
CREATE TABLE tenant_move_change (
  tenant_id uuid NOT NULL, id bigint GENERATED ALWAYS AS IDENTITY, tbl text NOT NULL, key jsonb NOT NULL,
  PRIMARY KEY (tenant_id,id));
ALTER TABLE tenant_move_change OWNER TO nava_migrator;
ALTER TABLE tenant_move_change ENABLE ROW LEVEL SECURITY; ALTER TABLE tenant_move_change FORCE ROW LEVEL SECURITY;
CREATE POLICY p ON tenant_move_change USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
-- fence: lock, then read, VOLATILE plpgsql
CREATE FUNCTION tenant_fence(t uuid) RETURNS void LANGUAGE plpgsql VOLATILE SECURITY INVOKER SET search_path=pg_catalog,public AS $$
DECLARE s text; BEGIN
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('tenant_move:'||t::text,0));
 SELECT state INTO s FROM tenants WHERE id=t;
 IF s IS NULL OR s NOT IN ('active','copying') THEN RAISE EXCEPTION 'tenant_moving' USING ERRCODE='55000'; END IF;
 PERFORM set_config('nava.move_capture', CASE WHEN s='copying' THEN 'on' ELSE 'off' END, true);
END $$;
CREATE FUNCTION tenant_fence_stable(t uuid) RETURNS text LANGUAGE plpgsql STABLE SET search_path=pg_catalog,public AS $$
DECLARE s text; BEGIN
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('tenant_move:'||t::text,0));
 SELECT state INTO s FROM tenants WHERE id=t; RETURN s; END $$;
CREATE FUNCTION tenant_fence_volatile(t uuid) RETURNS text LANGUAGE plpgsql VOLATILE SET search_path=pg_catalog,public AS $$
DECLARE s text; BEGIN
 PERFORM pg_advisory_xact_lock_shared(hashtextextended('tenant_move:'||t::text,0));
 SELECT state INTO s FROM tenants WHERE id=t; RETURN s; END $$;
CREATE FUNCTION tenant_move_capture() RETURNS trigger LANGUAGE plpgsql SECURITY INVOKER SET search_path=pg_catalog,public AS $$
DECLARE r jsonb := to_jsonb(CASE WHEN TG_OP='DELETE' THEN OLD ELSE NEW END); k jsonb := '{}'; c text; BEGIN
 IF coalesce(current_setting('nava.move_capture',true),'')<>'on' THEN RAISE EXCEPTION 'write without fence on %',TG_TABLE_NAME USING ERRCODE='55000'; END IF;
 FOREACH c IN ARRAY TG_ARGV LOOP k := k || jsonb_build_object(c, r->c); END LOOP;
 INSERT INTO tenant_move_change(tenant_id,tbl,key) VALUES ((r->>'tenant_id')::uuid,TG_TABLE_NAME,k);
 RETURN NULL; END $$;
GRANT USAGE ON SCHEMA public TO nava_app,nava_worker,nava_tenant_import,nava_tenant_export,nava_groupsync;
GRANT SELECT,INSERT,UPDATE,DELETE ON ALL TABLES IN SCHEMA public TO nava_app,nava_groupsync;
GRANT EXECUTE ON ALL FUNCTIONS IN SCHEMA public TO nava_app,nava_groupsync,nava_tenant_export;
CREATE POLICY t_app ON audit_log FOR ALL TO nava_app USING (tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid);
SET session_replication_role=replica;
INSERT INTO tenants(id,state) VALUES ('aaaaaaaa-0000-4000-8000-000000000001','active'),('bbbbbbbb-0000-4000-8000-000000000002','active');
INSERT INTO principals(tenant_id,id,keycloak_user_id,enabled,synced_at) SELECT id,id,'u'||id,true,now() FROM tenants;
INSERT INTO groups(tenant_id,id,keycloak_group_id,path) SELECT id,id,'g'||id,'/x' FROM tenants;
INSERT INTO entity_definitions(tenant_id,id,key,name,number_prefix,current_version) SELECT id,id,'ticket','T','TT',1 FROM tenants;
INSERT INTO entity_definition_versions(tenant_id,id,definition_id,version,schema,schema_sha256,fixed_columns,states,compat) SELECT id,id,id,1,'{}',sha256('x'),'{}','["new"]','initial' FROM tenants;
SET session_replication_role=origin;

-- ===== cap.sql
\set ON_ERROR_STOP 1
DO $$ DECLARE t record; BEGIN
 FOR t IN SELECT * FROM (VALUES ('records','INSERT OR UPDATE OR DELETE','id'),('idempotency_keys','INSERT OR UPDATE','principal_id,key'),('record_counters','INSERT OR UPDATE','entity_definition_id,scope_key'),('record_write_keys','INSERT OR UPDATE OR DELETE','idempotency_key,actor_principal_id'),('outbox','INSERT','id'),('workflow_ref','INSERT OR UPDATE','outbox_id'),('group_members','INSERT OR UPDATE OR DELETE','group_id,principal_id')) v(tbl,ev,k)
 LOOP EXECUTE format('CREATE TRIGGER tenant_move_capture AFTER %s ON %I FOR EACH ROW WHEN (current_setting(''nava.move_capture'',true) IS DISTINCT FROM ''off'') EXECUTE FUNCTION tenant_move_capture(%s)', t.ev,t.tbl,(SELECT string_agg(quote_literal(x),',') FROM unnest(string_to_array(t.k,',')) x)); END LOOP; END $$;

-- ===== create.sql
-- one ticket create, the rows the pipeline writes; :A tenant, :F fence statement
BEGIN; SELECT set_config('app.tenant_id',:'A',true) \g /dev/null
:F
SELECT gen_random_uuid() r, gen_random_uuid() o, gen_random_uuid() a \gset
INSERT INTO idempotency_keys(tenant_id,principal_id,key,request_hash,expires_at) VALUES (:'A',:'A',:'r',sha256('x'),now()+interval '1 day');
INSERT INTO record_counters(tenant_id,entity_definition_id,next) VALUES (:'A',:'A',2) ON CONFLICT (tenant_id,entity_definition_id,scope_key) DO UPDATE SET next=record_counters.next+1 RETURNING next \gset
INSERT INTO records(tenant_id,id,entity_definition_id,schema_version,number,state,data) VALUES (:'A',:'r',:'A',1,'TT-'||:next,'new',jsonb_build_object('title','Printer on floor 3 is broken','desc',repeat('lorem ipsum ',40)));
INSERT INTO audit_log(tenant_id,id,domain,action,subject_type,subject_id,entity_definition_id,version_after,actor_principal_id,source,diff,diff_salt,diff_sha256) VALUES (:'A',:'a','record','create','record',:'r',:'A',1,:'A','user',json_build_object('d',repeat('lorem ipsum ',45)),substr(sha256('s'),1,16),sha256('d'));
INSERT INTO record_write_keys(tenant_id,idempotency_key,actor_principal_id,definition_id,action,record_id,number,version,schema_version,audit_entry_id) VALUES (:'A',:'r',:'A',:'A','create',:'r','TT-'||:next,1,1,:'a');
INSERT INTO outbox(id,tenant_id,kind,dedupe_key,target_key,target_seq) VALUES (:'o',:'A','nava.interpreter',:'o',:'o',1);
INSERT INTO workflow_ref(tenant_id,outbox_id,record_id,kind) VALUES (:'A',:'o',:'r','nava.interpreter');
UPDATE idempotency_keys SET response_status=201,state='completed',response_body='{}' WHERE tenant_id=:'A' AND principal_id=:'A' AND key=:'r';
COMMIT;

-- ===== dbl.sh
P="docker exec -i rfc044-pg psql -d nava -qAt"
A=aaaaaaaa-0000-4000-8000-000000000001
K="hashtextextended('tenant_move:$A',0)"
reset(){ $P -U postgres -c "update tenants set state='active' where id='$A'"; }
reset
echo "== T1 snapshot: mover holds exclusive, flips state, commits; waiter's fence was already waiting"
for v in stable volatile onestmt; do
 (echo "begin; select pg_advisory_xact_lock($K); update tenants set state='moving' where id='$A'; select pg_sleep(2); commit;" | $P -U postgres >/dev/null) &
 sleep 0.8
 if [ $v = onestmt ]; then q="select (select state from tenants where id='$A') from (select pg_advisory_xact_lock_shared($K) offset 0) x"; else q="select tenant_fence_$v('$A')"; fi
 echo "$v waiter sees: $(echo "begin; select set_config('app.tenant_id','$A',true) \\g /dev/null
 $q; commit;" | $P -U nava_app)"
 wait; reset
done
echo "== T2 queued exclusive + second transaction of the same request"
(echo "begin; select pg_advisory_xact_lock_shared($K); select pg_sleep(4); commit;" | $P -U nava_app >/dev/null) &   # page/create tx
sleep 0.7
(echo "set lock_timeout='8s'; begin; select pg_advisory_xact_lock($K); commit;" | $P -U postgres >/dev/null) &        # mover queues
sleep 0.7
echo "set statement_timeout='1500ms'; begin; select pg_advisory_xact_lock_shared($K); commit;" | $P -U nava_app 2>&1 | head -1
wait
echo "== T3 wait on the recorded holders instead (read pg_locks as a runtime role)"
(echo "begin; select pg_advisory_xact_lock_shared($K); select pg_sleep(3); commit;" | $P -U nava_app >/dev/null) &
sleep 0.7
H="select string_agg(virtualtransaction,',') from pg_locks where locktype='advisory' and granted and database=(select oid from pg_database where datname='nava') and objsubid=1 and ((classid::bigint<<32)|objid::bigint)=$K"
echo "old holders: [$($P -U nava_tenant_export -c "$H")]"
echo "set statement_timeout='1500ms'; begin; select pg_advisory_xact_lock_shared($K) \\g /dev/null
select 'second tx of same request: not blocked'; commit;" | $P -U nava_app 2>&1
wait; echo "after they end: [$($P -U nava_tenant_export -c "$H")]"

-- ===== measure.sh
A=aaaaaaaa-0000-4000-8000-000000000001
S(){ docker exec rfc044-pg psql -U postgres -d nava -qAt -c "$1"; }
run(){ # label, F, n : WAL bytes per create, after a warm-up and a checkpoint-free window
 for i in 1 2 3; do docker exec rfc044-pg psql -U nava_app -d nava -q -v ON_ERROR_STOP=1 -v A=$A -v "F=$2" -f //tmp/create.sql || exit 1; done
 b=$(S "select pg_current_wal_insert_lsn()"); 
 for i in 1 2 3 4 5 6 7 8 9 10 11 12 13 14 15 16 17 18 19 20; do docker exec rfc044-pg psql -U nava_app -d nava -q -v ON_ERROR_STOP=1 -v A=$A -v "F=$2" -f //tmp/create.sql; done
 echo "$1: WAL bytes/create = $(S "select ((pg_current_wal_insert_lsn()-'$b')/20)::int"), log rows total = $(S "select count(*) from tenant_move_change")"; }
S "alter system set full_page_writes=off"; S "alter system set autovacuum=off"; S "select pg_reload_conf()" >/dev/null; S "checkpoint"
N="SELECT 1 \\g /dev/null"; F="SELECT tenant_fence(:'A') \\g /dev/null"
run "baseline, no fence no triggers" "$N"
docker exec -i rfc044-pg psql -U postgres -d nava -q < cap.sql
run "fence + triggers, tenant active" "$F"
S "update tenants set state='copying' where id='$A'"
run "fence + triggers, tenant copying" "$F"
S "select tbl,count(*) from tenant_move_change group by 1 order by 1"
echo "-- write with no fence:"; docker exec rfc044-pg psql -U nava_app -d nava -q -v ON_ERROR_STOP=1 -v A=$A -v "F=$N" -f //tmp/create.sql
S "update tenants set state='moving' where id='$A'"
echo "-- write while moving:"; docker exec rfc044-pg psql -U nava_app -d nava -q -v ON_ERROR_STOP=1 -v A=$A -v "F=$F" -f //tmp/create.sql
S "update tenants set state='active' where id='$A'"

-- ===== m1.sql
\set A '''aaaaaaaa-0000-4000-8000-000000000001'''
\set B '''bbbbbbbb-0000-4000-8000-000000000002'''
update tenants set state='importing' where id=:A;
GRANT SET ON PARAMETER session_replication_role TO nava_tenant_import;
GRANT SELECT ON tenants TO nava_tenant_import, nava_tenant_export;
GRANT INSERT,DELETE,SELECT ON records,audit_log,groups,outbox TO nava_tenant_import;
GRANT SELECT ON records TO nava_tenant_export;
CREATE POLICY t_sel ON tenants FOR SELECT TO nava_tenant_import,nava_tenant_export USING (id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY imp ON records FOR INSERT TO nava_tenant_import WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND EXISTS(SELECT 1 FROM tenants t WHERE t.id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND t.state='importing'));
CREATE POLICY imp ON audit_log FOR INSERT TO nava_tenant_import WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY imp ON groups FOR INSERT TO nava_tenant_import WITH CHECK (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid);
CREATE POLICY exp_row ON records FOR SELECT TO nava_tenant_export USING (tenant_id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND EXISTS(SELECT 1 FROM tenants t WHERE t.id=NULLIF(current_setting('app.tenant_id',true),'')::uuid AND t.state IN('importing')));
\echo == sealed audit entry, orphan record, as import role
SET ROLE nava_tenant_import;
\echo -- origin mode:
BEGIN; SELECT set_config('app.tenant_id',:A,true) \g /dev/null
INSERT INTO audit_log(tenant_id,id,occurred_at,txid,domain,action,subject_type,subject_id,actor_system,source,seq,prev_hash,entry_hash,sealed_at) VALUES(:A,gen_random_uuid(),'2026-01-01','5','record','create','record',:A,'x','system',1,sha256('a'),sha256('b'),now());
ROLLBACK;
RESET ROLE;

-- ===== m1b.sql
\set A '''aaaaaaaa-0000-4000-8000-000000000001'''
\set B '''bbbbbbbb-0000-4000-8000-000000000002'''
select current_user, (select rolsuper from pg_roles where rolname=current_user);
\echo -- replica mode, own tenant: sealed entry with an old txid, and a record with a missing type
BEGIN; SET LOCAL session_replication_role=replica; SELECT set_config('app.tenant_id',:A,true) \g /dev/null
INSERT INTO audit_log(tenant_id,id,occurred_at,txid,domain,action,subject_type,subject_id,entity_definition_id,version_after,actor_principal_id,source,seq,prev_hash,entry_hash,sealed_at) VALUES(:A,gen_random_uuid(),'2026-01-01','99999999','record','create','record',:A,:A,1,:A,'user',1,sha256('a'),sha256('b'),now());
INSERT INTO records(tenant_id,id,entity_definition_id,schema_version,number,state) VALUES(:A,gen_random_uuid(),gen_random_uuid(),1,'ZZ-1','new');
\echo -- replica mode, other tenant:
SAVEPOINT s; INSERT INTO records(tenant_id,id) VALUES(:B,gen_random_uuid()); ROLLBACK TO s;
\echo -- CHECK constraint still applies:
INSERT INTO records(tenant_id,id,schema_version) VALUES(:A,gen_random_uuid(),0); ROLLBACK TO s;
\echo -- generated column named in the insert:
INSERT INTO groups(tenant_id,id,keycloak_group_id,path,live) VALUES(:A,gen_random_uuid(),'gg','/a/b',true); ROLLBACK TO s;
\echo -- COPY FROM:
COPY records(tenant_id,id) FROM STDIN;
\.
ROLLBACK;


````
