#!/bin/bash
# Runs inside the container, next to schema.sql. Correctness only; no timings are reported.
cd "$(dirname "$0")"; export PGUSER=postgres PGDATABASE=postgres; q() { psql -U postgres -qAt -v ON_ERROR_STOP=0 "$@" 2>&1; }
load() { q -c 'DROP SCHEMA public CASCADE; CREATE SCHEMA public' >/dev/null; q -f schema.sql >/dev/null; }
echo "CALL draft_and_publish('a', :first);" > both.sql
echo "SELECT publish_actions();" > actions.sql
echo "SELECT switch_workflow('a');" > switch.sql
echo "SELECT write_workflow('a');" > plain.sql
for first in true false; do
  load
  pgbench -n --verbose-errors -c 4 -j 2 -t 300 -D first=$first -f both.sql@2 -f actions.sql@1 -f switch.sql@1 -f plain.sql@1 > out.txt 2> err.txt
  echo "rule first = $first: $(grep -c 'deadlock detected' err.txt) deadlocks, $(grep 'actually processed' out.txt), $(grep 'failed transactions' out.txt)"
  q -c "SELECT 'audit numbers without a gap: ' || (count(*) = max(seq)) FROM audit_log"
done
load
echo "-- two drafts change the same rule at the same moment, 20 rounds"
for i in $(seq 20); do
  q -c "INSERT INTO workflow_drafts SELECT k, 1, 0, 'approved', doc #> '{approvals,approved}', to_jsonb(k || $i) FROM unnest(ARRAY['a','b']) k, (SELECT doc FROM entity_action_versions ORDER BY version DESC LIMIT 1) d ON CONFLICT (key) DO UPDATE SET base = EXCLUDED.base, rule = EXCLUDED.rule"
  q -c "SELECT publish_both('a', false)" >> two.txt & q -c "SELECT publish_both('b', false)" >> two.txt & wait
done
sort two.txt | uniq -c
load
echo "-- a problem after both writes"
q -c "INSERT INTO workflow_drafts VALUES ('a', 1, 0, 'approved', '{\"need\":1}', '{\"need\":2}')"
q -c "SELECT publish_both('a', false, true)" | head -1
q -c "SELECT 'workflow version ' || current_version || ', actions version ' || (SELECT max(version) FROM entity_action_versions) || ', drafts ' || (SELECT count(*) FROM workflow_drafts) || ', audit entries ' || (SELECT count(*) FROM audit_log) FROM workflow_definitions WHERE key = 'a'"
echo "-- someone published another part of the actions document since the draft was saved"
q -c "SELECT publish_actions()" >/dev/null
q -c "SELECT publish_both('a', false)"
q -c "SELECT doc FROM entity_action_versions ORDER BY version DESC LIMIT 1"
echo "-- someone changed this rule since the draft was saved"
q -c "INSERT INTO workflow_drafts VALUES ('b', 1, 0, 'approved', '{\"need\":1}', '{\"need\":3}')"
q -c "SELECT publish_both('b', false)"
