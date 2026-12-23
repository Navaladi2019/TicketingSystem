//go:build identitystack

package identitystack

// TICK-1523 (ADR-018 D4 step 2, D7): Directory.CheckTenantRemoval and
// RemoveTenant against the real realm `nava`: CI-4 (a live neighbour is
// untouched), CI-5 (no account tied elsewhere is deleted) and this half of
// CI-11 (a repeat never touches the people of the tenant that has the domain
// now). Every tie is made as the master admin; every read and delete under
// test is made by the onboarding account.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

const removalPass = "dev-only-removal"

// removalSpec is a spec pointIdPAt accepts, as onboarding pins it.
func removalSpec(context.Context, uuid.UUID) (keycloak.IdPSpec, error) {
	spec, err := oidcSpec(context.Background(), uuid.Nil)
	spec.Config["validateSignature"], spec.Config["useJwksUrl"] = "true", "true"
	spec.Config["jwksUrl"] = "https://idp-tenant-a.example.com/realms/idp-tenant-a/protocol/openid-connect/certs"
	return spec, err
}

// removalTenant is a tenant's Keycloak side, with its own IdP realm.
type removalTenant struct {
	id     uuid.UUID
	org    string
	idp    string // alias
	realm  string // the company's own IdP
	domain string
	in     keycloak.TenantRemoval
}

// setUpTenant creates what a setup has made by the time it binds: the
// organization, the linked IdP and the groups. person@domain can sign in.
func setUpTenant(t *testing.T, d *keycloak.Directory, domain, person string) removalTenant {
	t.Helper()
	id := uuid.New()
	rt := removalTenant{id: id, idp: keycloak.TenantIdPAlias(id), realm: "rm-" + id.String()[:8], domain: domain}
	rt.in = keycloak.TenantRemoval{TenantID: id, CreatedAt: time.Now().Add(-time.Minute), Domains: []string{domain}}
	createIdPRealm(t, rt.realm, person+"@"+domain, removalPass)
	cleanupTenantOrg(t, id, onboard.Alias(id))
	t.Cleanup(func() {
		if g, ok := groupByPath(t, "/t/"+id.String()); ok {
			adminRealm(t, "nava", http.MethodDelete, "/groups/"+g, nil)
		}
	})
	var err error
	if rt.org, err = d.CreateTenantOrg(t.Context(), id, onboard.Alias(id), []string{domain}); err != nil {
		t.Fatalf("CreateTenantOrg: %v", err)
	}
	pointIdPAt(t, rt.idp, rt.realm)
	if _, err := d.EnsureAdminGroup(t.Context(), id); err != nil {
		t.Fatalf("EnsureAdminGroup: %v", err)
	}
	return rt
}

func (rt removalTenant) signIn(t *testing.T, person string) string {
	t.Helper()
	email := person + "@" + rt.domain
	deleteUserAfter(t, email)
	brokeredSignIn(t, rt.idp, email, removalPass)
	id := kcUserByEmail(t, email)
	if id == "" {
		t.Fatalf("%s has no account after signing in", person)
	}
	return id
}

func groupByPath(t *testing.T, path string) (string, bool) {
	t.Helper()
	code, b := adminRealm(t, "nava", http.MethodGet, "/group-by-path"+path, nil)
	var g struct{ ID string }
	_ = json.Unmarshal(b, &g)
	return g.ID, code == http.StatusOK
}

// removalUser creates an account in realm nava as an admin, deleted after the
// test.
func removalUser(t *testing.T, email string, credential bool) string {
	t.Helper()
	body := map[string]any{"username": email, "email": email, "enabled": true, "firstName": "Re", "lastName": "Moval"}
	if credential {
		body["credentials"] = []map[string]any{{"type": "password", "value": removalPass, "temporary": false}}
	}
	deleteUserAfter(t, email)
	if code, b := adminRealm(t, "nava", http.MethodPost, "/users", body); code != http.StatusCreated {
		t.Fatalf("create user: %d %s", code, b)
	}
	return kcUserByEmail(t, email)
}

