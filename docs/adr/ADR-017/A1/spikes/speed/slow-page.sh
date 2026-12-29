#!/bin/sh
# RR26: the page and count of case 3's group rule when no index on the rule's field
# can help. Drops those indexes in a transaction that is rolled back.
# Needs ./run.sh up and setup first.
q() { MSYS_NO_PATHCONV=1 docker exec -i tick1919-pg psql -X -q -At -v ON_ERROR_STOP=1 -U pgadmin -d nava "$@"; }
G=$(cd "$(dirname "$0")" && pwd)/harness/sql/golden
{
echo "SELECT indexrelid::regclass, pg_get_indexdef(indexrelid) FROM pg_index WHERE indrelid='records'::regclass AND pg_get_indexdef(indexrelid) LIKE '%assignment_group_id%';"
echo "SELECT 'E(' || quote_literal(spike_id('tenant0')) || ',' || quote_literal((SELECT def FROM spike_def WHERE tn=0)) || ',' || quote_literal(spike_id('person1/0')) || ',ARRAY[' || quote_literal(spike_id('group0/0')) || ']::uuid[],' || quote_literal(spike_id('company1')) || ',ARRAY[' || quote_literal(spike_id('group0/0')) || ']::uuid[],51)' AS call \\gset"
echo "SELECT :'call';"
echo "BEGIN;"
echo "DO \$\$ DECLARE i regclass; BEGIN FOR i IN SELECT indexrelid::regclass FROM pg_index WHERE indrelid='records'::regclass AND pg_get_indexdef(indexrelid) LIKE '%assignment_group_id%' LOOP EXECUTE 'DROP INDEX ' || i; END LOOP; END \$\$;"
echo "SELECT set_config('app.tenant_id', spike_id('tenant0')::text, true) \\g /dev/null"
echo "SET LOCAL ROLE nava_app;"
for f in page count; do echo "PREPARE x$f AS"; sed 's/;$//' $G/case3-rule-group-$f.sql; echo ";"
for i in 1 2 3; do echo "SELECT replace(:'call', 'E(', 'EXPLAIN (ANALYZE, BUFFERS) EXECUTE x$f(') AS c \\gset"; [ $f = count ] && echo "SELECT replace(:'c', ',51)', ')') AS c \\gset"; [ $i = 3 ] && echo ":c;" || echo ":c \\g /dev/null"; done; done
echo "ROLLBACK;"
} | q 2>&1
