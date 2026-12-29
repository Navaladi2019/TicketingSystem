SELECT array_agg(DISTINCT st)
FROM external_customer_group_member m
JOIN external_customer_group_right r ON r.tenant_id = m.tenant_id AND r.group_id = m.group_id
CROSS JOIN LATERAL unnest(r.move_states) st
WHERE m.tenant_id = $1 AND m.principal_id = $2 AND m.customer_id = $3 AND r.entity_definition_id = $4;
