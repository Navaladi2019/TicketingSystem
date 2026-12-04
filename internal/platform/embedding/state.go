// Package embedding holds the embedding-client vocabulary of ADR-007
// (PLAN-008 contract C1). TICK-810 adds the state and kind constants with the
// tables (contract C4); TICK-811 (P8-06) adds the request-context client.
package embedding

// The states of a tenant's opt-in row, embedding_client.state
// (embedding_client_state_check).
const (
	StateEnabled  = "enabled"
	StateDisabled = "disabled"
)

// The kinds of a registered host app, embedding_client_registry.kind
// (embedding_client_registry_kind_check).
const (
	KindBrowser     = "browser"
	KindIntegration = "integration"
)

// The states of a registered host app, embedding_client_registry.state
// (embedding_client_registry_state_check). A retired client cannot be
// enabled by a tenant (TICK-815 answers embedding_client_not_registered).
const (
	RegistryStateActive  = "active"
	RegistryStateRetired = "retired"
)

// States returns the values embedding_client.state may hold.
func States() []string { return []string{StateDisabled, StateEnabled} }

// Kinds returns the values embedding_client_registry.kind may hold.
func Kinds() []string { return []string{KindBrowser, KindIntegration} }

// RegistryStates returns the values embedding_client_registry.state may hold.
func RegistryStates() []string { return []string{RegistryStateActive, RegistryStateRetired} }
