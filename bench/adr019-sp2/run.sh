#!/bin/sh
# SP-2 (TICK-1583, ADR-019 R2 / AR-TICK-1558-02): do links, rule sets and the
# date sweep hold at 800,000 records? A throwaway postgres (docs/pins.md) with
# the repo's own migrations (nava-db roles + migrate), then ADR-019 annex 1's
# tables and indexes (01_ddl.sql, 03_indexes.sql), the synthetic data
# (02_seed.sql), the ApplyStep reference SQL (gen.sh), the sweep (sweep/)
# and the publish statements (publish.sql). Report:
# docs/adr/ADR-019/spikes/sp2/README.md. Needs Docker and Go. Not in CI.
#
#   sh bench/adr019-sp2/run.sh [step...]
#
# Steps (default: setup seed check explain publish):
#   setup    container, roles, migrations, annex DDL and indexes
#   seed     SP2_N records (default 800000), VACUUM ANALYZE, sizes, and a copy
#            (nava_seed) that every repeat of cells and split starts from
#   check    correctness: one key writes once; 50 clients on one cursor take
#            no position twice; tenant A's step never touches B's rows
#   explain  EXPLAIN (ANALYZE, BUFFERS) of every statement (explain.sql)
#   cells    the scored pgbench cells (CPU slot only)
#   rr50     round_robin, 50 clients on one cursor (CPU slot only)
#   split    reported: one client, a rule per client, and the candidate fixes
#            for hubs (countcap, walkcap) (CPU slot only)
#   fixes    candidates for round_robin and least_open (CPU slot only)
#   sweep    a sweep day of due records, side table and promoted slot
#   sweepcells  the shipped sweep SQL (internal/datesweep, build tag perf) in a
#            container of its own: many records due on one day, and reads past
#            records that have already fired. Counts only, at 20,000 records;
#            SP2_CELLS_TIMED=1 also times them (CPU slot only)
#   publish  link type cardinality change and removal, rolled back
#   a1*      the second run, ADR-019-A1: see a1.sh
# Without a CPU slot run only: SP2_N=20000 sh bench/adr019-sp2/run.sh
#
# Env: SP2_N (800000), SP2_CLIENTS (8), SP2_WARMUP (10 s), SP2_SECONDS (20 s a
# cell), SP2_REPEATS (3), SP2_ID (container suffix; with BENCH_KEEP=1 reuse a
# seeded container across invocations), SP2_OUT (output file),
# SP2_NO_CANDIDATE=1 (seed without 04_least_open_index.sql, for the "before" plans).
set -eu
cd "$(dirname "$0")/../.."
dir=bench/adr019-sp2
pgtag=$(sed -n 's/^| `postgres` | \([^ |]*\) |.*/\1/p' docs/pins.md)
[ -n "$pgtag" ] || { echo "no postgres row in docs/pins.md" >&2; exit 1; }
id=${SP2_ID:-$$}
pg=nava-sp2-pg-$id
n=${SP2_N:-800000}
clients=${SP2_CLIENTS:-8}
warm=${SP2_WARMUP:-10}
secs=${SP2_SECONDS:-20}
repeats=${SP2_REPEATS:-3}
out=${SP2_OUT:-bin/adr019-sp2-output-$n.txt}
MSYS_NO_PATHCONV=1
export MSYS_NO_PATHCONV

cleanup() {
    if [ "${BENCH_KEEP:-0}" = 1 ]; then echo "kept: $pg"; return; fi
    docker rm -fv "$pg" "$pg-cells" >/dev/null 2>&1 || true
}
trap cleanup EXIT
# shellcheck source=bench/adr019-sp2/a1.sh
. "$dir/a1.sh"

