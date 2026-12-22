package keycloak

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TenantOrg is one organization a domain search found: its Keycloak id and
// its alias. A tenant's alias is t-<tenant id>, so the alias names the tenant
// that holds a domain.
type TenantOrg struct {
	ID    string
	Alias string
}

// kcOrg is the part of Keycloak's OrganizationRepresentation the read-back
// uses.
type kcOrg struct {
	ID      string `json:"id"`
	Alias   string `json:"alias"`
	Domains []struct {
		Name string `json:"name"`
	} `json:"domains"`
}

// OrgsByDomain lists the organizations Keycloak finds for an email domain
// (GET /organizations?search=<domain>&exact=true; ADR-018 D6, check 4). It
// uses the onboarding account. An empty or malformed domain is refused before
// anything is sent: Keycloak would answer an empty search with every
// organization.
func (d *Directory) OrgsByDomain(ctx context.Context, domain string) ([]TenantOrg, error) {
	if d.onboarding == nil {
		return nil, ErrOnboardingDisabled
	}
	if !domainRE.MatchString(domain) {
		return nil, fmt.Errorf("%w: domain", identity.ErrInvalidInput)
	}
	found, err := pages[kcOrg](ctx, d.api, d.onboarding, "/organizations", "/organizations",
		url.Values{"search": {domain}, "exact": {"true"}})
	if err != nil {
		return nil, err
	}
	out := make([]TenantOrg, 0, len(found))
	for _, o := range found {
		out = append(out, TenantOrg{ID: o.ID, Alias: o.Alias})
	}
	return out, nil
}

// DeleteTenantOrg deletes an organization a setup of tenantID created, after
// the setup found the tenant cancelled (ADR-018 D6). The tenant's IdP
// (TenantIdPAlias) goes first, and only if it is linked to that organization
// alone or to none. Both deletes run under rollbackTimeout on a context that
// outlives the caller's request. An IdP that cannot be read stops it with
// nothing deleted; a failed IdP delete still deletes the organization and is
// returned.
func (d *Directory) DeleteTenantOrg(ctx context.Context, tenantID uuid.UUID, orgID string) error {
	if err := requireTenant(tenantID); err != nil {
		return err
	}
	if d.onboarding == nil {
		return ErrOnboardingDisabled
	}
	if orgID == "" || orgID == "." || orgID == ".." || strings.ContainsAny(orgID, "/?#%\\") {
		return fmt.Errorf("%w: organization id", identity.ErrInvalidInput)
	}
	rb, cancel := context.WithTimeout(context.WithoutCancel(ctx), rollbackTimeout)
	defer cancel()
	idpAlias := TenantIdPAlias(tenantID)
	var idpErr error
	idp, err := d.readIdP(rb, idpAlias)
	switch {
	case errors.Is(err, identity.ErrNotFound):
	case err != nil:
		return fmt.Errorf("keycloak: delete tenant org: read idp: %w", err)
	case onlyLinkedTo(idp, orgID):
		_, idpErr = d.api.do(rb, d.onboarding, http.MethodDelete, "/identity-provider/instances/{alias}",
			"/identity-provider/instances/"+url.PathEscape(idpAlias), nil, nil, http.StatusNoContent)
	}
	_, orgErr := d.api.do(rb, d.onboarding, http.MethodDelete, "/organizations/{id}",
		"/organizations/"+url.PathEscape(orgID), nil, nil, http.StatusNoContent)
	return errors.Join(idpErr, orgErr)
}

// SetAfterOrgCreateHook sets a function CreateTenantOrg calls right after it
// created the organization and before it reads it back, so a test against a
// real Keycloak can change the organization in that window (ADR-018 CI-8).
// Tests only: production code never sets it. nil removes it.
func (d *Directory) SetAfterOrgCreateHook(f func(ctx context.Context, orgID string)) {
	d.hookMu.Lock()
	defer d.hookMu.Unlock()
	d.afterOrgCreate = f
}

func (d *Directory) runAfterOrgCreate(ctx context.Context, orgID string) {
	d.hookMu.Lock()
	f := d.afterOrgCreate
	d.hookMu.Unlock()
	if f != nil {
		f(ctx, orgID)
	}
}

// readBack reads the organization CreateTenantOrg just created and checks it
// holds every domain asked for. When two organizations are created for one
// domain at the same instant, Keycloak answers 201 to both but creates one
// without its domain (ADR-018 D6): that is ErrDomainLinked. A failed read is
// returned as it is.
func (d *Directory) readBack(ctx context.Context, orgID string, domains []string) error {
	var org kcOrg
	if err := d.api.getJSON(ctx, d.onboarding, "/organizations/{id}", "/organizations/"+url.PathEscape(orgID), nil, &org); err != nil {
		return fmt.Errorf("keycloak: read back organization: %w", err)
	}
	if org.ID != orgID {
		return errors.New("keycloak: read back organization: another organization answered")
	}
	held := make(map[string]bool, len(org.Domains))
	for _, dom := range org.Domains {
		held[strings.ToLower(dom.Name)] = true
	}
	for _, dom := range domains {
		if !held[dom] {
			return ErrDomainLinked
		}
	}
	return nil
}