func linkIdP(t *testing.T, user, alias string) {
	t.Helper()
	code, b := adminRealm(t, "nava", http.MethodPost, "/users/"+user+"/federated-identity/"+alias,
		map[string]any{"userId": uuid.NewString(), "userName": user})
	if code != http.StatusNoContent {
		t.Fatalf("link %s to %s: %d %s", user, alias, code, b)
	}
}

// removalServiceAccount creates a client with a service account and returns
// that account's user id.
func removalServiceAccount(t *testing.T) string {
	t.Helper()
	clientID := "rm-" + uuid.NewString()[:8]
	if code, b := adminRealm(t, "nava", http.MethodPost, "/clients", map[string]any{
		"clientId": clientID, "publicClient": false, "serviceAccountsEnabled": true, "standardFlowEnabled": false,
	}); code != http.StatusCreated {
		t.Fatalf("create client: %d %s", code, b)
	}
	cs := hostClientByID(t, clientID)
	if len(cs) != 1 {
		t.Fatalf("client %s not found", clientID)
	}
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/clients/"+cs[0].ID, nil) })
	return userID(t, masterToken(t), keycloak.ServiceAccountUsernamePrefix+clientID)
}

// removalState is everything Keycloak holds for a tenant and the given accounts, as
// text to compare: the organization, its members, the IdP, the group tree and,
// per account, its record, links, groups, roles, credentials and organizations.
func removalState(t *testing.T, rt removalTenant, users ...string) string {
	t.Helper()
	paths := []string{
		"/organizations/" + rt.org, "/organizations/" + rt.org + "/members?max=100", "/identity-provider/instances/" + rt.idp,
		"/users?max=100&idpAlias=" + rt.idp, "/group-by-path/t/" + rt.id.String(), "/group-by-path/t/" + rt.id.String() + "/admins",
	}
	for _, u := range users {
		paths = append(paths, "/organizations/members/"+u+"/organizations")
		for _, p := range []string{"", "/federated-identity", "/groups", "/role-mappings", "/credentials"} {
			paths = append(paths, "/users/"+u+p)
		}
	}
	tok := masterToken(t) // one token for all the reads
	var out strings.Builder
	for _, p := range paths {
		code, b := admin(t, tok, http.MethodGet, p, nil)
		if code != http.StatusOK {
			t.Fatalf("GET %s: %d %s", p, code, b)
		}
		out.WriteString(p + " " + string(b) + "\n")
	}
	return out.String()
}

func userExists(t *testing.T, id string) bool {
	t.Helper()
	code, _ := adminRealm(t, "nava", http.MethodGet, "/users/"+id, nil)
	return code == http.StatusOK
}

func requireTenantGone(t *testing.T, rt removalTenant) {
	t.Helper()
	if ids := orgsByAlias(t, onboard.Alias(rt.id)); len(ids) != 0 {
		t.Errorf("organization left: %v", ids)
	}
	if idpExists(t, rt.id) {
		t.Error("IdP left")
	}
	if _, found := groupByPath(t, "/t/"+rt.id.String()); found {
		t.Error("group left")
	}
}

func removalDomain() string { return "rm-" + uuid.NewString()[:8] + ".test" }

// CI-4: a live neighbour is unchanged after a removal, and its user still
// signs in. The removed tenant's person had signed in, and a second sign-in
// had stopped halfway.
func TestRemoveTenantLeavesTheNeighbourAlone(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	failed := setUpTenant(t, d, removalDomain(), "ann")
	neighbour := setUpTenant(t, d, removalDomain(), "ned")
	reg.domain[failed.id], reg.domain[neighbour.id] = []string{failed.domain}, []string{neighbour.domain}
	ann, ned := failed.signIn(t, "ann"), neighbour.signIn(t, "ned")
	halfway := removalUser(t, "halfway@"+failed.domain, false)
	before := removalState(t, neighbour, ned)

	if err := d.CheckTenantRemoval(t.Context(), failed.in); err != nil {
		t.Fatalf("CheckTenantRemoval: %v", err)
	}
	rep, err := d.RemoveTenant(t.Context(), failed.in)
	if err != nil || rep != (keycloak.RemovalReport{AccountsDeleted: 2}) {
		t.Fatalf("RemoveTenant = %+v, %v, want 2 deleted and none left", rep, err)
	}
	requireTenantGone(t, failed)
	if userExists(t, ann) || userExists(t, halfway) {
		t.Error("an account of the failed setup is left")
	}
	if after := removalState(t, neighbour, ned); after != before {
		t.Errorf("the neighbour changed:\nbefore %s\nafter  %s", before, after)
	}
	brokeredSignIn(t, neighbour.idp, "ned@"+neighbour.domain, removalPass)

	if rep, err := d.RemoveTenant(t.Context(), failed.in); err != nil || rep != (keycloak.RemovalReport{}) {
		t.Errorf("repeat = %+v, %v, want nothing done", rep, err)
	}
}

