package keycloak

// CheckTenantRemoval and RemoveTenant remove what a customer setup that failed
// halfway left in Keycloak: the organization, the IdP, the group and the
// accounts of people who signed in (ADR-018 D4 step 2, D7). Every name is
// derived from the tenant id. An account is deleted only when keepReason
// finds nothing against it, on facts read again just before the delete, so an
// account that could belong to someone else stays.
//
// Every call uses the onboarding account. No log line, error or span holds an
// email address: an account is named by its Keycloak id.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

const (
	// removalRounds bounds step 2b: accounts that keep appearing end the call.
	removalRounds = 5
	// removalSettleTime is step 2f's wait: a sign-in cut off by the deletes
	// may still be writing its account.
	removalSettleTime = time.Second
)

// ErrRemovalConflict is returned when an account linked to the tenant's IdP or
// a member of its organization fails the account rule, or the IdP is linked to
// another organization. That account is not deleted; the log names its
// Keycloak id. A person removes the tie in Keycloak, then the call is repeated.
var ErrRemovalConflict = errors.New("keycloak: tenant removal: an account or the idp is tied to something outside the tenant")

// TenantRemoval names the tenant to remove from Keycloak.
type TenantRemoval struct {
	TenantID uuid.UUID
	// CreatedAt is the tenants row's created_at: an account with no IdP link
	// must be younger (proof 2 of ADR-018 D7).
	CreatedAt time.Time
	// Domains are the email domains the tenant still owns, empty on a late
	// repeat. They only say what to search for: the organization (steps 0, 2a
	// and 2g) and leftover accounts (step 2f). Whether the tenant owns a domain
	// is asked of the Registry each time the rule runs.
	Domains []string
}

// RemovalReport is what a RemoveTenant call did, valid with a nil error or a
// non-nil one. AccountsLeft counts accounts found only by email domain that
// failed the account rule.
type RemovalReport struct{ AccountsDeleted, AccountsLeft int }

// CheckTenantRemoval is step 0 of ADR-018 D4: the checks RemoveTenant starts
// with, changing nothing. nil means RemoveTenant would start deleting.
func (d *Directory) CheckTenantRemoval(ctx context.Context, r TenantRemoval) error {
	domains, err := d.removalDomains(r)
	if err != nil {
		return err
	}
	_, err = d.checkRemoval(ctx, r, domains, false)
	return err
}

// RemoveTenant runs steps 2a to 2g of ADR-018 D4, in that order. nil means
// Keycloak confirmed that the organization, the IdP and the group are gone;
// AccountsLeft may still be above 0. ErrRemovalConflict needs a person. Any
// other error means "not finished, call again": what is already gone is not an
// error.
func (d *Directory) RemoveTenant(ctx context.Context, r TenantRemoval) (RemovalReport, error) {
	var rep RemovalReport
	domains, err := d.removalDomains(r)
	if err != nil {
		return rep, err
	}
	err = d.removeTenant(ctx, r, domains, &rep)
	d.log.InfoContext(ctx, "tenant removal from keycloak",
		slog.String("tenant_id", r.TenantID.String()), slog.Bool("finished", err == nil),
		slog.Int("accounts_deleted", rep.AccountsDeleted), slog.Int("accounts_left", rep.AccountsLeft))
	return rep, err
}

func (d *Directory) removeTenant(ctx context.Context, r TenantRemoval, domains []string, rep *RemovalReport) error {
	scope, err := d.checkRemoval(ctx, r, domains, true) // 2a
	if err != nil {
		return err
	}
	if err := d.deleteTenantAccounts(ctx, scope, rep); err != nil { // 2b
		return err
	}
	if scope.orgID != "" { // 2c
		if err := d.deleteObject(ctx, "/organizations/{id}", "/organizations/"+url.PathEscape(scope.orgID)); err != nil {
			return err
		}
	}
	if err := d.deleteIdP(ctx, scope); err != nil { // 2d
		return err
	}
	switch g, err := d.rootGroupAs(ctx, d.onboarding, r.TenantID); { // 2e
	case errors.Is(err, identity.ErrNotFound):
	case err != nil:
		return err
	case unsafeID(g.ID):
		return errors.New("keycloak: tenant removal: malformed group id")
	default:
		if err := d.deleteObject(ctx, "/groups/{id}", "/groups/"+url.PathEscape(g.ID)); err != nil {
			return err
		}
	}
	if err := d.sweepDomains(ctx, scope, domains, rep); err != nil { // 2f
		return err
	}
	return d.confirmRemoved(ctx, r.TenantID, domains) // 2g
}

