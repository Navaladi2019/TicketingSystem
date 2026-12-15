#!/bin/sh
# SP-2: prints a psql script that runs EXPLAIN (ANALYZE, BUFFERS) on every
# statement of one generated ApplyStep script (gen.sh), with its pgbench
# variables replaced by literals, as nava_worker under the tenant's guard, in
# a transaction that is rolled back. The plans are therefore of the exact SQL
# the pgbench cells time. A value of @ stands for the psql variable of that
# name (set earlier with \gset).
#   sh explain.sh <script.pgb> name=value...
set -eu
script=$1; shift
subst=""
for kv in "$@"; do
    name=${kv%%=*}; value=${kv#*=}
    [ "$value" = @ ] && value=":'$name'" || value="'$value'"
    subst="$subst
s/([^:]):$name\\b/\\1$value/g"
done
echo "BEGIN;"
echo "SET LOCAL ROLE nava_worker;"
echo "SELECT set_config('app.tenant_id', :'t', true) IS NOT NULL AS guard;"
awk '
    /^\\/ { next }
    /^(BEGIN|COMMIT);$/ { next }
    /^SELECT set_config/ { next }
    /^-- / { sub(/^-- /, ""); gsub(/\047/, ""); print "\\echo -- " $0; next }
    {
        line = $0
        done = 0
        if (line ~ / \\gset$/) { sub(/ \\gset$/, "", line); done = 1 }
        else if (line ~ /;$/) { sub(/;$/, "", line); done = 1 }
        stmt = (stmt == "" ? line : stmt "\n" line)
        if (done) { print "EXPLAIN (ANALYZE, BUFFERS, COSTS OFF, SUMMARY ON)\n" stmt ";"; stmt = "" }
    }
' "$script" | sed -E "$subst"
echo "ROLLBACK;"
