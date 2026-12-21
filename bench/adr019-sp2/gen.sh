#!/bin/sh
# SP-2 (TICK-1583): prints one pgbench script of ApplyStep, ADR-019 D9's one
# transaction, as the reference SQL that P19-19 builds from:
#   1 idempotency lookup   2 cursor lock   3 record locks in id order
#   4 condition            5 choice        6 record update
#   7 audit insert         8 key claim     9 outbox insert
#   sh gen.sh <strategy> <condition>
# strategy:  fixed | round_robin | round_robin_own (a rule per client) | least_open
#   candidates: round_robin_claim (position taken in its own transaction),
#   least_open_counter (a kept count per person)
# condition: none | <exists|count|countcap|existsnone|walkcap>_<1|2>_<src|tgt>
#   exists/count of records reached over `linked`, 1 or 2 links deep, from
#   the step's record as the source (src) or the target (tgt) of the first
#   link: type A, then type B. The far record must be open. existsnone and
#   walkcap: no far record matches, on a field no index can answer, the worst case; walkcap reads at most
#   1,000 links per level (candidate).
# pgbench variables (-D): t tenant id, k tenant number, n its record count,
# team the rule's team id, rule the cursor key, assignee the fixed choice,
# wfbase and wfrand (key = wf:<wfbase + random * wfrand>:rules; wfrand=0
# repeats one key), pick (0: a random record; else that record number).
set -eu
strategy=$1
cond=$2
rule=:rule
if [ "$strategy" = round_robin_own ]; then strategy=round_robin; rule="'rr_own' || :client_id::text"; fi

cat <<'EOF'
\set wf :wfbase + random(1, 1000000000000) * :wfrand
\set i random(1, :n)
\if :pick > 0
\set i :pick
\endif
EOF
if [ "$strategy" = round_robin_claim ]; then cat <<'EOF'
-- 0. Claim a position: the cursor row is locked for one statement and a commit.
BEGIN;
SELECT set_config('app.tenant_id', :t, true);
WITH old AS (SELECT position FROM assignment_claim WHERE tenant_id = :t::uuid AND idempotency_key = 'wf:' || :wf::text || ':' || 'rules'),
c AS (UPDATE assignment_cursor SET next_position = next_position + 1
       WHERE tenant_id = :t::uuid AND rule_key = :rule AND NOT EXISTS (SELECT 1 FROM old) RETURNING next_position - 1 AS pos),
n AS (INSERT INTO assignment_claim SELECT :t::uuid, 'wf:' || :wf::text || ':' || 'rules', pos FROM c RETURNING position)
SELECT position AS pos FROM old UNION ALL SELECT position FROM n \gset
COMMIT;
EOF
fi
cat <<'EOF'
BEGIN;
SELECT set_config('app.tenant_id', :t, true);
-- 1. Idempotency: a step already applied under wf:<workflow>:<step> stops here.
SELECT count(*) AS done FROM record_write_keys
 WHERE tenant_id = :t::uuid AND idempotency_key = 'wf:' || :wf::text || ':' || 'rules' AND actor_principal_id IS NULL \gset
\if :done = 0
EOF

if [ "$strategy" = round_robin ]; then sed "s/:rule/$rule/" <<'EOF'
-- 2. Cursor lock, before any record lock.
SELECT next_position AS pos FROM assignment_cursor WHERE tenant_id = :t::uuid AND rule_key = :rule FOR UPDATE \gset
EOF
elif [ "$strategy" != round_robin_claim ]; then
    echo '\set pos 0'
fi

cat <<'EOF'
-- 3. Record locks, in id order (a rules step names one record).
WITH l AS (SELECT id, version, number, entity_definition_id FROM records
            WHERE tenant_id = :t::uuid AND id = ANY (ARRAY[md5(:k::text || '/r/' || :i::text)::uuid]) ORDER BY id FOR UPDATE)
SELECT count(*) AS found, coalesce(max(version), 0) AS ver, coalesce(max(number), '') AS num,
       coalesce(max(id::text), '') AS rid, coalesce(max(entity_definition_id::text), '') AS edid FROM l \gset
\if :found = 1
EOF

# 4. Condition.
if [ "$cond" = none ]; then
    echo '\set cond 1'
