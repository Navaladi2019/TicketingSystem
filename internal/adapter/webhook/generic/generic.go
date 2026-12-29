// Package generic is webhook.generic: any sender that follows Standard
// Webhooks.
package generic

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"time"
	"unicode/utf8"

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
		Name:         "Webhook",
		Description:  "Receives signed messages from another system.",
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

// Parse returns one event with the body as its payload. Its errors never repeat
// the body, because they are logged.
func (V1) Parse(_ http.Header, body []byte) ([]webhook.Event, error) {
	// encoding/json replaces invalid UTF-8 without an error.
	if !utf8.Valid(body) {
		return nil, errors.New("body is not UTF-8")
	}
	// A map keeps property names exact; a struct would also accept "TYPE".
	var msg map[string]json.RawMessage
	if json.Unmarshal(body, &msg) != nil || msg == nil {
		return nil, errors.New("body is not a JSON object")
	}
	var typ, timestamp string
	if json.Unmarshal(msg["type"], &typ) != nil || typ == "" {
		return nil, errors.New("type is not a non-empty string")
	}
	if json.Unmarshal(msg["timestamp"], &timestamp) != nil || !isRFC3339(timestamp) {
		return nil, errors.New("timestamp is not an RFC 3339 string")
	}
	var data map[string]json.RawMessage
	if json.Unmarshal(msg["data"], &data) != nil || data == nil {
		return nil, errors.New("data is not an object")
	}
	return []webhook.Event{{Type: typ, Payload: bytes.Clone(body)}}, nil
}

// isRFC3339 checks the form first: time.Parse also accepts an hour of one digit,
// a decimal comma and the offset +24:00, which the event schema refuses.
func isRFC3339(s string) bool {
	form := regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(\.\d+)?(Z|[+-]([01]\d|2[0-3]):[0-5]\d)$`)
	_, err := time.Parse(time.RFC3339, s)
	return err == nil && form.MatchString(s)
}
