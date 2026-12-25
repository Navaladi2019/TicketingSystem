package keycloak

import (
	"context"
	"errors"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// TICK-1524 (ADR-018 D6): the read-back in CreateTenantOrg, OrgsByDomain
// (check 4) and DeleteTenantOrg (the clean-up after a cancelled setup).

func readBackRoutes(orgJSON string) map[string][]kcAnswer {
	idpPath := "/identity-provider/instances/" + TenantIdPAlias(tA)
	return map[string][]kcAnswer{
		"GET " + idpPath: {gone("/identity-provider/instances/x"), {status: 200, body: idpJSON("", false, FirstBrokerLoginFlow)},
			{status: 200, body: idpJSON("org-1", false, FirstBrokerLoginFlow)}},
		"POST /organizations":                          one(kcAnswer{status: 201, loc: "http://x/admin/realms/nava/organizations/org-1"}),
		"GET /organizations/org-1":                     one(ok(orgJSON)),
		"POST /identity-provider/instances":            one(st(201)),
		"POST /organizations/org-1/identity-providers": one(st(204)),
		"GET " + idpPath + "/mappers":                  {ok(`[]`), ok(mapperJSON())},
		"POST " + idpPath + "/mappers":                 one(st(201)),
		"DELETE /organizations/org-1":                  one(st(204)),
		"DELETE " + idpPath:                            one(st(204)),
	}
}

func TestCreateTenantOrgReadsTheOrganizationBack(t *testing.T) {
	t.Parallel()
	two := []string{"a.test", "b.test"}
	for _, c := range []struct {
		name    string
		answer  kcAnswer
		wantErr func(error) bool
	}{
		{"holds every domain", ok(`{"id":"org-1","alias":"tenant-a","domains":[{"name":"b.test"},{"name":"a.test"}]}`), func(err error) bool { return err == nil }},
		{"no domain", ok(`{"id":"org-1","alias":"tenant-a","domains":[]}`), func(err error) bool { return errors.Is(err, ErrDomainLinked) }},
		{"one of two domains", ok(`{"id":"org-1","alias":"tenant-a","domains":[{"name":"a.test"}]}`), func(err error) bool { return errors.Is(err, ErrDomainLinked) }},
		{"the read fails", st(500), func(err error) bool { return err != nil && !errors.Is(err, ErrDomainLinked) }},
		{"another organization answers", ok(`{"id":"org-2","alias":"tenant-a","domains":[{"name":"a.test"},{"name":"b.test"}]}`), func(err error) bool {
			return err != nil && !errors.Is(err, ErrDomainLinked)
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r := readBackRoutes("")
			r["GET /organizations/org-1"] = one(c.answer)
			kc, u := newSeqKC(t, r)
			id, err := onboardingDir(t, u, oidcSpec, nil).CreateTenantOrg(t.Context(), tA, "tenant-a", two)
			if !c.wantErr(err) {
				t.Fatalf("CreateTenantOrg = %q, %v", id, err)
			}
			if !kc.saw("GET /organizations/org-1") {
				t.Fatalf("no read-back: %v", kc.seen)
			}
			if err == nil {
				if id != "org-1" || kc.saw("DELETE /organizations/org-1") {
					t.Fatalf("held every domain: id %q, requests %v", id, kc.seen)
				}
				return
			}
			// The read-back comes before the IdP: it is never created, and
			// the organization is rolled back.
			if id != "" || kc.saw("POST /identity-provider/instances") || !kc.saw("DELETE /organizations/org-1") {
				t.Fatalf("not rolled back before the IdP: id %q, requests %v", id, kc.seen)
			}
		})
	}
}

func TestCreateTenantOrgHookRunsBeforeTheReadBack(t *testing.T) {
	t.Parallel()
	kc, u := newSeqKC(t, readBackRoutes(`{"id":"org-1","alias":"tenant-a","domains":[{"name":"a.test"}]}`))
	d := onboardingDir(t, u, oidcSpec, nil)
	var got string
	var readBefore bool
	d.SetAfterOrgCreateHook(func(_ context.Context, orgID string) {
		got, readBefore = orgID, kc.saw("GET /organizations/org-1")
	})
	if _, err := d.CreateTenantOrg(t.Context(), tA, "tenant-a", []string{"a.test"}); err != nil {
		t.Fatal(err)
	}
	if got != "org-1" || readBefore {
		t.Fatalf("hook saw org %q, read-back already sent %v", got, readBefore)
	}
}

func TestOrgsByDomain(t *testing.T) {
	t.Parallel()
	kc, u := newSeqKC(t, map[string][]kcAnswer{
		"GET /organizations": one(ok(`[{"id":"org-1","alias":"t-1","domains":[{"name":"a.test"}]},{"id":"org-2","alias":"t-2"}]`)),
	})
	d := onboardingDir(t, u, oidcSpec, nil)
	got, err := d.OrgsByDomain(t.Context(), "a.test")
	if err != nil {
		t.Fatal(err)
	}
	want := []TenantOrg{{ID: "org-1", Alias: "t-1"}, {ID: "org-2", Alias: "t-2"}}
	if !slices.Equal(got, want) {
		t.Fatalf("OrgsByDomain = %+v, want %+v", got, want)
	}
	if len(kc.queries) != 1 {
		t.Fatalf("requests %v, want one search", kc.queries)
	}
	q, err := url.ParseQuery(strings.SplitN(kc.queries[0], "?", 2)[1])
	if err != nil || q.Get("search") != "a.test" || q.Get("exact") != "true" {
		t.Fatalf("search query %q, want search=a.test&exact=true", kc.queries[0])
	}

	_, u = newSeqKC(t, map[string][]kcAnswer{"GET /organizations": one(st(500))})
	if _, err := onboardingDir(t, u, oidcSpec, nil).OrgsByDomain(t.Context(), "a.test"); err == nil {
		t.Fatal("a failed search is an error")
	}
	kc, u = newSeqKC(t, map[string][]kcAnswer{"GET /organizations": one(ok(`[]`))})
	if _, err := onboardingDir(t, u, oidcSpec, nil).OrgsByDomain(t.Context(), "not a domain"); !errors.Is(err, identity.ErrInvalidInput) || len(kc.seen) != 0 {
		t.Fatalf("bad domain = %v, requests %v", err, kc.seen)
	}
	if _, err := onboardingDir(t, u, oidcSpec, nil).OrgsByDomain(t.Context(), ""); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("empty domain = %v: Keycloak would list every organization", err)
	}
	noOnb, _ := directoryFor(t, u)
	if _, err := noOnb.OrgsByDomain(t.Context(), "a.test"); !errors.Is(err, ErrOnboardingDisabled) {
		t.Fatalf("without the onboarding account = %v", err)
	}
}

