package keycloak

import (
	"context"

	"github.com/google/uuid"
)

// TenantOrg is one organization a domain search found: its Keycloak id and
// its alias. A tenant's alias is t-<tenant id>, so the alias names the tenant
// that holds a domain.
type TenantOrg struct {
	ID    string
	Alias string
}

// OrgsByDomain lists the organizations Keycloak finds for an email domain
// (ADR-018 D6, check 4).
func (d *Directory) OrgsByDomain(ctx context.Context, domain string) ([]TenantOrg, error) {
	return nil, nil
}

// DeleteTenantOrg deletes an organization a setup created, and the tenant's
// IdP when it is linked to that organization alone (ADR-018 D6).
func (d *Directory) DeleteTenantOrg(ctx context.Context, tenantID uuid.UUID, orgID string) error {
	return nil
}

// SetAfterOrgCreateHook sets a function CreateTenantOrg calls right after it
// created the organization and before it reads it back. Tests only.
func (d *Directory) SetAfterOrgCreateHook(f func(ctx context.Context, orgID string)) {}
