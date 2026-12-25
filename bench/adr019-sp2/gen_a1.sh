#!/bin/sh
# SP-2 second run (TICK-1583): prints one pgbench script of ApplyStep in
# ADR-019-A1's lock order (A1-5), the reference SQL that P19-19 builds from:
#   1 idempotency lookup  2 record lock  3 condition (A1-6, A1-8)
#   4 cursor lock         5 choice (A1-1, A1-3, A1-4)
#   6 record update, with the count trigger  7 audit  8 key claim  9 outbox
#   sh gen_a1.sh <strategy> <condition>
#   sh gen_a1.sh sql <condition>     only the condition's SELECT
# strategy:  fixed | round_robin | round_robin_own (a rule per client) | least_open
#            least_open_last: the record update is the step's last statement, so
#            the count rows are locked only for it and the commit
# condition: none | <who><kind>_<1|2>_<src|tgt>
#   who  wf: a workflow. At most 1,000 links at each level, all of them.
#        rd: a person or an AI. Links they can't read are left out before that
#            cap, and at most :lim links are read in all, hidden ones included.
#   kind exists | count: a linked record is open. none: as count, with nothing
#        matching, on a field that no index answers.
#   The answer is -1 for "too many" and -2 past :lim.
# Variables: as gen.sh, and lim, reader, groups (the reader's filter).
set -eu
strategy=$1; cond=$2

condition() {
    kind=${cond%%_*}; rest=${cond#*_}; depth=${rest%%_*}; end=${rest#*_}
    who=$(echo "$kind" | cut -c1-2); kind=$(echo "$kind" | cut -c3-)
    if [ "$end" = src ]; then near=source_record_id; far=target_record_id; else near=target_record_id; far=source_record_id; fi
    match="r.state = 'open'"; [ "$kind" = none ] && match="r.data ->> 'title' = 'no match'"
    filter="((r.requester_id IS NOT NULL AND r.requester_id = ANY(ARRAY[:reader]::uuid[]))
        OR (r.assignee_id IS NOT NULL AND r.assignee_id = ANY(ARRAY[:reader]::uuid[]))
        OR (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY(:groups::uuid[])))"
    if [ "$who" = wf ]; then
        echo "WITH l1 AS MATERIALIZED (SELECT $far AS id FROM record_links
  WHERE tenant_id = :t::uuid AND $near = :rid::uuid AND link_type = 'A' LIMIT 1001),"
        last=l1; over="(SELECT count(*) FROM l1) > 1000"
        if [ "$depth" = 2 ]; then
            # The second level is read only when the first is under the cap.
            echo "l2 AS MATERIALIZED (SELECT l.$far AS id FROM l1 JOIN record_links l
     ON l.tenant_id = :t::uuid AND l.$near = l1.id AND l.link_type = 'B'
  WHERE (SELECT count(*) FROM l1) <= 1000 LIMIT 1001),"
            last=l2; over="$over OR (SELECT count(*) FROM l2) > 1000"
        fi
        if [ "$kind" = exists ]; then
            echo "m AS (SELECT (EXISTS (SELECT 1 FROM $last JOIN records r ON r.tenant_id = :t::uuid AND r.id = $last.id AND $match))::int AS n)"
        else
            echo "m AS (SELECT count(DISTINCT r.id) AS n FROM $last JOIN records r ON r.tenant_id = :t::uuid AND r.id = $last.id AND $match)"
        fi
        echo "SELECT CASE WHEN $over THEN -1 ELSE (SELECT n FROM m) END AS cond"
        return
    fi
    # A person or an AI. l1, l2: links read. v1, v2: the ones they can see.
    # Links are counted before any record is read, so a refusal past :lim
    # costs index pages only. LATERAL ... OFFSET 0 keeps each record a primary
    # key lookup: with a limit of 20,000 the planner may prefer to scan records.
    echo "WITH l1 AS MATERIALIZED (SELECT $far AS id FROM record_links
  WHERE tenant_id = :t::uuid AND $near = :rid::uuid AND link_type = 'A' LIMIT :lim::int + 1),
