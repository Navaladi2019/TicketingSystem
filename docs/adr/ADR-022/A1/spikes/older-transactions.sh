#!/usr/bin/env bash
# ADR-022-A1 spike: can a role with no rights list the transactions of another
# role that were open at a moment, and wait for exactly those? No timing, no load.
# Usage: bash older-transactions.sh   (needs Docker and the postgres:16.10 image)
set -euo pipefail
N=adr022a1-spike
docker rm -f $N >/dev/null 2>&1 || true
docker run -d --rm --name $N -e POSTGRES_PASSWORD=x postgres:16.10 >/dev/null
trap 'docker rm -f $N >/dev/null 2>&1' EXIT
until docker exec $N pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; do sleep 0.5; done
su() { docker exec -i $N psql -h 127.0.0.1 -U postgres -qAt "$@"; }
export_pw() { docker exec -i -e PGPASSWORD=x $N psql -h 127.0.0.1 -d postgres -qAt "$@"; }
docker exec -i -e PGPASSWORD=x $N psql -h 127.0.0.1 -U postgres -q <<'SQL'
CREATE ROLE nava_app LOGIN PASSWORD 'x';
CREATE ROLE nava_offboard LOGIN PASSWORD 'x';
CREATE TABLE t (id int); GRANT SELECT, INSERT ON t TO nava_app;
SQL
# The list: other roles' open transactions now, by virtual transaction id.
LIST="SELECT l.virtualxid FROM pg_locks l JOIN pg_stat_activity a USING (pid)
 WHERE l.locktype='virtualxid' AND l.mode='ExclusiveLock' AND l.granted
   AND a.datname=current_database() AND a.usename = ANY ('{nava_app}') ORDER BY 1"
tx() { # $1 = seconds open before the first write
  export_pw -U nava_app -c "BEGIN" -c "SELECT pg_sleep($1)" -c "INSERT INTO t VALUES ($1)" -c "COMMIT" >/dev/null & }

echo "version: $(export_pw -U nava_offboard -c 'SHOW server_version')"
echo "nava_offboard memberships: $(export_pw -U nava_offboard -c "SELECT count(*) FROM pg_auth_members WHERE member='nava_offboard'::regrole")"
tx 6; OLD=$!
sleep 1
echo "1. older transaction, nothing written yet:"
export_pw -U nava_offboard -c "SELECT 'xid='||coalesce(a.backend_xid::text,'none')||' xact_start='||coalesce(a.xact_start::text,'hidden')||' query='||a.query FROM pg_stat_activity a WHERE usename='nava_app'"
SNAP=$(export_pw -U nava_offboard -c "$LIST")
echo "   listed: $(echo "$SNAP" | grep -c .)"
tx 30   # a later transaction, still open when the older one has ended
sleep 1
echo "2. open now, with the later one: $(export_pw -U nava_offboard -c "$LIST" | grep -c .)"
IN=$(echo "$SNAP" | sed "s/.*/'&'/" | paste -sd,)
while [ "$(export_pw -U nava_offboard -c "SELECT count(*) FROM ($LIST) s WHERE virtualxid IN ($IN)")" != 0 ]; do sleep 0.5; done
echo "3. wait over. older row committed and visible: $(docker exec -e PGPASSWORD=x $N psql -h 127.0.0.1 -U postgres -qAt -c 'SELECT count(*) FROM t WHERE id=6')"
echo "   later transaction still open, not waited for: $(export_pw -U nava_offboard -c "$LIST" | grep -c .)"
