// Package embedding is contract C1 of PLAN-008 (ADR-007 D2, D5, D6): the
// request-scoped record of the embedding client (host app) a tenant request
// came through. The client gate (TICK-813) is its only writer; the rate
// limiter (TICK-816), audit (TICK-817) and the approver check of the two-person
// rule (internal/authz, TICK-1730) read it.
//
// A Client is in the context only for an enabled, non-first-party client.
// A first-party request (ClientID in NAVA_FIRST_PARTY_CLIENTS) carries none,
// so FromContext's false means "not an embedding client", never "refused".
// The client id itself comes from identity.Principal.ClientID, the verified
// token's azp, never from a header.
package embedding

import "context"

// States of an embedding_client row (ADR-007 D2).
const (
	StateEnabled  = "enabled"
	StateDisabled = "disabled"
)

// Kinds of a registered host app: a browser app with allowed origins, or a
// server-side integration (ADR-007 D2, D4).
const (
	KindBrowser     = "browser"
	KindIntegration = "integration"
)

// Client is the enabled embedding client of the current request.
type Client struct {
	// ClientID is the Keycloak client id, the token's azp.
	ClientID string
	// Share is the client's fraction of the tenant's rate (rate_limit_share,
	// ADR-007 D6).
	Share float64
}

type ctxKey struct{}

// WithClient returns ctx carrying c.
func WithClient(ctx context.Context, c Client) context.Context {
	return context.WithValue(ctx, ctxKey{}, c)
}

// FromContext returns the request's embedding client, and false when the
// request came through no enabled embedding client.
func FromContext(ctx context.Context) (Client, bool) {
	c, ok := ctx.Value(ctxKey{}).(Client)
	return c, ok
}