// CI-5: an account linked to the IdP, or a member of the organization, that is
// tied to anything else stops the removal with nothing deleted. The check
// before it reports the same and changes nothing.
func TestRemoveTenantStopsAtAnAccountTiedElsewhere(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	rt := setUpTenant(t, d, removalDomain(), "ann")
	reg.domain[rt.id] = []string{rt.domain}
	ann := rt.signIn(t, "ann")
	otherOrg := ci5Org(t)
	bGroup := kcGroupID(t, "/t/"+tenantB.String())
	_, roleJSON := adminRealm(t, "nava", http.MethodGet, "/roles/tenant-admin", nil)
	var role map[string]any
	if err := json.Unmarshal(roleJSON, &role); err != nil {
		t.Fatal(err)
	}

	person := func(t *testing.T) string {
		return removalUser(t, "tied-"+uuid.NewString()[:8]+"@"+rt.domain, false)
	}
	ties := map[string]func(t *testing.T) string{
		"another tenant's group": func(t *testing.T) string {
			u := person(t)
			if code, b := adminRealm(t, "nava", http.MethodPut, "/users/"+u+"/groups/"+bGroup, nil); code != http.StatusNoContent {
				t.Fatalf("add to group: %d %s", code, b)
			}
			return u
		},
		"another organization": func(t *testing.T) string {
			u := person(t)
			addOrgMember(t, otherOrg, u)
			return u
		},
		"a second IdP link": func(t *testing.T) string {
			u := person(t)
			linkIdP(t, u, "idp-tenant-b")
			return u
		},
		"a credential": func(t *testing.T) string {
			return removalUser(t, "tied-"+uuid.NewString()[:8]+"@"+rt.domain, true)
		},
		"a role": func(t *testing.T) string {
			u := person(t)
			if code, b := adminRealm(t, "nava", http.MethodPost, "/users/"+u+"/role-mappings/realm", []any{role}); code != http.StatusNoContent {
				t.Fatalf("add role: %d %s", code, b)
			}
			return u
		},
		"a client role": func(t *testing.T) string {
			u := person(t)
			cs := hostClientByID(t, "realm-management")
			if len(cs) != 1 {
				t.Fatal("client realm-management not found")
			}
			_, b := adminRealm(t, "nava", http.MethodGet, "/clients/"+cs[0].ID+"/roles/view-events", nil)
			var clientRole map[string]any
			if err := json.Unmarshal(b, &clientRole); err != nil {
				t.Fatal(err)
			}
			if code, b := adminRealm(t, "nava", http.MethodPost, "/users/"+u+"/role-mappings/clients/"+cs[0].ID, []any{clientRole}); code != http.StatusNoContent {
				t.Fatalf("add client role: %d %s", code, b)
			}
			return u
		},
		"a service account": removalServiceAccount,
	}
	requireConflict := func(t *testing.T, tied string) {
		t.Helper()
		before := removalState(t, rt, ann, tied)
		if err := d.CheckTenantRemoval(t.Context(), rt.in); !errors.Is(err, keycloak.ErrRemovalConflict) {
			t.Errorf("CheckTenantRemoval = %v, want ErrRemovalConflict", err)
		}
		if after := removalState(t, rt, ann, tied); after != before {
			t.Errorf("the check changed Keycloak:\nbefore %s\nafter  %s", before, after)
		}
		rep, err := d.RemoveTenant(t.Context(), rt.in)
		if !errors.Is(err, keycloak.ErrRemovalConflict) || rep != (keycloak.RemovalReport{}) {
			t.Errorf("RemoveTenant = %+v, %v, want ErrRemovalConflict and nothing deleted", rep, err)
		}
		// Only the IdP's enabled flag may differ now.
		if got := strings.Replace(removalState(t, rt, ann, tied), `"enabled":false`, `"enabled":true`, 1); got != strings.Replace(before, `"enabled":false`, `"enabled":true`, 1) {
			t.Errorf("a refused removal changed more than the IdP's enabled flag:\nbefore %s\nafter  %s", before, got)
		}
	}
	for name, tie := range ties {
		t.Run("linked with "+name, func(t *testing.T) {
			u := tie(t)
			linkIdP(t, u, rt.idp)
			t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/users/"+u+"/federated-identity/"+rt.idp, nil) })
			requireConflict(t, u)
		})
		t.Run("member with "+name, func(t *testing.T) {
			u := tie(t)
			addOrgMember(t, rt.org, u)
			t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/organizations/"+rt.org+"/members/"+u, nil) })
			requireConflict(t, u)
		})
	}
	t.Run("member added by hand with neither proof", func(t *testing.T) {
		u := removalUser(t, "byhand-"+uuid.NewString()[:8]+"@elsewhere.test", false)
		addOrgMember(t, rt.org, u)
		requireConflict(t, u)
	})

	// With every tie removed the same tenant is removed: the refusals above
	// were about the ties.
	if err := d.CheckTenantRemoval(t.Context(), rt.in); err != nil {
		t.Fatalf("CheckTenantRemoval with no tie left: %v", err)
	}
	if rep, err := d.RemoveTenant(t.Context(), rt.in); err != nil || rep != (keycloak.RemovalReport{AccountsDeleted: 1}) {
		t.Fatalf("RemoveTenant with no tie left = %+v, %v", rep, err)
	}
	requireTenantGone(t, rt)
}

