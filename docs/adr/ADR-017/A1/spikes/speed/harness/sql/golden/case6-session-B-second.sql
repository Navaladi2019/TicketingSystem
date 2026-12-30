SELECT array_agg(r.entity_definition_id::text || '|' || r.can_reply || '|' || array_to_string(r.move_states, E'\x1f'))
FROM external_customer_group_member m
JOIN external_customer_group_right r ON r.tenant_id = m.tenant_id AND r.group_id = m.group_id
WHERE m.tenant_id = $1 AND m.principal_id = $2 AND m.customer_id = $3
  AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id = $1 AND u.customer_id = $3);
