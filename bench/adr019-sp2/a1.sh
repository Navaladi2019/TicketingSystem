# SP-2 second run (ADR-019-A1, "Second SP-2 run"): steps sourced by run.sh.
#   a1base   fixtures in tenant 1, saved as nava_seed_fx
#   a1fill   the Rollout migration, timed SP2_REPEATS times with a reader
#            polling records, then one tenant's recount; saved as nava_seed_a1
#   a1check  correctness (at SP2_N=20000, with check tenant 11); untimed
#   a1explain  plans of the deciding statements
#   a1cells  the second run's cells (CPU slot only)
# Order: setup seed a1base a1fill a1check|a1explain|a1cells. Seed with
# SP2_NO_CANDIDATE=1: A1 drops the index records_assignee_state.
limits=${SP2_LIMITS:-"5000 10000 20000"}
over=${SP2_OVER:-24000}

snapshot() { admin "DROP DATABASE IF EXISTS $1" "CREATE DATABASE $1 TEMPLATE nava STRATEGY file_copy"; }
fixture() { val "SELECT i FROM sp2_fixture WHERE k = $1 AND name = '$2'"; }

a1base() {
    restore
    sql pgadmin -v k=1 -v limits="{$(echo "$limits" | tr ' ' ',')}" -v over="$over" -f /bench/08_a1_fixtures.sql
    super "VACUUM (ANALYZE);"
    val "SELECT 'links ' || link_type || '=' || count(*) FROM record_links GROUP BY link_type ORDER BY 1"
    snapshot nava_seed_fx
}

a1apply() { sql nava_migrator -q -f /bench/06_a1_migration.sql; }

a1fill() {
    docker exec "$pg" sh -c "mkdir -p /bench/gen; echo \"\\\\set i random(1, 1000)
BEGIN;
SELECT set_config('app.tenant_id', :t, true);
SELECT version FROM records WHERE tenant_id = :t::uuid AND id = md5('2/r/' || :i::text)::uuid;
COMMIT;\" > /bench/gen/poll.pgb"
    for r in $(seq 1 "$repeats"); do
        restore nava_seed_fx
        poll 45 & sleep 3
        a1apply | grep -E 'RESULT|INSERT|Time|ERROR' | tr '\n' ' '; echo
        for k in 1 2; do sql nava_migrator -q -At -v k=$k -f /bench/07_a1_recount.sql | grep RESULT; done
        wait
        echo "### fill repeat $r done"
    done
    # 13 of the 260 people are switched off: 5%.
    super "INSERT INTO assignment_availability (tenant_id, principal_id, available)
           SELECT tid, md5(k || '/p/' || j)::uuid, false FROM sp2_tenant, generate_series(10, 260, 20) j" >/dev/null
    super "VACUUM (ANALYZE);" >/dev/null
    val "SELECT 'size assignee_state_count=' || pg_size_pretty(pg_total_relation_size('assignee_state_count')) || ' rows=' || (SELECT count(*) FROM assignee_state_count)"
    snapshot nava_seed_a1
}

# The longest a one-row read of records waits while the fill runs.
poll() {
    docker exec -e PGDATABASE=nava "$pg" sh -c "pgbench -n -M prepared -U nava_worker -c 1 -T $1 -f /bench/gen/poll.pgb -D t=$(tid 2) --log --log-prefix=/tmp/poll >/dev/null 2>&1; cat /tmp/poll.* | awk '{if (\$3 > m) m = \$3} END {printf \"RESULT longest wait of a read during the fill ms=%.0f reads=%d\n\", m / 1000, NR}'; rm -f /tmp/poll.*"
}

gena1() {
    mkdir -p bin/sp2-gen
    sh "$dir/gen_a1.sh" "$1" "$2" > "bin/sp2-gen/a1-$1-$2.pgb"
    docker exec "$pg" mkdir -p /bench/gen
    docker cp -q "bin/sp2-gen/a1-$1-$2.pgb" "$pg:/bench/gen/a1-$1-$2.pgb"
}

