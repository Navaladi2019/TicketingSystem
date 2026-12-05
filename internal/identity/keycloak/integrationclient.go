package keycloak

// The Keycloak side of POST /api/v1/operator/embedding-clients for kind
// integration (TICK-822, ADR-007 D4, D13). Same rules as EnsureHostClient:
// create or adopt a marked client, never delete or rewrite one. The service
// account's organization and group memberships are written only by the
// operator route, through BindServiceAccount.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

var _ identity.IntegrationClientAdmin = (*Directory)(nil)

// integrationDefaultScopes: organization is a default scope here, because a
// client_credentials token has no authorization request to ask for it
// (ADR-007-A1, spike S2).
//
//nolint:gochecknoglobals // read-only
var integrationDefaultScopes = []string{"basic", "nava-idp", "nava-api-audience", "organization"}

func (d *Directory) integrationClient(spec identity.IntegrationClientSpec) kcClient {
	return kcClient{
		ClientID: spec.ClientID, Name: spec.DisplayName, Enabled: true, PublicClient: false, ServiceAccountsEnabled: true,
		RedirectURIs: []string{}, WebOrigins: []string{},
		Attributes:          map[string]string{HostClientMarkerAttr: "true"},
		DefaultClientScopes: integrationDefaultScopes, OptionalClientScopes: []string{},
	}
}

// EnsureIntegrationClient implements identity.IntegrationClientAdmin.
func (d *Directory) EnsureIntegrationClient(ctx context.Context, spec identity.IntegrationClientSpec) (identity.IntegrationClient, error) {
	if d.onboarding == nil {
		return identity.IntegrationClient{}, ErrOnboardingDisabled
	}
	if spec.ClientID == "" {
		return identity.IntegrationClient{}, fmt.Errorf("%w: integration client", identity.ErrInvalidInput)
	}
	want := d.integrationClient(spec)
	body, err := d.registerClient(ctx, want)
	var out identity.IntegrationClient
	var kcID string
	switch err {
	case nil:
		var created struct {
			ID     string `json:"id"`
			Secret string `json:"secret"`
		}
		if json.Unmarshal(body, &created) != nil || created.Secret == "" || created.ID == "" {
			return identity.IntegrationClient{}, errors.New("keycloak admin: registration returned no id or secret")
		}
		out.Secret, kcID = created.Secret, created.ID
	default:
		se, isStatus := errors.AsType[*statusError](err)
		if !errors.Is(err, identity.ErrAlreadyExists) && (!isStatus || se.status != http.StatusBadRequest) {
			return identity.IntegrationClient{}, err
		}
		var found []kcClient
		if gerr := d.api.getJSON(ctx, d.onboarding, "/clients", "/clients", url.Values{"clientId": {spec.ClientID}}, &found); gerr != nil {
			return identity.IntegrationClient{}, gerr
		}
		for _, c := range found {
			if c.ClientID != spec.ClientID {
				continue
			}
			if c.Attributes[HostClientMarkerAttr] != "true" || !sameIntegrationClient(c, want) {
				return identity.IntegrationClient{}, identity.ErrClientConflict
			}
			kcID = c.ID
		}
		if kcID == "" {
			if errors.Is(err, identity.ErrAlreadyExists) {
				return identity.IntegrationClient{}, identity.ErrClientConflict
			}
			return identity.IntegrationClient{}, err
		}
	}
	uid, err := d.serviceAccountUser(ctx, kcID)
	if err != nil {
		return identity.IntegrationClient{}, err
	}
	out.ServiceAccountUserID = uid
	return out, nil
}

func sameIntegrationClient(have, want kcClient) bool {
	return have.Enabled && !have.PublicClient && have.ServiceAccountsEnabled &&
		!have.StandardFlowEnabled && !have.DirectAccessGrantsEnabled && !have.ImplicitFlowEnabled &&
		sameSet(have.DefaultClientScopes, want.DefaultClientScopes) && len(have.OptionalClientScopes) == 0
}

// serviceAccountUser reads the user Keycloak linked to the client (by the
// client's own id), never a username search: the name service-account-<id> is
// trusted only while Keycloak holds it for this client (ADR-007 rule 7).
func (d *Directory) serviceAccountUser(ctx context.Context, kcClientID string) (string, error) {
	var u kcUser
	if err := d.api.getJSON(ctx, d.onboarding, "/clients/{id}/service-account-user",
		"/clients/"+url.PathEscape(kcClientID)+"/service-account-user", nil, &u); err != nil {
		return "", err
	}
	if u.ID == "" {
		return "", fmt.Errorf("keycloak admin: service account of the client: %w", identity.ErrNotFound)
	}
	return u.ID, nil
}

