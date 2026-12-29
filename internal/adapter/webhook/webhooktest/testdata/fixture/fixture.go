// Package fixture is a webhook adapter that meets every rule of the port until
// a test breaks one of its fields.
package fixture

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter/webhook"
)

// Body is a body that the unbroken adapter accepts.
const Body = `{"n":1}`

// Adapter returns its fields.
type Adapter struct {
	Desc       adapter.Descriptor
	SchemeList []webhook.Scheme
	WindowSize time.Duration
	Doorbell   bool
	Schemas    map[string]json.RawMessage
	ParseFunc  func(http.Header, []byte) ([]webhook.Event, error)
}

// New returns the unbroken adapter.
func New() Adapter {
	return Adapter{
		Desc: adapter.Descriptor{
			Port: adapter.PortInboundWebhook, Key: "webhook.fixture", Version: 1,
			Name: "Fixture", Description: "A test connector.",
			ConfigSchema: json.RawMessage(`{"$schema":"https://json-schema.org/draft/2020-12/schema","type":"object","additionalProperties":false}`),
		},
		SchemeList: []webhook.Scheme{webhook.SchemeHMACSHA256},
		Schemas: map[string]json.RawMessage{
			"ping": json.RawMessage(`{"type":"object","properties":{"n":{"type":"integer"}},"required":["n"]}`),
		},
		ParseFunc: Parse,
	}
}

// Parse is the unbroken adapter's Parse.
func Parse(_ http.Header, body []byte) ([]webhook.Event, error) {
	var p struct{ N *int }
	if err := json.Unmarshal(body, &p); err != nil {
		return nil, err
	}
	if p.N == nil {
		return nil, errors.New("no n")
	}
	return []webhook.Event{{Type: "ping", Payload: append(json.RawMessage(nil), body...)}}, nil
}

// The methods of webhook.Adapter.

func (a Adapter) Descriptor() adapter.Descriptor                         { return a.Desc }
func (a Adapter) Schemes() []webhook.Scheme                              { return a.SchemeList }
func (a Adapter) Window() time.Duration                                  { return a.WindowSize }
func (a Adapter) RetryHorizon() time.Duration                            { return time.Hour }
func (a Adapter) DiscriminatorClaim() string                             { return "" }
func (a Adapter) CanonicalIssuer(string) (string, bool)                  { return "", false }
func (a Adapter) CanonicalAudience(string) (string, bool)                { return "", false }
func (a Adapter) CanonicalDiscriminator(string) (string, bool)           { return "", false }
func (a Adapter) DoorbellOnly() bool                                     { return a.Doorbell }
func (a Adapter) EventSchemas() map[string]json.RawMessage               { return a.Schemas }
func (a Adapter) Parse(h http.Header, b []byte) ([]webhook.Event, error) { return a.ParseFunc(h, b) }