sql() { u=$1; shift; docker exec -i "$pg" psql -X -v ON_ERROR_STOP=1 -U "$u" -d nava "$@"; }
super() { docker exec -i "$pg" psql -X -v ON_ERROR_STOP=1 -U pgadmin -d nava -c "$1"; }
val() { docker exec -i "$pg" psql -X -At -v ON_ERROR_STOP=1 -U pgadmin -d nava -c "$1"; }
tid() { val "SELECT md5('t' || $1)::text::uuid"; }
team() { val "SELECT md5('$1/g/$2')::uuid"; }
person() { val "SELECT md5('$1/p/$2')::uuid"; }
count() { val "SELECT n FROM sp2_tenant WHERE k = $1"; }

setup() {
    # P3-01's server settings (bench/records-list): defaults except memory,
    # warm cache, fsync on.
    docker run -d --name "$pg" --shm-size=3g -p 127.0.0.1::5432 \
        -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench "postgres:$pgtag" \
        -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB \
        -c max_connections=200 -c track_io_timing=on >/dev/null
    until docker exec "$pg" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
    port=$(docker port "$pg" 5432/tcp | head -n 1 | sed 's/.*://')
    go build -o bin/nava-db ./cmd/nava-db
    GOOS=linux GOARCH=amd64 CGO_ENABLED=0 go build -tags perf -o bin/sp2-sweep ./bench/adr019-sp2/sweep
    for r in NAVA_MIGRATOR NAVA_APP NAVA_WORKER NAVA_RELAY NAVA_PURGE NAVA_ONBOARD NAVA_GROUPSYNC \
        NAVA_AUDIT_READER NAVA_TENANT_LIST NAVA_PORTAL NAVA_ERASURE NAVA_BACKUP KEYCLOAK TEMPORAL PGBOUNCER_AUTH; do
        export "DBROLES_PASSWORD_$r=bench"
    done
    PGHOST=127.0.0.1 PGPORT=$port PGUSER=pgadmin PGPASSWORD=bench PGDATABASE=postgres ./bin/nava-db roles >bin/sp2-nava-db.log || { tail -n 1 bin/sp2-nava-db.log; exit 1; }
    PGHOST=127.0.0.1 PGPORT=$port PGUSER=nava_migrator PGPASSWORD=bench ./bin/nava-db migrate >bin/sp2-nava-db.log || { tail -n 1 bin/sp2-nava-db.log; exit 1; }
    docker cp "$dir/." "$pg:/bench"
    docker cp bin/sp2-sweep "$pg:/bench/sp2-sweep"
    echo "### migrations: $(val 'SELECT count(*) FROM goose_db_version WHERE version_id > 0')"
    # The annex's index swap runs before any typed link exists, as it must in
    # production (the old unordered pair index refuses B->A after A->B).
    sql nava_migrator -q -f /bench/01_ddl.sql
    sql nava_migrator -q -f /bench/03_indexes.sql
}

seed() {
    echo "### seed: $n records"
    sql pgadmin -q -v n="$n" -f /bench/02_seed.sql
    if [ "${SP2_NO_CANDIDATE:-0}" != 1 ]; then
        echo "### candidate index for least_open (04_least_open_index.sql)"
        sql nava_migrator -q -f /bench/04_least_open_index.sql
    fi
    super "VACUUM (ANALYZE);"
    super "CHECKPOINT;"
    sql pgadmin -f /bench/sizes.sql
    admin "DROP DATABASE IF EXISTS nava_seed" "CREATE DATABASE nava_seed TEMPLATE nava STRATEGY file_copy"
}

admin() { for a_q in "$@"; do docker exec "$pg" psql -X -q -v ON_ERROR_STOP=1 -U pgadmin -d postgres -c "$a_q"; done; }

# The cells reassign open records (to person 61 and team 3), so a repeat that
# follows another sees a different shape. Every repeat starts from the seed.
restore() {
    admin "DROP DATABASE IF EXISTS nava WITH (FORCE)" "CREATE DATABASE nava OWNER nava_migrator TEMPLATE ${1:-nava_seed} STRATEGY file_copy" \
        "GRANT CONNECT ON DATABASE nava TO nava_worker, nava_app" "ALTER DATABASE nava SET jit = off" "CHECKPOINT"
    probe
}

