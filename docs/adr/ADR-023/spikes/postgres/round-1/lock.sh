#!/bin/bash
# RFC-049 critique round 1 (Postgres). Runs INSIDE a postgres:16.10 container. Two real sessions per case,
# stepped on pg_stat_activity (idle in transaction / waiting on a Lock), not on sleeps.
TA=aaaaaaaa-0000-0000-0000-000000000000; A="set app.tenant_id='$TA';"; CT="decode(repeat('ab',40),'hex')"
q(){ psql -X -q -At -U "$1" -d postgres -c "$2" 2>&1; }
qq(){ echo "$2" | psql -X -q -At -U "$1" -d postgres 2>&1; }
open(){ rm -f /tmp/$1.in /tmp/$1.out; mkfifo /tmp/$1.in; PGAPPNAME=$1 psql -X -q -At -U $2 -d postgres </tmp/$1.in >/tmp/$1.out 2>&1 & eval "$1_pid=$!"; eval "exec $3>/tmp/$1.in"; }
start(){ open app nava_app 7; open rk nava_rekey 8; }
app(){ echo "$1" >&7; settle app; }; rk(){ echo "$1" >&8; settle rk; }
st(){ q postgres "select coalesce(max(case when wait_event_type='Lock' then 'WAITS('||wait_event||')' else state end),'gone') from pg_stat_activity where application_name='$1'"; }
settle(){ sleep 0.15; for n in $(seq 100); do s=$(st $1); case "$s" in active) sleep 0.05;; *) break;; esac; done; echo "   $1: $s"; }
fin(){ sleep 1.6; echo "   after 1.6 s: app=$(st app) rk=$(st rk)"; echo 'commit;' >&8; echo 'commit;' >&7; exec 7>&- 8>&-; wait $app_pid $rk_pid
 echo "   app errors: $(grep ERROR /tmp/app.out | head -2 | tr '\n' ' ')"; echo "   rk  errors: $(grep ERROR /tmp/rk.out | head -2| tr '\n' ' ')"
 echo "   end state: $(q postgres "select coalesce(string_agg(kek_id||'@v'||secret_version,', ' order by kek_id),'no wraps') from tenant_secret_key where secret_id='$1'"), secret rows $(q postgres "select count(*) from tenant_secret where id='$1'")"; }
id(){ printf '%08d-0000-0000-0000-000000000000' $1; }
seed(){ local i=$(id $1); shift; local k=; for x in "$@"; do k="$k insert into tenant_secret_key values('$TA','$i',1,'$x','w');"; done
 qq nava_app "$A begin; insert into tenant_secret(tenant_id,id,kind,ciphertext) values('$TA','$i','inbound_hmac',$CT); $k commit;"; }
LOCK(){ echo "select 1 from tenant_secret where id='$1' for update;"; }
UPD(){ echo "delete from tenant_secret_key where secret_id='$1'; update tenant_secret set ciphertext=$CT,version=version+1,replaced_at=now() where id='$1';"; }
INS(){ echo "insert into tenant_secret_key select '$TA','$1',version,'$2','app' from tenant_secret where id='$1';"; }
RK(){ echo "insert into tenant_secret_key values('$TA','$1',1,'new','rekey') on conflict (tenant_id,secret_id,kek_id) do nothing;"; }
DROP(){ echo "delete from tenant_secret_key o where o.kek_id='old' and o.secret_id='$1' and exists(select 1 from tenant_secret_key n where n.tenant_id=o.tenant_id and n.secret_id=o.secret_id and n.kek_id='new');"; }
ADV(){ echo "select pg_advisory_xact_lock(hashtextextended('tenant_secret:$TA:$1',0));"; }
q postgres "select version()"; q postgres "show deadlock_timeout"

