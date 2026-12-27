#!/bin/bash
# The proposed fixes for the two triggers, run against the same attacks.
P(){ psql -U postgres -v ON_ERROR_STOP=1 -v VERBOSITY=terse -qAt 2>&1; }
sed "s/WHERE id=NEW.app_id FOR UPDATE/WHERE id=NEW.app_id FOR NO KEY UPDATE/; s/AS \$\$ BEGIN\$/AS \$\$ BEGIN IF current_setting('transaction_isolation') <> 'read committed' THEN RAISE 'read committed only'; END IF;/" /check.sql | P
echo "CREATE TRIGGER refuse_retired AFTER INSERT ON encryption_key FOR EACH ROW EXECUTE FUNCTION refuse_retired();" | P
echo "SELECT '   functions with the guard: '||count(*) FROM pg_proc WHERE prosrc LIKE '%read committed only%'" | P
t(){ r=$1; s=$2; shift 2; echo "BEGIN $ISO; SET LOCAL ROLE $r; $s $* COMMIT;" | P; }
A1="SET LOCAL notify.app_id='1'; SET LOCAL spike.lock='on';"; S="DO \$\$ BEGIN PERFORM pg_sleep(3); END \$\$;"
ISO=""; t notify_owner "$A1" "INSERT INTO application VALUES(1); INSERT INTO api_key VALUES(1,10,'{s}',NULL);"
t notify_rekey "" "INSERT INTO encryption_key VALUES(7,NULL,'\\x01');"
echo "F1 repeatable read is refused for both"; ISO="ISOLATION LEVEL REPEATABLE READ"
t notify_rekey "" "INSERT INTO encryption_key VALUES(8,NULL,'\\x02');"; t notify_owner "$A1" "INSERT INTO api_key VALUES(1,11,'{s}',NULL);"
ISO=""; echo "F2 two keys at once when one exists"
t notify_owner "$A1" "INSERT INTO api_key VALUES(1,12,'{s}',NULL); $S" & sleep 1; t notify_owner "$A1" "INSERT INTO api_key VALUES(1,13,'{s}',NULL);"; wait
echo "SELECT '   live: '||count(*) FROM api_key WHERE scopes='{s}'" | P
echo "F3 two key inserts at the same instant, 60 pairs"
for i in $(seq 1 60); do for k in 1 2; do t notify_owner "$A1" "INSERT INTO api_key VALUES(1,$((1000+i*10+k)),'{p$i-$k}',NULL);" & done; wait; done | sort | uniq -c
echo "SELECT '   saved: '||count(*) FROM api_key WHERE id>1000" | P
echo FINISHED