v1 AS MATERIALIZED (SELECT r.id, r.hit FROM l1 CROSS JOIN LATERAL (
      SELECT r.id, ($match) AS hit FROM records r WHERE r.tenant_id = :t::uuid AND r.id = l1.id AND $filter OFFSET 0) r
  WHERE (SELECT count(*) FROM l1) <= :lim::int LIMIT 1001),"
    last=v1
    tail="WHEN (SELECT count(*) FROM l1) > :lim::int THEN -2 WHEN (SELECT count(*) FROM v1) > 1000 THEN -1"
    if [ "$depth" = 2 ]; then
        echo "l2 AS MATERIALIZED (SELECT l.$far AS id FROM v1 JOIN record_links l
     ON l.tenant_id = :t::uuid AND l.$near = v1.id AND l.link_type = 'B'
  WHERE (SELECT count(*) FROM v1) <= 1000 LIMIT :lim::int + 1 - (SELECT count(*) FROM l1)),
v2 AS MATERIALIZED (SELECT r.id, r.hit FROM l2 CROSS JOIN LATERAL (
      SELECT r.id, ($match) AS hit FROM records r WHERE r.tenant_id = :t::uuid AND r.id = l2.id AND $filter OFFSET 0) r
  WHERE (SELECT count(*) FROM l1) + (SELECT count(*) FROM l2) <= :lim::int LIMIT 1001),"
        last=v2
        tail="$tail
            WHEN (SELECT count(*) FROM l1) + (SELECT count(*) FROM l2) > :lim::int THEN -2 WHEN (SELECT count(*) FROM v2) > 1000 THEN -1"
    fi
    if [ "$kind" = exists ]; then agg="(bool_or(hit) IS TRUE)::int"; else agg="count(DISTINCT id) FILTER (WHERE hit)"; fi
    echo "m AS (SELECT $agg AS n FROM $last)
SELECT CASE $tail
            ELSE (SELECT n FROM m) END AS cond"
}

if [ "$strategy" = sql ]; then condition; exit; fi

rule=:rule; name=$strategy; last_update=0
case $strategy in
round_robin_own) strategy=round_robin; rule="'rr_own' || :client_id::text" ;;
least_open_last) strategy=least_open; last_update=1 ;;
esac

cat <<'EOF'
\set wf :wfbase + random(1, 1000000000000) * :wfrand
\set i random(1, :n)
\if :pick > 0
\set i :pick + :client_id * :step
\endif
BEGIN;
SELECT set_config('app.tenant_id', :t, true);
-- 1. Idempotency: a step already applied under wf:<workflow>:<step> stops here.
SELECT count(*) AS done FROM record_write_keys
 WHERE tenant_id = :t::uuid AND idempotency_key = 'wf:' || :wf::text || ':' || 'rules' AND actor_principal_id IS NULL \gset
\if :done = 0
-- 2. The record lock.
WITH l AS (SELECT id, version, number, entity_definition_id FROM records
            WHERE tenant_id = :t::uuid AND id = md5(:k::text || '/r/' || :i::text)::uuid FOR UPDATE)
SELECT count(*) AS found, coalesce(max(version), 0) AS ver, coalesce(max(number), '') AS num,
       coalesce(max(id::text), '') AS rid, coalesce(max(entity_definition_id::text), '') AS edid FROM l \gset
\if :found = 1
\set pos 0
EOF
reader=0
if [ "$cond" = none ]; then
    echo '\set cond 1'
else
    case $cond in rd*) reader=1 ;; esac
    echo "-- 3. Condition: $cond."
    condition | sed '$ s/$/ \\gset/'
fi
# A person or an AI is refused past a cap, and a refusal writes nothing. A
# workflow's rules step takes the rule set's default, which writes.
[ "$reader" = 1 ] && echo '\if :cond >= 0'

eligible="  JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id
       AND p.kind = 'user' AND p.enabled AND p.deleted_at IS NULL
  LEFT JOIN assignment_availability v ON v.tenant_id = gm.tenant_id AND v.principal_id = gm.principal_id"
case $strategy in
fixed) cat <<'EOF'
-- 5. Choice: fixed, unless the person is disabled or removed.
SELECT id AS assignee FROM principals WHERE tenant_id = :t::uuid AND id = :assignee::uuid AND enabled AND deleted_at IS NULL \gset
EOF
    ;;