# A fixed CPU task and the disk's flush, so a throttled or busy host shows.
probe() {
    echo "PROBE cpu_ms=$(docker exec "$pg" psql -X -At -U pgadmin -d postgres -c 'SET max_parallel_workers_per_gather = 0' -c '\timing on' -c 'SELECT sum(i) FROM generate_series(1, 5000000) i' | sed -n 's/^Time: \([0-9.]*\).*/\1/p') fdatasync_us=$(docker exec "$pg" sh -c 'pg_test_fsync -s 1 -f /var/lib/postgresql/data/probe.tmp | grep -m 1 -E "^ +fdatasync +[0-9]"' | awk '{print $(NF-1)}')"
}

# bench <script> <clients> <seconds|0 with -t> <tenant number> [-D ...]: the large
# tenant is 1, a small one 2. Runs as nava_worker over the socket, prepared
# statements (pgx's default), latency of every transaction logged.
bench() {
    # Names of their own: the callers loop over c, s and k.
    b_script=$1; b_clients=$2; b_secs=$3; b_k=$4; shift 4
    b_t=$(tid "$b_k")
    dur="-T $b_secs"; [ "$b_secs" = 0 ] && dur=""
    # shellcheck disable=SC2086
    docker exec -i -e PGDATABASE=nava "$pg" pgbench -n -M prepared -U "${SP2_ROLE:-nava_worker}" -c "$b_clients" -j "$b_clients" $dur \
        -f "/bench/gen/$b_script.pgb" -D t="$b_t" -D k="$b_k" -D n="$(count "$b_k")" \
        -D wfbase=0 -D wfrand=1 -D pick=0 "$@"
}

gen() { # gen <strategy> <condition>: writes gen/<strategy>-<condition>.pgb into the container
    mkdir -p "bin/sp2-gen"
    sh "$dir/gen.sh" "$1" "$2" > "bin/sp2-gen/$1-$2.pgb"
    docker exec "$pg" mkdir -p /bench/gen
    docker cp "bin/sp2-gen/$1-$2.pgb" "$pg:/bench/gen/$1-$2.pgb"
}

# Cell arguments for tenant k: the team of size 200 (3) unless given.
cellargs() { # cellargs <k> [team number]
    g=${2:-3}
    echo "-D team=$(team "$1" "$g") -D rule=rr_team$g -D assignee=$(person "$1" 61)"
}

