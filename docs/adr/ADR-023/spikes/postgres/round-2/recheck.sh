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
two(){ # $1 title, $2 begin clause, $3 lock_timeout of run 2, $4 seconds run 1 keeps the lock after run 2 starts waiting
 echo "## $1"; n=$((n+1)); seed 25$n old new; i=$(id 25$n); open rk nava_rekey 8; open rk2 nava_rekey 9
 rk "$2 set local lock_timeout='200ms'; $ONE $(DROP $i old new)"
 echo "$2 set local lock_timeout='$3'; $ONE $(DROP $i new old) commit;" >&9; sleep $4; echo "   rk2 while rk1 holds the lock: $(st rk2)"
 echo "commit;" >&8; exec 8>&- 9>&-; wait $rk_pid $rk2_pid
 echo "   rk2 errors: $(grep ERROR /tmp/rk2.out | head -1)"; echo "   end state: $(WR $i)"; }
n=2
two "T28a opposite drops, READ COMMITTED, second waits longer than 200 ms" "begin;" 200ms 1
two "T28b same, second run allowed to wait, so it really runs after the first" "begin;" 20s 1
two "T28c same as b, but both runs in REPEATABLE READ" "begin isolation level repeatable read;" 20s 1
echo "## T29 rekey client freezes after inserting its wrap; Replace waits; SET LOCAL idle_in_transaction_session_timeout='5s'"; seed 290 old; i=$(id 290); start
rk "begin; $TO set local idle_in_transaction_session_timeout='5s'; $ONE $(RK $i)"; T0=$(date +%s%N)
echo "$A begin; $(LOCK $i) $(UPD $i) $(INS $i new) commit; select 'replaced';" >&7; sleep 1; echo "   after 1 s: app=$(st app) rk=$(st rk)"
for k in $(seq 200); do grep -q replaced /tmp/app.out && break; sleep .1; done; echo "   Replace finished after about $(( ($(date +%s%N)-T0)/1000000 )) ms"
q nava_rekey "begin; set local lock_timeout='200ms'; $ONE commit; select 'lock free again'" | tail -1
exec 7>&- 8>&-; wait; echo "   app errors: $(grep -c ERROR /tmp/app.out)  end state: $(WR $i)"
stress(){ # $1 = advisory statement or empty
 q postgres "truncate tenant_secret cascade" >/dev/null 2>&1; : >/tmp/a.sql; : >/tmp/b.sql; echo "$A" >/tmp/c.sql
 for k in $(seq 1000 1149); do i=$(id $k); echo "insert into tenant_secret(tenant_id,id,kind,ciphertext) values('$TA','$i','inbound_hmac',$CT); insert into tenant_secret_key values('$TA','$i',1,'$(K old)','w'),('$TA','$i',1,'$(K new)','w');"; done >/tmp/s.sql
 (echo "$A"; cat /tmp/s.sql) | psql -X -q -U nava_app -d postgres
 for r in 1 2 3; do for k in $(seq 1000 1149); do i=$(id $k)
  echo "begin; $TO $1 $(DROP $i old new) commit; begin; $TO $1 insert into tenant_secret_key select tenant_id,secret_id,secret_version,'$(K old)','r' from tenant_secret_key where secret_id='$i' and kek_id='$(K new)' on conflict do nothing; commit;" >>/tmp/a.sql
  echo "begin; $TO $1 $(DROP $i new old) commit; begin; $TO $1 $(RK $i) commit;" >>/tmp/b.sql
  echo "begin; $(LOCK $i) $(UPD $i) $(INS $i new) commit;" >>/tmp/c.sql; done; done
 for f in a b; do psql -X -q -At -U nava_rekey -d postgres -f /tmp/$f.sql >/tmp/$f.out 2>&1 & done; psql -X -q -At -U nava_app -d postgres -f /tmp/c.sql >/tmp/c.out 2>&1 & wait
 echo "   customer errors: $(grep -c ERROR /tmp/c.out) of 450 replaces; Replaces applied: $(q postgres "select sum(version-1) from tenant_secret")"
 echo "   rotation errors: $(cat /tmp/a.out /tmp/b.out | grep ERROR | sed 's/.*ERROR: *//' | sort | uniq -c | tr '\n' ';')"
 echo "   secrets with no wrap: $(q nava_rekey "select count(*) from tenant_secret s where not exists(select 1 from tenant_secret_key k where k.tenant_id=s.tenant_id and k.secret_id=s.id)") of 150"; }
echo "## T30a two opposite rekey+drop runs and a Replace loop, 150 secrets x 3, WITH the lock"; stress "$ONE"
echo "## T30b control, WITHOUT the lock"; stress ""
echo DONE
