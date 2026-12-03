package isolation

// commentLinkPaths are S12's tables (P3-50, TICK-902): comments and
// record_links are per tenant, insert-only, nava_app only, and their
// composite foreign keys hold the tenant. Tenant B has a comment and a link
// on its own record whose id is RecordA1 (testdata/seed.sql), so a lookup by
// record id alone would reach it. Every path runs as tenant A and aims at
// tenant B.
func commentLinkPaths() []Path {
	sql := func(name, role string, expect Expect, query string, args ...any) Path {
		return Path{Name: name, Case: "CI-2", Role: role, SQL: &SQLCall{Query: query, Args: args, Expect: expect}}
	}
	return []Path{
		sql("comments: list the comments of a record id both tenants have", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM comments WHERE record_id = $1 ORDER BY created_at, id", RecordA1),
		sql("comments: list tenant B's work notes", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM comments WHERE record_id = $1 AND visibility = 'internal'", RecordB1),
		sql("comments: read tenant B's comment by id", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM comments WHERE id = $1", CommentB1),
		sql("comments: write a comment for tenant B", "nava_app", Denied,
			"INSERT INTO comments (tenant_id, id, record_id, visibility, body, author_id) VALUES ($1, $2, $3, 'public', 'x', $4)",
			TenantB, NewID, RecordB1, PrincipalB1),
		// The composite foreign keys hold the tenant, though the policy passes
		// the row.
		sql("comments: comment in tenant A on tenant B's record", "nava_app", Denied,
			"INSERT INTO comments (tenant_id, id, record_id, visibility, body, author_id) VALUES ($1, $2, $3, 'public', 'x', $4)",
			TenantA, NewID, RecordB1, PrincipalA1),
		sql("comments: comment in tenant A as tenant B's principal", "nava_app", Denied,
			"INSERT INTO comments (tenant_id, id, record_id, visibility, body, author_id) VALUES ($1, $2, $3, 'public', 'x', $4)",
			TenantA, NewID, RecordA1, PrincipalB1),
		sql("comments: rewrite tenant B's comments", "nava_app", Denied,
			"UPDATE comments SET body = 'x' WHERE tenant_id = $1", TenantB),
		sql("comments: delete tenant B's comments", "nava_app", Denied,
			"DELETE FROM comments WHERE tenant_id = $1", TenantB),
		sql("comments: the worker reads tenant B's comments", "nava_worker", Denied,
			"SELECT tenant_id FROM comments WHERE record_id = $1", RecordB1),

		sql("record_links: list the links of a record id both tenants have", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM record_links WHERE source_record_id = $1 OR target_record_id = $1", RecordA1),
		sql("record_links: list tenant B's links by target", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM record_links WHERE target_record_id = $1", RecordB2),
		sql("record_links: write a link for tenant B", "nava_app", Denied,
			"INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by) VALUES ($1, $2, $3, $4, 'relates_to', $5)",
			TenantB, NewID, RecordB1, RecordB2, PrincipalB1),
		sql("record_links: link tenant A's record to tenant B's", "nava_app", Denied,
			"INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by) VALUES ($1, $2, $3, $4, 'relates_to', $5)",
			TenantA, NewID, RecordA1, RecordB1, PrincipalA1),
		sql("record_links: link tenant B's record to tenant A's", "nava_app", Denied,
			"INSERT INTO record_links (tenant_id, id, source_record_id, target_record_id, link_type, created_by) VALUES ($1, $2, $3, $4, 'relates_to', $5)",
			TenantA, NewID, RecordB2, RecordA2, PrincipalA1),
		sql("record_links: rewrite tenant B's links", "nava_app", Denied,
			"UPDATE record_links SET target_record_id = source_record_id WHERE tenant_id = $1", TenantB),
		sql("record_links: delete tenant B's links", "nava_app", Denied,
			"DELETE FROM record_links WHERE tenant_id = $1", TenantB),
		sql("record_links: the worker reads tenant B's links", "nava_worker", Denied,
			"SELECT tenant_id FROM record_links WHERE source_record_id = $1", RecordB1),
	}
}
