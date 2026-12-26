#!/bin/bash
# RFC-049 rev 1: the Postgres specialist's round 1 harness, run against the revised SQL. Runs INSIDE a postgres:16.10 container. Two real sessions per case,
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
 echo "   end state: $(q postgres "select coalesce(string_agg(case right(kek_id,1) when '0' then 'old' when '1' then 'new' when '2' then 'pod' else 'out' end||'@v'||secret_version,', ' order by kek_id),'no wraps') from tenant_secret_key where secret_id='$1'"), secret rows $(q postgres "select count(*) from tenant_secret where id='$1'")"; }
K(){ case $1 in old) echo inbound:local:s1:00000000000000000000000000000000;; new) echo inbound:local:s1:11111111111111111111111111111111;; pod) echo inbound:local:s1:22222222222222222222222222222222;; out) echo outbound:local:s1:33333333333333333333333333333333;; esac; }
id(){ printf '%08d-0000-0000-0000-000000000000' $1; }
seed(){ local i=$(id $1); shift; local k=; for x in "$@"; do k="$k insert into tenant_secret_key values('$TA','$i',1,'$(K $x)','w');"; done
 qq nava_app "$A begin; insert into tenant_secret(tenant_id,id,kind,ciphertext) values('$TA','$i','inbound_hmac',$CT); $k commit;"; }
