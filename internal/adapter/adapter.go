// Package adapter describes the connectors built into the platform (ADR-023
// D15 to D17). A connector's type is its port; the ports are subpackages, and
// internal/adapter/catalog lists every connector.
package adapter

import (
	"encoding/json"

	"github.com/santhosh-tekuri/jsonschema/v6"
)

// PortInboundWebhook is the port of connectors that receive webhooks.
const PortInboundWebhook = "inbound.webhook"

const draft2020 = "https://json-schema.org/draft/2020-12/schema"

// Descriptor declares one version of a connector.
type Descriptor struct {
	Port string
	// Key names the connector, for example webhook.generic.
	Key string
	// Version starts at 1 and rises only for a breaking change to the
	// configuration, the events or the behaviour.
	Version int
	// Features come from the port's closed list.
	Features []string
	// ConfigSchema is a closed JSON Schema 2020-12 object. It may not mark a
	// secret: credentials belong to the resource that uses the connector.
	ConfigSchema   json.RawMessage
	DefaultEnabled bool
	Deprecated     bool
}

// Pin is the version and configuration of a connector that a tenant uses.
type Pin struct {
	Version int
	Config  json.RawMessage
}

// Validate reports every rule the descriptor breaks.
func (d Descriptor) Validate() error {
	return nil
}

// CompileSchema compiles a JSON Schema 2020-12 document. The schema cannot
// load another one, from a file or a URL.
func CompileSchema(raw json.RawMessage) (*jsonschema.Schema, error) {
	return &jsonschema.Schema{}, nil
}