// CI-5, last part: an account found only by its email domain is left alone and
// counted, one that another tenant's IdP created included.
func TestRemoveTenantLeavesDomainAccountsTiedElsewhere(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	rt := setUpTenant(t, d, removalDomain(), "ann")
	reg.domain[rt.id] = []string{rt.domain}
	withPassword := removalUser(t, "password@"+rt.domain, true)
	fromB := removalUser(t, "from-b@"+rt.domain, false)
	linkIdP(t, fromB, "idp-tenant-b")
	sub := removalUser(t, "person@sub."+rt.domain, false)
	halfway := removalUser(t, "halfway@"+rt.domain, false)

	rep, err := d.RemoveTenant(t.Context(), rt.in)
	if err != nil || rep != (keycloak.RemovalReport{AccountsDeleted: 1, AccountsLeft: 2}) {
		t.Fatalf("RemoveTenant = %+v, %v, want 1 deleted and 2 left", rep, err)
	}
	requireTenantGone(t, rt)
	if userExists(t, halfway) {
		t.Error("the account of the halted sign-in is left")
	}
	for name, u := range map[string]string{"password": withPassword, "another tenant's IdP": fromB, "sub-domain": sub} {
		if !userExists(t, u) {
			t.Errorf("%s: the account was deleted", name)
		}
	}
}