// removalDomains checks the input before any call and returns the domains in
// lower case. A malformed domain is refused: the steps would search for it.
func (d *Directory) removalDomains(r TenantRemoval) ([]string, error) {
	if err := requireTenant(r.TenantID); err != nil {
		return nil, err
	}
	if r.CreatedAt.IsZero() {
		return nil, fmt.Errorf("%w: no creation time", identity.ErrInvalidInput)
	}
	domains := make([]string, 0, len(r.Domains))
	for _, dom := range r.Domains {
		dom = strings.ToLower(dom)
		if !domainRE.MatchString(dom) {
			return nil, fmt.Errorf("%w: domain", identity.ErrInvalidInput)
		}
		if !slices.Contains(domains, dom) {
			domains = append(domains, dom)
		}
	}
	if d.onboarding == nil {
		return nil, ErrOnboardingDisabled
	}
	return domains, nil
}

// ---- the account rule (ADR-018 D7) -----------------------------------------

// removalScope is what the account rule compares an account with.
type removalScope struct {
	tenantID  uuid.UUID
	orgID     string // "" when the organization is already gone
	createdAt time.Time
	// defaultRole is the realm role every account holds.
	defaultRole string
}

// accountFacts is everything the account rule needs to know about an account.
type accountFacts struct {
	serviceAccount bool
	email          string
	// ownedDomain is the email's domain when the Registry said the tenant
	// owns it, else "".
	ownedDomain string
	created     time.Time
	links       []string // IdP aliases
	credentials int
	realmRoles  []string
	clientRoles []string // clients the account holds a role of
	groups      []string // paths
	orgIDs      []string
}

// keepReason is the account rule: "" when the account may be deleted, else why
// it must stay. The account needs one proof that it came from this setup, and
// no tie to anything else. The reason holds no personal data.
func keepReason(s removalScope, f accountFacts) string {
	idp := TenantIdPAlias(s.tenantID)
	foreignOrg := func(id string) bool { return id == "" || id != s.orgID }
	switch {
	case f.serviceAccount:
		return "service account"
	case f.credentials > 0:
		return "has a credential"
	case len(f.clientRoles) > 0 || slices.ContainsFunc(f.realmRoles, func(r string) bool { return r != s.defaultRole }):
		return "has a role"
	case slices.ContainsFunc(f.groups, func(p string) bool { return !inTenant(s.tenantID, p) }):
		return "in a group outside the tenant"
	case slices.ContainsFunc(f.orgIDs, foreignOrg):
		return "in another organization"
	case slices.ContainsFunc(f.links, func(l string) bool { return l != idp }):
		return "linked to another identity provider"
	case len(f.links) > 0:
		return "" // proof 1: signed in through this tenant's IdP and no other
	}
	// Proof 2: a sign-in stopped before its link was made.
	dom := emailDomain(f.email)
	switch {
	case dom == "" || dom != f.ownedDomain:
		return "no link, and the email is in no domain the tenant owns"
	case !f.created.After(s.createdAt):
		return "no link, and not created after the tenant"
	}
	return ""
}

// emailDomain is what follows the last "@", in lower case, or "".
func emailDomain(email string) string {
	i := strings.LastIndex(email, "@")
	if i < 0 {
		return ""
	}
	return strings.ToLower(email[i+1:])
}

// readAccountFacts reads every fact of the account from Keycloak and the
// Registry. found is false when Keycloak says the account does not exist. A
// fact that cannot be read is an error.
func (d *Directory) readAccountFacts(ctx context.Context, s removalScope, id string) (f accountFacts, found bool, err error) {
	if unsafeID(id) {
		return f, false, errors.New("keycloak: tenant removal: malformed account id")
	}
	err = d.readKeycloakFacts(ctx, id, &f)
	if errors.Is(err, identity.ErrNotFound) {
		return f, false, nil
	}
	if err != nil {
		return f, false, err
	}
	if dom := emailDomain(f.email); dom != "" {
		owns, err := d.reg.TenantOwnsEmailDomain(ctx, s.tenantID, dom)
		if err != nil {
			return f, false, fmt.Errorf("keycloak: tenant removal: email domain: %w", err)
		}
		if owns {
			f.ownedDomain = dom
		}
	}
	return f, true, nil
}