# A1's variables. The reader sees a record as its requester or assignee, or
# through three groups that hold none of these records.
a1vars() { echo "-D step=0 -D lim=20000 -D reader=$(person "$1" 900) -D groups={$(team "$1" 91),$(team "$1" 92),$(team "$1" 93)}"; }
a1cell() { # a1cell <label> <script> <k> <team> [-D ...]
    l=$1; x=$2; kk=$3; tm=$4; shift 4
    # shellcheck disable=SC2046
    cell "$l" "$x" "$kk" "$tm" $(a1vars "$kk") "$@"
}
a1one() { # one client, as nava_app when the script is a reader's
    keep=$clients; kw=$warm; ks=$secs; clients=1; warm=${SP2_WARMUP1:-3}; secs=${SP2_SECONDS1:-10}
    case $2 in *-rd*) SP2_ROLE=nava_app ;; esac
    a1cell "$@"
    unset SP2_ROLE; clients=$keep; warm=$kw; secs=$ks
}

conds_wf="wfexists_1_src wfexists_1_tgt wfexists_2_src wfexists_2_tgt wfcount_1_src wfcount_1_tgt wfcount_2_src wfcount_2_tgt"
conds_none="wfnone_1_src wfnone_1_tgt wfnone_2_src wfnone_2_tgt"
conds_rd="rdexists_1_src rdexists_1_tgt rdexists_2_src rdexists_2_tgt rdcount_1_src rdcount_1_tgt rdcount_2_src rdcount_2_tgt rdnone_2_src"

savegen() { # an ordinary save: lock, update, audit. assign: a random person; state: open <-> closed
    for w in assign state; do
        if [ $w = assign ]; then set_="assignee_id = md5(:k::text || '/p/' || :j::text)::uuid"; else set_="state = CASE WHEN state = 'open' THEN 'closed' ELSE 'open' END"; fi
        cat > "bin/sp2-gen/save-$w.pgb" <<EOF
\\set i random(1, :n)
\\set j random(1, 260)
BEGIN;
SELECT set_config('app.tenant_id', :t, true);
SELECT version AS ver, entity_definition_id AS edid, id AS rid FROM records WHERE tenant_id = :t::uuid AND id = md5(:k::text || '/r/' || :i::text)::uuid FOR UPDATE \\gset
UPDATE records SET $set_, data = data, updated_at = now(), version = version + 1 WHERE tenant_id = :t::uuid AND id = :rid::uuid;
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, entity_definition_id, version_before, version_after,
                       actor_system, source, source_ref, diff, diff_salt, diff_sha256)
VALUES (:t::uuid, gen_random_uuid(), 'record', 'update', 'record', :rid::uuid, :edid::uuid, :ver::bigint, :ver::bigint + 1,
        'workflow', 'workflow', 'save', '{"save":1}', decode(md5(random()::text), 'hex'), sha256(convert_to('{"save":1}', 'UTF8')));
COMMIT;
EOF
        docker cp -q "bin/sp2-gen/save-$w.pgb" "$pg:/bench/gen/save-$w.pgb"
    done
}

a1gen() {
    savegen
    for s in least_open least_open_last round_robin round_robin_own fixed; do gena1 "$s" none; done
    for c in $conds_wf $conds_none $conds_rd; do gena1 fixed "$c"; done
}

