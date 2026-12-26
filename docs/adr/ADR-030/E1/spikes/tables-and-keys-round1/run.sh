#!/bin/bash
# As in ../tables-and-keys, with the rules changed after review round 1
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
P < /check.sql
t(){ r=$1; s=$2; shift 2; echo "BEGIN $ISO; SET LOCAL ROLE $r; $s $* COMMIT;" | P; }
A1="SET LOCAL notify.app_id='1';"; T11="$A1 SET LOCAL notify.tenant_id='11';"; T12="$A1 SET LOCAL notify.tenant_id='12';"
S="DO \$\$ BEGIN PERFORM pg_sleep(3); END \$\$;"
t notify_owner "$A1" "INSERT INTO application VALUES(1); INSERT INTO send_count(app_id) VALUES(1);"
echo "W1 no tenant set: topic and shared text are written and changed"
t notify_api "$A1" "INSERT INTO topic VALUES(1,'code',0); INSERT INTO topic_template VALUES(1,'code',1,'en','app'); UPDATE topic SET delay=1; UPDATE topic_template SET body='app 2'; SELECT '   ok';"
echo "W2 bound to tenant 11: insert and update, topic then text"
t notify_api "$T11" "INSERT INTO topic VALUES(1,'x',0);"; t notify_api "$T11" "UPDATE topic SET delay=9;"
t notify_api "$T11" "INSERT INTO topic_template VALUES(1,'code',2,'en','by 11');"; t notify_api "$T11" "UPDATE topic_template SET body='by 11';"
echo "W3 tenant 12 still reads"; t notify_api "$T12" "SELECT '   '||body FROM topic_template;"
ins(){ echo "INSERT INTO api_key SELECT 1,$1,'$2',NULL,min(s) FROM generate_series(1,2) s WHERE s NOT IN (SELECT slot FROM api_key WHERE scopes='$2' AND tenant_id IS NULL AND revoked_at IS NULL);"; }
n=0; for ISO in "ISOLATION LEVEL READ COMMITTED" "ISOLATION LEVEL REPEATABLE READ"; do n=$((n+1)); echo "== $ISO"
echo "K1 one key exists, two more at once"
t notify_owner "$A1" "$(ins ${n}1 "{s$n}")"; t notify_owner "$A1" "$(ins ${n}2 "{s$n}") $S" & sleep 1; t notify_owner "$A1" "$(ins ${n}3 "{s$n}")"; wait
echo "SELECT '   live: '||count(*) FROM api_key WHERE scopes='{s$n}'" | P
echo "R1 id added again while its delete is being committed, then later"
t notify_rekey "" "INSERT INTO encryption_key VALUES($n,NULL,'\\x01');"
t notify_rekey "" "DELETE FROM encryption_key WHERE id=$n; $S" & sleep 1; t notify_rekey "" "INSERT INTO encryption_key VALUES($n,NULL,'\\x02');"; wait
t notify_rekey "" "INSERT INTO encryption_key VALUES($n,NULL,'\\x02');"
done; ISO=""
echo "K2 a third in turn, scopes unsorted, twice the same, none"
t notify_owner "$A1" "$(ins 90 '{s1}')"
for s in '{token,send}' '{send,send}' '{}'; do t notify_owner "$A1" "INSERT INTO api_key VALUES(1,91,'$s',NULL,1);"; done
echo "K3 60 pairs at the same instant, other scopes each"
for i in $(seq 1 60); do for k in 1 2; do t notify_owner "$A1" "INSERT INTO api_key VALUES(1,$((1000+i*10+k)),'{p$i-$k}',NULL,1);" & done; wait; done | sort | uniq -c
echo "SELECT '   saved: '||count(*) FROM api_key WHERE id>1000" | P
echo "R2 notify key add twice, ON CONFLICT DO NOTHING; rekey empties or reads the list"
t notify_rekey "" "INSERT INTO encryption_key VALUES(50,NULL,'\\x01');"; t notify_rekey "" "INSERT INTO encryption_key VALUES(50,NULL,'\\x01') ON CONFLICT DO NOTHING; SELECT '   repeat changes nothing';"
t notify_rekey "" "DELETE FROM encryption_key_used;"; t notify_rekey "" "SELECT * FROM encryption_key_used;"
U(){ echo "UPDATE send_count SET sent=CASE WHEN minute<date_trunc('minute',statement_timestamp()) THEN $1 ELSE sent+$1 END, minute=greatest(minute,date_trunc('minute',statement_timestamp())) WHERE app_id=1 RETURNING '   count '||sent;"; }
echo "S1 the count with UPDATE only"; t notify_api "$A1" "$(U 60)"
echo "S2 with SELECT as well"; echo "GRANT SELECT ON send_count TO notify_api;" | P; t notify_api "$A1" "$(U 60)"
echo "S3 the application's row is locked FOR UPDATE for 3 s meanwhile"
t notify_owner "$A1" "DO \$\$ BEGIN PERFORM 1 FROM application FOR UPDATE; PERFORM pg_sleep(3); END \$\$;" & sleep 1
a=$(date +%s%N); t notify_api "$T11" "$(U 1)"; b=$(date +%s%N); [ $(( (b-a)/1000000 )) -lt 1000 ] && echo "   didn't wait" || echo "   waited"; wait
echo "S4 api adds or deletes a count"; t notify_api "SET LOCAL notify.app_id='2';" "INSERT INTO send_count VALUES(2);"; t notify_api "$A1" "DELETE FROM send_count;"
echo FINISHED
