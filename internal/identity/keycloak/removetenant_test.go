package keycloak

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TICK-1523 (ADR-018 D4 step 2, D7): CheckTenantRemoval and RemoveTenant.

const (
	rmOrg    = "org-a"
	rmDomain = "tenant-a.test"
	rmGroup  = "g-root"
)

//nolint:gochecknoglobals // read-only test fixtures
var (
	rmCreated = time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	rmTenant  = dirTenantA
	rmIdP     = TenantIdPAlias(dirTenantA)
	rmInput   = TenantRemoval{TenantID: dirTenantA, CreatedAt: rmCreated, Domains: []string{rmDomain}}
)

// removalRegistry answers TenantOwnsEmailDomain; everything else is noRegistry.
type removalRegistry struct {
	noRegistry
	owns func(tenant uuid.UUID, domain string) (bool, error)
}

func (r removalRegistry) TenantOwnsEmailDomain(_ context.Context, tenant uuid.UUID, domain string) (bool, error) {
	return r.owns(tenant, domain)
}

func ownsDomainA(tenant uuid.UUID, domain string) (bool, error) {
	return tenant == rmTenant && domain == rmDomain, nil
}

type removalFx struct {
	kc    *removalKC
	d     *Directory
	spans *tracetest.InMemoryExporter
	logs  *bytes.Buffer
}

// newRemoval is a setup that failed halfway: the organization, the linked and
// enabled IdP and the group exist, and no account yet.
func newRemoval(t *testing.T, opts ...func(*DirectoryConfig)) removalFx {
	t.Helper()
	kc, url := newRemovalKC(t)
	kc.orgs[rmOrg] = &fakeOrg{alias: "t-" + rmTenant.String(), domains: []string{rmDomain}}
	kc.idps[rmIdP] = &fakeIdPObj{enabled: true, orgs: []string{rmOrg}, secret: "**********"}
	kc.groups[rootPath(rmTenant)] = rmGroup
	kc.groups[rootPath(rmTenant)+"/admins"] = "g-admins"
	logs := &bytes.Buffer{}
	d, spans := directoryFor(t, url, append([]func(*DirectoryConfig){withOnboarding, func(c *DirectoryConfig) {
		c.Registry = removalRegistry{owns: ownsDomainA}
		c.Logger = slog.New(slog.NewJSONHandler(logs, nil))
	}}, opts...)...)
	d.settle = time.Millisecond
	return removalFx{kc: kc, d: d, spans: spans, logs: logs}
}

// signedIn adds an account that signed in through the tenant's IdP.
func (f removalFx) signedIn(id string) *fakeAccount {
	u := &fakeAccount{
		id: id, username: id + "@" + rmDomain, email: id + "@" + rmDomain, created: rmCreated.Add(time.Hour),
		links: []string{rmIdP}, realmRoles: []string{"default-roles-nava"}, groups: []string{rootPath(rmTenant) + "/admins"},
	}
	f.kc.users[id] = u
	f.kc.orgs[rmOrg].members = append(f.kc.orgs[rmOrg].members, id)
	return u
}

// halfway adds an account of a sign-in that stopped before its link was made.
func (f removalFx) halfway(id string) *fakeAccount {
	u := &fakeAccount{id: id, username: id + "@" + rmDomain, email: id + "@" + rmDomain, created: rmCreated.Add(time.Hour), realmRoles: []string{"default-roles-nava"}}
	f.kc.users[id] = u
	return u
}

func (f removalFx) writes() []string {
	f.kc.mu.Lock()
	defer f.kc.mu.Unlock()
	return slices.DeleteFunc(slices.Clone(f.kc.calls), func(c string) bool { return strings.HasPrefix(c, "GET ") })
}

func (f removalFx) deletes() []string {
	return slices.DeleteFunc(f.writes(), func(c string) bool { return !strings.HasPrefix(c, "DELETE ") })
}

func (f removalFx) requireGone(t *testing.T) {
	t.Helper()
	if len(f.kc.orgs)+len(f.kc.idps)+len(f.kc.groups) != 0 {
		t.Errorf("left behind: orgs %v idps %v groups %v", f.kc.orgs, f.kc.idps, f.kc.groups)
	}
}

func plainError(t *testing.T, err error) {
	t.Helper()
	if err == nil || errors.Is(err, ErrRemovalConflict) || errors.Is(err, identity.ErrNotFound) || errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("err = %v, want an ordinary error", err)
	}
}

// ---- the account rule (D7) -------------------------------------------------

