SELECT array_agg(DISTINCT g.st)
FROM external_session s
JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
JOIN external_access_settings x ON x.tenant_id = s.tenant_id
LEFT JOIN external_customer_domain d ON d.tenant_id = i.tenant_id AND d.domain = i.email_domain
LEFT JOIN external_connection n ON n.tenant_id = i.tenant_id AND n.id = i.connection_id
JOIN external_customer_group_member m ON m.tenant_id = i.tenant_id AND m.principal_id = i.principal_id AND m.customer_id = i.customer_id
CROSS JOIN LATERAL (SELECT unnest(r.move_states) AS st FROM external_customer_group_right r
	WHERE r.tenant_id = m.tenant_id AND r.group_id = m.group_id AND r.entity_definition_id = $3 OFFSET 0) g
WHERE s.tenant_id = $1 AND s.token_hash = $2 AND (x.doc->>'company_sharing')::boolean
	  AND c.enabled AND c.share_tickets
	  AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id = i.tenant_id AND u.customer_id = i.customer_id)
	  AND ((i.method = 'oidc' AND n.customer_id = i.customer_id)
	    OR (i.method = 'email' AND s.created_at > now() - interval '24 hours' AND d.customer_id = i.customer_id));