func TestDeleteTenantOrg(t *testing.T) {
	t.Parallel()
	idpPath := "/identity-provider/instances/" + TenantIdPAlias(tA)
	routes := func(idp kcAnswer) map[string][]kcAnswer {
		return map[string][]kcAnswer{
			"GET " + idpPath:              one(idp),
			"DELETE " + idpPath:           one(st(204)),
			"DELETE /organizations/org-1": one(st(204)),
		}
	}
	for _, c := range []struct {
		name       string
		idp        kcAnswer
		wantIdPDel bool
	}{
		{"IdP linked to this organization alone", ok(idpJSON("org-1", false, FirstBrokerLoginFlow)), true},
		{"IdP not linked", ok(idpJSON("", false, FirstBrokerLoginFlow)), true},
		{"IdP linked elsewhere is kept", ok(idpJSON("org-other", false, FirstBrokerLoginFlow)), false},
		{"no IdP", gone("/identity-provider/instances/x"), false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			kc, u := newSeqKC(t, routes(c.idp))
			// The request is over: the clean-up runs on a context of its own.
			ctx, cancel := context.WithCancel(t.Context())
			cancel()
			if err := onboardingDir(t, u, oidcSpec, nil).DeleteTenantOrg(ctx, tA, "org-1"); err != nil {
				t.Fatal(err)
			}
			if kc.saw("DELETE "+idpPath) != c.wantIdPDel || !kc.saw("DELETE /organizations/org-1") {
				t.Fatalf("requests %v, want IdP deleted %v and the organization deleted", kc.seen, c.wantIdPDel)
			}
		})
	}

	r := routes(ok(idpJSON("org-1", false, FirstBrokerLoginFlow)))
	r["DELETE /organizations/org-1"] = one(st(500))
	_, u := newSeqKC(t, r)
	if err := onboardingDir(t, u, oidcSpec, nil).DeleteTenantOrg(t.Context(), tA, "org-1"); err == nil {
		t.Fatal("a failed organization delete is an error")
	}
	r = routes(st(500))
	kc, u := newSeqKC(t, r)
	if err := onboardingDir(t, u, oidcSpec, nil).DeleteTenantOrg(t.Context(), tA, "org-1"); err == nil || kc.saw("DELETE /organizations/org-1") {
		t.Fatalf("an unreadable IdP = %v, requests %v: nothing is deleted while the IdP's links are unknown", err, kc.seen)
	}
	r = routes(ok(idpJSON("org-1", false, FirstBrokerLoginFlow)))
	r["DELETE "+idpPath] = one(st(500))
	kc, u = newSeqKC(t, r)
	if err := onboardingDir(t, u, oidcSpec, nil).DeleteTenantOrg(t.Context(), tA, "org-1"); err == nil || !kc.saw("DELETE /organizations/org-1") {
		t.Fatalf("a failed IdP delete = %v, requests %v: the organization is still deleted, the error kept", err, kc.seen)
	}
	d := onboardingDir(t, u, oidcSpec, nil)
	if err := d.DeleteTenantOrg(t.Context(), uuid.Nil, "org-1"); err == nil {
		t.Fatal("no tenant is an error")
	}
	for _, bad := range []string{"", "a/b", ".."} {
		if err := d.DeleteTenantOrg(t.Context(), tA, bad); !errors.Is(err, identity.ErrInvalidInput) {
			t.Fatalf("org id %q = %v", bad, err)
		}
	}
	noOnb, _ := directoryFor(t, u)
	if err := noOnb.DeleteTenantOrg(t.Context(), tA, "org-1"); !errors.Is(err, ErrOnboardingDisabled) {
		t.Fatalf("without the onboarding account = %v", err)
	}
}
