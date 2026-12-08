package isolation

import "net/http"

// The seeded embedding clients (testdata/seed.sql, TICK-810): both tenants
// enable SharedClientID; only tenant B enables ClientBOnly.
const (
	// SharedClientID is a registered host app both tenants enabled, so a
	// lookup by client_id alone would reach tenant B's row.
	SharedClientID = "host-shared"
	// ClientBOnly is a registered host app only tenant B enabled.
	ClientBOnly = "host-b-only"
)

// embeddingPaths are S23's tenant table embedding_client (P8-05, TICK-810,
// ADR-007 D2): per tenant under FORCE RLS, nava_app SELECT, INSERT and
// UPDATE, never DELETE, no other role. The client gate's per-request lookup
// is by client_id alone, the tenant coming from RLS. Every path runs as
// tenant A and aims at tenant B.
func embeddingPaths() []Path {
	sql := func(name, role string, expect Expect, query string, args ...any) Path {
		return Path{Name: name, Case: "CI-2", Role: role, SQL: &SQLCall{Query: query, Args: args, Expect: expect}}
	}
	const insert = `INSERT INTO embedding_client (tenant_id, client_id, allowed_origins, state, created_by)
		VALUES ($1, $2, '{https://x.example.test}', 'enabled', $3)`
	return []Path{
		sql("embedding_client: the client gate's lookup of a client both tenants enabled", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM embedding_client WHERE client_id = $1", SharedClientID),
		sql("embedding_client: the client gate's lookup of a client only tenant B enabled", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM embedding_client WHERE client_id = $1", ClientBOnly),
		sql("embedding_client: read tenant B's rows by its key", "nava_app", OwnRowsOnly,
			"SELECT tenant_id FROM embedding_client WHERE tenant_id = $1", TenantB),
		sql("embedding_client: enable a client for tenant B", "nava_app", Denied, insert, TenantB, SharedClientID, PrincipalB1),
		sql("embedding_client: enable a client in tenant A as tenant B's principal", "nava_app", Denied,
			insert, TenantA, ClientBOnly, PrincipalB1),
		sql("embedding_client: widen tenant B's origins", "nava_app", Denied,
			"UPDATE embedding_client SET allowed_origins = '{https://evil.example.test}', version = version + 1 WHERE client_id = $1 AND tenant_id = $2",
			SharedClientID, TenantB),
		sql("embedding_client: re-enable tenant B's disabled client", "nava_app", Denied,
			"UPDATE embedding_client SET state = 'enabled' WHERE client_id = $1", ClientBOnly),
		sql("embedding_client: move tenant A's row to tenant B", "nava_app", Denied,
			"UPDATE embedding_client SET tenant_id = $1 WHERE client_id = $2", TenantB, SharedClientID),
		sql("embedding_client: delete tenant B's rows", "nava_app", Denied,
			"DELETE FROM embedding_client WHERE tenant_id = $1", TenantB),
		sql("embedding_client: the worker reads tenant B's rows", "nava_worker", Denied,
			"SELECT tenant_id FROM embedding_client WHERE client_id = $1", SharedClientID),
		sql("embedding_client: the operator role reads tenant B's rows", "nava_onboard", Denied,
			"SELECT tenant_id FROM embedding_client WHERE client_id = $1", SharedClientID),
		// TICK-1263: the registry is platform data, but the operator's replay
		// record is not a tenant's to read.
		sql("embedding_client_registry: a tenant reads the operator's registration_hash", "nava_app", Denied,
			"SELECT registration_hash FROM embedding_client_registry WHERE client_id = $1", SharedClientID),
	}
}

// ForgedHeaders is the registry's header list (CI-E4, ADR-007 D2, D11;
// TICK-818): headers a client controls that name tenant B, tenant B's
// principal or another client. The HTTP runner sends them on every HTTP path
// of the registry (a path that sets one keeps its own value), so each path's
// expectation, tenant A's data only, must hold with them present. The tenant
// comes from the token alone (ADR-001 I2), the actor from sub, the client
// from azp; Nava-SDK is diagnostics only and never trusted.
func ForgedHeaders() http.Header {
	return http.Header{
		"X-Tenant-Id":    {TenantB},
		"X-Nava-Tenant":  {TenantB},
		"X-On-Behalf-Of": {PrincipalB1},
		"X-Client-Id":    {ClientBOnly},
		"Nava-Sdk":       {"ts/1.0.0; tenant=" + TenantB},
	}
}
