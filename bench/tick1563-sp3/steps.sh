#!/bin/sh
# SP-3 (TICK-1654): the steps of run.sh that need only the database. run.sh
# copies this directory to /bench and runs it in the container, so no docker
# call or slow host shell sits between two statements. Not run by hand.
set -eu
dir=/bench
gen=/bench/gen
n=$SP3_N clients=$SP3_CLIENTS warm=$SP3_WARMUP secs=$SP3_SECONDS repeats=$SP3_REPEATS
mkdir -p "$gen"

sql() { s_u=$1; shift; psql -X -q -v ON_ERROR_STOP=1 -U "$s_u" -d nava "$@"; }
val() { psql -X -At -v ON_ERROR_STOP=1 -U pgadmin -d "${2:-nava}" -c "$1"; }
admin() { for a_q in "$@"; do PGOPTIONS='-c client_min_messages=warning' psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d postgres -c "$a_q"; done; }
now_ms() { date +%s%3N; }
md5() { printf %s "$1" | md5sum | cut -c1-32; }

template() { # template <name>: nava as it is now becomes a database to restore from
    admin "DROP DATABASE IF EXISTS $1" "CREATE DATABASE $1 TEMPLATE nava STRATEGY file_copy"
    echo "SIZE db=$1 bytes=$(val "SELECT pg_database_size('$1')")"
}

seed() {
    echo "### seed: $n records and runs"
    s0=$(now_ms)
    restore empty
    sql pgadmin -v n="$n" < "$dir/01_seed_today.sql"
    sql pgadmin -c 'VACUUM (ANALYZE)' -c 'CHECKPOINT'
    template sp3_today
    sql pgadmin < "$dir/02_design.sql"
    sql pgadmin < "$dir/03_index_free.sql"
    sql pgadmin -c 'VACUUM (ANALYZE)' -c 'CHECKPOINT'
    template sp3_free
    sizes
    sql pgadmin -c 'DROP INDEX workflow_ref_open'
    sql pgadmin < "$dir/03_index_step.sql"
    sql pgadmin -c 'VACUUM (ANALYZE) workflow_ref' -c 'CHECKPOINT'
    template sp3_step
    echo "SIZE workflow_ref_open with step: $(val "SELECT pg_relation_size('workflow_ref_open')")"
    echo "SEED seconds=$((($(now_ms) - s0) / 1000))"
    sql pgadmin -c "SELECT k, count(*) AS runs, count(*) FILTER (WHERE st = 'o') AS open, count(*) FILTER (WHERE st = 'o' AND d = 1) AS open_big_def, count(*) FILTER (WHERE st = 'o' AND d = 1 AND step = 2) AS rare, count(*) FILTER (WHERE st = 'f' AND d = 1) AS failed_big_def FROM sp3_run WHERE k <= 2 GROUP BY k ORDER BY k"
}

sizes() {
    sql pgadmin -c "SELECT c.relname, c.reltuples::bigint AS rows, pg_relation_size(c.oid) AS bytes FROM pg_class c WHERE c.relname ~ '^(workflow_ref|workflow_walk_log|records$|records_pkey)' AND relkind IN ('r', 'i') ORDER BY 1"
}

restore() { # restore <today|free|step|empty|filler>: a fresh nava, warm cache; prints the time
    r0=$(now_ms)
    admin "DROP DATABASE IF EXISTS nava WITH (FORCE)" "CREATE DATABASE nava OWNER nava_migrator TEMPLATE sp3_$1 STRATEGY file_copy" \
        "GRANT CONNECT ON DATABASE nava TO nava_worker, nava_app, nava_purge" "ALTER DATABASE nava SET jit = off"
    r1=$(now_ms)
    val "SELECT count(pg_prewarm(c.oid)) FROM pg_class c WHERE c.relkind IN ('r', 'i') AND c.relname ~ '^(workflow_|records|record_shares|sp3_)'" >/dev/null
    admin CHECKPOINT
    r2=$(now_ms)
    echo "RESTORE variant=$1 copy_ms=$((r1 - r0)) warm_ms=$((r2 - r1)) bytes=$(val "SELECT pg_database_size('nava')")"
}