func TestAccountRule(t *testing.T) {
	t.Parallel()
	scope := removalScope{tenantID: rmTenant, orgID: rmOrg, createdAt: rmCreated, defaultRole: "default-roles-nava"}
	other := "/t/00000000-0000-4000-8000-0000000000b1"
	proof1 := func() accountFacts {
		return accountFacts{
			email: "a@elsewhere.test", created: rmCreated.Add(-time.Hour), links: []string{rmIdP},
			realmRoles: []string{"default-roles-nava"}, groups: []string{rootPath(rmTenant), rootPath(rmTenant) + "/admins"}, orgIDs: []string{rmOrg},
		}
	}
	proof2 := func() accountFacts {
		return accountFacts{email: "a@" + rmDomain, ownedDomain: rmDomain, created: rmCreated.Add(time.Millisecond), realmRoles: []string{"default-roles-nava"}}
	}
	cases := []struct {
		name   string
		base   func() accountFacts
		change func(*accountFacts)
		remove bool
	}{
		{"proof 1: signed in", proof1, func(*accountFacts) {}, true},
		{"proof 1: no group, role or organization at all", proof1, func(f *accountFacts) { f.groups, f.realmRoles, f.orgIDs = nil, nil, nil }, true},
		{"proof 1: a second link", proof1, func(f *accountFacts) { f.links = append(f.links, "idp-other") }, false},
		{"proof 1: the link is another IdP's", proof1, func(f *accountFacts) { f.links = []string{"idp-other"} }, false},
		{"proof 1 gone, proof 2 absent: no link", proof1, func(f *accountFacts) { f.links = nil }, false},

		{"proof 2: stopped halfway", proof2, func(*accountFacts) {}, true},
		{"proof 2: upper-case email", proof2, func(f *accountFacts) { f.email = "A@TENANT-A.TEST" }, true},
		{"proof 2: another IdP's link", proof2, func(f *accountFacts) { f.links = []string{"idp-other"} }, false},
		{"proof 2: domain not owned", proof2, func(f *accountFacts) { f.ownedDomain = "" }, false},
		{"proof 2: sub-domain", proof2, func(f *accountFacts) { f.email = "a@sub." + rmDomain }, false},
		{"proof 2: longer domain", proof2, func(f *accountFacts) { f.email = "a@" + rmDomain + ".au" }, false},
		{"proof 2: owned domain before the last @", proof2, func(f *accountFacts) { f.email = `"a@` + rmDomain + `"@evil.test` }, false},
		{"proof 2: no email", proof2, func(f *accountFacts) { f.email = "" }, false},
		{"proof 2: no email and no owned domain", proof2, func(f *accountFacts) { f.email, f.ownedDomain = "", "" }, false},
		{"proof 2: nothing after the @", proof2, func(f *accountFacts) { f.email, f.ownedDomain = "a@", "" }, false},
		{"proof 2: created at the same instant", proof2, func(f *accountFacts) { f.created = rmCreated }, false},
		{"proof 2: created before", proof2, func(f *accountFacts) { f.created = rmCreated.Add(-time.Millisecond) }, false},
		{"proof 2: creation time missing", proof2, func(f *accountFacts) { f.created = time.UnixMilli(0) }, false},
	}
	for _, p := range []struct {
		name string
		base func() accountFacts
	}{{"proof 1", proof1}, {"proof 2", proof2}} {
		for _, tie := range []struct {
			name   string
			change func(*accountFacts)
		}{
			{"service account", func(f *accountFacts) { f.serviceAccount = true }},
			{"credential", func(f *accountFacts) { f.credentials = 1 }},
			{"realm role", func(f *accountFacts) { f.realmRoles = append(f.realmRoles, "tenant-admin") }},
			{"another realm's default role", func(f *accountFacts) { f.realmRoles = []string{"default-roles-other"} }},
			{"client role", func(f *accountFacts) { f.clientRoles = []string{"realm-management"} }},
			{"another tenant's group", func(f *accountFacts) { f.groups = append(f.groups, other) }},
			{"a group outside /t", func(f *accountFacts) { f.groups = append(f.groups, "/staff") }},
			{"a group whose path extends the tenant id", func(f *accountFacts) { f.groups = append(f.groups, rootPath(rmTenant)+"x") }},
			{"another organization", func(f *accountFacts) { f.orgIDs = append(f.orgIDs, "org-b") }},
		} {
			cases = append(cases, struct {
				name   string
				base   func() accountFacts
				change func(*accountFacts)
				remove bool
			}{p.name + " with a tie: " + tie.name, p.base, tie.change, false})
		}
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			f := c.base()
			c.change(&f)
			if why := keepReason(scope, f); (why == "") != c.remove {
				t.Errorf("keepReason = %q, want delete = %v", why, c.remove)
			}
		})
	}
	// With the organization already gone, any organization is another one.
	gone := scope
	gone.orgID = ""
	f := proof1()
	f.orgIDs = []string{""}
	if keepReason(gone, f) == "" {
		t.Error("an unnamed organization matched a missing one")
	}
}

