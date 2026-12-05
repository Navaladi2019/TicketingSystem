package isolation

// The integration principal of tenant A (TICK-823, PLAN-008 P8-18; ADR-007
// D4; RFC-017 CI-E5): a host backend's Keycloak service account, recorded by
// group sync as principals.kind = 'integration' with no federated links. Its
// client is registered as an integration client and enabled by tenant A, and
// also enabled by tenant B (CI-E5 item 5: a tenant B embedding_client row for
// tenant A's client stays inert). Tenant B also holds a principals row with
// the same Keycloak id, as the seed does for kc-user-shared, so a lookup by
// that id alone would find both tenants' rows.
const (
	// IntegrationClientA is the service account's client (the token's azp).
	IntegrationClientA = "ci-e5-integration-a"
	// IntegrationSubject is the service account's Keycloak user id (sub).
	IntegrationSubject = "kc-sa-ci-e5-integration-a"
	// PrincipalIntegrationA is tenant A's principals row for it.
	PrincipalIntegrationA = "0a000000-0000-4000-8000-0000000003a9"
	// PrincipalIntegrationB is tenant B's look-alike row with the same
	// Keycloak id; group sync would never write it (TICK-821), so it is here
	// only to make a lookup by the Keycloak id alone visible.
	PrincipalIntegrationB = "0b000000-0000-4000-8000-0000000003b9"
)

// Actor is a kind of caller holding a valid token for tenant A. Every
// registered HTTP path must give each actor tenant A's data only, so an
// actor added here is a caller the isolation suite has to refuse the same
// way as a tenant A user (CI-E5: "every CI-2 cross-tenant path refused").
type Actor struct {
	Name string
	// Subject is the token's sub, principals.keycloak_user_id.
	Subject string
	// ClientID is the token's azp. A client other than the suite's
	// first-party one goes through the real client gate, so tenant A must
	// enable it.
	ClientID string
	// PrincipalID is tenant A's principals.id for Subject: what /me must
	// name and what audit entries must carry.
	PrincipalID string
	// Kind is principals.kind.
	Kind string
}

// UserActor is tenant A's seeded user kc-user-shared through the first-party
// client: the actor TestRegisteredPaths runs every HTTP path as.
func UserActor() Actor {
	return Actor{Name: "tenant A user", Subject: "kc-user-shared", ClientID: suiteFirstParty, PrincipalID: PrincipalA1, Kind: "user"}
}

// IntegrationActor is tenant A's integration principal through its own
// client (TICK-823). TestCIE5IntegrationPrincipalRunsEveryCI2HTTPPath runs
// every HTTP path as it.
func IntegrationActor() Actor {
	return Actor{Name: "tenant A integration principal", Subject: IntegrationSubject, ClientID: IntegrationClientA,
		PrincipalID: PrincipalIntegrationA, Kind: "integration"}
}

// Actors is the list of callers the HTTP paths run as.
func Actors() []Actor {
	return []Actor{UserActor(), IntegrationActor()}
}
