C=tick1325-pg
P() { docker exec -i $C psql -X -q -U "$1" -d postgres -v ON_ERROR_STOP=0 -At 2>&1; }
A="set app.tenant_id='aaaaaaaa-0000-0000-0000-000000000000';"; B="set app.tenant_id='bbbbbbbb-0000-0000-0000-000000000000';"
TA=aaaaaaaa-0000-0000-0000-000000000000; TB=bbbbbbbb-0000-0000-0000-000000000000
S1=11111111-0000-0000-0000-000000000000; S2=22222222-0000-0000-0000-000000000000
CT="decode(repeat('ab',40),'hex')"
echo "## T1 app writes A's hmac secret, B's ai key"
echo "$A begin; insert into tenant_secret(tenant_id,id,kind,ciphertext) values('$TA','$S1','inbound_hmac',$CT); insert into tenant_secret_key values('$TA','$S1',1,'k1','w1'); insert into consumer values('$TA',1,'$S1'); commit;
$B begin; insert into tenant_secret(tenant_id,id,kind,ciphertext) values('$TB','$S2','ai_model_key',$CT); insert into tenant_secret_key values('$TB','$S2',1,'k1','w1'); commit;" | P nava_app
echo "## T2 app reads ciphertext -> denied"; echo "$A select ciphertext from tenant_secret; select wrapped_dek from tenant_secret_key;" | P nava_app
echo "## T3 tenant A asks for B's id, then an unknown id (worker): both 0 rows"
echo "$A select count(*) from tenant_secret where id='$S2'; select count(*) from tenant_secret where id=gen_random_uuid();" | P nava_worker
echo "## T4 no tenant set (worker)"; echo "select count(*) from tenant_secret;" | P nava_worker
echo "## T5 inbound sees hmac of A (1), not B's ai key even under B (0)"; echo "$A select count(*) from tenant_secret; $B select count(*) from tenant_secret;" | P nava_inbound
echo "## T6 A's row naming B's secret -> FK refuses"; echo "$A insert into consumer values('$TA',2,'$S2');" | P nava_app
echo "## T7 delete a secret in use -> FK refuses"; echo "$A begin; delete from tenant_secret_key where secret_id='$S1'; delete from tenant_secret where id='$S1'; rollback;" | P nava_app
echo "## T8 rekey: no access to tenant_secret; sees all tenants' wraps"; echo "select count(*) from tenant_secret; select count(*) from tenant_secret_key;" | P nava_rekey
REPL() { echo "$A begin; $1 delete from tenant_secret_key where secret_id='$S1'; update tenant_secret set ciphertext=$CT, version=version+1, replaced_at=now() where id='$S1'; insert into tenant_secret_key select '$TA','$S1',version,'k1','new' from tenant_secret where id='$S1'; commit; select 'replace done, version='||version from tenant_secret where id='$S1';" | P nava_app; }
echo "## T9 replace commits between rekey's read and its insert -> stale wrap refused"
REPL "select 1 from tenant_secret where id='$S1' for update;"
echo "insert into tenant_secret_key values('$TA','$S1',1,'k2','stale');" | P nava_rekey
echo "## T10 rekey has inserted (uncommitted) when replace starts, replace WITHOUT row lock first"
(echo "begin; insert into tenant_secret_key values('$TA','$S1',2,'k2','w'); select pg_sleep(4); commit;" | P nava_rekey) & sleep 1.5; REPL ""; wait
echo "delete from tenant_secret_key where kek_id='k2';" | P nava_rekey
echo "## T11 same, replace takes the row lock first"
V=$(echo "$A select version from tenant_secret where id='$S1';" | P nava_app)
(echo "begin; insert into tenant_secret_key values('$TA','$S1',$V,'k2','w'); select pg_sleep(4); commit;" | P nava_rekey) & sleep 1.5; REPL "select 1 from tenant_secret where id='$S1' for update;"; wait
echo "select secret_version,kek_id,convert_from(wrapped_dek,'utf8') from tenant_secret_key where secret_id='$S1';" | P nava_rekey