// ---- input -----------------------------------------------------------------

func TestTenantRemovalRefusesBadInputBeforeAnyCall(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(*TenantRemoval){
		"nil tenant":       func(r *TenantRemoval) { r.TenantID = uuid.Nil },
		"zero created at":  func(r *TenantRemoval) { r.CreatedAt = time.Time{} },
		"empty domain":     func(r *TenantRemoval) { r.Domains = []string{""} },
		"malformed domain": func(r *TenantRemoval) { r.Domains = []string{rmDomain, "a.test&x=1"} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRemoval(t)
			in := rmInput
			change(&in)
			if err := f.d.CheckTenantRemoval(t.Context(), in); !errors.Is(err, identity.ErrInvalidInput) {
				t.Errorf("CheckTenantRemoval = %v", err)
			}
			if _, err := f.d.RemoveTenant(t.Context(), in); !errors.Is(err, identity.ErrInvalidInput) {
				t.Errorf("RemoveTenant = %v", err)
			}
			if len(f.kc.calls) != 0 {
				t.Errorf("calls = %v, want none", f.kc.calls)
			}
		})
	}
	t.Run("empty idp alias", func(t *testing.T) {
		t.Parallel()
		f := newRemoval(t)
		if _, err := f.d.linkedAccounts(t.Context(), ""); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("err = %v", err)
		}
		if len(f.kc.calls) != 0 {
			t.Errorf("calls = %v, want none", f.kc.calls)
		}
	})
	t.Run("no onboarding account", func(t *testing.T) {
		t.Parallel()
		f := newRemoval(t, func(c *DirectoryConfig) { c.Onboarding = nil })
		if err := f.d.CheckTenantRemoval(t.Context(), rmInput); !errors.Is(err, ErrOnboardingDisabled) {
			t.Errorf("CheckTenantRemoval = %v", err)
		}
		if _, err := f.d.RemoveTenant(t.Context(), rmInput); !errors.Is(err, ErrOnboardingDisabled) {
			t.Errorf("RemoveTenant = %v", err)
		}
		if len(f.kc.calls) != 0 {
			t.Errorf("calls = %v, want none", f.kc.calls)
		}
	})
}

// ---- the steps -------------------------------------------------------------

func TestRemoveTenantRemovesEverythingInOrder(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.signedIn("u1")
	f.halfway("u2")
	f.halfway("u3").credentials = 1                     // someone else's: left
	f.halfway("u4").email = "x@" + rmDomain + ".au"     // not this domain: not even counted
	f.kc.orgs["org-b"] = &fakeOrg{alias: "t-neighbour"} // untouched
	rep, err := f.d.RemoveTenant(t.Context(), rmInput)
	if err != nil || rep != (RemovalReport{AccountsDeleted: 2, AccountsLeft: 1}) {
		t.Fatalf("RemoveTenant = %+v, %v", rep, err)
	}
	want := []string{
		"PUT /identity-provider/instances/" + rmIdP, "DELETE /users/u1", "DELETE /organizations/" + rmOrg,
		"DELETE /identity-provider/instances/" + rmIdP, "DELETE /groups/" + rmGroup, "DELETE /users/u2",
	}
	if got := f.writes(); !slices.Equal(got, want) {
		t.Errorf("writes = %v\nwant     %v", got, want)
	}
	if f.kc.users["u3"] == nil || f.kc.users["u4"] == nil || f.kc.orgs["org-b"] == nil {
		t.Error("an object of someone else was deleted")
	}
	delete(f.kc.orgs, "org-b")
	f.requireGone(t)

	// A repeat finds nothing and is nil.
	n := len(f.writes())
	rep, err = f.d.RemoveTenant(t.Context(), TenantRemoval{TenantID: rmTenant, CreatedAt: rmCreated})
	if err != nil || rep != (RemovalReport{}) || len(f.writes()) != n {
		t.Errorf("repeat = %+v, %v, %d writes", rep, err, len(f.writes())-n)
	}
}