round_robin) cat <<EOF
-- 4. The matched rule's cursor, after the record.
SELECT next_position AS pos FROM assignment_cursor WHERE tenant_id = :t::uuid AND rule_key = $rule FOR UPDATE \\gset
-- 5. Choice: round_robin among the people who can be assigned.
SELECT m.principal_id AS assignee FROM (
    SELECT gm.principal_id, row_number() OVER (ORDER BY gm.principal_id) - 1 AS rn, count(*) OVER () AS cnt
      FROM group_members gm
$eligible
     WHERE gm.tenant_id = :t::uuid AND gm.group_id = :team::uuid AND coalesce(v.available, true)) m
 WHERE m.rn = :pos % m.cnt \\gset
UPDATE assignment_cursor SET next_position = next_position + 1 WHERE tenant_id = :t::uuid AND rule_key = $rule;
EOF
    ;;
least_open) cat <<EOF
-- 5. Choice: least_open from the kept counts, ties by hash.
SELECT gm.principal_id AS assignee
  FROM group_members gm
$eligible
  LEFT JOIN LATERAL (SELECT sum(c.n) AS s FROM assignee_state_count c
                      WHERE c.tenant_id = :t::uuid AND c.principal_id = gm.principal_id
                        AND c.entity_definition_id = :edid::uuid AND c.state = ANY ('{open}'::text[])) o ON true
 WHERE gm.tenant_id = :t::uuid AND gm.group_id = :team::uuid AND coalesce(v.available, true)
 ORDER BY coalesce(o.s, 0), md5(gm.principal_id::text || :rid::text) LIMIT 1 \\gset
EOF
    ;;
*) echo "unknown strategy $strategy" >&2; exit 2 ;;
esac

update() { cat <<'EOF'
-- 6. Record update, as store.Update does it. The count trigger runs here.
UPDATE records SET assignee_id = :assignee::uuid, assignment_group_id = :team::uuid, data = data,
       updated_at = now(), version = version + 1
 WHERE tenant_id = :t::uuid AND id = :rid::uuid AND version = :ver;
EOF
}
echo '\set newver :ver + 1'
[ "$last_update" = 1 ] || update
cat <<EOF
-- 7. Audit: the record's entry and the action_run entry (D12).
WITH d AS (
    SELECT 'record' AS st, 'update' AS act,
           json_build_object('assignee_id', :assignee::text, 'assignment_group_id', :team::text) AS diff
    UNION ALL
    SELECT 'action_run', 'run',
           json_build_object('rule_set', 'routing', 'ontology_version', 1, 'matched', :cond::int,
                             'strategy', '$name', 'rule', :rule::text, 'position', :pos::bigint)),
a AS (
    INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, entity_definition_id,
                           version_before, version_after, actor_system, source, source_ref,
                           diff, diff_salt, diff_sha256)
    SELECT :t::uuid, gen_random_uuid(), 'record', d.act, d.st, :rid::uuid, :edid::uuid,
           CASE WHEN d.st = 'record' THEN :ver::bigint END, CASE WHEN d.st = 'record' THEN :newver::bigint END,
           'workflow', 'workflow', 'wf:' || :wf::text || ':' || 'rules',
           d.diff, decode(md5(random()::text), 'hex'), sha256(convert_to(d.diff::text, 'UTF8'))
      FROM d
    RETURNING id, subject_type)
SELECT id AS aid FROM a WHERE subject_type = 'record' \\gset
-- 8. Claim the idempotency key, in the same transaction.
INSERT INTO record_write_keys (tenant_id, idempotency_key, definition_id, action, record_id, number,
                               version, schema_version, audit_entry_id, actor_principal_id)
VALUES (:t::uuid, 'wf:' || :wf::text || ':' || 'rules', :edid::uuid, 'update', :rid::uuid, :num, :newver, 1, :aid::uuid, NULL);
-- 9. Outbox: the start the update queues.
INSERT INTO outbox (id, tenant_id, kind, kind_version, dedupe_key, target_key, target_seq, causation_depth, payload)
VALUES (gen_random_uuid(), :t::uuid, 'nava.interpreter', 1, 'wf:' || :wf::text || ':' || 'rules' || ':' || 'start',
        'nava.interpreter:' || gen_random_uuid(), 0, 1,
        jsonb_build_object('definition_version_id', md5(:k::text || '/wdv/end')::uuid::text, 'record_id', :rid::text))
ON CONFLICT (tenant_id, dedupe_key) DO NOTHING;
EOF
[ "$last_update" = 1 ] && update
[ "$reader" = 1 ] && echo '\endif'
cat <<'EOF'
\endif
\endif
COMMIT;
EOF
