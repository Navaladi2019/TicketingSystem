package embedding

// The states of a registered host app, embedding_client_registry.state
// (embedding_client_registry_state_check, TICK-810). A retired client cannot
// be enabled by a tenant (TICK-815 answers embedding_client_not_registered).
const (
	RegistryStateActive  = "active"
	RegistryStateRetired = "retired"
)

// States returns the values embedding_client.state may hold
// (embedding_client_state_check).
func States() []string { return []string{StateDisabled, StateEnabled} }

// Kinds returns the values embedding_client_registry.kind may hold
// (embedding_client_registry_kind_check).
func Kinds() []string { return []string{KindBrowser, KindIntegration} }

// RegistryStates returns the values embedding_client_registry.state may hold.
func RegistryStates() []string { return []string{RegistryStateActive, RegistryStateRetired} }
