// Package identity is the platform's port to the identity provider (ADR-001
// A.4, PLAN-001 T15). The core reaches the IdP only through the interfaces
// here; internal/identity/keycloak is the one adapter in M1, and the only code
// that imports a Keycloak client, calls the Keycloak admin API or reads
// Keycloak-specific claims (D-P6, CI-11).
//
// Every adapter must pass the suite in internal/identity/contracttest.
package identity

import (
	"context"
	"errors"

	"github.com/google/uuid"
)

// The errors a resolver returns for a request it refuses. An adapter wraps
// exactly one of them with a bounded reason; callers match with errors.Is,
// never on the text (T20 maps the first two to 401 problem responses, the
// last to 403).
var (
	// ErrTenantUnresolved: the token is valid but resolves to no tenant, or to
	// more than one, or the brokering IdP is in doubt (401 tenant_unresolved).
	ErrTenantUnresolved = errors.New("tenant_unresolved")
	// ErrInvalidToken: the token failed validation (401 invalid_token).
	ErrInvalidToken = errors.New("invalid_token")
	// ErrTenantSuspended: the token passed every check of the two errors
	// above, but its tenant is suspended (403 tenant_suspended, ADR-016 D5).
	// A token that fails any other check gets that check's error instead, so
	// only a real member learns of the suspension.
	ErrTenantSuspended = errors.New("tenant_suspended")
)

// Principal is who a tenant request runs as. TenantID comes only from
// tenant_identity_binding, never from a claim value (I2).
type Principal struct {
	TenantID    uuid.UUID
	PrincipalID uuid.UUID
	// Kind is one of the principal kinds below. Whoever builds a Principal
	// sets it; the access planner grants nothing to an unset or unknown kind
	// (ADR-017 D1).
	Kind string
	// Groups are platform group ids of this tenant, never IdP group names. An
	// external principal has none, whatever group_members says.
	Groups []uuid.UUID
	// IdPAlias is the brokering IdP bound to the tenant, or empty for a
	// local login.
	IdPAlias string
	// ClientID is the verified access token's azp: the Keycloak client the
	// request came through (ADR-007 D2). Only the resolver sets it, from the
	// signed token, never from a header. It never selects the tenant; the
	// client gate uses it only to refuse (I2).
	ClientID string
	// ExternalIdentityID and ExternalMethod are the external_identity row an
	// outside user signed in with, and its method; zero for everyone else.
	// Only internal/platform/portalsession sets them (ADR-017-E1 E1-5,
	// TestOnlyPortalsessionAssignsThePortalClientID).
	ExternalIdentityID uuid.UUID
	ExternalMethod     string
	// GuestTicket is the one ticket a guest raised (ADR-017-E4 E4-2); nil for a
	// guest who has raised none and for everyone else. Only
	// internal/platform/portalsession sets it.
	GuestTicket *GuestTicket
	// SpikeCompany and SpikeSee are RFC-059's K and See (entity type ids):
	// the company whose tickets the caller's groups open, and for which types.
	SpikeCompany uuid.UUID
	SpikeSee     []uuid.UUID
}

// GuestTicket names the ticket a guest's code opens.
type GuestTicket struct {
	EntityType string // the type's key
	ID         uuid.UUID
	Number     string
}

// Principal kinds. Group sync writes user and integration (principals.kind,
// ADR-007 D4); an integration principal is a host backend's Keycloak service
// account and has no federated links. An external principal is an outside user
// (ADR-017 D1): it has no Keycloak id, so no token resolves to one, and the
// access planner limits it to the records it requested (D8).
//
// PrincipalKindSystem is in memory only: the platform's own writer, with a
// tenant and no principal id. No principals row ever has it.
const (
	PrincipalKindUser        = "user"
	PrincipalKindIntegration = "integration"
	PrincipalKindExternal    = "external"
	PrincipalKindSystem      = "system"
)