func (d *Directory) readKeycloakFacts(ctx context.Context, id string, f *accountFacts) error {
	path := "/users/" + url.PathEscape(id)
	get := func(route string, v any) error {
		return d.api.getJSON(ctx, d.onboarding, "/users/{id}"+route, path+route, nil, v)
	}
	var u struct {
		kcUser
		CreatedTimestamp int64 `json:"createdTimestamp"`
	}
	if err := get("", &u); err != nil {
		return err
	}
	if u.ID != id {
		return errors.New("keycloak: tenant removal: another account answered")
	}
	f.email = u.Email
	f.created = time.UnixMilli(u.CreatedTimestamp)
	f.serviceAccount = strings.HasPrefix(u.Username, ServiceAccountUsernamePrefix)

	var links []kcFederated
	if err := get("/federated-identity", &links); err != nil {
		return err
	}
	for _, l := range links {
		f.links = append(f.links, l.IdentityProvider)
	}
	var creds []json.RawMessage
	if err := get("/credentials", &creds); err != nil {
		return err
	}
	f.credentials = len(creds)
	var roles struct {
		RealmMappings []struct {
			Name string `json:"name"`
		} `json:"realmMappings"`
		ClientMappings map[string]json.RawMessage `json:"clientMappings"`
	}
	if err := get("/role-mappings", &roles); err != nil {
		return err
	}
	for _, r := range roles.RealmMappings {
		f.realmRoles = append(f.realmRoles, r.Name)
	}
	f.clientRoles = slices.Collect(maps.Keys(roles.ClientMappings))
	groups, err := pages[kcGroup](ctx, d.api, d.onboarding, "/users/{id}/groups", path+"/groups", nil)
	if err != nil {
		return err
	}
	for _, g := range groups {
		f.groups = append(f.groups, g.Path)
	}
	var orgs []kcOrgRef
	if err := d.api.getJSON(ctx, d.onboarding, "/organizations/members/{id}/organizations",
		"/organizations/members/"+url.PathEscape(id)+"/organizations", nil, &orgs); err != nil {
		return err
	}
	for _, o := range orgs {
		f.orgIDs = append(f.orgIDs, o.ID)
	}
	return nil
}

// ---- the steps -------------------------------------------------------------

// checkRemoval is step 2a, and step 0 when disable is false: find the
// organization, disable the IdP so nobody starts a new sign-in, then check that
// the IdP is linked to no other organization and that every account linked to
// it, and every member, passes the account rule.
func (d *Directory) checkRemoval(ctx context.Context, r TenantRemoval, domains []string, disable bool) (removalScope, error) {
	s := removalScope{
		tenantID: r.TenantID, createdAt: r.CreatedAt,
		defaultRole: "default-roles-" + strings.ToLower(d.api.realm),
	}
	var err error
	if s.orgID, err = d.findTenantOrgID(ctx, r.TenantID, domains); err != nil {
		return s, err
	}
	if disable {
		if err := d.disableIdP(ctx, r.TenantID); err != nil {
			return s, err
		}
	}
	_, conflict, err := d.checkIdPLinks(ctx, s)
	if err != nil {
		return s, err
	}
	accounts, err := d.tenantAccounts(ctx, s)
	if err != nil {
		return s, err
	}
	// Every account is checked, so the log names all that need a person.
	for _, id := range accounts {
		f, found, err := d.readAccountFacts(ctx, s, id)
		if err != nil {
			return s, err
		}
		if !found {
			continue
		}
		if why := keepReason(s, f); why != "" {
			conflict = true
			d.warnAccountKept(ctx, s, id, why)
		}
	}
	if conflict {
		return s, ErrRemovalConflict
	}
	return s, nil
}

// checkIdPLinks reads the tenant's IdP and reports whether it exists and
// whether it is linked to an organization other than the tenant's.
func (d *Directory) checkIdPLinks(ctx context.Context, s removalScope) (exists, conflict bool, err error) {
	idp, err := d.readIdP(ctx, TenantIdPAlias(s.tenantID))
	if errors.Is(err, identity.ErrNotFound) {
		return false, false, nil
	}
	if err != nil {
		return false, false, err
	}
	for _, l := range idp.OrganizationLinks {
		if l.OrganizationID == "" || l.OrganizationID != s.orgID {
			conflict = true
			d.log.WarnContext(ctx, "tenant removal stopped: the idp is linked to another organization",
				slog.String("tenant_id", s.tenantID.String()), slog.String("organization_id", l.OrganizationID))
		}
	}
	return true, conflict, nil
}