// CI-11, this half: the domain now belongs to the corrected tenant, whose
// people were created after the cancelled tenant's row. Repeating the removal,
// with no domains or with that domain, deletes none of them.
func TestRemoveTenantRepeatSparesTheCorrectedTenant(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	old := setUpTenant(t, d, removalDomain(), "ann")
	reg.domain[old.id] = []string{old.domain}
	old.signIn(t, "ann")
	if _, err := d.RemoveTenant(t.Context(), old.in); err != nil {
		t.Fatalf("first removal: %v", err)
	}

	corrected := setUpTenant(t, d, old.domain, "ann")
	delete(reg.domain, old.id)
	reg.domain[corrected.id] = []string{corrected.domain}
	ann := corrected.signIn(t, "ann")
	halfway := removalUser(t, "halfway@"+corrected.domain, false)
	before := removalState(t, corrected, ann, halfway)

	for name, c := range map[string]struct {
		domains []string
		left    int
	}{"no domains": {nil, 0}, "the domain passed again": {[]string{old.domain}, 2}} {
		in := old.in
		in.Domains = c.domains
		rep, err := d.RemoveTenant(t.Context(), in)
		if err != nil || rep != (keycloak.RemovalReport{AccountsLeft: c.left}) {
			t.Errorf("%s: RemoveTenant = %+v, %v, want nothing deleted and %d left", name, rep, err, c.left)
		}
		if after := removalState(t, corrected, ann, halfway); after != before {
			t.Errorf("%s: the corrected tenant changed:\nbefore %s\nafter  %s", name, before, after)
		}
	}
	brokeredSignIn(t, corrected.idp, "ann@"+corrected.domain, removalPass)
}

// A removal that stopped after the organization was deleted is finished by a
// repeat: the IdP's link to the deleted organization is no conflict. An
// organization of someone else that only has the tenant's alias as its name,
// which Keycloak's search also finds, is not the tenant's.
func TestRemoveTenantResumesWithoutTheOrganization(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	rt := setUpTenant(t, d, removalDomain(), "ann")
	reg.domain[rt.id] = []string{rt.domain}
	ann := rt.signIn(t, "ann")
	if code, b := adminRealm(t, "nava", http.MethodDelete, "/organizations/"+rt.org, nil); code != http.StatusNoContent {
		t.Fatalf("delete organization: %d %s", code, b)
	}
	decoy := "decoy-" + uuid.NewString()[:8]
	if code, b := adminRealm(t, "nava", http.MethodPost, "/organizations", map[string]any{
		"name": onboard.Alias(rt.id), "alias": decoy, "enabled": true, "domains": []map[string]any{{"name": decoy + ".invalid", "verified": false}},
	}); code != http.StatusCreated {
		t.Fatalf("create decoy organization: %d %s", code, b)
	}
	// The search matches names and domains, never an alias.
	_, b := adminRealm(t, "nava", http.MethodGet, "/organizations?exact=true&search="+onboard.Alias(rt.id), nil)
	var found []struct{ ID, Alias string }
	if err := json.Unmarshal(b, &found); err != nil || len(found) != 1 || found[0].Alias != decoy {
		t.Fatalf("search by the tenant's alias = %s, want the decoy, found by its name", b)
	}
	decoyID := found[0].ID
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/organizations/"+decoyID, nil) })

	rep, err := d.RemoveTenant(t.Context(), rt.in)
	if err != nil || rep != (keycloak.RemovalReport{AccountsDeleted: 1}) {
		t.Fatalf("RemoveTenant = %+v, %v, want 1 deleted", rep, err)
	}
	if userExists(t, ann) || idpExists(t, rt.id) {
		t.Error("the account or the IdP is left")
	}
	if code, _ := adminRealm(t, "nava", http.MethodGet, "/organizations/"+decoyID, nil); code != http.StatusOK {
		t.Errorf("the other organization: status %d, want it untouched", code)
	}
}

// An organization renamed in Keycloak, whose IdP is already gone, is still
// found by the tenant's domain and removed with its members.
func TestRemoveTenantRemovesARenamedOrganization(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	rt := setUpTenant(t, d, removalDomain(), "ann")
	reg.domain[rt.id] = []string{rt.domain}
	ann := rt.signIn(t, "ann")
	org := "/organizations/" + rt.org
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, org, nil) })
	_, b := adminRealm(t, "nava", http.MethodGet, org, nil)
	var rep map[string]any
	if err := json.Unmarshal(b, &rep); err != nil || rep["alias"] != onboard.Alias(rt.id) {
		t.Fatalf("read organization: %v %s", err, b)
	}
	rep["name"] = "Renamed " + rt.realm
	if code, b := adminRealm(t, "nava", http.MethodPut, org, rep); code != http.StatusNoContent {
		t.Fatalf("rename organization: %d %s", code, b)
	}
	if code, b := adminRealm(t, "nava", http.MethodDelete, "/identity-provider/instances/"+rt.idp, nil); code != http.StatusNoContent {
		t.Fatalf("delete idp: %d %s", code, b)
	}

	if err := d.CheckTenantRemoval(t.Context(), rt.in); err != nil {
		t.Errorf("CheckTenantRemoval = %v", err)
	}
	if got, err := d.RemoveTenant(t.Context(), rt.in); err != nil || got != (keycloak.RemovalReport{AccountsDeleted: 1}) {
		t.Errorf("RemoveTenant = %+v, %v, want 1 deleted", got, err)
	}
	if code, _ := adminRealm(t, "nava", http.MethodGet, org, nil); code != http.StatusNotFound {
		t.Errorf("the renamed organization: status %d, want 404", code)
	}
	if userExists(t, ann) {
		t.Error("the account is left")
	}
}

