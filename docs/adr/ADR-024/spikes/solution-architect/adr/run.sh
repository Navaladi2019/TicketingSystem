#!/bin/sh
# usage: sh run.sh   (needs Docker; one throwaway postgres:16.10, 1 CPU, no published port)
C=adr024-check; H=$(dirname "$0")
docker run -d --rm --name $C --cpus 1 --memory 512m --network none -e POSTGRES_HOST_AUTH_METHOD=trust postgres:16.10 >/dev/null || exit 1
trap 'docker rm -f $C >/dev/null' EXIT
until docker exec $C psql -h 127.0.0.1 -U postgres -qc 'select 1' >/dev/null 2>&1; do sleep 1; done
P="docker exec -i $C psql -h 127.0.0.1 -U postgres -v VERBOSITY=terse"
$P -q -v QUIET=off < "$H/check.sql" 2>&1
T="SELECT set_config('app.tenant_id','aaaaaaaa-0000-0000-0000-000000000000',true) \\g /dev/null"
LOCK="SELECT 'record locked' FROM records WHERE id='00000000-0000-0000-0000-000000000001' FOR UPDATE;"
RETRY="INSERT INTO workflow_ref (tenant_id,outbox_id,record_id,retry_of) SELECT tenant_id,gen_random_uuid(),record_id,outbox_id FROM workflow_ref r WHERE outbox_id::text LIKE '%a2' AND outcome='failed' AND NOT EXISTS (SELECT 1 FROM workflow_ref x WHERE x.retry_of=r.outbox_id);"
echo "==== 3 two retries at once: expect INSERT 0 1 once and INSERT 0 0 once"
for i in 1 2; do printf '%s\n' "SET ROLE nava_app;" "BEGIN;" "$T" "$LOCK" "$RETRY" "SELECT pg_sleep(1) \\g /dev/null" "COMMIT;" | $P -t 2>&1 | grep -E 'INSERT|ERROR|COMMIT' | sed "s/^/retry $i: /" & done; wait
echo "==== 4 a late ApplyStep holds the record while a retry runs: expect no deadlock, and 0 rows for ApplyStep"
printf '%s\n' "SET ROLE nava_worker;" "BEGIN;" "$T" "$LOCK" "SELECT pg_sleep(2) \\g /dev/null" "SELECT 'open run found' FROM workflow_ref WHERE outbox_id::text LIKE '%a2' AND closed_at IS NULL FOR SHARE;" "COMMIT;" | $P 2>&1 | grep -E 'row|ERROR|COMMIT' | sed 's/^/apply: /' &
sleep 1
printf '%s\n' "SET ROLE nava_app;" "BEGIN;" "$T" "$LOCK" "SELECT outcome FROM workflow_ref WHERE outbox_id::text LIKE '%a2';" "COMMIT;" | $P -t 2>&1 | grep -E 'failed|ERROR|COMMIT' | sed 's/^/retry: /'
wait
