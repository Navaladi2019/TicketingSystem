// Package kittenants is the embedding kits' tenant fixture (PLAN-008 P8-36,
// TICK-853; ADR-007-A1 "Fixtures: seeded vs onboarded tenants"). The S23 and
// S26 kits sign in with the D1-A1.3 pair, organization_alias and idp_hint,
// which name the Keycloak objects onboarding creates (t-<uuid>, idp-<uuid>).
// The seed tenants in realm-nava.json use hand-picked names, so the kits use
// two tenants created through onboarding instead.
//
// scripts/acceptance/embedding-tenants.sh runs the stack part
// (fixture_test.go, build tags identitystack and acceptance) and prints one
// Tenant per line as JSON. This file holds what is pure: the two tenants'
// fixed inputs and the derivation of what the script prints.
package kittenants

import (
	"strings"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// Spec is the fixed input of one kit tenant. Every value is constant, so a
// second run on the same stack, and a run on another fresh stack, names the
// same tenant (the onboarding idempotency key and the operator decide its id).
type Spec struct {
	// Name is the tenant's display name in the kits ("Kit A").
	Name string
	// Key is the onboarding Idempotency-Key.
	Key string
	// Domain is the tenant's one email domain.
	Domain string
	// Realm is the upstream IdP realm that stands in for the tenant's company
	// IdP; idp-<uuid> is pointed at it.
	Realm string
}

// Password is the dev-stack password of both users in Realm, "dev-only-"
// and the domain's first label (dev-only-kit-a). Dev stack only, like every
// password in realm-nava.json.
func (s Spec) Password() string {
	return "dev-only-" + strings.SplitN(s.Domain, ".", 2)[0]
}

// AdminUser is the tenant's first admin, the one onboarding invites.
func (s Spec) AdminUser() string { return "admin@" + s.Domain }

// AgentUser is a member of the tenant who is not an admin.
func (s Spec) AgentUser() string { return "agent@" + s.Domain }

// Specs are the two kit tenants, in output order.
func Specs() []Spec {
	return []Spec{
		{Name: "Kit A", Key: "kit-embedding-tenant-a", Domain: "kit-a.test", Realm: "kit-idp-a"},
		{Name: "Kit B", Key: "kit-embedding-tenant-b", Domain: "kit-b.test", Realm: "kit-idp-b"},
	}
}

// Tenant is one line of the script's output. The field order is the output
// order the kits read (TICK-853).
type Tenant struct {
	TenantID          string `json:"tenant_id"`
	AdminUser         string `json:"admin_user"`
	AgentUser         string `json:"agent_user"`
	Password          string `json:"password"`
	OrganizationAlias string `json:"organization_alias"`
	IdPHint           string `json:"idp_hint"`
}

// Derive is the Tenant that onboarding s as the operator with subject
// operatorSub creates. The tenant id is onboard.TenantID, and the pair is
// computed exactly as D1-A1.3 does: onboard.Alias and
// keycloak.TenantIdPAlias of the tenant id, reading nothing.
func Derive(operatorSub string, s Spec) Tenant {
	id := onboard.TenantID(operatorSub, s.Key)
	return Tenant{
		TenantID:          id.String(),
		AdminUser:         s.AdminUser(),
		AgentUser:         s.AgentUser(),
		Password:          s.Password(),
		OrganizationAlias: onboard.Alias(id),
		IdPHint:           keycloak.TenantIdPAlias(id),
	}
}

// AuditorUser is a member of the tenant's auditors group (the S33 kit).
func (s Spec) AuditorUser() string { return "auditor@" + s.Domain }

// PlatformAuditSpec is "Kit P", the tenant the S33 kit
// (scripts/acceptance/platform-audit.sh, TICK-1271) onboards to show its
// platform_audit_log entries. It is not one of Specs: the embedding kits
// never see it, and the S33 kit deletes its admins group.
func PlatformAuditSpec() Spec {
	return Spec{Name: "Kit P", Key: "kit-platform-audit-p", Domain: "kit-p.test", Realm: "kit-idp-p"}
}

// WantOnboardingActions are the platform_audit_log actions one onboarding
// writes for its tenant, in order (ADR-004-A3 A3-15): Begin, Bind, the admins
// pointer, the auditors pointer, Activate.
func WantOnboardingActions() []string {
	return []string{"create", "update", "update", "update", "state_change"}
}