// Keycloak's organization search matches a name or a domain, not the alias. Another
// tenant's organization in the answer is neither read as this tenant's nor
// deleted, whether or not the tenant's own is still there.
func TestRemoveTenantDeletesOnlyTheOrganizationWithItsAlias(t *testing.T) {
	t.Parallel()
	for _, own := range []bool{true, false} {
		f := newRemoval(t)
		f.kc.orgs["org-b"] = &fakeOrg{alias: "t-neighbour"}
		if !own {
			delete(f.kc.orgs, rmOrg)
			f.kc.idps[rmIdP].orgs = nil
		}
		f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
			if call != "GET /organizations" {
				return nil, false
			}
			found := []map[string]any{{"id": "org-b", "alias": "t-neighbour", "name": "t-" + rmTenant.String()}}
			if f.kc.orgs[rmOrg] != nil {
				found = append(found, map[string]any{"id": rmOrg, "alias": "t-" + rmTenant.String()})
			}
			a := jsonAnswer(found)
			return &a, false
		}
		if _, err := f.d.RemoveTenant(t.Context(), rmInput); err != nil {
			t.Errorf("own organization %v: RemoveTenant = %v", own, err)
		}
		if f.kc.orgs["org-b"] == nil || f.kc.orgs[rmOrg] != nil {
			t.Errorf("own organization %v: organizations left = %v, want only the neighbour's", own, f.kc.orgs)
		}
	}
}

// An organization renamed in Keycloak is found by the tenant's domain, whether
// or not its IdP is still there.
func TestRemoveTenantFindsARenamedOrganization(t *testing.T) {
	t.Parallel()
	for _, idp := range []bool{true, false} {
		f := newRemoval(t)
		f.kc.orgs[rmOrg].name = "Renamed"
		f.signedIn("u1")
		if !idp {
			delete(f.kc.idps, rmIdP)
			f.kc.users["u1"].links = nil
		}
		in := rmInput
		in.Domains = []string{"other.test", strings.ToUpper(rmDomain)}
		if err := f.d.CheckTenantRemoval(t.Context(), in); err != nil {
			t.Errorf("idp %v: CheckTenantRemoval = %v", idp, err)
		}
		if rep, err := f.d.RemoveTenant(t.Context(), in); err != nil || rep != (RemovalReport{AccountsDeleted: 1}) {
			t.Errorf("idp %v: RemoveTenant = %+v, %v, want 1 deleted", idp, rep, err)
		}
		f.requireGone(t)
	}
}

// Step 2g searches by domain too: an organization renamed after step 2a found
// it, and whose delete did nothing, is still there.
func TestRemoveTenantConfirmsARenamedOrganizationIsGone(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
		if call != "DELETE /organizations/"+rmOrg {
			return nil, false
		}
		f.kc.orgs[rmOrg].name = "Renamed"
		a := st(204)
		return &a, false
	}
	_, err := f.d.RemoveTenant(t.Context(), rmInput)
	plainError(t, err)
	if !strings.Contains(err.Error(), "organization is still there") {
		t.Errorf("err = %v, want the organization still there", err)
	}
}

// An organization that holds the tenant's domain under another alias is not
// the tenant's: it stays, and it does not count as "still there".
func TestRemoveTenantLeavesTheDomainsOtherOrganization(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	delete(f.kc.orgs, rmOrg)
	f.kc.idps[rmIdP].orgs = nil
	f.kc.orgs["org-b"] = &fakeOrg{alias: "t-neighbour", domains: []string{rmDomain}}
	if _, err := f.d.RemoveTenant(t.Context(), rmInput); err != nil {
		t.Errorf("RemoveTenant = %v", err)
	}
	if f.kc.orgs["org-b"] == nil {
		t.Error("another tenant's organization was deleted")
	}
}

// The IdP goes back as it was read, but for enabled.
func TestRemoveTenantDisablesTheIdPFirst(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.signedIn("u1").credentials = 1
	if _, err := f.d.RemoveTenant(t.Context(), rmInput); !errors.Is(err, ErrRemovalConflict) {
		t.Fatalf("err = %v, want ErrRemovalConflict", err)
	}
	if i := f.kc.idps[rmIdP]; i.enabled || i.secret != "**********" || !slices.Equal(i.orgs, []string{rmOrg}) {
		t.Errorf("idp = %+v, want disabled and otherwise unchanged", i)
	}
	put := slices.Index(f.kc.calls, "PUT /identity-provider/instances/"+rmIdP)
	if users := slices.Index(f.kc.calls, "GET /users"); put < 0 || users < put {
		t.Errorf("accounts read at %d, before the IdP was disabled at %d", users, put)
	}
}

