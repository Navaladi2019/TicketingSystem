#!/bin/sh
# Swaps the list index in nava_half and nava_worst: sh index.sh <container> plain|covering
# Covering needs record_id too: PostgreSQL filters on an included column
# without reading the table only in an index-only scan.
set -eu
export MSYS_NO_PATHCONV=1
case $2 in plain) inc="" ;; covering) inc="INCLUDE (record_id, share_at)" ;; *) exit 1 ;; esac
for db in nava_half nava_worst; do
    docker exec "$1" psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d $db -c "DROP INDEX approval_request_waiting" \
        -c "CREATE INDEX approval_request_waiting ON approval_request (tenant_id, current_group_id, expires_at, id) $inc WHERE state = 'pending'" \
        -c "VACUUM (ANALYZE) approval_request" -c "SELECT pg_size_pretty(pg_relation_size('approval_request_waiting')) AS size_$2"
done
