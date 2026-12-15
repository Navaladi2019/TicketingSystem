-- SP-2 candidate (step 1.6 fix): least_open counts each team member's open
-- records. Without this index the count walks records_list_assignee from
-- (tenant_id) for every member, because entity_definition_id sits between
-- tenant_id and assignee_id: 37,399 buffers and 59 ms for a team of 200 at
-- 10,000 records in the tenant (20,000 in all). With it: an index-only range
-- per member, 461 buffers and 3.2 ms. Not limited to state = 'open' because
-- which states count as open is tenant configuration (D8), so no per-tenant
-- index. As nava_migrator, no transaction (online, as a migration would be).
SET maintenance_work_mem = '512MB';
CREATE INDEX CONCURRENTLY records_assignee_state ON records (tenant_id, assignee_id, state);
