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
q postgres "select version()"
q postgres "truncate tenant_secret cascade"
for n in 1 2 3; do echo "## T15d run $n: as T15a, but Replace pauses 1.5 s before inserting its wrap. No mitigation"; seed 18$n old; i=$(id 18$n); start
app "$A begin; $(LOCK $i) $(UPD $i)"; rk "begin; $(RK $i)"; sleep 1.5; app "$(INS $i new)"; fin $i; done
echo "## T15e as T15d, rekey SET LOCAL lock_timeout='200ms'"; seed 185 old; i=$(id 185); start
app "$A begin; $(LOCK $i) $(UPD $i)"; echo "begin; set local lock_timeout='200ms'; $(RK $i)" >&8; sleep 1.5; app "$(INS $i new)"; fin $i
echo "## T17b drop, one secret per tx, vs the same two-secret app tx"; seed 191 old new; seed 192 old new; i=$(id 191); j=$(id 192); start
app "$A begin; $(LOCK $j) $(UPD $j)"; rk "begin; $(DROP $i) commit;"; rk "begin; $(DROP $j)"; app "$(LOCK $i) $(UPD $i)"; app "$(INS $i new) $(INS $j new)"; app "commit;"; fin $i
echo DONE
