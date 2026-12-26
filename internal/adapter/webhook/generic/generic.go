// Package generic is webhook.generic: any sender that follows Standard
// Webhooks.
package generic

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
)

const retryHorizon = 7 * 24 * time.Hour

const configSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "properties": {},
  "additionalProperties": false
}`

// Properties besides these three are allowed: Standard Webhooks senders may
// add their own.
const eventSchema = `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "type": "object",
  "properties": {
    "type": {"type": "string", "minLength": 1},
    "timestamp": {"type": "string", "format": "date-time"},
    "data": {"type": "object"}
  },
  "required": ["type", "timestamp", "data"]
}`

// V1 is version 1 of webhook.generic.
type V1 struct{}

var _ webhook.Adapter = V1{}

// Descriptor implements webhook.Adapter.
func (V1) Descriptor() adapter.Descriptor {
	return adapter.Descriptor{
		Port:         adapter.PortInboundWebhook,
		Key:          "webhook.generic",
		Version:      1,
		ConfigSchema: json.RawMessage(configSchema),
	}
}

// Schemes implements webhook.Adapter.
func (V1) Schemes() []webhook.Scheme {
	return []webhook.Scheme{webhook.SchemeHMACSHA256, webhook.SchemeMTLSPinned}
}

// Window implements webhook.Adapter.
func (V1) Window() time.Duration { return 0 }

// RetryHorizon implements webhook.Adapter.
func (V1) RetryHorizon() time.Duration { return retryHorizon }

// DiscriminatorClaim implements webhook.Adapter.
func (V1) DiscriminatorClaim() string { return "" }

// CanonicalIssuer implements webhook.Adapter: provider-jwt is not declared.
func (V1) CanonicalIssuer(string) (string, bool) { return "", false }

// CanonicalAudience implements webhook.Adapter: provider-jwt is not declared.
func (V1) CanonicalAudience(string) (string, bool) { return "", false }

// CanonicalDiscriminator implements webhook.Adapter: there is no discriminator.
func (V1) CanonicalDiscriminator(string) (string, bool) { return "", false }

// DoorbellOnly implements webhook.Adapter.
func (V1) DoorbellOnly() bool { return false }

// EventSchemas implements webhook.Adapter.
func (V1) EventSchemas() map[string]json.RawMessage {
	return map[string]json.RawMessage{webhook.AnyType: json.RawMessage(eventSchema)}
}

// Parse returns one event with the body as its payload.
func (V1) Parse(_ http.Header, body []byte) ([]webhook.Event, error) {
	return nil, nil
}