// deleteIdP is step 2d. The links are read again just before the delete.
func (d *Directory) deleteIdP(ctx context.Context, s removalScope) error {
	exists, conflict, err := d.checkIdPLinks(ctx, s)
	switch {
	case err != nil:
		return err
	case conflict:
		return ErrRemovalConflict
	case !exists:
		return nil
	}
	return d.deleteObject(ctx, idpRoute, idpPath(s.tenantID))
}

func (d *Directory) warnAccountKept(ctx context.Context, s removalScope, id, why string) {
	d.log.WarnContext(ctx, "tenant removal stopped: an account is tied to something outside the tenant",
		slog.String("tenant_id", s.tenantID.String()), slog.String("keycloak_user_id", id), slog.String("reason", why))
}

// deleteTenantAccounts is step 2b: it deletes the linked accounts and the
// members until none is listed.
func (d *Directory) deleteTenantAccounts(ctx context.Context, s removalScope, rep *RemovalReport) error {
	for round := 0; ; round++ {
		accounts, err := d.tenantAccounts(ctx, s)
		if err != nil {
			return err
		}
		if len(accounts) == 0 {
			return nil
		}
		if round == removalRounds {
			return errors.New("keycloak: tenant removal: accounts keep appearing")
		}
		for _, id := range accounts {
			why, err := d.deleteAccount(ctx, s, id, rep)
			if err != nil {
				return err
			}
			if why != "" {
				d.warnAccountKept(ctx, s, id, why)
				return ErrRemovalConflict
			}
		}
	}
}

// sweepDomains is step 2f: accounts a sign-in stopped halfway left behind have
// no link and no organization, so they are found by email domain. One that
// fails the account rule may be someone else's: it is counted and left.
func (d *Directory) sweepDomains(ctx context.Context, s removalScope, domains []string, rep *RemovalReport) error {
	if len(domains) == 0 {
		return nil
	}
	wait := time.NewTimer(d.settle)
	defer wait.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("keycloak: tenant removal: %w", ctx.Err())
	case <-wait.C:
	}
	s.orgID = "" // deleted: any organization is another one now
	for _, dom := range domains {
		// Keycloak matches a part of the address, so "@a.test" also finds
		// "@a.test.au": keep exact matches only.
		found, err := d.listAccounts(ctx, "/users", "/users", url.Values{"email": {"@" + dom}})
		if err != nil {
			return err
		}
		for _, u := range found {
			if emailDomain(u.Email) != dom {
				continue
			}
			why, err := d.deleteAccount(ctx, s, u.ID, rep)
			if err != nil {
				return err
			}
			if why != "" {
				rep.AccountsLeft++
			}
		}
	}
	return nil
}

// deleteAccount applies the account rule to facts read now and deletes the
// account if it passes. keep is why it was not deleted, "" when it is gone.
func (d *Directory) deleteAccount(ctx context.Context, s removalScope, id string, rep *RemovalReport) (keep string, err error) {
	f, found, err := d.readAccountFacts(ctx, s, id)
	if err != nil || !found {
		return "", err
	}
	if why := keepReason(s, f); why != "" {
		return why, nil
	}
	if err := d.deleteObject(ctx, "/users/{id}", "/users/"+url.PathEscape(id)); err != nil {
		return "", err
	}
	rep.AccountsDeleted++
	return "", nil
}

// confirmRemoved is step 2g. "Gone" is Keycloak's own answer: no organization
// with the alias, and its "not found" for the IdP and the group.
func (d *Directory) confirmRemoved(ctx context.Context, tenantID uuid.UUID, domains []string) error {
	orgID, err := d.findTenantOrgID(ctx, tenantID, domains)
	if err != nil {
		return err
	}
	if orgID != "" {
		return errors.New("keycloak: tenant removal: the organization is still there")
	}
	if _, err := d.readIdP(ctx, TenantIdPAlias(tenantID)); !errors.Is(err, identity.ErrNotFound) {
		return stillThere("idp", err)
	}
	if _, err := d.rootGroupAs(ctx, d.onboarding, tenantID); !errors.Is(err, identity.ErrNotFound) {
		return stillThere("group", err)
	}
	return nil
}

func stillThere(what string, err error) error {
	if err != nil {
		return fmt.Errorf("keycloak: tenant removal: confirm the %s is gone: %w", what, err)
	}
	return fmt.Errorf("keycloak: tenant removal: the %s is still there", what)
}

// ---- Keycloak calls --------------------------------------------------------

const idpRoute = "/identity-provider/instances/{alias}"

