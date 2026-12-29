-- $1 = the tenant
-- $2 = the ticket type
-- $3 = me, its member
-- $4 = the rare group
-- $5 = K, the company with 200000 tickets
-- $6 = the rare group
SELECT count(*) FROM (SELECT 1 FROM ((SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($4::uuid[])))) LIMIT 1001) UNION ALL (SELECT 1 FROM records r WHERE r.tenant_id = $1 AND r.entity_definition_id = $2 AND true AND (((r.shared_customer_id IS NOT NULL AND r.shared_customer_id = $5::uuid) AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($6::uuid[]))) AND NOT ((r.requester_id IS NOT NULL AND r.requester_id = $3::uuid) AND (r.assignment_group_id IS NOT NULL AND r.assignment_group_id = ANY($4::uuid[])))) LIMIT 1001)) u LIMIT 1001) c;