// The tenant's domain now belongs to an organization with another alias: the
// removal succeeds and leaves that organization as it was.
func TestRemoveTenantLeavesTheDomainsOtherOrganization(t *testing.T) {
	reg := newRegistry()
	d := newDirectory(t, reg, true, removalSpec)
	rt := setUpTenant(t, d, removalDomain(), "ann")
	reg.domain[rt.id] = []string{rt.domain}
	if code, b := adminRealm(t, "nava", http.MethodDelete, "/organizations/"+rt.org, nil); code != http.StatusNoContent {
		t.Fatalf("delete organization: %d %s", code, b)
	}
	other := "other-" + uuid.NewString()[:8]
	if code, b := adminRealm(t, "nava", http.MethodPost, "/organizations", map[string]any{
		"name": other, "alias": other, "enabled": true, "domains": []map[string]any{{"name": rt.domain, "verified": false}},
	}); code != http.StatusCreated {
		t.Fatalf("create the other organization: %d %s", code, b)
	}
	_, b := adminRealm(t, "nava", http.MethodGet, "/organizations?exact=true&search="+rt.domain, nil)
	var found []struct{ ID, Alias string }
	if err := json.Unmarshal(b, &found); err != nil || len(found) != 1 || found[0].Alias != other {
		t.Fatalf("search by the domain = %s, want the other organization", b)
	}
	org := "/organizations/" + found[0].ID
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, org, nil) })
	_, before := adminRealm(t, "nava", http.MethodGet, org, nil)

	if err := d.CheckTenantRemoval(t.Context(), rt.in); err != nil {
		t.Errorf("CheckTenantRemoval = %v", err)
	}
	if rep, err := d.RemoveTenant(t.Context(), rt.in); err != nil || rep != (keycloak.RemovalReport{}) {
		t.Errorf("RemoveTenant = %+v, %v, want nothing deleted or left", rep, err)
	}
	if code, after := adminRealm(t, "nava", http.MethodGet, org, nil); code != http.StatusOK || string(after) != string(before) {
		t.Errorf("the other organization changed: %d\nbefore %s\nafter  %s", code, before, after)
	}
}

// The onboarding account reads what the account rule needs (RFC-040 V4 left
// the last two untested): a denied read would stop every removal.
func TestOnboardingAccountReadsAccountFacts(t *testing.T) {
	u := removalUser(t, "facts-"+uuid.NewString()[:8]+"@elsewhere.test", true)
	tok := accountToken(t, onboardingCreds)
	for path, want := range map[string]string{
		"/users/" + u + "/credentials":                   `"type":"password"`,
		"/users/" + u + "/role-mappings":                 `"name":"default-roles-nava"`,
		"/users/" + u:                                    `"createdTimestamp":`,
		"/users/" + u + "/federated-identity":            "[]",
		"/users/" + u + "/groups":                        "[]",
		"/organizations/members/" + u + "/organizations": "[]",
		"/users?idpAlias=" + url.QueryEscape("idp-none"): "[]",
	} {
		if code, b := admin(t, tok, http.MethodGet, path, nil); code != http.StatusOK || !strings.Contains(string(b), want) {
			t.Errorf("onboarding account GET %s = %d %s, want 200 with %s", path, code, b, want)
		}
	}
}
