// Package webhook is the port inbound.webhook: what a connector that receives
// webhooks declares (ADR-023 D15a, D19; ADR-011 D7 to D10).
package webhook

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
)

// Scheme is a way to authenticate a delivery. The set is closed (ADR-011 D7).
type Scheme string

// The schemes.
const (
	SchemeHMACSHA256  Scheme = "hmac-sha256"
	SchemeMTLSPinned  Scheme = "mtls-pinned"
	SchemeProviderJWT Scheme = "provider-jwt"
	// SchemeA2ABearer is a fixed secret that does not protect the message, so
	// only a doorbell-only adapter may declare it (ADR-011-A2 A2-3).
	SchemeA2ABearer Scheme = "a2a-bearer"
)

// Known reports whether s is one of the schemes.
func (s Scheme) Known() bool {
	switch s {
	case SchemeHMACSHA256, SchemeMTLSPinned, SchemeProviderJWT, SchemeA2ABearer:
		return true
	}
	return false
}

const (
	// DefaultWindow is the timestamp window of an adapter whose Window is 0.
	DefaultWindow = 300 * time.Second
	// MaxWindow is the largest window an adapter may declare (ADR-011 D9).
	MaxWindow = 900 * time.Second
	// AnyType is the EventSchemas key for every type without its own entry.
	AnyType = "*"
)

// Event is one event read from a delivery.
type Event struct {
	Type    string
	Payload json.RawMessage
}

// Adapter is one version of a webhook connector. webhooktest.Conformance
// checks the rules an implementation must meet.
type Adapter interface {
	Descriptor() adapter.Descriptor
	// Schemes are the authentication schemes an endpoint may use.
	Schemes() []Scheme
	// Window is the accepted timestamp difference: 0 means DefaultWindow, and
	// MaxWindow is the ceiling.
	Window() time.Duration
	// RetryHorizon is how long the provider keeps retrying a delivery.
	RetryHorizon() time.Duration
	// DiscriminatorClaim is the provider-jwt claim an endpoint pins, "" for
	// none.
	DiscriminatorClaim() string
	// CanonicalIssuer returns the canonical form, false when the value has none.
	CanonicalIssuer(string) (string, bool)
	// CanonicalAudience is CanonicalIssuer for the audience.
	CanonicalAudience(string) (string, bool)
	// CanonicalDiscriminator is CanonicalIssuer for the discriminator claim.
	CanonicalDiscriminator(string) (string, bool)
	// DoorbellOnly says that the content is never used, so no part of the body
	// is stored or logged (ADR-011-A2 A2-1).
	DoorbellOnly() bool
	// EventSchemas is the JSON Schema of each event type's payload.
	EventSchemas() map[string]json.RawMessage
	// Parse reads the events of a verified delivery. It is pure: no I/O, no
	// clock, and h and body stay unchanged.
	Parse(h http.Header, body []byte) ([]Event, error)
}

// Validate reports whether a service may start with the adapter: its
// descriptor is valid, and a2a-bearer is declared only by a doorbell-only
// adapter (ADR-023 D15a).
func Validate(a Adapter) error {
	d := a.Descriptor()
	if err := d.Validate(); err != nil {
		return err
	}
	if slices.Contains(a.Schemes(), SchemeA2ABearer) && !a.DoorbellOnly() {
		return fmt.Errorf("connector %q version %d: scheme %s needs a doorbell-only adapter", d.Key, d.Version, SchemeA2ABearer)
	}
	return nil
}