func idpPath(tenantID uuid.UUID) string {
	return "/identity-provider/instances/" + url.PathEscape(TenantIdPAlias(tenantID))
}

// unsafeID reports whether an id cannot be one segment of an admin path.
func unsafeID(id string) bool {
	return id == "" || id == "." || id == ".." || strings.ContainsAny(id, "/?#%\\")
}

// findTenantOrgID finds the organization with exactly the alias t-<tenant id>,
// or "". Keycloak's exact search matches names and domains, never the alias.
// Setup gives the organization its alias as its name, so the first search finds
// it unless someone renamed it; the searches by domain then do. Only the alias
// says whose an organization is: one that holds a domain under another alias is
// not the tenant's.
//
// Known limit: with no domains, a renamed organization is not found. That is
// acceptable, because the tenant's domains are freed only after a removal that
// searched by them has succeeded.
func (d *Directory) findTenantOrgID(ctx context.Context, tenantID uuid.UUID, domains []string) (string, error) {
	alias := "t-" + tenantID.String()
	for _, search := range append([]string{alias}, domains...) {
		orgs, err := pages[kcOrg](ctx, d.api, d.onboarding, "/organizations", "/organizations",
			url.Values{"search": {search}, "exact": {"true"}})
		if err != nil {
			return "", err
		}
		for _, o := range orgs {
			if o.Alias != alias {
				continue
			}
			if unsafeID(o.ID) {
				return "", errors.New("keycloak: tenant removal: malformed organization id")
			}
			return o.ID, nil
		}
	}
	return "", nil
}

// disableIdP writes the tenant's IdP back as it was read, but for enabled.
// Keycloak masks the client secret in the read and keeps the stored one when
// the mask comes back. A missing IdP is not an error.
func (d *Directory) disableIdP(ctx context.Context, tenantID uuid.UUID) error {
	var raw map[string]any
	err := d.api.getJSON(ctx, d.onboarding, idpRoute, idpPath(tenantID), nil, &raw)
	if errors.Is(err, identity.ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	if raw["alias"] != TenantIdPAlias(tenantID) {
		return errors.New("keycloak: tenant removal: another idp answered")
	}
	if raw["enabled"] == false {
		return nil
	}
	raw["enabled"] = false
	_, err = d.api.do(ctx, d.onboarding, http.MethodPut, idpRoute, idpPath(tenantID), nil, raw, http.StatusNoContent)
	if errors.Is(err, identity.ErrNotFound) {
		return nil
	}
	return err
}

// deleteObject deletes one object. Keycloak's own "not found" is success.
func (d *Directory) deleteObject(ctx context.Context, route, path string) error {
	_, err := d.api.do(ctx, d.onboarding, http.MethodDelete, route, path, nil, nil, http.StatusNoContent)
	if errors.Is(err, identity.ErrNotFound) {
		return nil
	}
	return err
}

// tenantAccounts lists the ids of the accounts linked to the tenant's IdP and
// of the members of its organization, each once.
func (d *Directory) tenantAccounts(ctx context.Context, s removalScope) ([]string, error) {
	accounts, err := d.linkedAccounts(ctx, TenantIdPAlias(s.tenantID))
	if err != nil {
		return nil, err
	}
	if s.orgID != "" {
		members, err := d.listAccounts(ctx, "/organizations/{id}/members", "/organizations/"+url.PathEscape(s.orgID)+"/members", nil)
		if err != nil && !errors.Is(err, identity.ErrNotFound) {
			return nil, err
		}
		accounts = append(accounts, members...)
	}
	ids := make([]string, 0, len(accounts))
	for _, u := range accounts {
		ids = append(ids, u.ID)
	}
	slices.Sort(ids)
	return slices.Compact(ids), nil
}

// linkedAccounts lists every account linked to the IdP. An empty alias is
// refused before any call: Keycloak would answer it with every account.
func (d *Directory) linkedAccounts(ctx context.Context, idpAlias string) ([]kcUser, error) {
	if idpAlias == "" {
		return nil, fmt.Errorf("%w: idp alias", identity.ErrInvalidInput)
	}
	return d.listAccounts(ctx, "/users", "/users", url.Values{"idpAlias": {idpAlias}})
}

// listAccounts reads every page of an account list.
func (d *Directory) listAccounts(ctx context.Context, route, path string, query url.Values) ([]kcUser, error) {
	return pages[kcUser](ctx, d.api, d.onboarding, route, path, query)
}