func TestRemovalConflicts(t *testing.T) {
	t.Parallel()
	for name, seed := range map[string]func(removalFx){
		"linked account with a credential": func(f removalFx) { f.signedIn("u-tied").credentials = 1 },
		"member with no link, email elsewhere": func(f removalFx) {
			u := f.signedIn("u-tied")
			u.links, u.email = nil, "x@elsewhere.test"
		},
		"linked service account": func(f removalFx) { f.signedIn("u-tied").username = ServiceAccountUsernamePrefix + "x" },
		"linked, not a member, second organization": func(f removalFx) {
			f.signedIn("u-tied")
			f.kc.orgs[rmOrg].members = nil
			f.kc.orgs["org-b"] = &fakeOrg{alias: "t-b", members: []string{"u-tied"}}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRemoval(t)
			f.signedIn("u-clean")
			seed(f)
			if err := f.d.CheckTenantRemoval(t.Context(), rmInput); !errors.Is(err, ErrRemovalConflict) {
				t.Errorf("CheckTenantRemoval = %v", err)
			}
			if w := f.writes(); len(w) != 0 {
				t.Errorf("CheckTenantRemoval sent %v", w)
			}
			f.logs.Reset()
			rep, err := f.d.RemoveTenant(t.Context(), rmInput)
			if !errors.Is(err, ErrRemovalConflict) || rep != (RemovalReport{}) {
				t.Errorf("RemoveTenant = %+v, %v", rep, err)
			}
			if d := f.deletes(); len(d) != 0 {
				t.Errorf("deleted %v", d)
			}
			for _, want := range []string{`"level":"WARN"`, `"u-tied"`, rmTenant.String()} {
				if !strings.Contains(f.logs.String(), want) {
					t.Errorf("log %q lacks %s", f.logs, want)
				}
			}
			if strings.Contains(f.logs.String(), `"u-clean"`) {
				t.Errorf("log %q names an account that passes", f.logs)
			}
		})
	}
	t.Run("idp linked to another organization", func(t *testing.T) {
		t.Parallel()
		for _, gone := range []bool{false, true} {
			f := newRemoval(t)
			f.kc.idps[rmIdP].orgs = append(f.kc.idps[rmIdP].orgs, "org-b")
			if gone { // the tenant's own organization is already deleted
				delete(f.kc.orgs, rmOrg)
				f.kc.idps[rmIdP].orgs = []string{"org-b"}
			}
			if err := f.d.CheckTenantRemoval(t.Context(), rmInput); !errors.Is(err, ErrRemovalConflict) || len(f.writes()) != 0 {
				t.Errorf("CheckTenantRemoval = %v, writes %v", err, f.writes())
			}
			if _, err := f.d.RemoveTenant(t.Context(), rmInput); !errors.Is(err, ErrRemovalConflict) || len(f.deletes()) != 0 {
				t.Errorf("RemoveTenant = %v, deletes %v", err, f.deletes())
			}
		}
	})
}

// AR-030: the adapter never maps a role or touches a credential. The account
// rule reads both (ADR-018 D7) and sends nothing but GET to those routes.
func TestRemoveTenantOnlyReadsRolesAndCredentials(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.signedIn("u1")
	f.halfway("u2")
	f.halfway("u3").realmRoles = []string{"tenant-admin"}
	if err := f.d.CheckTenantRemoval(t.Context(), rmInput); err != nil {
		t.Fatal(err)
	}
	if _, err := f.d.RemoveTenant(t.Context(), rmInput); err != nil {
		t.Fatal(err)
	}
	reads := 0
	for _, c := range f.kc.calls {
		if strings.Contains(c, "role") || strings.Contains(c, "credential") {
			reads++
			if !strings.HasPrefix(c, "GET ") {
				t.Errorf("sent %s", c)
			}
		}
	}
	if reads == 0 {
		t.Error("no role or credential was read: nothing was checked")
	}
}

// An IdP linked elsewhere between 2a and its delete is kept.
func TestRemoveTenantChecksTheIdPLinksAgain(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
		if call == "DELETE /organizations/"+rmOrg {
			f.kc.idps[rmIdP].orgs = append(f.kc.idps[rmIdP].orgs, "org-b")
		}
		return nil, false
	}
	if _, err := f.d.RemoveTenant(t.Context(), rmInput); !errors.Is(err, ErrRemovalConflict) || f.kc.idps[rmIdP] == nil {
		t.Errorf("err = %v, idp kept = %v", err, f.kc.idps[rmIdP] != nil)
	}
}

func TestCheckTenantRemovalPasses(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.signedIn("u1")
	if err := f.d.CheckTenantRemoval(t.Context(), rmInput); err != nil || len(f.writes()) != 0 {
		t.Errorf("CheckTenantRemoval = %v, writes %v", err, f.writes())
	}
	if !f.kc.idps[rmIdP].enabled {
		t.Error("the check disabled the IdP")
	}
}

// Re-check: a tie gained between 2a and the delete keeps the account.
func TestRemoveTenantChecksAgainBeforeEachDelete(t *testing.T) {
	t.Parallel()
	for name, tie := range map[string]func(*fakeAccount){
		"credential":      func(u *fakeAccount) { u.credentials = 1 },
		"group elsewhere": func(u *fakeAccount) { u.groups = append(u.groups, "/t/other") },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRemoval(t)
			f.signedIn("u1")
			f.signedIn("u2")
			f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
				if call == "DELETE /users/u1" { // u2 passed 2a; it changes now
					tie(f.kc.users["u2"])
				}
				return nil, false
			}
			rep, err := f.d.RemoveTenant(t.Context(), rmInput)
			if !errors.Is(err, ErrRemovalConflict) || rep.AccountsDeleted != 1 {
				t.Fatalf("RemoveTenant = %+v, %v", rep, err)
			}
			if f.kc.users["u2"] == nil || f.kc.orgs[rmOrg] == nil {
				t.Error("deleted past a conflict")
			}
		})
	}
}