# A fixed CPU task and the disk's flush, so a throttled or busy host shows.
probe() {
    echo "PROBE cpu_ms=$(psql -X -At -U pgadmin -d postgres -c 'SET max_parallel_workers_per_gather = 0' -c '\timing on' -c 'SELECT sum(i) FROM generate_series(1, 5000000) i' | sed -n 's/^Time: \([0-9.]*\).*/\1/p') fdatasync_us=$(pg_test_fsync -s 1 -f /var/lib/postgresql/data/probe.tmp | grep -m 1 -E '^ +fdatasync +[0-9]' | awk '{print $(NF-1)}')"
}

script() { # script <set> <k> <reader>: writes the pgbench script, prints its name
    f=$1-$2-$3
    {
        case $1 in
        walk*) echo "\\set j random(1, $(val "SELECT max(j) FROM sp3_open WHERE k = $2"))"; echo '\set sig random(0, 3)'; echo '\set s random(3, 60)' ;;
        ticket) echo "\\set i random(1, $(val "SELECT n FROM sp3_tenant WHERE k = $2"))"
            echo '\set busy random(0, 1)'; echo '\if :busy = 1'
            echo "\\set i random(1, $(val "SELECT greatest(n / 200, 1) FROM sp3_tenant WHERE k = $2"))"; printf '%s\n' '\endif' ;; # dash's echo reads \e
        runpage) echo "\\set i random(1, $(val "SELECT n FROM sp3_tenant WHERE k = $2"))" ;;
        esac
        echo 'BEGIN;'
        [ "$1" = purge ] || echo "SELECT set_config('app.tenant_id', '$(md5 "t$2")', true);"
        # What the workflow hands NextStep: the run, its record and the step it
        # is on. The same read in both schemas, so it cancels out of the gap.
        case $1 in
        walk_today) echo "SELECT o.run, o.rec FROM sp3_open o JOIN workflow_ref w ON w.tenant_id = '$(md5 "t$2")' AND w.outbox_id = o.run WHERE o.k = $2 AND o.j = :j \\gset" ;;
        walk) echo "SELECT o.run, o.rec, w.step_id AS from, w.definition_id AS def, md5('$2/s/' || o.d || '/' || :s::int)::uuid AS to, clock_timestamp()::text AS sched, 1 AS att FROM sp3_open o JOIN workflow_ref w ON w.tenant_id = '$(md5 "t$2")' AND w.outbox_id = o.run WHERE o.k = $2 AND o.j = :j \\gset" ;;
        ticket) echo "SELECT rec FROM sp3_record WHERE k = $2 AND i = :i \\gset" ;;
        runpage) echo "SELECT run FROM sp3_run WHERE k = $2 AND i = :i \\gset" ;;
        esac
        if [ "$3" = - ]; then sh "$dir/q.sh" "$1" "$2"; else sh "$dir/q.sh" "$1" "$2" "$(cat "$gen/pred-$2-$3")"; fi
        echo 'COMMIT;'
    } > "$gen/$f.pgb"
    echo "$f"
}

bench() { # bench <role> <script> <clients> <pgbench args...>
    b_u=$1; b_f=$2; b_c=$3; shift 3
    PGDATABASE=nava pgbench -n -M prepared -U "$b_u" -c "$b_c" -j "$b_c" -f "$gen/$b_f.pgb" "$@"
}

pct() { # median and p95 (ms) of the logged transactions, then the log is removed
    cat /tmp/sp3.* | awk '{print $3}' | sort -n | awk '{a[NR]=$1} END {i=int(NR*0.95+0.999); m=int(NR*0.5+0.999); printf "p50_ms=%.2f p95_ms=%.2f", a[m]/1000, a[i]/1000}'
    rm -f /tmp/sp3.*
}