// PortalClientID is the reserved client id of the outside-user portal
// (ADR-017 D16). Only the portal's session check, internal/platform/portalsession,
// may give a principal this ClientID (TestOnlyPortalsessionAssignsThePortalClientID).
// No Keycloak token carries it as azp, no embedding client may use it, and it
// is never a first-party client. The client gate passes it only for an
// external principal.
const PortalClientID = "nava-portal"

// IdentityResolver turns a raw access token into a tenant principal. Only the
// core API's authentication middleware calls it.
//
// It returns an error wrapping ErrInvalidToken, ErrTenantUnresolved or
// ErrTenantSuspended for a token it refuses, and a zero Principal with any
// error. An error wrapping none of them means it could not decide (its Store failed); the middleware answers
// that with 500, never with a 401 that would make a client drop a good token.
type IdentityResolver interface { //nolint:revive // name fixed by PLAN-001's interface contract
	Resolve(ctx context.Context, rawAccessToken string) (Principal, error)
}

// Operator is a platform operator (D-P12). PrincipalID is the IdP subject.
type Operator struct {
	PrincipalID string
}

// OperatorResolver turns a raw access token into a platform operator: realm
// role nava-operator + aud nava-operator-api, both required (D-P12, TICK-57).
// Audience alone is never enough. A tenant token returns ErrInvalidToken.
type OperatorResolver interface {
	ResolveOperator(ctx context.Context, rawAccessToken string) (Operator, error)
}

// The errors a DirectoryAdmin returns for a request it refuses. Match with
// errors.Is; the text never carries an email or an id.
var (
	// ErrNotFound: the user or group is unknown, or is not in the tenant's
	// subtree. The two cases are not told apart. The Keycloak client returns
	// it only for a 404 whose JSON "error" is Keycloak's own for that route;
	// any other 404 (a proxy's) is an ordinary error.
	ErrNotFound = errors.New("directory: not found")
	// ErrIdPNotBound: the user is federated to an IdP that is not bound to the
	// target tenant (A.1 platform rules).
	ErrIdPNotBound = errors.New("directory: federated to an IdP not bound to the tenant")
	// ErrAlreadyExists: the organization or IdP already exists, or an IdP is
	// already linked to an organization.
	ErrAlreadyExists = errors.New("directory: already exists")
	// ErrInviteRefused: InviteUser refused an existing user, or an address in
	// a domain the tenant does not own; DisableUser refused a user who is in
	// another tenant's subtree (disabling is realm-wide). Nothing was
	// changed. Callers must not tell the requester which case it was.
	ErrInviteRefused = errors.New("directory: refused")
	// ErrInvalidInput: an argument is malformed.
	ErrInvalidInput = errors.New("directory: invalid input")
)

// DirectoryAdmin manages tenant organizations, users and groups in the IdP.
// Only tenant onboarding (nava_onboard) and group sync (nava_groupsync) call
// it. T18 (TICK-73) implements it for Keycloak.
type DirectoryAdmin interface {
	CreateTenantOrg(ctx context.Context, tenantID uuid.UUID, alias string, domains []string) (orgID string, err error)
	// InviteUser puts the invitee in the tenant's group (creating the user if
	// the email is new) and makes the invitee a tenant admin: they are also
	// placed in the tenant's admins group (AdminGroupName). It rejects a user
	// federated to an IdP not bound to the tenant with ErrIdPNotBound.
	//
	// TODO(TODO-S8-02): every invitee is an admin today. Before any feature
	// invites non-admins, split out InviteAdmin and put a role marker on
	// pending_invite.
	InviteUser(ctx context.Context, tenantID uuid.UUID, email string) error
	DisableUser(ctx context.Context, tenantID, principalID uuid.UUID) error
	SetGroupMembers(ctx context.Context, tenantID, groupID uuid.UUID, members []uuid.UUID) error
	// EnsureAdminGroup returns the IdP id of the tenant's AdminGroupName group
	// (/t/<tenant_id>/admins), creating it when missing. It is idempotent.
	// Onboarding records the platform id of that group in tenant_admin_group;
	// InviteUser and invitee placement put the invited admin in it.
	EnsureAdminGroup(ctx context.Context, tenantID uuid.UUID) (keycloakGroupID string, err error)
	// EnsureAuditorGroup is EnsureAdminGroup for the AuditorGroupName group
	// (/t/<tenant_id>/auditors). Onboarding records its platform id in
	// tenant_auditor_group. No invitee is placed in it.
	EnsureAuditorGroup(ctx context.Context, tenantID uuid.UUID) (keycloakGroupID string, err error)
	// ChangesSince is poll and diff (D-P13): a full snapshot plus a digest
	// cursor; Unchanged when the digest matches cursor.
	ChangesSince(ctx context.Context, tenantID uuid.UUID, cursor string) (DirectoryChanges, string, error)
}

