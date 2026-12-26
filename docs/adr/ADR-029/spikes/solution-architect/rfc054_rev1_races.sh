A=00000000-0000-0000-0000-00000000000a
P="psql -h 127.0.0.1 -U nava_app -d postgres -qAt"
B="BEGIN;
SELECT set_config('app.tenant_id','$A',true) \g /dev/null"
L="SELECT 'x' FROM support_grant FOR NO KEY UPDATE \g /dev/null
SELECT 'x' FROM support_session FOR NO KEY UPDATE \g /dev/null"
C="SELECT count(*) FROM support_grant g JOIN support_session s ON s.grant_id=g.id JOIN tenants x ON x.id=g.tenant_id WHERE g.state='approved' AND g.expires_at>clock_timestamp() AND s.state='live' AND s.expires_at>clock_timestamp() AND x.state='active'"
E1="UPDATE support_grant SET state='ended',ended_by=gen_random_uuid();"
echo "W1 release first, End waits; ended_at must be after released_at"
printf '%s\n' "$B" "$L" "SELECT 'release sees', ($C);" "SELECT 'released_at', clock_timestamp();" "SELECT pg_sleep(3);" "SELECT 'release commits', clock_timestamp();" "COMMIT;" | $P & sleep 1.2
printf '%s\n' "$B" "SELECT 'end tx start', now();" "$E1" "SELECT 'ended_at', ended_at FROM support_grant;" "COMMIT;" | $P; wait
psql -h 127.0.0.1 -U postgres -qAt -c "ALTER TABLE support_grant DISABLE TRIGGER USER; UPDATE support_grant SET state='approved',ended_by=NULL,ended_at=NULL; ALTER TABLE support_grant ENABLE TRIGGER USER"
echo "W2 End first, release waits; must see 0"
printf '%s\n' "$B" "$E1" "SELECT pg_sleep(3);" "COMMIT;" | $P & sleep 1.2
printf '%s\n' "$B" "$L" "SELECT 'release sees', ($C);" "ROLLBACK;" | $P; wait
psql -h 127.0.0.1 -U postgres -qAt -c "ALTER TABLE support_grant DISABLE TRIGGER USER; UPDATE support_grant SET state='approved',ended_by=NULL,ended_at=NULL; ALTER TABLE support_grant ENABLE TRIGGER USER"
echo "W3 session ended first (DELETE current), release waits; must see 0"
printf '%s\n' "$B" "UPDATE support_session SET state='ended';" "SELECT pg_sleep(3);" "COMMIT;" | $P & sleep 1.2
printf '%s\n' "$B" "$L" "SELECT 'release sees', ($C);" "ROLLBACK;" | $P; wait
psql -h 127.0.0.1 -U postgres -qAt -c "ALTER TABLE support_session DISABLE TRIGGER USER; UPDATE support_session SET state='live',ended_at=NULL; ALTER TABLE support_session ENABLE TRIGGER USER; ALTER TABLE support_grant DISABLE TRIGGER USER; UPDATE support_grant SET expires_at=clock_timestamp()+interval '2 s'; ALTER TABLE support_grant ENABLE TRIGGER USER"
echo "W4 grant expires while release waits on a lock that changes nothing; must see 0"
printf '%s\n' "$B" "SELECT 'x' FROM support_grant FOR NO KEY UPDATE \g /dev/null" "SELECT pg_sleep(4);" "ROLLBACK;" | $P & sleep 1
printf '%s\n' "$B" "$L" "SELECT 'release sees', ($C);" "ROLLBACK;" | $P; wait