// The registry is asked every time the rule runs: a domain freed between two
// checks no longer proves anything.
func TestRemoveTenantAsksTheRegistryEveryTime(t *testing.T) {
	t.Parallel()
	asked := 0
	f := newRemoval(t, func(c *DirectoryConfig) {
		c.Registry = removalRegistry{owns: func(uuid.UUID, string) (bool, error) { asked++; return asked == 1, nil }}
	})
	u := f.signedIn("u1") // a member with no link: proof 2 only
	u.links = nil
	if _, err := f.d.RemoveTenant(t.Context(), rmInput); !errors.Is(err, ErrRemovalConflict) || f.kc.users["u1"] == nil {
		t.Errorf("err = %v after %d questions, want ErrRemovalConflict and the account kept", err, asked)
	}
}

// CI-11's half: a repeat after the domain was freed deletes no one.
func TestRemoveTenantLeavesAccountsOfAFreedDomain(t *testing.T) {
	t.Parallel()
	for name, in := range map[string]TenantRemoval{
		"no domains":                  {TenantID: rmTenant, CreatedAt: rmCreated},
		"domain now another tenant's": rmInput,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRemoval(t, func(c *DirectoryConfig) {
				c.Registry = removalRegistry{owns: func(tenant uuid.UUID, _ string) (bool, error) { return tenant != rmTenant, nil }}
			})
			f.halfway("u-b")
			rep, err := f.d.RemoveTenant(t.Context(), in)
			if err != nil || rep.AccountsDeleted != 0 || rep.AccountsLeft != len(in.Domains) || f.kc.users["u-b"] == nil {
				t.Errorf("RemoveTenant = %+v, %v", rep, err)
			}
		})
	}
}

// ---- failures --------------------------------------------------------------

func TestRemoveTenantUnreadableFactIsNeverAPass(t *testing.T) {
	t.Parallel()
	facts := []string{"/users/u1", "/users/u1/federated-identity", "/users/u1/credentials", "/users/u1/role-mappings", "/users/u1/groups", "/organizations/members/u1/organizations"}
	answers := map[string]kcAnswer{
		"403": st(403), "500": st(500), "proxy 404": proxy404(), "null": ok(`null`), "wrong shape": ok(`"x"`), "html": ok(`<html>`),
	}
	for _, path := range facts {
		for name, a := range answers {
			for _, found := range []string{"linked", "domain"} {
				t.Run(path+" "+name+" "+found, func(t *testing.T) {
					t.Parallel()
					f := newRemoval(t)
					if found == "linked" {
						f.signedIn("u1")
					} else {
						f.halfway("u1")
					}
					f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
						if call == "GET "+path {
							return &a, false
						}
						return nil, false
					}
					if found == "linked" {
						plainError(t, f.d.CheckTenantRemoval(t.Context(), rmInput))
					}
					_, err := f.d.RemoveTenant(t.Context(), rmInput)
					plainError(t, err)
					if slices.Contains(f.deletes(), "DELETE /users/u1") {
						t.Error("the account was deleted")
					}
				})
			}
		}
	}
	t.Run("the user read names another account", func(t *testing.T) {
		t.Parallel()
		f := newRemoval(t)
		f.signedIn("u1")
		f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
			if call == "GET /users/u1" {
				return &kcAnswer{status: 200, body: `{"id":"u9"}`}, false
			}
			return nil, false
		}
		_, err := f.d.RemoveTenant(t.Context(), rmInput)
		plainError(t, err)
	})
	for name, regErr := range map[string]error{"registry error": errors.New("db down"), "registry not found": ErrRegistryNotFound} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			f := newRemoval(t, func(c *DirectoryConfig) {
				c.Registry = removalRegistry{owns: func(uuid.UUID, string) (bool, error) { return true, regErr }}
			})
			f.halfway("u1")
			_, err := f.d.RemoveTenant(t.Context(), rmInput)
			plainError(t, err)
			if f.kc.users["u1"] == nil {
				t.Error("the account was deleted")
			}
		})
	}
}

