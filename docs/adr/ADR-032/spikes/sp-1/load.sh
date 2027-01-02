#!/bin/sh
# Load n tickets into a fresh database in the container $1 and check the
# queries. nava_empty is the repo's migrated, empty database.
#   sh load.sh <container> <n>
set -eu
cd "$(dirname "$0")"
export MSYS_NO_PATHCONV=1
q() { docker exec -i "$1" psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d "$2" ${3:+-v n="$3"}; }
echo 'DROP DATABASE IF EXISTS nava WITH (FORCE);' | q "$1" postgres
echo 'CREATE DATABASE nava TEMPLATE nava_empty STRATEGY file_copy;' | q "$1" postgres
for f in 01_ddl 02_seed 03_indexes; do q "$1" nava "$2" < $f.sql; done
q "$1" nava <<'SQL'
SELECT version();
SELECT state, count(*) FROM (SELECT CASE WHEN state <> 'pending' THEN 'closed' WHEN expires_at > now() THEN 'live' ELSE 'expired, still pending' END AS state,
  current_group_id = md5('1/g/1')::uuid AS big_team FROM approval_request WHERE tenant_id = md5('t1')::uuid) x GROUP BY ROLLUP (state) ORDER BY 1;
SELECT count(*) AS live_for_team_1 FROM approval_request WHERE tenant_id = md5('t1')::uuid AND state = 'pending' AND expires_at > now() AND current_group_id = md5('1/g/1')::uuid;
SELECT round(avg(n), 2) AS excluded_per_request FROM (SELECT count(*) AS n FROM approval_excluded WHERE tenant_id = md5('t1')::uuid GROUP BY request_id) x;
SELECT relname, reltuples::bigint AS rows, pg_size_pretty(pg_relation_size(oid)) AS size FROM pg_class
 WHERE relname IN ('records', 'records_pkey', 'principals', 'workflow_ref') OR relname LIKE 'approval%' ORDER BY 1;
SELECT count(pg_prewarm(oid)) AS prewarmed FROM pg_class WHERE relname IN ('records', 'records_pkey', 'principals', 'principals_pkey', 'workflow_ref', 'workflow_ref_pkey', 'record_shares', 'record_shares_pkey') OR relname LIKE 'approval%' AND relkind IN ('r', 'i');
SQL