check() {
    gen fixed none
    gen round_robin none
    echo "### check 1: one key, run twice, writes once"
    k=2
    # shellcheck disable=SC2046
    bench fixed-none 1 0 "$k" $(cellargs "$k") -D wfbase=424242 -D wfrand=0 -D pick=17 -t 2 | grep -E 'processed|failed|aborted' || true
    val "SELECT 'keys=' || count(*) FROM record_write_keys WHERE idempotency_key = 'wf:424242:rules'"
    val "SELECT 'record_audit=' || count(*) FROM audit_log WHERE source_ref = 'wf:424242:rules' AND subject_type = 'record'"
    val "SELECT 'action_run=' || count(*) FROM audit_log WHERE source_ref = 'wf:424242:rules' AND subject_type = 'action_run'"
    val "SELECT 'outbox=' || count(*) FROM outbox WHERE dedupe_key = 'wf:424242:rules:start'"
    val "SELECT 'version=' || version FROM records WHERE tenant_id = md5('t$k')::uuid AND id = md5('$k/r/17')::uuid"
    echo "PASS-IF keys=1 record_audit=1 action_run=1 outbox=1 version=2"

    echo "### check 2: 50 clients on one cursor, 1,000 assignments"
    k=1; t=$(tid $k)
    super "INSERT INTO assignment_cursor VALUES ('$t', 'rr_check', 0)" >/dev/null
    bench round_robin-none 50 0 "$k" -D team="$(team $k 3)" -D rule=rr_check -D assignee=none -t 20 | grep -E 'processed|failed|aborted' || true
    val "SELECT 'next_position=' || next_position FROM assignment_cursor WHERE rule_key = 'rr_check'"
    val "SELECT 'runs=' || count(*) || ' distinct_positions=' || count(DISTINCT diff::jsonb ->> 'position') || ' max_position=' || max((diff::jsonb ->> 'position')::int) FROM audit_log WHERE subject_type = 'action_run' AND diff::jsonb ->> 'rule' = 'rr_check'"
    val "SELECT 'per_person min=' || min(c) || ' max=' || max(c) || ' people=' || count(*) FROM (SELECT r.diff::jsonb ->> 'assignee_id' AS a, count(*) AS c FROM audit_log a JOIN audit_log r ON r.tenant_id = a.tenant_id AND r.txid = a.txid AND r.subject_type = 'record' WHERE a.subject_type = 'action_run' AND a.diff::jsonb ->> 'rule' = 'rr_check' GROUP BY 1) x"
    echo "PASS-IF next_position=1000 runs=1000 distinct_positions=1000 max_position=999 per_person min=5 max=5 people=200"

    echo "### check 3: tenant 1's step never touches tenant 2's rows"
    h="SELECT md5(string_agg(id::text || version || coalesce(assignee_id::text, ''), ',' ORDER BY id)) || '/' || (SELECT string_agg(rule_key || next_position, ',' ORDER BY rule_key) FROM assignment_cursor WHERE tenant_id = md5('t2')::uuid) || '/' || (SELECT count(*) FROM record_write_keys WHERE tenant_id = md5('t2')::uuid) || '/' || (SELECT count(*) FROM audit_log WHERE tenant_id = md5('t2')::uuid) || '/' || (SELECT count(*) FROM outbox WHERE tenant_id = md5('t2')::uuid) FROM records WHERE tenant_id = md5('t2')::uuid"
    before=$(val "$h")
    t1=$(tid 1)
    # Tenant 1's guard and tenant_id, tenant 2's record numbers and team.
    for s in fixed-none round_robin-none; do
        docker exec -i -e PGDATABASE=nava "$pg" pgbench -n -M prepared -U nava_worker -c 1 -t 20 -f "/bench/gen/$s.pgb" \
            -D t="$t1" -D k=2 -D n="$(count 2)" -D wfbase=0 -D wfrand=1 -D pick=0 \
            -D team="$(team 2 3)" -D rule=rr_team3 -D assignee="$(person 2 61)" | grep -E 'processed|failed|aborted' || true
    done
    sql pgadmin -f /bench/isolation.sql
    after=$(val "$h")
    if [ "$before" = "$after" ]; then echo "PASS tenant 2 unchanged ($after)"; else echo "FAIL tenant 2 changed: $before -> $after"; fi
}

explain() { # every ApplyStep statement, per strategy and condition, then the sweep's
    echo "### EXPLAIN (ANALYZE, BUFFERS), $n records"
    super "VACUUM (ANALYZE);" >/dev/null
    for s in fixed round_robin least_open; do gen "$s" none; done
    for c in exists count; do for d in 1 2; do for e in src tgt; do gen fixed "${c}_${d}_$e"; done; done; done
    plans=bin/sp2-gen/explain-all.sql
    echo '\pset pager off' > "$plans"
    big_n=$(count 1)
    for k in 1 2; do
        i=17; [ "$k" = 1 ] && i=1017
        xplain "$k" "$i" round_robin-none 3
        for g in 1 2 3; do xplain "$k" "$i" least_open-none "$g"; done
        for c in exists count; do for d in 1 2; do for e in src tgt; do
            xplain "$k" "$i" "fixed-${c}_${d}_$e" 3
        done; done; done
    done
    for c in exists count; do for d in 1 2; do
        xplain 1 1 "fixed-${c}_${d}_src" 3 hub
        xplain 1 "$big_n" "fixed-${c}_${d}_tgt" 3 hub
    done; done
    docker cp "$plans" "$pg:/bench/explain-all.sql"
    sql pgadmin -f /bench/explain-all.sql
    echo "### the sweep's statements"
    sql pgadmin -f /bench/explain_sweep.sql
}

