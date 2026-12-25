#!/bin/sh
# SP-3 (TICK-1654): prints one statement set. pgbench and psql both run this
# text: a :name is a pgbench variable, or a psql variable set to a quoted
# literal, so plans and timings are of the same SQL.
#   sh q.sh <set> <tenant number> [read predicate over records r]
# Sets: walk_today walk (NextStep's transaction body), apply_ref (ApplyStep's
# FOR SHARE read), ticket runpage (one record's runs, one run),
# count_exact count_capped count_failed, count_exact_all count_failed_all,
# page_rare page_hot, purge.
set -eu
set_=$1; k=$2; pred=${3:-true}
md5() { printf %s "$1" | md5sum | cut -c1-32; }
t="'$(md5 "t$k")'::uuid"
def="'$(md5 "$k/wd/1")'::uuid"
ed="'$(md5 "$k/ed")'::uuid"
step() { echo "'$(md5 "$k/s/1/$1")'::uuid"; }
board="w.tenant_id = $t AND w.definition_id = $def"
rec="JOIN records r ON r.tenant_id = w.tenant_id AND r.id = w.record_id AND r.entity_definition_id = $ed"

lock() { cat <<EOF
SELECT version AS ver FROM records WHERE tenant_id = $t AND id = :rec::uuid FOR SHARE \\gset
EOF
}
page() { cat <<EOF
SELECT w.outbox_id, w.created_at, w.wait_until, r.id, r.number, r.state, r.data ->> 'title' AS title
  FROM workflow_ref w $rec
 WHERE $board AND w.closed_at IS NULL AND w.step_id = $(step "$1") AND $pred
 ORDER BY w.outbox_id LIMIT 50;
EOF
}

case $set_ in
walk_today) # recordVersionSQL and setWaitSQL (internal/workerguard/cause.go)
    lock
    cat <<EOF
WITH u AS (UPDATE workflow_ref SET record_changed_signal_id = CASE WHEN :sig::int = 0 THEN '$(md5 signal)'::uuid END
 WHERE tenant_id = $t AND outbox_id = :run::uuid AND kind = 'nava.interpreter' AND closed_at IS NULL RETURNING 1)
SELECT count(*) AS n FROM u \\gset
EOF
    ;;
walk) # RFC-050 D6 with the fence of ruling 2: position first, then the log
    lock
    cat <<EOF
WITH u AS (UPDATE workflow_ref SET record_changed_signal_id = CASE WHEN :sig::int = 0 THEN '$(md5 signal)'::uuid END,
       definition_id = COALESCE(definition_id, :def::uuid), step_id = :to::uuid, wait_until = now() + interval '2 days',
       walk_step_id = :from::uuid, walk_scheduled_at = :sched::timestamptz, walk_attempt = :att::int
 WHERE tenant_id = $t AND outbox_id = :run::uuid AND kind = 'nava.interpreter' AND closed_at IS NULL
   AND (step_id IS NULL OR step_id = :from::uuid
        OR (walk_step_id = :from::uuid AND (walk_scheduled_at, walk_attempt) <= (:sched::timestamptz, :att::int))) RETURNING 1)
SELECT count(*) AS n FROM u \\gset
INSERT INTO workflow_walk_log (tenant_id, run_id, walk_step_id, from_step_id, from_exit, steps)
SELECT $t, :run::uuid, :from::uuid, '$(md5 "$k/s/1/50")'::uuid, '$(md5 next)'::uuid, ARRAY[:from::uuid, :to::uuid] WHERE :n::int > 0
ON CONFLICT (tenant_id, run_id, walk_step_id) DO UPDATE SET steps = EXCLUDED.steps;
EOF
    ;;
apply_ref) # RFC-050 D11: a step writes only if its run's row exists and is open
    echo "SELECT 1 FROM workflow_ref WHERE tenant_id = $t AND outbox_id = :run::uuid AND closed_at IS NULL FOR SHARE;" ;;
ticket)
    cat <<EOF
SELECT count(*) AS seen FROM records r WHERE r.tenant_id = $t AND r.id = :rec::uuid AND $pred;
SELECT w.outbox_id, w.created_at, w.closed_at, w.outcome, w.step_id, w.definition_version_id, d.key
  FROM workflow_ref w LEFT JOIN workflow_definitions d ON d.tenant_id = w.tenant_id AND d.id = w.definition_id
 WHERE w.tenant_id = $t AND w.record_id = :rec::uuid AND w.kind = 'nava.interpreter' ORDER BY w.created_at DESC LIMIT 50;
EOF
    ;;
runpage)
    cat <<EOF
SELECT w.*, r.number, r.data ->> 'title' AS title, v.version, v.body
  FROM workflow_ref w $rec
  JOIN workflow_definition_versions v ON v.tenant_id = w.tenant_id AND v.id = w.definition_version_id
 WHERE w.tenant_id = $t AND w.outbox_id = :run::uuid AND $pred;
SELECT walk_step_id, at, from_step_id, from_exit, steps FROM workflow_walk_log
 WHERE tenant_id = $t AND run_id = :run::uuid ORDER BY at;
EOF
    ;;
count_exact) # index without step_id
    cat <<EOF
SELECT w.step_id, count(*) AS runs FROM workflow_ref w $rec
 WHERE $board AND w.closed_at IS NULL AND $pred GROUP BY w.step_id;
EOF
    ;;
count_capped) # index with step_id: at most 1,000 runs READ for each step
    steps=$(for s in $(seq 1 60); do md5 "$k/s/1/$s"; done | tr '\n' ',' | sed 's/,$//')
    cat <<EOF
SELECT s.step_id, x.runs_read, x.visible
  FROM unnest('{$steps}'::uuid[]) s(step_id), LATERAL (
       SELECT count(*) AS runs_read, count(r.id) AS visible
         FROM (SELECT w.tenant_id, w.record_id FROM workflow_ref w
                WHERE $board AND w.step_id = s.step_id AND w.closed_at IS NULL ORDER BY w.outbox_id LIMIT 1000) w
         LEFT $rec AND $pred) x
 WHERE x.runs_read > 0;
EOF
    ;;
count_failed) # the failed runs' own index
    echo "SELECT count(*) AS failed FROM workflow_ref w $rec WHERE $board AND w.outcome = 'failed' AND $pred;" ;;
# Candidates, reported only: for a reader whose rule admits every record
# (authz.ListRead.AllRows) the join narrows nothing; the foreign key already
# says the record exists.
count_exact_all) echo "SELECT w.step_id, count(*) AS runs FROM workflow_ref w WHERE $board AND w.closed_at IS NULL GROUP BY w.step_id;" ;;
count_failed_all) echo "SELECT count(*) AS failed FROM workflow_ref w WHERE $board AND w.outcome = 'failed';" ;;
page_rare) page 2 ;;
page_hot) page 1 ;;
purge) # internal/purge, workflow_ref's batch; the log goes by cascade
    cat <<'EOF'
DELETE FROM workflow_ref WHERE (tenant_id, outbox_id) IN (
 SELECT tenant_id, outbox_id FROM workflow_ref WHERE closed_at < now() - make_interval(secs => 2592000) LIMIT 1000);
EOF
    ;;
*) echo "unknown set $set_" >&2; exit 1 ;;
esac
