#!/bin/bash
# Security review of ADR-030-E1. Needs check.sql from docs/adr/ADR-030/E1/spikes/tables-and-keys at /check.sql.
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
P < /check.sql
echo "CREATE TRIGGER refuse_retired AFTER INSERT ON encryption_key FOR EACH ROW EXECUTE FUNCTION refuse_retired();" | P
t(){ r=$1; s=$2; shift 2; echo "BEGIN $ISO; SET LOCAL ROLE $r; $s $* COMMIT;" | P; }
A1="SET LOCAL notify.app_id='1'; SET LOCAL spike.lock='on';"; T11="$A1 SET LOCAL notify.tenant_id='11';"; T12="$A1 SET LOCAL notify.tenant_id='12';"
S="DO \$\$ BEGIN PERFORM pg_sleep(3); END \$\$;"
ISO=""
t notify_owner "$A1" "INSERT INTO application VALUES(1); INSERT INTO tenant VALUES(1,11),(1,12);"
echo "A1 a request bound to tenant 11 writes the shared text; tenant 12 reads it"
t notify_api "$T11" "INSERT INTO topic_template VALUES(1,'code',1,'en','written by tenant 11');"
t notify_api "$T12" "SELECT '   tenant 12 sees: '||body FROM topic_template;"
echo "A2 the same with a restrictive INSERT policy: shared texts only without a tenant"
echo "CREATE POLICY no_tenant ON topic_template AS RESTRICTIVE FOR INSERT WITH CHECK (coalesce(current_setting('notify.tenant_id',true),'')='');" | P
t notify_api "$T11" "INSERT INTO topic_template VALUES(1,'code',2,'en','written by tenant 11');"
t notify_api "$A1" "INSERT INTO topic_template VALUES(1,'code',3,'en','app key'); SELECT '   application key: written';"
t notify_api "$T12" "SELECT '   tenant 12 still reads rows: '||count(*) FROM topic_template;"
for ISO in "ISOLATION LEVEL READ COMMITTED" "ISOLATION LEVEL REPEATABLE READ" "ISOLATION LEVEL SERIALIZABLE"; do
echo "== $ISO"
id=$((++n+200)); sc="{s$n}"
ISO0=$ISO; ISO=""; t notify_rekey "" "INSERT INTO encryption_key VALUES($id,NULL,'\\x01');"
t notify_owner "$A1" "INSERT INTO api_key VALUES(1,$((n*10)),'$sc',NULL);"; ISO=$ISO0
echo "B retired id: insert starts while the delete is uncommitted"
t notify_rekey "" "DELETE FROM encryption_key WHERE id=$id; $S" & sleep 1; t notify_rekey "" "SELECT 1 FROM encryption_key LIMIT 0; INSERT INTO encryption_key VALUES($id,NULL,'\\x02');"; wait
echo "SELECT '   in use: '||(SELECT count(*) FROM encryption_key WHERE id=$id)||', retired: '||(SELECT count(*) FROM encryption_key_retired WHERE id=$id)" | P
echo "C two keys at once when one exists"
t notify_owner "$A1" "INSERT INTO api_key VALUES(1,$((n*10+1)),'$sc',NULL); $S" & sleep 1; t notify_owner "$A1" "SELECT 1 FROM api_key LIMIT 0; INSERT INTO api_key VALUES(1,$((n*10+2)),'$sc',NULL);"; wait
echo "SELECT '   live: '||count(*) FROM api_key WHERE scopes='$sc'" | P
done
ISO=""
echo "D two key inserts at the same instant, 60 pairs, other scopes each"
for i in $(seq 1 60); do for k in 1 2; do t notify_owner "$A1" "INSERT INTO api_key VALUES(1,$((1000+i*10+k)),'{p$i-$k}',NULL);" & done; wait; done | sort | uniq -c
echo FINISHED
