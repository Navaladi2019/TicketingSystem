-- SP-2 second run (ADR-019-A1): repair or fill ONE tenant's counts, one
-- transaction at READ COMMITTED, as nava_migrator. psql -v k=<tenant number>.
-- FORCE is lifted on records before counting: the exclusive lock holds back
-- every save, so none can commit between the count and the overwrite.
-- Every user of assignee_state_count locks records first, so the two locks
-- here are taken in the same order.
\set ON_ERROR_STOP on
SELECT md5('t' || :k)::uuid AS t \gset
BEGIN ISOLATION LEVEL READ COMMITTED;
SET LOCAL lock_timeout = '5s';
ALTER TABLE records NO FORCE ROW LEVEL SECURITY;
SELECT clock_timestamp() AS locked \gset
ALTER TABLE assignee_state_count NO FORCE ROW LEVEL SECURITY;
WITH fresh AS MATERIALIZED (
    SELECT tenant_id, assignee_id, entity_definition_id, state, count(*) AS n FROM records
     WHERE tenant_id = :'t' AND assignee_id IS NOT NULL GROUP BY 1, 2, 3, 4),
gone AS (
    UPDATE assignee_state_count c SET n = 0
     WHERE c.tenant_id = :'t' AND c.n <> 0
       AND NOT EXISTS (SELECT 1 FROM fresh f WHERE f.assignee_id = c.principal_id
                        AND f.entity_definition_id = c.entity_definition_id AND f.state = c.state))
INSERT INTO assignee_state_count AS c (tenant_id, principal_id, entity_definition_id, state, n)
SELECT * FROM fresh ORDER BY 1, 2, 3, 4
ON CONFLICT (tenant_id, principal_id, entity_definition_id, state) DO UPDATE SET n = excluded.n WHERE c.n <> excluded.n;
ALTER TABLE assignee_state_count FORCE ROW LEVEL SECURITY;
ALTER TABLE records FORCE ROW LEVEL SECURITY;
COMMIT;
SELECT 'RESULT recount tenant=' || :k || ' blocked_ms=' || round(extract(epoch FROM clock_timestamp() - :'locked'::timestamptz) * 1000) AS recount;