else
    kind=${cond%%_*}; rest=${cond#*_}; depth=${rest%%_*}; end=${rest#*_}
    if [ "$end" = src ]; then near=source_record_id; far=target_record_id; else near=target_record_id; far=source_record_id; fi
    if [ "$depth" = 1 ]; then
        from="record_links l1 JOIN records r ON r.tenant_id = l1.tenant_id AND r.id = l1.$far"
        where="l1.tenant_id = :t::uuid AND l1.$near = :rid::uuid AND l1.link_type = 'A' AND r.state = 'open'"
    else
        from="record_links l1 JOIN record_links l2 ON l2.tenant_id = l1.tenant_id AND l2.$near = l1.$far AND l2.link_type = 'B'
     JOIN records r ON r.tenant_id = l2.tenant_id AND r.id = l2.$far"
        where="l1.tenant_id = :t::uuid AND l1.$near = :rid::uuid AND l1.link_type = 'A' AND r.state = 'open'"
    fi
    echo "-- 4. Condition: linked $kind, $depth deep, the record as the $end end."
    if [ "$kind" = countcap ]; then
        # Candidate fix: `count` compared with a constant (here >= 10) stops
        # at 11 rows. Exact for 1 deep (one link per pair); 2 deep counts paths.
        echo "SELECT count(*) AS cond FROM (SELECT 1 FROM $from
  WHERE $where LIMIT 11) c \\gset"
    elif [ "$kind" = existsnone ]; then
        echo "SELECT CASE WHEN EXISTS (SELECT 1 FROM $from
  WHERE $(echo "$where" | sed "s/r.state = 'open'/r.data ->> 'title' = 'no match'/")) THEN 1 ELSE 0 END AS cond \\gset"
    elif [ "$kind" = walkcap ]; then
        # Candidate fix: a bound on the links read. The 1,001st link is the
        # signal that the bound was passed; what the step then does is a
        # design decision.
        walk="SELECT $far AS id FROM record_links WHERE tenant_id = :t::uuid AND $near = :rid::uuid AND link_type = 'A' LIMIT 1001"
        [ "$depth" = 1 ] || walk="SELECT l2.$far AS id FROM ($walk) l1 JOIN record_links l2
      ON l2.tenant_id = :t::uuid AND l2.$near = l1.id AND l2.link_type = 'B' LIMIT 1001"
        echo "SELECT count(*) AS cond FROM ($walk) w
  JOIN records r ON r.tenant_id = :t::uuid AND r.id = w.id AND r.data ->> 'title' = 'no match' \\gset"
    elif [ "$kind" = exists ]; then
        echo "SELECT CASE WHEN EXISTS (SELECT 1 FROM $from
  WHERE $where) THEN 1 ELSE 0 END AS cond \\gset"
    else
        echo "SELECT count(DISTINCT r.id) AS cond FROM $from
  WHERE $where \\gset"
    fi
fi

# 5. Choice.
case $strategy in
fixed)
    echo '-- 5. Choice: fixed.'
    cat <<'EOF'
SELECT :assignee::text AS assignee \gset
EOF
    ;;
round_robin) sed "s/:rule/$rule/" <<'EOF'
-- 5. Choice: round_robin, position pos among the team's live members by id.
SELECT m.principal_id AS assignee FROM (
    SELECT gm.principal_id, row_number() OVER (ORDER BY gm.principal_id) - 1 AS rn, count(*) OVER () AS cnt
      FROM group_members gm
      JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id AND p.deleted_at IS NULL
     WHERE gm.tenant_id = :t::uuid AND gm.group_id = :team::uuid) m
 WHERE m.rn = :pos % m.cnt \gset
UPDATE assignment_cursor SET next_position = next_position + 1 WHERE tenant_id = :t::uuid AND rule_key = :rule;
EOF
    ;;
round_robin_claim) cat <<'EOF'
-- 5. Choice: round_robin, the claimed position.
SELECT m.principal_id AS assignee FROM (
    SELECT gm.principal_id, row_number() OVER (ORDER BY gm.principal_id) - 1 AS rn, count(*) OVER () AS cnt
      FROM group_members gm
      JOIN principals p ON p.tenant_id = gm.tenant_id AND p.id = gm.principal_id AND p.deleted_at IS NULL
     WHERE gm.tenant_id = :t::uuid AND gm.group_id = :team::uuid) m
 WHERE m.rn = :pos % m.cnt \gset
EOF
    ;;
least_open_counter) cat <<'EOF'
-- 5. Choice: least_open from the kept counts, ties by id.
SELECT m.principal_id AS assignee
  FROM group_members m
  JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id AND p.deleted_at IS NULL
  LEFT JOIN assignee_open_count o ON o.tenant_id = m.tenant_id AND o.principal_id = m.principal_id
 WHERE m.tenant_id = :t::uuid AND m.group_id = :team::uuid
 ORDER BY coalesce(o.open_count, 0), m.principal_id LIMIT 1 \gset
EOF
    ;;
least_open) cat <<'EOF'
-- 5. Choice: least_open, the live member with the fewest open records, ties by id.
SELECT m.principal_id AS assignee
  FROM group_members m
  JOIN principals p ON p.tenant_id = m.tenant_id AND p.id = m.principal_id AND p.deleted_at IS NULL
  CROSS JOIN LATERAL (SELECT count(*) AS c FROM records r
                       WHERE r.tenant_id = :t::uuid AND r.assignee_id = m.principal_id AND r.state = 'open') o
 WHERE m.tenant_id = :t::uuid AND m.group_id = :team::uuid
 ORDER BY o.c, m.principal_id LIMIT 1 \gset
EOF
    ;;
*) echo "unknown strategy $strategy" >&2; exit 2 ;;
esac

cat <<EOF
-- 6. Record update: the pipeline's UPDATE (store.Update) sets data too.
UPDATE records SET assignee_id = :assignee::uuid, assignment_group_id = :team::uuid, data = data,
       updated_at = now(), version = version + 1
 WHERE tenant_id = :t::uuid AND id = :rid::uuid AND version = :ver RETURNING version AS newver \\gset
-- 7. Audit: the record's entry and the action_run entry (D12).
WITH d AS (
    SELECT 'record' AS st, 'update' AS act,
           json_build_object('assignee_id', :assignee::text, 'assignment_group_id', :team::text) AS diff
    UNION ALL
    SELECT 'action_run', 'run',
           json_build_object('rule_set', 'routing', 'ontology_version', 1, 'matched', :cond::int,
                             'strategy', '$strategy', 'rule', :rule::text, 'position', :pos::bigint)),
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
if [ "$strategy" = least_open_counter ]; then cat <<'EOF'
-- 10. The new assignee's count, last, so its row is locked only for the commit.
-- (The spike counts every step as a newly opened record: the busiest case.)
UPDATE assignee_open_count SET open_count = open_count + 1 WHERE tenant_id = :t::uuid AND principal_id = :assignee::uuid;
EOF
fi
cat <<'EOF'
\endif
\endif
COMMIT;
EOF