a1cells() {
    a1gen
    OWN="INSERT INTO assignment_cursor SELECT tid, 'rr_own' || c, 0 FROM sp2_tenant, generate_series(0, 49) c ON CONFLICT DO NOTHING"
    for r in $(seq 1 "$repeats"); do
        restore nava_seed_a1
        super "$OWN" >/dev/null
        # One client first: the cells below move records between people.
        for c in $conds_wf; do a1one "10,000 links, $c" "a1-fixed-$c" 1 3 -D pick="$(fixture 1 "hub_${c##*_}")"; done
        for c in $conds_none; do a1one "exactly 1,000 links, $c" "a1-fixed-$c" 1 3 -D pick="$(fixture 1 "exact1000_${c##*_}")"; done
        for c in $conds_rd; do
            case $c in rdnone*) continue ;; esac
            a1one "reader, 10,000 links mostly hidden, $c" "a1-fixed-$c" 1 3 -D pick="$(fixture 1 "hub_${c##*_}")"
        done
        for lim in $limits; do
            a1one "reader, exactly $lim links read, 2 levels" a1-fixed-rdnone_2_src 1 3 -D pick="$(fixture 1 "limit_$lim")" -D lim="$lim"
            a1one "reader, past the limit of $lim" a1-fixed-rdnone_2_src 1 3 -D pick="$(fixture 1 over)" -D lim="$lim"
        done
        for k in 1 2; do
            for g in 1 2 3; do a1cell "least_open A1 team$g" a1-least_open-none "$k" "$g"; done
            a1cell "round_robin A1, a rule per client" a1-round_robin_own-none "$k" 3
        done
        # Reported from here on.
        for k in 1 2; do
            a1cell "round_robin A1, one shared cursor" a1-round_robin-none "$k" 3
            for g in 1 2 3; do a1cell "least_open A1 team$g, record update last" a1-least_open_last-none "$k" "$g"; done
        done
        SP2_ROLE=nava_app
        for k in 1 2; do for w in assign state; do cell "save $w, with the trigger" "save-$w" "$k"; done; done
        for op in ins upd del; do sql nava_migrator -qc "DROP TRIGGER records_assignee_count_$op ON records"; done
        for k in 1 2; do for w in assign state; do cell "save $w, without the trigger" "save-$w" "$k"; done; done
        unset SP2_ROLE
        echo "### a1cells repeat $r done"
    done
}

# The condition's own SELECT, as the role that runs it, for tenant k, record i.
ask() { # ask <k> <record number> <condition> <limit>
    role=nava_worker; case $3 in rd*) role=nava_app ;; esac
    # Looked up first: docker exec -i would read the pipe below.
    q_t=$(tid "$1"); q_me=$(person "$1" 900); q_g=$(team "$1" 91)
    q=$(sh "$dir/gen_a1.sh" sql "$3" | sed -E "s/:t::/'$q_t'::/g; s/:rid::/md5('$1\/r\/$2')::/g; s/:lim::/$4::/g; s/:reader\b/'$q_me'/g; s/:groups::/'{$q_g}'::/g")
    docker exec -i "$pg" psql -X -qAt -v ON_ERROR_STOP=1 -U $role -d nava <<EOF | tail -1
BEGIN;
SELECT set_config('app.tenant_id', '$q_t', true);
$q;
ROLLBACK;
EOF
}
expect() { # expect <what> <got> <want>
    if [ -n "$2" ] && [ "$2" = "$3" ]; then echo "PASS $1: $2"; else echo "FAIL $1: got $2, want $3"; fi
}
drift="SELECT count(*) FROM (SELECT tenant_id, principal_id, entity_definition_id, state, n FROM assignee_state_count WHERE n <> 0) c
  FULL JOIN (SELECT tenant_id, assignee_id AS principal_id, entity_definition_id, state, count(*) AS n FROM records WHERE assignee_id IS NOT NULL GROUP BY 1, 2, 3, 4) r
  USING (tenant_id, principal_id, entity_definition_id, state) WHERE c.n IS DISTINCT FROM r.n"
others="SELECT md5(string_agg(c::text, ',' ORDER BY c)) FROM assignee_state_count c WHERE tenant_id <> md5('t1')::uuid"

a1check() {
    restore nava_seed_a1
    sql pgadmin -q -v k=11 -v limits='{5000}' -v over=9000 -f /bench/09_a1_check_tenant.sql | tail -15
    sql nava_migrator -q -At -v k=11 -f /bench/07_a1_recount.sql
    super "ANALYZE" >/dev/null
    a1gen
    f() { fixture 11 "$1"; }
    echo "### A1-6: the cap"
    expect "10,000 links of which 3 match two levels deep: too many, never 0" "$(ask 11 "$(f deep3)" wfcount_2_src 0)" -1
    expect "the same, exists" "$(ask 11 "$(f deep3)" wfexists_2_src 0)" -1
    expect "1,001 links, 200 open: too many" "$(ask 11 "$(f over1)" wfcount_1_src 0)" -1
    expect "1,001 links, exists, a match within reach: too many" "$(ask 11 "$(f over1)" wfexists_1_src 0)" -1
    expect "1,000 links, exact count" "$(ask 11 "$(f exact1)" wfcount_1_src 0)" 200
    expect "1,000 links, exists" "$(ask 11 "$(f exact1)" wfexists_1_src 0)" 1
    expect "one record by two paths counts once" "$(ask 11 "$(f twopaths)" wfcount_2_tgt 0)" 1
    expect "no links" "$(ask 11 35999 wfcount_2_tgt 0)" 0
    echo "### A1-8: hidden links"
    for c in rdcount_1_src rdexists_1_src; do
        expect "3 visible and 10,000 hidden as only 3, $c" "$(ask 11 "$(f vis3)" $c 20000)" "$(ask 11 "$(f clean3)" $c 20000)"
    done
    expect "3 visible of 10,003" "$(ask 11 "$(f vis3)" rdcount_1_src 20000)" 3
    expect "3 visible and 2,000 hidden at the second level" "$(ask 11 "$(f deepvis3)" rdcount_2_src 20000)" 3
    expect "exactly at the limit: the exact count" "$(ask 11 "$(f limit_5000)" rdcount_2_src 5000)" \
        "$(val "SELECT count(*) FROM record_links a JOIN record_links b ON b.tenant_id = a.tenant_id AND b.source_record_id = a.target_record_id AND b.link_type = 'B' JOIN records r ON r.tenant_id = b.tenant_id AND r.id = b.target_record_id AND r.state = 'open' AND r.requester_id = md5('11/p/900')::uuid WHERE a.tenant_id = md5('t11')::uuid AND a.link_type = 'A' AND a.source_record_id = md5('11/r/$(f limit_5000)')::uuid")"
    expect "one link past the limit: refused" "$(ask 11 "$(f limit_5000)" rdcount_2_src 4999)" -2
    expect "past the limit at the first level: refused" "$(ask 11 "$(f vis3)" rdcount_1_src 5000)" -2
    expect "a workflow caps hidden links too" "$(ask 11 "$(f vis3)" wfcount_1_src 0)" -1

    echo "### A1-T2: 50 tickets at once, ten equally busy people, 20 bursts"
    # Every client chooses before any commits: a 100 ms pause after the choice.
    sed "s/^-- 6\. .*/SELECT pg_sleep(0.1);/" bin/sp2-gen/a1-least_open-none.pgb > bin/sp2-gen/burst.pgb
    docker cp -q bin/sp2-gen/burst.pgb "$pg:/bench/gen/burst.pgb"
    for b in $(seq 1 20); do
        super "UPDATE assignee_state_count SET n = 0 WHERE principal_id IN (SELECT md5('11/p/' || j)::uuid FROM generate_series(901, 910) j)" >/dev/null
        # shellcheck disable=SC2046
        bench burst 50 0 11 -D team="$(team 11 4)" -D rule=x -D assignee=x $(a1vars 11) -D pick=$((2000 + b * 1000)) -D step=5 -t 1 >/dev/null 2>&1 || echo "FAIL burst $b exited non-zero"
        val "SELECT max(c) FROM (SELECT count(*) c FROM records WHERE tenant_id = md5('t11')::uuid AND number IN (SELECT 'TK-' || ($((2000 + b * 1000)) + 5 * g) FROM generate_series(0, 49) g) AND assignment_group_id = md5('11/g/4')::uuid GROUP BY assignee_id) x"
    done | sort -n | uniq -c | awk '{printf "burst: most tickets for one person %s, in %s bursts\n", $2, $1; if ($2 > m) m = $2; if ($2 !~ /^[0-9]+$/) bad = 1} END {print ((m <= 15 && m > 0 && !bad) ? "PASS" : "FAIL") " most for one person: " m " (limit 15)"}'
    super "SELECT 1" >/dev/null
    for k in 11; do sql nava_migrator -q -At -v k=$k -f /bench/07_a1_recount.sql >/dev/null; done

    echo "### A1-1: who is never chosen"
    expect "unavailable people chosen by least_open or round_robin" "$(elig)" 0

    echo "### A1-T3: kept counts"
    expect "drift before" "$(val "$drift")" 0
    h=$(val "$others")
    mixed 1
    expect "wrong counts after 16 clients of mixed writes in tenant 1" "$(val "$drift")" 0
    expect "other tenants' counts after tenant 1's writes" "$(val "$others")" "$h"
    (mixed 1) & sleep 3
    for x in 1 2 3; do sql nava_migrator -q -At -v k=1 -f /bench/07_a1_recount.sql | grep RESULT; sleep 1; done
    wait
    expect "wrong counts after three recounts under load" "$(val "$drift")" 0
    super "UPDATE assignee_state_count SET n = n + 5 WHERE tenant_id = md5('t1')::uuid AND n % 3 = 0" >/dev/null
    super "DELETE FROM assignee_state_count WHERE tenant_id = md5('t1')::uuid AND n % 7 = 1" >/dev/null
    expect "damage is seen" "$([ "$(val "$drift")" -gt 0 ] && echo yes)" yes
    sql nava_migrator -q -At -v k=1 -f /bench/07_a1_recount.sql >/dev/null
    expect "wrong counts after a repair" "$(val "$drift")" 0
    expect "other tenants' counts after all of it" "$(val "$others")" "$h"
    expect "FORCE is back on both tables" "$(val "SELECT count(*) FROM pg_class WHERE relname IN ('records', 'assignee_state_count') AND relforcerowsecurity AND relrowsecurity")" 2
    expect "tenant 1 as nava_worker sees no other tenant's counts" "$(docker exec -i "$pg" psql -X -qAt -U nava_worker -d nava -c "BEGIN" -c "SELECT set_config('app.tenant_id', '$(tid 1)', true)" -c "SELECT count(*) FROM assignee_state_count WHERE tenant_id <> '$(tid 1)'" | tail -1)" 0

    echo "### A1-T8, CI-6: one key writes once; 50 clients on one cursor"
    for s in least_open round_robin; do
        # shellcheck disable=SC2046
        bench "a1-$s-none" 1 0 2 $(cellargs 2) $(a1vars 2) -D wfbase=4242$(echo $s | wc -c) -D wfrand=0 -D pick=17 -t 2 >/dev/null
    done
    expect "audit entries for two keys run twice" "$(val "SELECT count(*) FROM audit_log WHERE subject_type = 'action_run' AND tenant_id = md5('t2')::uuid AND source_ref LIKE 'wf:4242%'")" 2
    super "INSERT INTO assignment_cursor VALUES ('$(tid 1)', 'rr_check', 0)" >/dev/null
    # shellcheck disable=SC2046
    bench a1-round_robin-none 50 0 1 -D team="$(team 1 3)" -D rule=rr_check -D assignee=x $(a1vars 1) -t 19 | grep -E 'processed|failed' || true
    expect "950 turns over 190 available people: each gets" "$(val "SELECT min(c) || '-' || max(c) || ' of ' || count(*) FROM (SELECT count(*) c FROM audit_log a JOIN audit_log r ON r.tenant_id = a.tenant_id AND r.txid = a.txid AND r.subject_type = 'record' WHERE a.subject_type = 'action_run' AND a.diff::jsonb ->> 'rule' = 'rr_check' GROUP BY r.diff::jsonb ->> 'assignee_id') x")" "5-5 of 190"
}

elig() { # 400 steps of each strategy in tenant 1, then who got one while switched off
    for s in least_open round_robin; do
        # shellcheck disable=SC2046
        bench "a1-$s-none" 8 0 1 $(cellargs 1) $(a1vars 1) -t 50 >/dev/null 2>&1
    done
    val "SELECT count(*) FROM audit_log r JOIN assignment_availability v ON v.tenant_id = r.tenant_id AND v.principal_id::text = r.diff::jsonb ->> 'assignee_id' AND NOT v.available WHERE r.subject_type = 'record' AND r.source_ref LIKE 'wf:%'"
}

mixed() { # reassign, change state, create (nava_worker, 16 clients) and create + delete (superuser, 4)
    {
        cat bin/sp2-gen/save-assign.pgb bin/sp2-gen/save-state.pgb
        cat <<'EOF'
\set x random(1, 1000000000000)
BEGIN;
SELECT set_config('app.tenant_id', :t, true);
INSERT INTO records (tenant_id, id, version, entity_definition_id, schema_version, number, state, assignee_id, created_by, created_at, updated_at, data)
VALUES (:t::uuid, md5('x' || :x::text)::uuid, 1, md5(:k::text || '/ed')::uuid, 1, 'X-' || :x::text, 'open', md5(:k::text || '/p/' || :j::text)::uuid,
        md5(:k::text || '/p/1')::uuid, now(), now(), '{}');
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, entity_definition_id, version_after,
                       actor_system, source, source_ref, diff, diff_salt, diff_sha256)
VALUES (:t::uuid, gen_random_uuid(), 'record', 'create', 'record', md5('x' || :x::text)::uuid, md5(:k::text || '/ed')::uuid, 1,
        'workflow', 'workflow', 'mixed', '{"save":1}', decode(md5(random()::text), 'hex'), sha256(convert_to('{"save":1}', 'UTF8')));
COMMIT;
EOF
    } > bin/sp2-gen/mixed.pgb
    { sed -n '/^\\set x/,$p' bin/sp2-gen/mixed.pgb | sed '1i \\\\set j random(1, 260)'
      cat <<'EOF'
BEGIN;
DELETE FROM records WHERE tenant_id = :t::uuid AND id = md5('x' || :x::text)::uuid;
INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, entity_definition_id, version_before,
                       actor_system, source, source_ref, diff, diff_salt, diff_sha256)
VALUES (:t::uuid, gen_random_uuid(), 'record', 'delete', 'record', md5('x' || :x::text)::uuid, md5(:k::text || '/ed')::uuid, 1,
        'workflow', 'workflow', 'mixed', '{"save":1}', decode(md5(random()::text), 'hex'), sha256(convert_to('{"save":1}', 'UTF8')));
COMMIT;
EOF
    } > bin/sp2-gen/mixdel.pgb
    for m in mixed mixdel; do docker cp -q "bin/sp2-gen/$m.pgb" "$pg:/bench/gen/$m.pgb"; done
    for m in "mixed nava_worker 16" "mixdel pgadmin 4"; do
        # shellcheck disable=SC2086
        set -- $1 $m
        docker exec -e PGDATABASE=nava "$pg" pgbench -n -M prepared -U "$3" -c "$4" -j 4 -T 8 -f "/bench/gen/$2.pgb" -D t="$(tid "$1")" -D k="$1" -D n="$(count "$1")" 2>&1 \
            | grep -E 'processed|failed|ERROR|aborted' | sed "s/^/$2: /" | head -4 &
    done
    wait
}

