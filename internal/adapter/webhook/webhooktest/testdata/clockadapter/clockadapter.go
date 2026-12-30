// Package clockadapter is a broken webhook adapter: its source reads the clock.
package clockadapter

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
)

// Adapter meets every rule except pure-source.
type Adapter struct{}

// The methods of webhook.Adapter.

func (*Adapter) Descriptor() adapter.Descriptor {
	return adapter.Descriptor{
		Port: adapter.PortInboundWebhook, Key: "webhook.clock", Version: 1,
		Name: "Fixture", Description: "A test connector.",
		ConfigSchema: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false}`),
	}
}
func (*Adapter) Schemes() []webhook.Scheme                    { return []webhook.Scheme{webhook.SchemeHMACSHA256} }
func (*Adapter) Window() time.Duration                        { return 0 }
func (*Adapter) RetryHorizon() time.Duration                  { return time.Hour }
func (*Adapter) DiscriminatorClaim() string                   { return "" }
func (*Adapter) CanonicalIssuer(string) (string, bool)        { return "", false }
func (*Adapter) CanonicalAudience(string) (string, bool)      { return "", false }
func (*Adapter) CanonicalDiscriminator(string) (string, bool) { return "", false }
func (*Adapter) DoorbellOnly() bool                           { return false }
func (*Adapter) EventSchemas() map[string]json.RawMessage {
	return map[string]json.RawMessage{"ping": json.RawMessage(`{"type":"object"}`)}
}

// Parse accepts only {}.
func (*Adapter) Parse(_ http.Header, body []byte) ([]webhook.Event, error) {
	if time.Now().IsZero() || string(body) != "{}" {
		return nil, errors.New("not {}")
	}
	return []webhook.Event{{Type: "ping", Payload: json.RawMessage(`{}`)}}, nil
}
