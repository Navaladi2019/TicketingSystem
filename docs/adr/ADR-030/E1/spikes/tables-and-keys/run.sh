#!/bin/bash
# Runs inside a throwaway postgres:16 container: docker exec -i <name> bash < run.sh, with check.sql at /check.sql
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
P < /check.sql
t(){ r=$1; s=$2; shift 2; echo "BEGIN; SET LOCAL ROLE $r; $s $* COMMIT;" | P; }
A1="SET LOCAL notify.app_id='1';"; T11="$A1 SET LOCAL notify.tenant_id='11';"; T12="$A1 SET LOCAL notify.tenant_id='12';"
ON="SET LOCAL spike.lock='on';"; OFF="SET LOCAL spike.lock='off';"
S="DO \$\$ BEGIN PERFORM pg_sleep(3); END \$\$;"
t notify_owner "$A1" "INSERT INTO application VALUES(1); INSERT INTO tenant VALUES(1,11),(1,12);"
t notify_owner "SET LOCAL notify.app_id='2';" "INSERT INTO application VALUES(2); INSERT INTO tenant VALUES(2,21);"
echo "T1 one table, optional tenant: tenant 11's request forgets its WHERE"
t notify_api "$T11" "INSERT INTO one_table VALUES(1,NULL,'t','shared'),(1,11,'t','own 11'),(1,12,'t','own 12'); SELECT '   '||body FROM one_table;"
t notify_api "$T11" "INSERT INTO topic_template VALUES(1,'t',1,'en','shared'); INSERT INTO tenant_topic_template VALUES(1,11,'t',1,'en','own 11');"
t notify_api "$T12" "INSERT INTO tenant_topic_template VALUES(1,12,'t',1,'en','own 12');"
echo "T2 two tables, the same mistake: api, then worker"
for r in notify_api notify_worker; do t $r "$T11" "SELECT '   '||body FROM topic_template; SELECT '   '||body FROM tenant_topic_template;"; done
echo "T3 tenant texts without a tenant set"
t notify_api "$A1" "SELECT body FROM tenant_topic_template;"
echo "T4 tenant 11 writes a text for tenant 12"
t notify_api "$T11" "INSERT INTO tenant_topic_template VALUES(1,12,'t',2,'en','x');"
echo "T5 application 2 reads the shared texts of application 1"
echo "   rows: $(t notify_api "SET LOCAL notify.app_id='2';" "SELECT count(*) FROM topic_template;")"
key(){ echo "INSERT INTO api_key VALUES(1,$1,'$2',$3);"; }
echo "K1 no lock on the application: one key exists, two more at once"
t notify_owner "$A1 $OFF" "$(key 1 '{send}' NULL)"
t notify_owner "$A1 $OFF" "$(key 2 '{send}' NULL) $S" & sleep 1; t notify_owner "$A1 $OFF" "$(key 3 '{send}' NULL)"; wait
C="SELECT '   live: '||count(*) FROM api_key WHERE scopes="
echo "$C'{send}'" | P
echo "K2 with the lock, the same"
t notify_owner "$A1 $ON" "$(key 4 '{token}' NULL)"
t notify_owner "$A1 $ON" "$(key 5 '{token}' NULL) $S" & sleep 1; t notify_owner "$A1 $ON" "$(key 6 '{token}' NULL)"; wait
echo "$C'{token}'" | P
echo "K3 other scopes, or a tenant limit, count on their own; a revoked key doesn't count; it can't come back as a third"
t notify_owner "$A1 $ON" "$(key 7 '{send,token}' NULL) $(key 8 '{token}' 11) SELECT '   both added';"
t notify_owner "$A1 $ON" "UPDATE api_key SET revoked_at=now() WHERE id=4; $(key 9 '{token}' NULL) SELECT '   replaced';"
t notify_owner "$A1 $ON" "UPDATE api_key SET revoked_at=NULL WHERE id=4;"
trig(){ echo "DROP TRIGGER IF EXISTS refuse_retired ON encryption_key; CREATE TRIGGER refuse_retired $1 INSERT ON encryption_key FOR EACH ROW EXECUTE FUNCTION refuse_retired();" | P; }
race(){ t notify_rekey "" "INSERT INTO encryption_key VALUES($1,NULL,'\\x01');"
  t notify_rekey "" "DELETE FROM encryption_key WHERE id=$1; $S" & sleep 1; t notify_rekey "" "INSERT INTO encryption_key VALUES($1,NULL,'\\x02');"; wait
  echo "SELECT '   in use: '||(SELECT count(*) FROM encryption_key WHERE id=$1)||', retired: '||(SELECT count(*) FROM encryption_key_retired WHERE id=$1)" | P; }
echo "R1 the check runs BEFORE INSERT: id added again while its delete is being committed"; trig BEFORE; race 101
echo "R2 the check runs AFTER INSERT, the same"; trig AFTER; race 102
echo "R3 added again later"
t notify_rekey "" "INSERT INTO encryption_key VALUES(102,NULL,'\\x02');"
echo "R4 notify_rekey empties the list, or changes a key's row"
t notify_rekey "" "DELETE FROM encryption_key_retired;"; t notify_rekey "" "UPDATE encryption_key SET check_value='\\x03';"
echo "R5 api and worker add a key, or read the list"
for r in notify_api notify_worker; do t $r "" "INSERT INTO encryption_key VALUES(9,NULL,'\\x01');"; t $r "" "SELECT * FROM encryption_key_retired;"; done
echo "S1 two tenants of one application hand over 60 people each at the same moment, cap 100"
M="'2026-01-01 10:00+00'"
t notify_api "$T11" "INSERT INTO handover VALUES(1,11,1); SELECT add_sends(60,$M); $S" & sleep 1; t notify_api "$T12" "INSERT INTO handover VALUES(1,12,1); SELECT add_sends(60,$M);"; wait
echo "SELECT '   handovers saved: '||count(*)||', count: '||(SELECT sent FROM send_count WHERE app_id=1) FROM handover" | P
echo "S2 the refused one again in the next minute"
t notify_api "$T12" "INSERT INTO handover VALUES(1,12,1); SELECT add_sends(60,'2026-01-01 10:01+00');"
echo "S3 application 2 has a count of its own"
t notify_api "SET LOCAL notify.app_id='2';" "SELECT add_sends(60,'2026-01-01 10:01+00'); SELECT '   rows it sees: '||count(*) FROM send_count;"
echo FINISHED