// AdminGroupName is the name of every tenant's admin group, a child of the
// tenant's root group. Only the directory adapter and onboarding use the name;
// authorization uses the platform id in tenant_admin_group, never the path.
const AdminGroupName = "admins"

// AuditorGroupName is the name of every tenant's auditors group, a child of
// the tenant's root group. Authorization uses the platform id in
// tenant_auditor_group, never the path (D-5-4).
const AuditorGroupName = "auditors"

// DirectoryChanges is one ChangesSince snapshot. Directory membership is
// membership of a group under /t/<tenant_id>/ (TICK-73 ruling 2026-10-25), so
// Users are the members of those groups, not the members of the Keycloak
// organization.
type DirectoryChanges struct {
	Unchanged bool
	Users     []DirectoryUser  // members of any group under /t/<tenant_id>/
	Groups    []DirectoryGroup // under /t/<tenant_id>/, excluding /ou/
	OrgUnits  []DirectoryGroup // under /t/<tenant_id>/ou/
}

// DirectoryUser is a user in a tenant's directory snapshot.
type DirectoryUser struct {
	KeycloakUserID string
	Email          string
	Enabled        bool
	FederatedLinks []FederatedLink
	// DisplayName is the user's first and last name, or the IdP's display
	// name; empty when the IdP has neither. It is never the email or the
	// username (ADR-013 D8).
	DisplayName string `json:",omitempty"`
	// PrimaryOrgUnitPath is the user's nava_primary_org_unit attribute: the
	// group path of the org unit they want as primary (ADR-010 D-11-6). Empty
	// when the attribute is absent. groupsync honours it only when it names a
	// live unit the user belongs to.
	PrimaryOrgUnitPath string `json:",omitempty"`
	// ServiceAccountName is set only for a user whose Keycloak username has
	// the service-account prefix ("service-account-<clientId>"): the clientId
	// part, lowercased as Keycloak stores usernames. It is a claim, not proof:
	// Keycloak sends no service-account marker on any user route, and an
	// admin can create a person with such a username. Group sync records the
	// user as an integration principal (ADR-007 D4) only when the name is an
	// active integration client in embedding_client_registry, the user has no
	// federated links, and the two facts below say it belongs to exactly one
	// tenant.
	ServiceAccountName string `json:",omitempty"`
	// OrganizationIDs are the Keycloak organizations the service account is
	// a member of, sorted. Read for service accounts only.
	OrganizationIDs []string `json:",omitempty"`
	// InOtherTenantGroup is true when the service account is also a member of
	// a group under another tenant's /t/<tenant_id> subtree. Read for service
	// accounts only.
	InOtherTenantGroup bool `json:",omitempty"`
	// ServiceAccountFactsDenied is true when Keycloak refused (401 or 403)
	// group sync's read of the two facts above: a misconfigured role, not a
	// passing fault. Group sync then refuses the account alone; the rest of
	// the tenant still syncs. Any other read error fails the snapshot.
	ServiceAccountFactsDenied bool `json:",omitempty"`
}