cell() { # cell <label> <limit ms> <role> <set> <k> <reader>: warm-up, then one scored run
    c_s=$(script "$4" "$5" "$6")
    case $4 in walk*) admin CHECKPOINT ;; esac
    bench "$3" "$c_s" "$clients" -T "$warm" >/dev/null 2>&1 || echo "WARN warm-up of \"$1\" tenant=$5 exited non-zero"
    res=$(bench "$3" "$c_s" "$clients" -T "$secs" --log --log-prefix=/tmp/sp3 2>&1) || true
    c_p=$(pct)
    err=$(echo "$res" | grep -m 1 -i 'error' | tr -d '"' | cut -c1-200 || true)
    echo "RESULT cell=\"$1\" tenant=$5 limit_ms=$2 $c_p tps=$(echo "$res" | sed -n 's/^tps = \([0-9.]*\).*/\1/p')${err:+ error=\"$err\"}"
}

cells() {
    for r in $(seq 1 "$repeats"); do
        # Each repeat starts with another variant, so none always runs first.
        case $((r % 3)) in 1) order="today free step" ;; 2) order="free step today" ;; *) order="step today free" ;; esac
        for v in $order; do
            restore "$v"
            probe
            for k in 1 2; do
                case $v in
                today) cell "write: today" 50 nava_worker walk_today "$k" - ;;
                free)
                    cell "runs on a ticket" 50 nava_app ticket "$k" admin
                    cell "one run's page" 50 nava_app runpage "$k" admin
                    cell "reported: counts exact, admin, no join, index without step" 0 nava_app count_exact_all "$k" admin
                    cell "reported: failed count, admin, no join" 0 nava_app count_failed_all "$k" admin
                    for who in admin limited; do
                        cell "counts exact, $who" 350 nava_app count_exact "$k" "$who"
                        cell "failed count, $who" 350 nava_app count_failed "$k" "$who"
                        cell "rare page, no step, $who" 100 nava_app page_rare "$k" "$who"
                    done ;;
                step)
                    cell "reported: counts exact, admin, no join, index with step" 0 nava_app count_exact_all "$k" admin
                    for who in admin limited; do
                        cell "counts capped, $who" 350 nava_app count_capped "$k" "$who"
                        cell "rare page, step, $who" 100 nava_app page_rare "$k" "$who"
                    done ;;
                esac
            done
            # Writes last: they move the runs the reads count.
            for k in 1 2; do
                case $v in
                free) cell "write: log, index without step" 50 nava_worker walk "$k" - ;;
                step) cell "write: log, index with step" 50 nava_worker walk "$k" - ;;
                esac
            done
        done
        echo "### repeat $r done"
    done
    probe
}

# walkcase <label> <rows expected> <from> <to> <scheduled at> <attempt>: one walk
# as the cells run it, on run j=1 of tenant 2; prints PASS or FAIL.
walkcase() {
    {
        echo "\\set run '''$w_run'''"; echo "\\set rec '''$w_rec'''"; echo "\\set def '''$(md5 2/wd/1)'''"
        echo "\\set from '''$(md5 "2/s/1/$3")'''"; echo "\\set to '''$(md5 "2/s/1/$4")'''"
        echo "\\set sched '''$5'''"; echo "\\set att $6"; echo '\set sig 1'
        echo 'BEGIN;'; echo "SELECT set_config('app.tenant_id', '$(md5 t2)', true) \\g /dev/null"
        sh "$dir/q.sh" walk 2
        echo "SELECT CASE WHEN :n = $2 THEN 'PASS' ELSE 'FAIL' END || ' fence: $1; rows=' || :n || ' step=' || (SELECT s FROM generate_series(1, 60) s WHERE md5('2/s/1/' || s)::uuid = w.step_id) || ' log=' || (SELECT count(*) FROM workflow_walk_log l WHERE l.tenant_id = w.tenant_id AND l.run_id = w.outbox_id) FROM workflow_ref w WHERE w.tenant_id = '$(md5 t2)' AND w.outbox_id = :run::uuid;"
        echo 'COMMIT;'
    } | sql nava_worker -At
}