echo "## T12 Replace under REPEATABLE READ, snapshot taken before rekey commits"; seed 12 old; i=$(id 12); start
app "$A begin isolation level repeatable read; select count(*) from tenant_secret;"; rk "begin; $(RK $i) commit;"; app "$(LOCK $i) $(UPD $i)"; app "$(INS $i new)"; fin $i
echo "## T14 Replace has inserted new@v2 (uncommitted), rekey then inserts new@v1"; seed 14 old; i=$(id 14); start
app "$A begin; $(LOCK $i) $(UPD $i) $(INS $i new)"; rk "begin; $(RK $i)"; app "commit;"; fin $i
for n in 1 2 3; do echo "## T15a run $n: Replace holds row lock; rekey inserts new@v1; Replace inserts new@v2. No mitigation"; seed 15$n old; i=$(id 15$n); start
app "$A begin; $(LOCK $i) $(UPD $i)"; rk "begin; $(RK $i)"; app "$(INS $i new)"; fin $i; done
echo "## T15b same, rekey SET LOCAL lock_timeout='200ms'"; seed 155 old; i=$(id 155); start
app "$A begin; $(LOCK $i) $(UPD $i)"; echo "begin; set local lock_timeout='200ms'; $(RK $i)" >&8; app "$(INS $i new)"; fin $i
echo "## T15c same, both take one advisory xact lock first"; seed 156 old; i=$(id 156); start
app "$A begin; $(ADV $i) $(LOCK $i) $(UPD $i)"; rk "begin; $(ADV $i) $(RK $i)"; app "$(INS $i new)"; app "commit;"; fin $i
echo "## T16a Delete WITHOUT row lock, rekey wrap in flight"; seed 160 old; i=$(id 160); start
rk "begin; $(RK $i)"; app "$A begin; delete from tenant_secret_key where secret_id='$i'; delete from tenant_secret where id='$i';"; rk "commit;"; fin $i
echo "## T16b Delete WITH row lock first"; seed 161 old; i=$(id 161); start
rk "begin; $(RK $i)"; app "$A begin; $(LOCK $i) delete from tenant_secret_key where secret_id='$i'; delete from tenant_secret where id='$i';"; rk "commit;"; fin $i
echo "## T13 stale replica: Replace seals to old while the guarded drop runs"; seed 13 old new; i=$(id 13); start
app "$A begin; $(LOCK $i) $(UPD $i) $(INS $i old)"; rk "begin; $(DROP $i)"; app "commit;"; fin $i
echo "## T17 drop holds wraps of two secrets in one tx; one app tx replaces both in the other order"; seed 171 old new; seed 172 old new; i=$(id 171); j=$(id 172); start
app "$A begin; $(LOCK $j) $(UPD $j)"; rk "begin; $(DROP $i)"; rk "$(DROP $j)"; app "$(LOCK $i) $(UPD $i)"; app "$(INS $i new) $(INS $j new)"; fin $i
echo "## T18 rekey reads kind (needed by status --by-tenant)"; q nava_rekey "select tenant_id,kind from tenant_secret"
echo "## T19 a secret with no wrap commits"; i=$(id 19); seed 19; q postgres "select 'secret rows '||count(*) from tenant_secret where id='$i'"; echo "visible to rekey: $(q nava_rekey "select count(*) from tenant_secret_key where secret_id='$i'")"
echo "## T21 with SELECT(tenant_id,id,kind,version) and a SELECT policy for nava_rekey"
q postgres "grant select (tenant_id,id,kind,version) on tenant_secret to nava_rekey"; q postgres "create policy s_rk_sel on tenant_secret for select to nava_rekey using (true)"
echo "by kind: $(q nava_rekey "select kind,count(*) from tenant_secret group by 1")"; echo "no wrap at all: $(q nava_rekey "select count(*) from tenant_secret s where not exists(select 1 from tenant_secret_key k where k.tenant_id=s.tenant_id and k.secret_id=s.id)")"; q nava_rekey "select ciphertext from tenant_secret"
echo "## P1 plans: 20,000 secrets, 2,000 tenants, 2 wraps of 1,168 B each"
psql -X -q -At -U postgres -d postgres <<S
truncate tenant_secret cascade;
insert into tenant_secret(tenant_id,id,kind,ciphertext) select md5((g%2000)::text)::uuid, md5('s'||g)::uuid, case when g%4=0 then 'ai_model_key' else 'inbound_hmac' end, decode(repeat(md5(g::text),4),'hex') from generate_series(1,20000) g;
insert into tenant_secret_key select tenant_id,id,1,k,decode(repeat(md5(id::text||k),73),'hex') from tenant_secret, (values('old'),('new')) v(k);
vacuum analyze tenant_secret; vacuum analyze tenant_secret_key;
select relname, pg_size_pretty(pg_relation_size(oid)) from pg_class where relname ~ '^tenant_secret' and relkind in ('r','i') order by 1;
S
i=$(q postgres "select id from tenant_secret where tenant_id=md5('7')::uuid order by id limit 1"); t=$(q postgres "select md5('7')::uuid")
E="explain (analyze,buffers,costs off,timing off,summary off)"
echo "-- Load as nava_worker"; qq nava_worker "set app.tenant_id='$t'; $E select s.version,s.ciphertext,k.kek_id,k.wrapped_dek from tenant_secret s join tenant_secret_key k on k.tenant_id=s.tenant_id and k.secret_id=s.id and k.secret_version=s.version where s.tenant_id='$t' and s.id='$i' and s.kind='inbound_hmac';"
B="$E select o.tenant_id,o.secret_id,o.secret_version,o.wrapped_dek from tenant_secret_key o where (o.tenant_id,o.secret_id)>('$t','$i') and o.kek_id='old' and not exists(select 1 from tenant_secret_key n where n.tenant_id=o.tenant_id and n.secret_id=o.secret_id and n.kek_id='new') order by o.tenant_id,o.secret_id limit 100;"
psql -X -q -U postgres -d postgres -c "delete from tenant_secret_key where kek_id='new' and get_byte(uuid_send(secret_id),0)<128" -c "vacuum analyze tenant_secret_key"
echo "-- rekey batch, WITH index (kek_id,tenant_id,secret_id)"; qq nava_rekey "$B"
q postgres "drop index tenant_secret_key_kek"; echo "-- rekey batch, WITHOUT it"; qq nava_rekey "$B"
echo "-- status count WITHOUT it"; qq nava_rekey "$E select kek_id,count(*) from tenant_secret_key group by 1;"
echo DONE