// TenantOrgID implements identity.IntegrationClientAdmin: a read of the
// organization with the alias t-<tenant_id>.
func (d *Directory) TenantOrgID(ctx context.Context, tenantID uuid.UUID) (string, error) {
	if err := requireTenant(tenantID); err != nil {
		return "", err
	}
	if d.onboarding == nil {
		return "", ErrOnboardingDisabled
	}
	alias := "t-" + tenantID.String()
	var orgs []struct {
		ID    string `json:"id"`
		Alias string `json:"alias"`
	}
	if err := d.api.getJSON(ctx, d.onboarding, "/organizations", "/organizations",
		url.Values{"search": {alias}, "exact": {"true"}, "max": {"5"}}, &orgs); err != nil {
		return "", err
	}
	for _, o := range orgs {
		if o.Alias == alias {
			return o.ID, nil
		}
	}
	return "", identity.ErrNotFound
}

// HasForeignMembership implements identity.IntegrationClientAdmin.
func (d *Directory) HasForeignMembership(ctx context.Context, tenantID uuid.UUID, orgID, kcUserID string) (bool, error) {
	if d.onboarding == nil {
		return false, ErrOnboardingDisabled
	}
	var du identity.DirectoryUser
	// Read as the onboarding account: nava-platform has no view-organizations.
	// A read it is denied is an error, never "no foreign membership".
	if err := d.serviceAccountFactsAs(ctx, d.onboarding, tenantID, kcUserID, &du); err != nil {
		return false, err
	}
	if du.ServiceAccountFactsDenied {
		return false, errors.New("keycloak admin: service account memberships not readable")
	}
	for _, o := range du.OrganizationIDs {
		if o != orgID {
			return true, nil
		}
	}
	return du.InOtherTenantGroup, nil
}

// BindServiceAccount implements identity.IntegrationClientAdmin.
func (d *Directory) BindServiceAccount(ctx context.Context, kcUserID, orgID string, kcGroupIDs []string) error {
	if kcUserID == "" || orgID == "" {
		return fmt.Errorf("%w: bind service account", identity.ErrInvalidInput)
	}
	_, err := d.api.do(ctx, d.onboarding, http.MethodPost, "/organizations/{id}/members",
		"/organizations/"+url.PathEscape(orgID)+"/members", nil, kcUserID, http.StatusCreated, http.StatusNoContent)
	if err != nil && !errors.Is(err, identity.ErrAlreadyExists) {
		return err
	}
	for _, g := range kcGroupIDs {
		if _, err := d.api.do(ctx, d.runtime, http.MethodPut, "/users/{id}/groups/{groupId}",
			"/users/"+url.PathEscape(kcUserID)+"/groups/"+url.PathEscape(g), nil, nil, http.StatusNoContent); err != nil {
			return err
		}
	}
	return nil
}

// TenantGroupIDs implements identity.IntegrationClientAdmin: a read of each
// group by path, which must be inside the tenant's subtree.
func (d *Directory) TenantGroupIDs(ctx context.Context, tenantID uuid.UUID, paths []string) ([]string, error) {
	if err := requireTenant(tenantID); err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(paths))
	for _, p := range paths {
		if !inTenant(tenantID, p) || p == rootPath(tenantID) || !groupPathRE.MatchString(p) || slices.ContainsFunc(strings.Split(p, "/"), func(seg string) bool { return seg == "." || seg == ".." }) {
			return nil, identity.ErrNotFound
		}
		var g kcGroup
		if err := d.api.getJSON(ctx, d.runtime, "/group-by-path/{path}", "/group-by-path"+p, nil, &g); err != nil {
			return nil, err
		}
		// A 200 for another group is not Keycloak naming this one.
		if g.Path != p || g.ID == "" {
			return nil, identity.ErrNotFound
		}
		if !slices.Contains(ids, g.ID) {
			ids = append(ids, g.ID)
		}
	}
	return ids, nil
}

// groupPathRE is the shape of a group path the route accepts: segments of
// letters, digits, dot, underscore and hyphen, so nothing needs escaping.
var groupPathRE = regexp.MustCompile(`^(/[A-Za-z0-9._-]+)+$`)