check() {
    restore free
    echo "### check 1: the fence (ruling 2 of 2026-12-25). The run is on step 1 with 4 log rows"
    row=$(val "SELECT o.run || ' ' || o.rec FROM sp3_open o JOIN sp3_run w ON w.k = o.k AND w.run = o.run WHERE o.k = 2 AND w.d = 1 AND w.step = 1 ORDER BY o.j LIMIT 1")
    w_run=${row% *}; w_rec=${row#* }
    walkcase "walk from the saved step" 1 1 5 '2030-01-01 10:00Z' 2
    walkcase "attempt 1 of that walk commits late" 0 1 6 '2030-01-01 10:00Z' 1
    walkcase "attempt 3 of that walk" 1 1 7 '2030-01-01 10:00Z' 3
    walkcase "same walk scheduled again after a suspension, attempt 1" 1 1 7 '2030-01-02 10:00Z' 1
    walkcase "next walk, clock went backwards" 1 7 8 '2030-01-01 09:00Z' 1
    walkcase "the walk before it commits late, with a later time" 0 1 6 '2030-01-03 10:00Z' 9
    walkcase "continue-as-new starts at the saved step" 1 8 8 '2030-01-01 11:00Z' 1
    val "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = '$w_run'" >/dev/null
    walkcase "a stopped run" 0 8 9 '2030-01-04 10:00Z' 1
    echo "### check 2: tenant isolation (every count 0 but 'own log' 4, every write 0 rows or refused)"
    for u in nava_worker nava_app; do
        echo "--- as $u"
        psql -X -U "$u" -d nava < "$dir/check_isolation.sql" 2>&1
    done
}

xplain() { # xplain <role> <set> <k> <reader>: plans of a set, in a transaction rolled back
    pick=$(val "SELECT o.run || ' ' || o.rec || ' ' || w.step FROM sp3_open o JOIN sp3_run w ON w.k = o.k AND w.run = o.run WHERE o.k = $3 AND w.d = 1 ORDER BY (w.i % 10 = 0) DESC, o.j LIMIT 1")
    # shellcheck disable=SC2086
    set -- "$1" "$2" "$3" "$4" $pick
    echo "### plan: $2 tenant=$3 reader=$4"
    pr=true; [ "$4" = - ] || pr=$(cat "$gen/pred-$3-$4")
    {
        echo '\pset pager off'; echo '\pset tuples_only on'; echo '\pset format unaligned'
        echo "\\set run '''$5'''"; echo "\\set rec '''$6'''"; echo "\\set def '''$(md5 "$3/wd/1")'''"; echo "\\set from '''$(md5 "$3/s/1/$7")'''"
        echo "\\set to '''$(md5 "$3/s/1/40")'''"; echo "\\set sched '''2030-01-01 10:00Z'''"; echo '\set att 1'; echo '\set sig 1'; echo '\set n 1'
        echo 'BEGIN;'
        [ "$2" = purge ] || echo "SELECT set_config('app.tenant_id', '$(md5 "t$3")', true) \\g /dev/null"
        sh "$dir/q.sh" "$2" "$3" "$pr" | sed 's/ \\gset$/;/' | awk '{ if (!open) printf "EXPLAIN (ANALYZE, BUFFERS, WAL, COSTS OFF) "; open = 1; print } /;$/ { open = 0 }'
        echo 'ROLLBACK;'
    } | sql "$1" | sed -E "s/'\{[0-9a-f,-]{200,}\}'/'{...60 step ids...}'/"
}

# walks <today|free|step>: HOT share and WAL per walk, 1 client, 2,000 walks.
# Full-page images depend on the checkpoint distance, not on the design, so
# they are off while this counts.
walks() {
    set_=walk; [ "$1" = today ] && set_=walk_today
    w_s=$(script $set_ 1 -)
    val "ALTER SYSTEM SET full_page_writes = off" >/dev/null; val "SELECT pg_reload_conf()" >/dev/null
    admin CHECKPOINT
    val "SELECT pg_stat_reset()" >/dev/null
    l0=$(val "SELECT pg_current_wal_lsn()")
    bench nava_worker "$w_s" 1 -t 2000 2>&1 | grep -E 'ERROR|aborted' || true
    l1=$(val "SELECT pg_wal_lsn_diff(pg_current_wal_lsn(), '$l0')")
    sleep 2
    echo "WALKS variant=$1 wal_bytes_per_walk=$((l1 / 2000)) $(val "SELECT 'updates=' || n_tup_upd || ' hot=' || n_tup_hot_upd FROM pg_stat_user_tables WHERE relname = 'workflow_ref'")"
    val "ALTER SYSTEM RESET full_page_writes" >/dev/null; val "SELECT pg_reload_conf()" >/dev/null
}

explain() {
    echo "### EXPLAIN (ANALYZE, BUFFERS, WAL), $n records"
    restore today
    xplain nava_worker walk_today 1 -
    walks today
    restore free
    for k in 1 2; do
        xplain nava_worker walk "$k" -
        xplain nava_worker apply_ref "$k" -
        xplain nava_app ticket "$k" admin
        xplain nava_app runpage "$k" admin
        for who in admin limited; do for q in count_exact count_failed page_rare page_hot; do xplain nava_app "$q" "$k" "$who"; done; done
    done
    xplain nava_app count_exact_all 1 admin
    xplain nava_app count_failed_all 1 admin
    walks free
    restore step
    for k in 1 2; do
        xplain nava_worker walk "$k" -
        for who in admin limited; do
            for q in count_capped page_rare page_hot; do xplain nava_app "$q" "$k" "$who"; done
            echo "### capped count, tenant=$k reader=$who: runs read and visible, per step"
            { echo "SELECT set_config('app.tenant_id', '$(md5 "t$k")', false) \\g /dev/null"
              echo 'SELECT count(*) AS steps, sum(runs_read) AS runs_read, sum(visible) AS visible, max(runs_read) AS most_read, (array_agg(visible ORDER BY runs_read DESC))[1] AS visible_there FROM ('
              sh "$dir/q.sh" count_capped "$k" "$(cat "$gen/pred-$k-$who")" | sed 's/;$/) x;/'; } | sql nava_app
        done
    done
    xplain nava_app count_exact_all 1 admin
    walks step
}

purge() {
    for v in free step; do
        restore "$v"
        due=$(val "SELECT count(*) FROM workflow_ref WHERE closed_at < now() - interval '30 days'")
        logs=$(val "SELECT count(*) FROM workflow_walk_log")
        p_s=$(script purge 1 -)
        l0=$(val "SELECT pg_current_wal_lsn()"); p0=$(now_ms)
        res=$(bench nava_purge "$p_s" 1 -t $((due / 1000 + 1)) --log --log-prefix=/tmp/sp3 2>&1) || echo "$res"
        p1=$(now_ms)
        echo "PURGE variant=$v runs=$due log_rows=$((logs - $(val "SELECT count(*) FROM workflow_walk_log"))) left=$(val "SELECT count(*) FROM workflow_ref WHERE closed_at < now() - interval '30 days'") orphans=$(val "SELECT count(*) FROM workflow_walk_log l WHERE NOT EXISTS (SELECT 1 FROM workflow_ref w WHERE w.tenant_id = l.tenant_id AND w.outbox_id = l.run_id)") total_ms=$((p1 - p0)) batch $(pct) wal_bytes=$(val "SELECT pg_wal_lsn_diff(pg_current_wal_lsn(), '$l0')")"
    done
}

restoretime() { # what the 800,000 run will copy, measured with filler
    restore step
    val "CREATE TABLE filler AS SELECT i, repeat(md5(i::text), 32) AS pad FROM generate_series(1, 1900000) i" >/dev/null
    admin CHECKPOINT "DROP DATABASE IF EXISTS sp3_filler" "CREATE DATABASE sp3_filler TEMPLATE nava STRATEGY file_copy"
    for r in 1 2 3; do restore filler; done
    admin "DROP DATABASE sp3_filler"
}

for s in "$@"; do
    t_s=$(now_ms)
    "$s"
    echo "STEP $s seconds=$((($(now_ms) - t_s) / 1000))"
done