LOCK(){ echo "select version, 1/(current_setting('transaction_isolation')='read committed')::int as rc from tenant_secret where id='$1' for update;"; }
LOCK0(){ echo "select 1 from tenant_secret where id='$1' for update;"; }
UPD(){ echo "delete from tenant_secret_key where secret_id='$1'; update tenant_secret set ciphertext=$CT,version=version+1,replaced_at=now() where id='$1';"; }
INS(){ echo "insert into tenant_secret_key select '$TA','$1',version,'$(K $2)','app' from tenant_secret where id='$1';"; }
TO="set local lock_timeout='200ms';"
RK(){ echo "insert into tenant_secret_key select tenant_id,secret_id,secret_version,'$(K new)','rekey' from tenant_secret_key where secret_id='$1' and kek_id='$(K old)' on conflict (tenant_id,secret_id,kek_id) do nothing;"; }
DROP(){ local o=${2:-old} t=${3:-new}; echo "delete from tenant_secret_key o where o.kek_id='$(K $o)' and o.secret_id='$1' and exists(select 1 from tenant_secret_key n where n.tenant_id=o.tenant_id and n.secret_id=o.secret_id and n.secret_version=o.secret_version and n.kek_id='$(K $t)');"; }
ONE="select pg_advisory_xact_lock(hashtext('nava_rekey'));"
PASS(){ qq nava_rekey "begin; $TO $ONE $1 commit;"; }
WR(){ q postgres "select coalesce(string_agg(case right(kek_id,1) when '0' then 'old' when '1' then 'new' when '2' then 'pod' else 'out' end||'@v'||secret_version,', ' order by kek_id),'no wraps') from tenant_secret_key where secret_id='$1'"; }
q postgres "select version()"
echo "## T12a Replace, REPEATABLE READ, no guard: still fails late"; seed 121 old; i=$(id 121); start
app "$A begin isolation level repeatable read; select count(*) from tenant_secret;"; rk "begin; $TO $(RK $i) commit;"; app "$(LOCK0 $i) $(UPD $i)"; fin $i
echo "## T12b with the guard: refused at the lock statement, nothing written"; seed 122 old; i=$(id 122); start
app "$A begin isolation level repeatable read; select count(*) from tenant_secret;"; app "$(LOCK $i)"; fin $i
echo "## T13 stale replica: Replace seals to old while the guarded drop runs"; seed 13 old new; i=$(id 13); start
app "$A begin; $(LOCK $i) $(UPD $i) $(INS $i old)"; echo "begin; $TO $(DROP $i)" >&8; app "commit;"; fin $i
echo "   status, wraps under old: $(q nava_rekey "select count(*) from tenant_secret_key where kek_id='$(K old)' and secret_id='$i'")"
PASS "$(RK $i)"; PASS "$(DROP $i)"; echo "   after a second rekey and drop: $(WR $i)"
echo "## T14 Replace has inserted new@v2 (uncommitted), rekey then runs"; seed 14 old; i=$(id 14); start
app "$A begin; $(LOCK $i) $(UPD $i) $(INS $i new)"; echo "begin; $TO $(RK $i)" >&8; app "commit;"; fin $i
for n in 1 2 3; do echo "## T15b run $n: rekey between Replace's update and its insert"; seed 15$n old; i=$(id 15$n); start
app "$A begin; $(LOCK $i) $(UPD $i)"; echo "begin; $TO insert into tenant_secret_key values('$TA','$i',1,'$(K new)','rekey') on conflict do nothing;" >&8; app "$(INS $i new)"; fin $i; done
for n in 1 2 3; do echo "## T15e run $n: as T15b, Replace pauses 1.5 s"; seed 18$n old; i=$(id 18$n); start
app "$A begin; $(LOCK $i) $(UPD $i)"; echo "begin; $TO insert into tenant_secret_key values('$TA','$i',1,'$(K new)','rekey') on conflict do nothing;" >&8; sleep 1.5; app "$(INS $i new)"; fin $i; done
echo "## T15f rekey skipped by the timeout, stale replica wrote old@v2; next pass"; seed 157 old; i=$(id 157); start
app "$A begin; $(LOCK $i) $(UPD $i)"; echo "begin; $TO insert into tenant_secret_key values('$TA','$i',1,'$(K new)','rekey') on conflict do nothing;" >&8; sleep .5; app "$(INS $i old)"; fin $i
PASS "$(RK $i)"; echo "   after the next pass: $(WR $i)"
echo "## T16b Delete with the row lock, rekey wrap in flight"; seed 161 old; i=$(id 161); start
rk "begin; $TO $(RK $i)"; app "$A begin; $(LOCK $i) delete from tenant_secret_key where secret_id='$i'; delete from tenant_secret where id='$i';"; rk "commit;"; fin $i
echo "## T17b drop, one secret per tx, vs one app tx replacing both"; seed 171 old new; seed 172 old new; i=$(id 171); j=$(id 172); start
app "$A begin; $(LOCK $j) $(UPD $j)"; rk "begin; $TO $(DROP $i) commit;"; echo "begin; $TO $(DROP $j)" >&8; app "$(LOCK $i) $(UPD $i)"; app "$(INS $i new) $(INS $j new)"; app "commit;"; fin $i; echo "   second secret: $(WR $j)"
echo "## T24 cancelled pod move: old + other pod's wrap, drop old target new"; seed 24 old pod; i=$(id 24); PASS "$(DROP $i)"; echo "   $(WR $i)"
echo "## T25 two opposite drops at once, WITHOUT the single-run lock"; seed 251 old new; i=$(id 251); start; open rk2 nava_rekey 9
rk "begin; $TO $(DROP $i old new)"; echo "begin; $TO $(DROP $i new old) commit;" >&9; sleep .3; rk "commit;"; echo "\\q" >&9; exec 9>&-; fin $i
echo "## T25b same WITH the single-run lock"; seed 252 old new; i=$(id 252); start; open rk2 nava_rekey 9
rk "begin; $TO $ONE $(DROP $i old new)"; echo "begin; $TO $ONE $(DROP $i new old) commit;" >&9; sleep .1; rk "commit;"; sleep .3; echo "\\q" >&9; exec 9>&-; fin $i
echo "## T22 status finds: no wrap, wrong pair, unexpected key"; q postgres "truncate tenant_secret cascade"; seed 221; seed 222 out; seed 223 new; seed 224 pod
echo "no wrap: $(q nava_rekey "select count(*) from tenant_secret s where not exists(select 1 from tenant_secret_key k where k.tenant_id=s.tenant_id and k.secret_id=s.id)")"
echo "wrong pair: $(q nava_rekey "select count(*) from tenant_secret s join tenant_secret_key k on k.tenant_id=s.tenant_id and k.secret_id=s.id where split_part(k.kek_id,':',1) <> case s.kind when 'inbound_hmac' then 'inbound' else 'outbound' end")"
echo "not an expected kek_id: $(q nava_rekey "select count(*) from tenant_secret_key where kek_id not in ('$(K new)','$(K out)')")"
q nava_rekey "select ciphertext from tenant_secret"
echo "## T26 each service sees only its own pair (A holds one inbound and one ai secret)"; q postgres "truncate tenant_secret cascade"; seed 261 new; i=$(id 262)
qq nava_app "$A begin; insert into tenant_secret(tenant_id,id,kind,ciphertext) values('$TA','$i','ai_model_key',$CT); insert into tenant_secret_key values('$TA','$i',1,'$(K out)','w'); commit;"
for r in nava_inbound nava_worker; do echo "$r: $(qq $r "$A select (select string_agg(kind,',') from tenant_secret)||' / '||(select string_agg(split_part(kek_id,':',1),',') from tenant_secret_key)")"; done
echo DONE