// FederatedLink is one federated identity of a user.
type FederatedLink struct {
	IdPAlias       string
	ExternalUserID string
}

// DirectoryGroup is a group or org unit in a tenant's directory snapshot.
// ParentKeycloakGroupID is empty for a top-level group or unit.
type DirectoryGroup struct {
	KeycloakGroupID       string
	ParentKeycloakGroupID string
	Path                  string
	Name                  string
	MemberKeycloakUserIDs []string
}

// Binding is a tenant_identity_binding row: the tenant an (issuer,
// organization id) pair is bound to, and the IdP aliases bound to it.
type Binding struct {
	TenantID   uuid.UUID
	IdPAliases []string
	// TenantState is the bound tenant's tenants.state. A resolver refuses
	// every state but TenantStateActive, the zero value included (T17a), and
	// only after every other check, so a refused token never learns it.
	TenantState string
}

// TenantStateActive is the only tenants.state a resolver accepts. Onboarding
// moves a tenant from provisioning to active as its last step (T21).
const TenantStateActive = "active"

// TenantStateSuspended is the tenants.state an operator sets (ADR-016 D3); a
// resolver answers it with ErrTenantSuspended.
const TenantStateSuspended = "suspended"

// PrincipalRecord is a principals row as group sync recorded it, with the
// principal's group ids.
type PrincipalRecord struct {
	ID uuid.UUID
	// Kind is principals.kind.
	Kind    string
	Enabled bool
	// LinksKnown is false when federated_links is NULL: sync has not recorded
	// the user's links, which the resolver treats as unknown and refuses
	// (A.1 step 3, docs/data/identity.md).
	LinksKnown bool
	// FederatedIdPs are the identityProvider aliases of the user's federated
	// links. Empty with LinksKnown means synced, no federated identity.
	FederatedIdPs []string
	Groups        []uuid.UUID
}

// Errors a Store returns when a row is missing. A resolver refuses the token
// with ErrTenantUnresolved for either.
var (
	ErrNoBinding   = errors.New("identity: no tenant binding")
	ErrNoPrincipal = errors.New("identity: no principal")
)

// Store reads the platform's own identity rows (A.1 steps 3-4). An adapter's
// resolver calls it after validating the token; internal/identity/pgstore is
// the PostgreSQL implementation.
type Store interface {
	// Binding looks (issuer, orgID) up in tenant_identity_binding, with the
	// bound tenant's state. It returns ErrNoBinding for no row, and an error
	// for more than one.
	Binding(ctx context.Context, issuer, orgID string) (Binding, error)
	// Principal reads the principal whose IdP user id is subject, in tenantID
	// only. It returns ErrNoPrincipal for no row.
	Principal(ctx context.Context, tenantID uuid.UUID, subject string) (PrincipalRecord, error)
}

// TenantGroupPrefix is the path prefix of every group of a tenant in the
// directory: groups sit at /t/<tenant_id>/... (D26). Group sync and /me both
// use it, so the layout is written down once.
func TenantGroupPrefix(tenantID uuid.UUID) string { return "/t/" + tenantID.String() + "/" }

// GroupPath is one group a principal belongs to, with the group's raw path as
// stored (it still carries TenantGroupPrefix).
type GroupPath struct {
	ID   uuid.UUID
	Path string
}

// GroupPathReader reads the paths of the groups a principal belongs to, in
// tenantID only, sorted by group id. It reads by principal, never by group id,
// so a caller cannot list groups it is not in. Paths are for display only
// (ADR-002 section 1.4): no authorization decision, ACL, cache key or metric
// may key on one. Only GetMe calls it; the forbidigo rules in .golangci.yml
// hold that. It is separate from Store so the resolver never sees paths.
//
// TODO(TODO-017): the I5 ACL compiler takes group uuids only; a test asserts
// it never reads groups.path or identity.GroupPath.
type GroupPathReader interface {
	GroupPaths(ctx context.Context, tenantID, principalID uuid.UUID) ([]GroupPath, error)
}