xplain() { # xplain <k> <record number> <script> <team number> [hub]: appends to $plans
    k=$1; i=$2; script=$3; g=$4
    {
        echo "\\echo '### plan: $script tenant=$k record=$i team=$g ${5:-}'"
        echo "SELECT md5('t' || $k)::uuid AS t, md5('$k/r/$i')::uuid AS rid, version AS ver, version + 1 AS newver,"
        echo "       md5('$k/g/$g')::uuid AS team, md5('$k/p/61')::uuid AS assignee, md5('$k/ed')::uuid AS edid,"
        echo "       gen_random_uuid() AS aid FROM records WHERE tenant_id = md5('t' || $k)::uuid AND id = md5('$k/r/$i')::uuid \\gset"
        sh "$dir/explain.sh" "bin/sp2-gen/$script.pgb" t=@ k="$k" i="$i" rid=@ wf=7 team=@ rule="rr_team$g" \
            assignee=@ pos=0 cond=1 ver=@ newver=@ num="TK-$i" edid=@ aid=@
    } >> "$plans"
}

cells() {
    for s in fixed round_robin least_open; do gen "$s" none; done
    for c in exists count; do for d in 1 2; do for e in src tgt; do gen fixed "${c}_${d}_$e"; done; done; done
    big_n=$(count 1)
    for r in $(seq 1 "$repeats"); do
        restore
        for k in 1 2; do
            cell "fixed" fixed-none "$k"
            cell "round_robin" round_robin-none "$k"
            for g in 1 2 3; do cell "least_open team$g" least_open-none "$k" "$g"; done
            for c in exists count; do for d in 1 2; do for e in src tgt; do
                cell "linked ${c} ${d} ${e}" "fixed-${c}_${d}_$e" "$k"
            done; done; done
        done
        for c in exists count; do for d in 1 2; do
            cell "hub linked ${c} ${d} src" "fixed-${c}_${d}_src" 1 3 -D pick=1
            cell "hub linked ${c} ${d} tgt" "fixed-${c}_${d}_tgt" 1 3 -D pick="$big_n"
        done; done
        echo "### repeat $r done"
    done
}

