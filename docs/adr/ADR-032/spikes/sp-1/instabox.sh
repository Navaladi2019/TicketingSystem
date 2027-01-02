#!/bin/sh
# The repeat run on the shared Linux machine naval1 (4 vCPU, 8 GB), inside
# /data/workspace/TICK-2005, where this folder, bin/nava-db and bin/sp1-runner
# (both built for linux/amd64) were copied:
#   sh instabox.sh setup            container, roles, migrations
#   sh instabox.sh load <n>         the data, as nava_half
#   sh instabox.sh case half|worst  turns the one database into that case
#   sh instabox.sh index plain|covering
#   sh instabox.sh time <name> [runner flags]   one repeat; waits up to 5 min for an idle machine
#   sh instabox.sh clean
# One database at a time: two don't fit on the disk.
set -eu
cd "$(dirname "$0")"
pg=nava-sp1-pg
q() { docker exec -i $pg psql -X -q -v ON_ERROR_STOP=1 -U pgadmin "$@"; }
db() { q -d postgres -Atc "SELECT datname FROM pg_database WHERE datname IN ('nava_half', 'nava_worst')"; }
case $1 in
setup)
    mkdir -p pgdata out
    docker run -d --name $pg --shm-size=3g -p 127.0.0.1:55432:5432 -v "$PWD/pgdata:/var/lib/postgresql/data" -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench \
        postgres:16.10 -c shared_buffers=2GB -c effective_cache_size=5GB -c max_wal_size="${SP1_MAX_WAL:-2GB}" -c max_connections=200 -c track_io_timing=on >/dev/null
    until docker exec $pg pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
    export PGHOST=127.0.0.1 PGPORT=55432 PGPASSWORD=bench
    for r in NAVA_MIGRATOR NAVA_APP NAVA_WORKER NAVA_RELAY NAVA_PURGE NAVA_ONBOARD NAVA_GROUPSYNC NAVA_AUDIT_READER NAVA_TENANT_LIST \
        NAVA_PORTAL NAVA_ERASURE NAVA_BACKUP NAVA_REKEY KEYCLOAK TEMPORAL PGBOUNCER_AUTH; do export "DBROLES_PASSWORD_$r=bench"; done
    PGUSER=pgadmin PGDATABASE=postgres ./bin/nava-db roles | tail -n 1
    PGUSER=nava_migrator ./bin/nava-db migrate | tail -n 1
    q -d postgres -c 'CREATE DATABASE nava_empty TEMPLATE nava STRATEGY file_copy'
    docker cp bin/sp1-runner $pg:/tmp/runner >/dev/null ;;
load)
    sh load.sh $pg "$2"
    q -d postgres -c 'ALTER DATABASE nava RENAME TO nava_half'
    q -d nava_half -v worst=0 < 04_asked.sql
    # The disk is shared and small. No query here uses these (see the plans).
    q -d nava_half -c 'DROP TABLE sp1_req' -c 'DROP INDEX records_list_group_state, records_list_group, records_list_state, records_list_updated, records_list_created, records_list_requester, records_list_assignee' ;;
case)
    old=$(db); [ "$old" = "nava_$2" ] || q -d postgres -c "ALTER DATABASE $old RENAME TO nava_$2"
    q -d "nava_$2" -v worst="$([ "$2" = worst ] && echo 1 || echo 0)" < 04_asked.sql ;;
index)
    inc=""; [ "$2" = plain ] || inc="INCLUDE (record_id, share_at)"
    q -d "$(db)" -c "DROP INDEX approval_request_waiting" -c "CREATE INDEX approval_request_waiting ON approval_request (tenant_id, current_group_id, expires_at, id) $inc WHERE state = 'pending'" -c "VACUUM (ANALYZE) approval_request" ;;
time)
    name=$2; shift 2
    i=0; while [ $i -lt 30 ] && [ "$(top -bn2 -d5 | awk '/^%Cpu/{n=$8} END{print int(n)}')" -lt 90 ]; do i=$((i + 1)); sleep 5; done
    cg=$(find /sys/fs/cgroup -maxdepth 4 -type d -name "docker-$(docker inspect -f '{{.Id}}' $pg).scope" | head -n 1)
    rm -f out/stop
    ( p=""; while [ ! -f out/stop ]; do # time, vCPUs busy outside the container, vCPUs stolen by the host
        now="$(date +%s.%N) $(awk '/^cpu /{print $2+$3+$4+$7+$8, $9}' /proc/stat) $(awk '/^usage_usec/{print $2}' "$cg/cpu.stat")"
        [ -z "$p" ] || echo "$p $now" | awk -v t="$(date -u +%H:%M:%S)" '{d=$5-$1; printf "%s %.2f %.2f\n", t, ($6-$2)/100/d-($8-$4)/1e6/d, ($7-$3)/100/d}'
        p=$now; sleep 2; done ) > "out/host-$name.txt" &
    docker exec $pg /tmp/runner -dsn "postgres://nava_app:bench@127.0.0.1:5432/$(db)?sslmode=disable" -mode final -dbs "$(db | sed 's/nava_//')" -warm 3s -run 10s "$@" > out/t || echo "runner failed" >> out/t
    touch out/stop; wait; rm -f out/stop
    {
        echo "| data | query | reader | requests | p50 ms | p95 ms | p99 ms | req/s | measured from (UTC) | other vCPUs busy, at most | stolen, at most |"
        echo "|---|---|---|---|---|---|---|---|---|---|---|"
        awk -F'|' -v h="out/host-$name.txt" 'function s(t,a){split(t,a,":");return a[1]*3600+a[2]*60+a[3]}
          BEGIN{while((getline l < h)>0){split(l,a," ");n++;at[n]=s(a[1]);o[n]=a[2]+0;st[n]=a[3]+0}}
          {t=$10;gsub(/ /,"",t);b=s(t);m=0;x=0;for(i=1;i<=n;i++)if(at[i]>=b+1&&at[i]<=b+10){if(o[i]>m)m=o[i];if(st[i]>x)x=st[i]} printf "%s %.1f | %.1f |\n",$0,m,x}' out/t
    } > "out/repeat-$name.md"
    rm -f out/t; cat "out/repeat-$name.md" ;;
clean) docker rm -fv $pg; sudo rm -rf pgdata ;;
esac