a1explain() {
    restore nava_seed_a1
    a1gen
    plans=bin/sp2-gen/explain-a1.sql
    echo '\pset pager off' > "$plans"
    for k in 1 2; do for g in 1 3; do a1plan "$k" 1017 least_open-none "$g" nava_worker 0; done; a1plan "$k" 1017 round_robin-none 3 nava_worker 0; done
    for c in wfcount_1_src wfcount_2_tgt; do a1plan 1 "$(fixture 1 "hub_${c##*_}")" "fixed-$c" 3 nava_worker 0; done
    for c in wfnone_1_src wfnone_2_src wfnone_2_tgt; do a1plan 1 "$(fixture 1 "exact1000_${c##*_}")" "fixed-$c" 3 nava_worker 0; done
    for c in rdcount_1_src rdexists_2_tgt; do a1plan 1 "$(fixture 1 "hub_${c##*_}")" "fixed-$c" 3 nava_app 20000; done
    for lim in $limits; do
        a1plan 1 "$(fixture 1 "limit_$lim")" fixed-rdnone_2_src 3 nava_app "$lim"
        a1plan 1 "$(fixture 1 over)" fixed-rdnone_2_src 3 nava_app "$lim"
    done
    docker cp -q "$plans" "$pg:/bench/explain-a1.sql"
    sql pgadmin -f /bench/explain-a1.sql
}
a1plan() { # a1plan <k> <record number> <script> <team> <role> <limit>
    {
        echo "\\echo '### plan: $3 tenant=$1 record=$2 team=$4 limit=$6'"
        echo "SELECT md5('t' || $1)::uuid AS t, md5('$1/r/$2')::uuid AS rid, version AS ver, version + 1 AS newver,"
        echo "       md5('$1/g/$4')::uuid AS team, md5('$1/p/61')::uuid AS assignee, md5('$1/ed')::uuid AS edid, md5('$1/p/900')::uuid AS reader,"
        echo "       gen_random_uuid() AS aid FROM records WHERE tenant_id = md5('t' || $1)::uuid AND id = md5('$1/r/$2')::uuid \\gset"
        sh "$dir/explain.sh" "bin/sp2-gen/a1-$3.pgb" t=@ k="$1" i="$2" rid=@ wf=7 team=@ rule="rr_team$4" \
            assignee=@ pos=0 cond=1 ver=@ newver=@ num="TK-$2" edid=@ aid=@ reader=@ groups='{}' lim="$6" | sed "s/SET LOCAL ROLE nava_worker/SET LOCAL ROLE $5/"
    } >> "$plans"
}
