-- TICK-1292: an MCV statistic on records (tenant_id, entity_definition_id,
-- assignment_group_id) so the planner estimates the row ACL's group leaf.
--
-- The ACL renders a group grant as "(assignment_group_id IS NOT NULL AND
-- assignment_group_id = $n)" (two-valued leaves, ADR-010 D5; the SQL text is
-- fixed by CI-6). Per-column statistics multiply the two conjuncts, so the
-- non-NULL fraction is counted twice: on the S21 seed (95% of rows with no
-- group) Alice's 20,137-row group is estimated at 1,000, and her AND-filter
-- page walks the whole group on records_list_group (12k buffers, about 20 ms)
-- before it semi-joins 556 due_at side rows. An MCV list evaluates every
-- clause on its columns against each item together, so the estimate is the
-- group's true share and the page reads the side rows first. Evidence:
-- docs/data/tick-1292-acl-group-estimate.md.
--
-- Online: CREATE STATISTICS takes SHARE UPDATE EXCLUSIVE on records, which
-- blocks neither reads nor writes. A statistic adds nothing to the write path;
-- it is built by ANALYZE. The column-list ANALYZE builds it now (one 30,000-row
-- sample) instead of waiting for autoanalyze, which a quiet table may not
-- reach for a long time.

-- +goose Up
CREATE STATISTICS IF NOT EXISTS records_acl_group_mcv (mcv)
    ON tenant_id, entity_definition_id, assignment_group_id FROM records;
ANALYZE records (tenant_id, entity_definition_id, assignment_group_id);

-- +goose Down
DROP STATISTICS IF EXISTS records_acl_group_mcv;