func TestRemoveTenantStopsAfterFiveRounds(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.signedIn("u0")
	n := 0
	f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
		if strings.HasPrefix(call, "DELETE /users/") {
			n++
			f.signedIn(fmt.Sprintf("u%d", n))
		}
		return nil, false
	}
	rep, err := f.d.RemoveTenant(t.Context(), rmInput)
	plainError(t, err)
	if rep.AccountsDeleted != 5 || n != 5 || f.kc.orgs[rmOrg] == nil {
		t.Errorf("deleted %d in %d rounds, organization kept = %v; want 5, 5, true", rep.AccountsDeleted, n, f.kc.orgs[rmOrg] != nil)
	}
}

// Every Keycloak call fails once, before and after it took effect: an error
// each time, and a second call finishes.
func TestRemoveTenantResumesAfterAnyFailedCall(t *testing.T) {
	t.Parallel()
	seed := func(t *testing.T) removalFx {
		f := newRemoval(t)
		f.signedIn("u1")
		f.halfway("u2")
		return f
	}
	clean := seed(t)
	if _, err := clean.d.RemoveTenant(t.Context(), rmInput); err != nil {
		t.Fatal(err)
	}
	calls := clean.kc.calls
	if len(calls) < 20 {
		t.Fatalf("only %d calls: %v", len(calls), calls)
	}
	for i, name := range calls {
		for _, applied := range []bool{false, true} {
			t.Run(fmt.Sprintf("%d %s applied=%v", i, name, applied), func(t *testing.T) {
				t.Parallel()
				f := seed(t)
				f.kc.before = func(n int, _ string) (*kcAnswer, bool) {
					if n == i {
						return &kcAnswer{status: http.StatusServiceUnavailable}, applied
					}
					return nil, false
				}
				_, err := f.d.RemoveTenant(t.Context(), rmInput)
				plainError(t, err)
				if _, err := f.d.RemoveTenant(t.Context(), rmInput); err != nil {
					t.Fatalf("second call: %v", err)
				}
				f.requireGone(t)
				if len(f.kc.users) != 0 {
					t.Errorf("accounts left: %v", f.kc.users)
				}
			})
		}
	}
}

func TestRemoveTenantReadsEveryPageBeforeTheFirstDelete(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	for i := range 250 {
		f.signedIn(fmt.Sprintf("u%03d", i))
	}
	rep, err := f.d.RemoveTenant(t.Context(), rmInput)
	if err != nil || rep.AccountsDeleted != 250 {
		t.Fatalf("RemoveTenant = %+v, %v", rep, err)
	}
	first := slices.IndexFunc(f.kc.calls, func(c string) bool { return strings.HasPrefix(c, "DELETE ") })
	for i := range 250 {
		if !slices.Contains(f.kc.calls[:first], fmt.Sprintf("GET /users/u%03d/credentials", i)) {
			t.Fatalf("u%03d was not checked before the first delete", i)
		}
	}
}

// Something someone else deleted meanwhile is success, but only on Keycloak's
// own 404.
func TestRemoveTenantAlreadyGone(t *testing.T) {
	t.Parallel()
	idpPath := "/identity-provider/instances/" + rmIdP
	for _, target := range []string{"DELETE /users/u1", "DELETE /organizations/" + rmOrg, "DELETE " + idpPath, "DELETE /groups/" + rmGroup, "DELETE /users/u2", "PUT " + idpPath} {
		seed := func(t *testing.T) removalFx {
			f := newRemoval(t)
			f.signedIn("u1")
			f.halfway("u2")
			return f
		}
		t.Run(target+" keycloak 404", func(t *testing.T) {
			t.Parallel()
			f := seed(t)
			path := target[strings.Index(target, "/"):]
			body := kcNotFoundBody(path)
			if strings.HasPrefix(path, "/organizations/") {
				body = `{"errorMessage":"Organization not found."}`
			}
			done := false
			f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
				if call != target || done {
					return nil, false
				}
				done = true
				if strings.HasPrefix(target, "PUT") {
					delete(f.kc.idps, rmIdP)
				}
				return &kcAnswer{status: 404, body: body}, !strings.HasPrefix(target, "PUT")
			}
			if _, err := f.d.RemoveTenant(t.Context(), rmInput); err != nil || !done {
				t.Fatalf("err = %v, reached = %v", err, done)
			}
			f.requireGone(t)
		})
		t.Run(target+" proxy 404", func(t *testing.T) {
			t.Parallel()
			f := seed(t)
			f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
				if call == target {
					a := proxy404()
					return &a, false
				}
				return nil, false
			}
			_, err := f.d.RemoveTenant(t.Context(), rmInput)
			plainError(t, err)
		})
	}
	t.Run("an account deleted between the list and its facts", func(t *testing.T) {
		t.Parallel()
		f := newRemoval(t)
		f.signedIn("u1")
		f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
			if call == "GET /users/u1" {
				delete(f.kc.users, "u1")
			}
			return nil, false
		}
		rep, err := f.d.RemoveTenant(t.Context(), rmInput)
		if err != nil || rep != (RemovalReport{}) {
			t.Errorf("RemoveTenant = %+v, %v", rep, err)
		}
	})
}

