package keycloak

// EnsureHostClient: the Keycloak side of POST /api/v1/operator/embedding-clients
// (TICK-814, ADR-007 D1 and D13, amendment A1 D1-A1.1). It creates a host
// app's client, or adopts the one an earlier attempt of the same registration
// created. It never deletes or rewrites a client: a delete would not run if the
// process died, and could remove a concurrent request's client.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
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
// account: create through the client registration service, adopt through a
// read. Adoption compares the platform's configuration, not the Keycloak name:
// the registry row, not the client, is what a replay is judged by.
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
	err := d.registerClient(ctx, want)
	if err == nil {
		return spec.RegistrationHash, nil
	}
	se, isStatus := errors.AsType[*statusError](err)
	if !errors.Is(err, identity.ErrAlreadyExists) && (!isStatus || se.status != http.StatusBadRequest) {
		return "", err
	}
	regErr := err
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
	if errors.Is(regErr, identity.ErrAlreadyExists) {
		return "", identity.ErrClientConflict
	}
	// A 400 for another reason, and no client of that id: report the 400.
	return "", regErr
}

// registrationRoute is the client registration service, below the realm and
// outside /admin: the one route the create-client role opens. Creating through
// it, not through POST /admin/realms/{realm}/clients (which needs
// manage-clients), keeps the onboarding account from reading or editing the
// clients that exist, whose secrets and mappers the API tokens depend on
// (TICK-814 security review). The realm's registration policies bound what a
// registered client may ask for (realm-nava.json, allowed client scopes).
//
// TODO(TODO-TICK-814-02): the production realm's nava-onboarding account needs
// create-client and view-clients (never manage-clients) and the Allowed Client
// Scopes registration policy; only the compose realm names them today.
const registrationRoute = "/realms/{realm}/clients-registrations/default"

// registerClient creates c through the client registration service as the
// onboarding account. A clientId that exists answers 400 there, not 409: it is
// reported as identity.ErrAlreadyExists when Keycloak's message says so.
func (d *Directory) registerClient(ctx context.Context, c kcClient) error {
	payload, err := json.Marshal(c)
	if err != nil {
		return errors.New("keycloak admin: encode body")
	}
	for attempt := 0; ; attempt++ {
		tok, err := d.api.bearer(ctx, d.onboarding)
		if err != nil {
			return err
		}
		req, err := http.NewRequestWithContext(telemetry.WithRoute(ctx, registrationRoute), http.MethodPost,
			d.api.base+"/realms/"+url.PathEscape(d.api.realm)+"/clients-registrations/default", bytes.NewReader(payload))
		if err != nil {
			return errors.New("keycloak admin: build request")
		}
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		r, err := d.api.send(req)
		if err != nil {
			return fmt.Errorf("keycloak admin: POST %s: %w", registrationRoute, err)
		}
		if r.status == http.StatusUnauthorized && attempt == 0 {
			d.onboarding.mu.Lock()
			d.onboarding.token = ""
			d.onboarding.mu.Unlock()
			continue
		}
		if r.status == http.StatusCreated {
			return nil
		}
		msg := registrationMessage(r.body)
		se := &statusError{method: http.MethodPost, route: registrationRoute, status: r.status, message: msg}
		if r.status == http.StatusBadRequest && inUseRE.MatchString(msg) {
			return fmt.Errorf("%w: %w", identity.ErrAlreadyExists, se)
		}
		// Keycloak's own words, bounded, so the next surprise reads straight
		// from the log: the registration service names no client secret.
		return fmt.Errorf("%w: %s", se, msg)
	}
}

// inUseRE is what the registration service says for a clientId that exists:
// 400 {"error":"invalid_client_metadata","error_description":"Client
// Identifier in use"} on Keycloak 26.8.1 (the identitystack tests pin it).
// "already exists" is the admin API's wording, kept as a fallback.
var inUseRE = regexp.MustCompile(`(?i)identifier in use|already exists`)

// registrationMessage is the bounded error text of a registration reply:
// "<error>: <error_description>", or errorMessage.
func registrationMessage(body []byte) string {
	var e struct {
		Error       string `json:"error"`
		Description string `json:"error_description"`
		Message     string `json:"errorMessage"`
	}
	if json.Unmarshal(body, &e) != nil {
		return ""
	}
	m := e.Description
	if m == "" {
		m = e.Message
	}
	if e.Error != "" {
		m = e.Error + ": " + m
	}
	if len(m) > 256 {
		return ""
	}
	return m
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