cell() { # cell <label> <script> <k> [team] [-D ...]: warm-up, then one scored run
    label=$1; script=$2; k=$3; g=${4:-3}; shift 3; [ $# -gt 0 ] && shift
    # shellcheck disable=SC2046
    bench "$script" "$clients" "$warm" "$k" $(cellargs "$k" "$g") "$@" >/dev/null 2>&1 || echo "WARN warm-up of \"$label\" tenant=$k exited non-zero"
    # shellcheck disable=SC2046
    # A client that hits an error aborts and pgbench exits non-zero: record it
    # on the RESULT line (with the first error) rather than stop the run.
    res=$(bench "$script" "$clients" "$secs" "$k" $(cellargs "$k" "$g") "$@" --log --log-prefix=/tmp/sp2 2>&1) || true
    p95=$(docker exec "$pg" sh -c 'cat /tmp/sp2.* | awk "{print \$3}" | sort -n | awk "{a[NR]=\$1} END {i=int(NR*0.95+0.999); printf \"%.2f\", a[i]/1000}"; rm -f /tmp/sp2.*')
    tps=$(echo "$res" | sed -n 's/^tps = \([0-9.]*\).*/\1/p')
    fails=$(echo "$res" | sed -n 's/^number of failed transactions: \([0-9]*\).*/\1/p')
    err=$(echo "$res" | grep -m 1 'ERROR' | cut -c1-200 || true)
    echo "RESULT cell=\"$label\" tenant=$k p95_ms=$p95 tps=$tps failed=${fails:-0}${err:+ error=\"$err\"}"
}

one() { # like cell, with one client
    keep=$clients; clients=1; cell "$@"; clients=$keep
}

split() { # reported, not scored: lock queues apart from query cost, and the candidate fixes
    gen fixed none
    gen round_robin_own none
    OWN="INSERT INTO assignment_cursor SELECT tid, 'rr_own' || c, 0 FROM sp2_tenant, generate_series(0, 49) c ON CONFLICT DO NOTHING"
    gen least_open none
    for c in exists count countcap existsnone walkcap; do for d in 1 2; do for e in src tgt; do gen fixed "${c}_${d}_$e"; done; done; done
    big_n=$(count 1)
    for r in $(seq 1 "$repeats"); do
        restore
        super "$OWN" >/dev/null
        for g in 1 2 3; do one "least_open team$g, 1 client" least_open-none 1 "$g"; done
        for k in 1 2; do cell "round_robin, a rule per client" round_robin_own-none "$k"; done
        cell "fixed, 8 clients on one ordinary record" fixed-none 1 3 -D pick=17
        one "fixed, 1 client" fixed-none 1 3
        for c in exists count countcap existsnone walkcap; do for d in 1 2; do
            one "hub $c $d src, 1 client" "fixed-${c}_${d}_src" 1 3 -D pick=1
            one "hub $c $d tgt, 1 client" "fixed-${c}_${d}_tgt" 1 3 -D pick="$big_n"
        done; done
        echo "### split repeat $r done"
    done
}

fixes() { # candidate fixes for round_robin on one cursor and for least_open
    gen round_robin_claim none
    gen least_open_counter none
    for r in $(seq 1 "$repeats"); do
        restore
        sql nava_migrator -q -f /bench/05_candidate_tables.sql
        super "INSERT INTO assignee_open_count SELECT tenant_id, assignee_id, count(*) FILTER (WHERE state = 'open') FROM records GROUP BY 1, 2" >/dev/null
        super "ANALYZE assignee_open_count" >/dev/null
        for k in 1 2; do
            cell "round_robin_claim" round_robin_claim-none "$k"
            for g in 1 2 3; do cell "least_open_counter team$g" least_open_counter-none "$k" "$g"; done
        done
        val "SELECT 'CHECK claims=' || (SELECT count(*) FROM assignment_claim) || ' cursor=' || (SELECT sum(next_position) FROM assignment_cursor WHERE rule_key = 'rr_team3') || ' distinct=' || (SELECT count(DISTINCT (tenant_id, position)) FROM assignment_claim) || ' counted_minus_steps=' || ((SELECT sum(open_count) FROM assignee_open_count) - (SELECT count(*) FROM audit_log WHERE subject_type = 'action_run' AND diff::jsonb ->> 'strategy' = 'least_open_counter')) || ' open_at_seed=' || (SELECT count(*) FILTER (WHERE state = 'open') FROM records)"
        echo "### fixes repeat $r done"
    done
}

rr50() {
    gen round_robin none
    for k in 1 2; do
        # shellcheck disable=SC2046
        res=$(bench round_robin-none 50 "$secs" "$k" $(cellargs "$k" 3) --log --log-prefix=/tmp/sp2 2>&1) || true
        p95=$(docker exec "$pg" sh -c 'cat /tmp/sp2.* | awk "{print \$3}" | sort -n | awk "{a[NR]=\$1} END {i=int(NR*0.95+0.999); printf \"%.2f\", a[i]/1000}"; rm -f /tmp/sp2.*')
        echo "RESULT cell=\"round_robin 50 clients one cursor\" tenant=$k p95_ms=$p95 tps=$(echo "$res" | sed -n 's/^tps = \([0-9.]*\).*/\1/p')"
    done
}

sweep() {
    echo "### sweep day: tenant 1, side table (end_date due 2029-06-15)"
    docker exec "$pg" /bench/sp2-sweep -k 1 -storage side -from 2029-06-14 -to 2029-06-15
    echo "### sweep day: tenant 1, promoted slot px_ts_1 (renew_date due 2029-07-15)"
    docker exec "$pg" /bench/sp2-sweep -k 1 -storage slot -from 2029-07-14 -to 2029-07-15
    echo "### a second sweep of the same day fires nothing"
    docker exec "$pg" /bench/sp2-sweep -k 1 -storage side -from 2029-06-14 -to 2029-06-15
}

sweepcells() {
    # The package's test harness makes the roles and migrates, so this step
    # needs an empty cluster. Counting runs without full page images and
    # autovacuum, so checkpoints and background work don't change the counts.
    fpw=off; [ "${SP2_CELLS_TIMED:-0}" = 1 ] && fpw=on
    docker run -d --name "$pg-cells" --shm-size=1g -p 127.0.0.1::5432 \
        -e POSTGRES_USER=pgadmin -e POSTGRES_PASSWORD=bench "postgres:$pgtag" \
        -c shared_buffers=2GB -c effective_cache_size=6GB -c max_wal_size=8GB -c jit=off -c full_page_writes=$fpw -c autovacuum=$fpw >/dev/null
    until docker exec "$pg-cells" pg_isready -h 127.0.0.1 -U pgadmin -d postgres >/dev/null 2>&1; do sleep 1; done
    NAVA_TEST_PG_URL="postgres://pgadmin:bench@127.0.0.1:$(docker port "$pg-cells" 5432/tcp | head -n 1 | sed 's/.*://')/postgres" \
        go test -tags "integration perf" -count=1 -timeout 60m -v -run '^TestSP2' ./internal/datesweep
    docker rm -fv "$pg-cells" >/dev/null
}

publish() {
    echo "### publish: cardinality change and removal of link types A and D, rolled back"
    sql pgadmin -f /bench/publish.sql
}

# Two runs in one container share its CPU, its rows and /tmp/sp2.*.
if docker exec "$pg" pgrep pgbench >/dev/null 2>&1; then echo "pgbench already runs in $pg" >&2; exit 1; fi
[ $# -eq 0 ] && set -- setup seed check explain publish
mkdir -p bin "$(dirname "$out")"
rm -f "$out.ok" # the pipe below hides a failed step's exit code
{
    echo "### $(date -u +%Y-%m-%dT%H:%M:%SZ) steps: $*; n=$n; $clients clients, ${warm}s warm-up, ${secs}s a cell, $repeats repeats"
    echo "### host: $(uname -s); docker $(docker version --format '{{.Server.Version}}')"
    docker info --format '### docker VM: {{.NCPU}} CPUs, {{.MemTotal}} bytes, kernel {{.KernelVersion}}'
    echo "### other containers at start: $(docker ps --format '{{.Names}}' | grep -v "^$pg\$" | tr '\n' ' ')"
    for s in "$@"; do
        "$s"
        [ "$s" = setup ] && docker exec "$pg" psql -X -U pgadmin -d nava -c "SELECT version();" \
            -c "SELECT name, setting, unit FROM pg_settings WHERE name IN ('shared_buffers','effective_cache_size','work_mem','random_page_cost','max_parallel_workers_per_gather','jit','max_connections','fsync','synchronous_commit') ORDER BY name;"
    done
    : > "$out.ok"
} 2>&1 | tee -a "$out"
[ -f "$out.ok" ] || { echo "a step failed: see $out" >&2; exit 1; }
rm -f "$out.ok"
echo "wrote $out"
