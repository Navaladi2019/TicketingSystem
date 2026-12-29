SELECT s.tenant_id, i.id, i.principal_id, i.method, coalesce(i.email_domain, ''), i.state,
	t.state, a.host IS NOT NULL, (i.customer_id IS NOT NULL AND c.enabled IS NOT TRUE) OR dc.enabled IS FALSE
		OR (i.method = 'oidc' AND nc.enabled IS FALSE),
	i.method = 'oidc' AND n.enabled IS NOT TRUE, i.method = 'email' AND o.id IS NOT NULL,
	p.kind, p.enabled,
	s.expires_at <= now(), s.idle_at <= now() - interval '12 hours', s.idle_at <= now() - interval '5 minutes',
	x.doc, i.customer_id, k.a
FROM external_session s
JOIN tenants t ON t.id = s.tenant_id
JOIN external_identity i ON i.tenant_id = s.tenant_id AND i.id = s.identity_id
JOIN principals p ON p.tenant_id = i.tenant_id AND p.id = i.principal_id
LEFT JOIN portal_address a ON a.tenant_id = s.tenant_id AND a.host = $3 AND a.retired_at IS NULL
LEFT JOIN external_customer c ON c.tenant_id = i.tenant_id AND c.id = i.customer_id
LEFT JOIN external_customer_domain d ON d.tenant_id = i.tenant_id AND d.domain = i.email_domain
LEFT JOIN external_customer dc ON dc.tenant_id = d.tenant_id AND dc.id = d.customer_id
LEFT JOIN external_connection n ON n.tenant_id = i.tenant_id AND n.id = i.connection_id
LEFT JOIN external_customer nc ON nc.tenant_id = n.tenant_id AND nc.id = n.customer_id
LEFT JOIN external_connection o ON o.tenant_id = d.tenant_id AND o.customer_id = d.customer_id AND o.enabled AND o.sso_only
LEFT JOIN external_access_settings x ON x.tenant_id = s.tenant_id
LEFT JOIN LATERAL (
	SELECT array_agg(t.def::text || '|' || t.can_reply || '|' || t.states) AS a
	FROM (
		SELECT g.def, bool_or(g.can_reply) AS can_reply, coalesce(string_agg(DISTINCT v.st, E'\x1f'), '') AS states
		FROM external_customer_group_member m
		CROSS JOIN LATERAL (SELECT r.entity_definition_id AS def, r.can_reply, r.move_states FROM external_customer_group_right r WHERE r.tenant_id = m.tenant_id AND r.group_id = m.group_id OFFSET 0) g
		LEFT JOIN LATERAL (SELECT e COLLATE "C" AS st FROM unnest(g.move_states) e) v ON true
		WHERE m.tenant_id = i.tenant_id AND m.principal_id = i.principal_id AND m.customer_id = i.customer_id
	  AND c.enabled AND c.share_tickets
	  AND NOT EXISTS (SELECT 1 FROM external_unshare u WHERE u.tenant_id = i.tenant_id AND u.customer_id = i.customer_id)
	  AND ((i.method = 'oidc' AND n.customer_id = i.customer_id)
	    OR (i.method = 'email' AND s.created_at > now() - interval '24 hours' AND d.customer_id = i.customer_id))
		GROUP BY g.def
	) t
) k ON true
WHERE s.tenant_id = $1 AND s.token_hash = $2;