type ctxKey struct{}

// NewContext returns ctx carrying p. Only the two authentication middlewares
// call it: platform/auth with the principal its resolver returned, and
// platform/portalsession with the one its session row gave.
func NewContext(ctx context.Context, p Principal) context.Context {
	return context.WithValue(ctx, ctxKey{}, p)
}

// FromContext returns the request's resolved principal, and false outside an
// authenticated request.
func FromContext(ctx context.Context) (Principal, bool) {
	p, ok := ctx.Value(ctxKey{}).(Principal)
	return p, ok
}

// ErrClientConflict means EnsureHostClient found a Keycloak client under the
// requested clientId that the platform did not register (no registration
// marker) or whose configuration differs from the request. It is never
// adopted and never changed.
var ErrClientConflict = errors.New("host client: conflict")

// HostClientSpec is a host app's Keycloak client as the operator registers it
// (ADR-007 D1, D13): public, PKCE, organization an optional scope.
type HostClientSpec struct {
	ClientID    string
	DisplayName string
	// RedirectURIs and WebOrigins are exactly the lists the operator sent.
	RedirectURIs []string
	WebOrigins   []string
}

// HostClientAdmin creates host-app clients in the IdP. It is a port of its own
// so DirectoryAdmin's contract is unchanged; only the operator route calls it.
type HostClientAdmin interface {
	// EnsureHostClient creates the client, or adopts one an earlier attempt
	// created: a client with the platform marker and the requested
	// configuration. A client without the marker, or with another
	// configuration, is ErrClientConflict. It never deletes or changes a
	// client. Whether a request is a replay is the registry row's to say
	// (embedding_client_registry.registration_hash), not the client's.
	EnsureHostClient(ctx context.Context, spec HostClientSpec) error
}

// IntegrationClientSpec is a host backend's Keycloak client as the operator
// registers it (ADR-007 D4, D13): confidential, a service account,
// client_credentials only.
type IntegrationClientSpec struct {
	ClientID    string
	DisplayName string
}

// IntegrationClient is what EnsureIntegrationClient found or made.
type IntegrationClient struct {
	// ServiceAccountUserID is the Keycloak id of the client's service account.
	ServiceAccountUserID string
	// Secret is the client secret, set only when this call created the
	// client; an adopted client's secret is never read.
	Secret string
}

// IntegrationClientAdmin creates a host backend's client and binds its service
// account to one tenant. Only the operator route calls it. The Keycloak
// adapter implements it next to HostClientAdmin.
type IntegrationClientAdmin interface {
	// EnsureIntegrationClient creates the client, or adopts one an earlier
	// attempt created (marker and requested configuration). Otherwise
	// ErrClientConflict. It never deletes or changes a client.
	EnsureIntegrationClient(ctx context.Context, spec IntegrationClientSpec) (IntegrationClient, error)
	// TenantOrgID returns the Keycloak organization id of the tenant's
	// organization, or ErrNotFound. It changes nothing.
	TenantOrgID(ctx context.Context, tenantID uuid.UUID) (string, error)
	// TenantGroupIDs returns the Keycloak ids of the groups at the given paths,
	// each of which must be a group under /t/<tenant_id>/; ErrNotFound if any is
	// missing or outside the tenant. It changes nothing.
	TenantGroupIDs(ctx context.Context, tenantID uuid.UUID, paths []string) ([]string, error)
	// HasForeignMembership reports whether the user is a member of an
	// organization other than orgID, or of a group under another tenant's
	// /t/<tenant_id> subtree.
	HasForeignMembership(ctx context.Context, tenantID uuid.UUID, orgID, kcUserID string) (bool, error)
	// BindServiceAccount adds the user to the organization and to each
	// Keycloak group. Idempotent: an existing membership is success.
	BindServiceAccount(ctx context.Context, kcUserID, orgID string, kcGroupIDs []string) error
}