// 2g: a proxy's 404, or an object that is still there, is not "gone".
func TestRemoveTenantConfirmsEverythingIsGone(t *testing.T) {
	t.Parallel()
	idpGet, groupGet := "GET /identity-provider/instances/"+rmIdP, "GET /group-by-path"+rootPath(rmTenant)
	still := map[string]kcAnswer{
		"GET /organizations": ok(`[{"id":"org-z","alias":"t-` + rmTenant.String() + `"}]`),
		idpGet:               ok(`{"alias":"` + rmIdP + `"}`),
		groupGet:             ok(`{"id":"g","path":"` + rootPath(rmTenant) + `"}`),
	}
	for target, present := range still {
		for name, a := range map[string]kcAnswer{"still there": present, "proxy 404": proxy404(), "500": st(500)} {
			t.Run(target+" "+name, func(t *testing.T) {
				t.Parallel()
				f := newRemoval(t)
				deleted := false
				f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
					deleted = deleted || call == "DELETE /groups/"+rmGroup
					if deleted && call == target {
						return &a, false
					}
					return nil, false
				}
				_, err := f.d.RemoveTenant(t.Context(), rmInput)
				plainError(t, err)
			})
		}
	}
}

// An id from Keycloak that is no plain segment never reaches a path.
func TestRemoveTenantRefusesUnsafeIDs(t *testing.T) {
	t.Parallel()
	for _, id := range []string{"", ".", "..", "a/b", "a%2Fb", "a?x"} {
		f := newRemoval(t)
		f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
			if call == "GET /users" {
				return &kcAnswer{status: 200, body: fmt.Sprintf(`[{"id":%q}]`, id)}, false
			}
			return nil, false
		}
		_, err := f.d.RemoveTenant(t.Context(), rmInput)
		plainError(t, err)
		if d := f.deletes(); len(d) != 0 {
			t.Errorf("id %q: deleted %v", id, d)
		}
	}
}

func TestRemoveTenantStopsWaitingWhenCancelled(t *testing.T) {
	t.Parallel()
	f := newRemoval(t)
	f.d.settle = time.Hour
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	f.kc.before = func(_ int, call string) (*kcAnswer, bool) {
		if strings.HasPrefix(call, "DELETE /groups/") {
			time.AfterFunc(20*time.Millisecond, cancel)
		}
		return nil, false
	}
	if _, err := f.d.RemoveTenant(ctx, rmInput); !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

// ---- privacy ---------------------------------------------------------------

func TestRemoveTenantLeaksNoEmail(t *testing.T) {
	t.Parallel()
	run := func(t *testing.T, seed func(removalFx), hook func(removalFx, int, string) *kcAnswer) int {
		t.Helper()
		f := newRemoval(t)
		f.signedIn("u1").email = secretEmail
		f.halfway("u2").email = "carol.private2@" + rmDomain
		seed(f)
		if hook != nil {
			f.kc.before = func(n int, call string) (*kcAnswer, bool) { return hook(f, n, call), false }
		}
		checkErr := f.d.CheckTenantRemoval(t.Context(), rmInput)
		_, err := f.d.RemoveTenant(t.Context(), rmInput)
		out := []string{f.logs.String(), fmt.Sprint(err), fmt.Sprint(checkErr)}
		for _, s := range f.spans.GetSpans() {
			out = append(out, s.Name, s.Status.Description, fmt.Sprint(s.Attributes), fmt.Sprint(s.Events))
		}
		for _, o := range out {
			for _, bad := range []string{"carol", "%40", "@" + rmDomain} {
				if strings.Contains(strings.ToLower(o), bad) {
					t.Errorf("%q leaked in %q", bad, o)
				}
			}
		}
		if len(f.spans.GetSpans()) == 0 || f.logs.Len() == 0 {
			t.Error("no span or no log line: nothing was checked")
		}
		return len(f.kc.calls)
	}
	total := run(t, func(removalFx) {}, nil)
	run(t, func(f removalFx) { f.kc.users["u1"].credentials = 1 }, nil)
	run(t, func(f removalFx) { f.kc.users["u2"].credentials = 1 }, nil)
	for i := range total {
		run(t, func(removalFx) {}, func(_ removalFx, n int, _ string) *kcAnswer {
			if n == i {
				return &kcAnswer{status: 409, body: `{"errorMessage":"User exists with same email ` + secretEmail + `","error":"` + secretEmail + `"}`}
			}
			return nil
		})
	}
}
