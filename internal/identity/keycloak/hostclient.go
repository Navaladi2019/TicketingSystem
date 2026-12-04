package keycloak

// EnsureHostClient: the Keycloak side of POST /api/v1/operator/embedding-clients
// (TICK-814, ADR-007 D1 and D13, amendment A1 D1-A1.1). It creates a host
// app's client, or adopts the one an earlier attempt of the same registration
// created. It never deletes or rewrites a client: a delete would not run if the
// process died, and could remove a concurrent request's client.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// Attributes the platform sets on every host client it creates.
const (
	// HostClientMarkerAttr marks a client the platform registered; only a
	// marked client is ever adopted.
	HostClientMarkerAttr = "nava.registered"
	// HostClientHashAttr carries identity.HostClientSpec.RegistrationHash.
	HostClientHashAttr = "nava.registration_hash"
	pkceMethodAttr     = "pkce.code.challenge.method"
)

// The client scopes of a host client (the S1 and S1b shape). organization is
// optional, never default: the host asks for organization:<alias> (A1 D1-A1.1).
//
//nolint:gochecknoglobals // read-only
var (
	hostDefaultScopes  = []string{"basic", "nava-idp", "nava-api-audience"}
	hostOptionalScopes = []string{"organization"}
)

var _ identity.HostClientAdmin = (*Directory)(nil)

type kcClient struct {
	ID                        string            `json:"id,omitempty"`
	ClientID                  string            `json:"clientId"`
	Name                      string            `json:"name,omitempty"`
	Enabled                   bool              `json:"enabled"`
	PublicClient              bool              `json:"publicClient"`
	StandardFlowEnabled       bool              `json:"standardFlowEnabled"`
	DirectAccessGrantsEnabled bool              `json:"directAccessGrantsEnabled"`
	ImplicitFlowEnabled       bool              `json:"implicitFlowEnabled"`
	ServiceAccountsEnabled    bool              `json:"serviceAccountsEnabled"`
	RedirectURIs              []string          `json:"redirectUris"`
	WebOrigins                []string          `json:"webOrigins"`
	Attributes                map[string]string `json:"attributes"`
	DefaultClientScopes       []string          `json:"defaultClientScopes"`
	OptionalClientScopes      []string          `json:"optionalClientScopes"`
}

// EnsureHostClient implements identity.HostClientAdmin with the onboarding
// account.
func (d *Directory) EnsureHostClient(ctx context.Context, spec identity.HostClientSpec) (string, error) {
	if d.onboarding == nil {
		return "", ErrOnboardingDisabled
	}
	if spec.ClientID == "" || len(spec.RedirectURIs) == 0 || spec.RegistrationHash == "" {
		return "", fmt.Errorf("%w: host client", identity.ErrInvalidInput)
	}
	want := kcClient{
		ClientID: spec.ClientID, Name: spec.DisplayName, Enabled: true, PublicClient: true, StandardFlowEnabled: true,
		RedirectURIs: spec.RedirectURIs, WebOrigins: nonNil(spec.WebOrigins),
		Attributes: map[string]string{
			pkceMethodAttr: "S256", HostClientMarkerAttr: "true", HostClientHashAttr: spec.RegistrationHash,
		},
		DefaultClientScopes: hostDefaultScopes, OptionalClientScopes: hostOptionalScopes,
	}
	_, err := d.api.do(ctx, d.onboarding, http.MethodPost, "/clients", "/clients", nil, want, http.StatusCreated)
	if err == nil {
		return spec.RegistrationHash, nil
	}
	if !errors.Is(err, identity.ErrAlreadyExists) {
		return "", err
	}
	// Keycloak has the clientId: adopt it only if the platform made it and it
	// is the client asked for.
	var found []kcClient
	if err := d.api.getJSON(ctx, d.onboarding, "/clients", "/clients", url.Values{"clientId": {spec.ClientID}}, &found); err != nil {
		return "", err
	}
	for _, c := range found {
		if c.ClientID != spec.ClientID {
			continue
		}
		if c.Attributes[HostClientMarkerAttr] != "true" || !sameHostClient(c, want) {
			return "", identity.ErrClientConflict
		}
		return c.Attributes[HostClientHashAttr], nil
	}
	return "", identity.ErrClientConflict
}

// sameHostClient compares the configuration the platform sets; the
// registration hash is not part of it.
func sameHostClient(have, want kcClient) bool {
	return have.Enabled == want.Enabled && have.PublicClient == want.PublicClient &&
		have.StandardFlowEnabled == want.StandardFlowEnabled && !have.DirectAccessGrantsEnabled &&
		!have.ImplicitFlowEnabled && !have.ServiceAccountsEnabled &&
		have.Attributes[pkceMethodAttr] == "S256" &&
		sameSet(have.RedirectURIs, want.RedirectURIs) && sameSet(have.WebOrigins, want.WebOrigins) &&
		sameSet(have.DefaultClientScopes, want.DefaultClientScopes) &&
		sameSet(have.OptionalClientScopes, want.OptionalClientScopes)
}

func sameSet(a, b []string) bool {
	x, y := slices.Clone(a), slices.Clone(b)
	slices.Sort(x)
	slices.Sort(y)
	return slices.Equal(slices.Compact(x), slices.Compact(y))
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
