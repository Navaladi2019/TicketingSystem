package keycloak

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// fakeIntegrationKC answers the calls the integration-client adapter makes:
// the registration service, the client reads, the organization routes and the
// group routes.
type fakeIntegrationKC struct {
	mu        sync.Mutex
	clients   map[string]kcClient // by clientId
	saUser    string              // service-account-user answer; "" is an empty body
	noSecret  bool
	denyOrgs  bool
	reg400    bool
	fail      map[string]int      // "METHOD suffix" -> status, for a fault at one step
	orgs      map[string]string   // alias -> id
	userOrgs  map[string][]string // user -> org ids
	userPaths map[string][]string // user -> group paths
	members   map[string]bool     // org|user
	puts      []string
}

func newFakeIntegrationKC(t *testing.T) (*fakeIntegrationKC, *Directory) {
	t.Helper()
	f := &fakeIntegrationKC{
		clients: map[string]kcClient{}, saUser: "sa-user-1", orgs: map[string]string{},
		userOrgs: map[string][]string{}, userPaths: map[string][]string{}, members: map[string]bool{},
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("/realms/nava/clients-registrations/default", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if st, ok := f.fail["POST clients-registrations"]; ok {
			w.WriteHeader(st)
			return
		}
		if f.reg400 {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_client_metadata","error_description":"Client scope not allowed"}`)
			return
		}
		var c kcClient
		if json.NewDecoder(r.Body).Decode(&c) != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		if _, ok := f.clients[c.ClientID]; ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_client_metadata","error_description":"Client Identifier in use"}`)
			return
		}
		c.ID = "kc-" + c.ClientID
		f.clients[c.ClientID] = c
		w.WriteHeader(http.StatusCreated)
		if f.noSecret {
			_, _ = io.WriteString(w, `{"id":"`+c.ID+`"}`)
			return
		}
		_, _ = io.WriteString(w, `{"id":"`+c.ID+`","secret":"s3cr3t"}`)
	})
	mux.HandleFunc("/admin/realms/nava/", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		p := strings.TrimPrefix(r.URL.Path, "/admin/realms/nava")
		for k, st := range f.fail {
			if m, suffix, _ := strings.Cut(k, " "); m == r.Method && strings.HasSuffix(p, suffix) {
				w.WriteHeader(st)
				return
			}
		}
		switch {
		case p == "/clients":
			out := []kcClient{}
			if c, ok := f.clients[r.URL.Query().Get("clientId")]; ok {
				out = append(out, c)
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasSuffix(p, "/service-account-user"):
			if f.saUser == "" {
				_, _ = io.WriteString(w, `{}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"`+f.saUser+`"}`)
		case p == "/organizations":
			out := []map[string]string{}
			if id, ok := f.orgs[r.URL.Query().Get("search")]; ok {
				out = append(out, map[string]string{"id": id, "alias": r.URL.Query().Get("search")})
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasPrefix(p, "/organizations/members/") && f.denyOrgs:
			w.WriteHeader(http.StatusForbidden)
		case strings.HasPrefix(p, "/organizations/members/"):
			u := strings.TrimSuffix(strings.TrimPrefix(p, "/organizations/members/"), "/organizations")
			out := []map[string]string{}
			for _, o := range f.userOrgs[u] {
				out = append(out, map[string]string{"id": o})
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasPrefix(p, "/organizations/") && strings.HasSuffix(p, "/members") && r.Method == http.MethodPost:
			org := strings.TrimSuffix(strings.TrimPrefix(p, "/organizations/"), "/members")
			var user string
			_ = json.NewDecoder(r.Body).Decode(&user)
			if f.members[org+"|"+user] {
				w.WriteHeader(http.StatusConflict)
				_, _ = io.WriteString(w, `{"errorMessage":"User is already a member of the organization."}`)
				return
			}
			f.members[org+"|"+user] = true
			f.userOrgs[user] = append(f.userOrgs[user], org)
			w.WriteHeader(http.StatusCreated)
		case strings.HasPrefix(p, "/group-by-path/"):
			gp := strings.TrimPrefix(p, "/group-by-path")
			if strings.HasSuffix(gp, "/missing") {
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":"Group path does not exist"}`)
				return
			}
			if strings.HasSuffix(gp, "/other") {
				_, _ = io.WriteString(w, `{"id":"g-x","path":"/t/elsewhere"}`)
				return
			}
			_, _ = io.WriteString(w, `{"id":"g-`+strings.ReplaceAll(gp, "/", "_")+`","path":"`+gp+`"}`)
		case strings.HasPrefix(p, "/users/") && strings.HasSuffix(p, "/groups") && r.Method == http.MethodGet:
			u := strings.TrimSuffix(strings.TrimPrefix(p, "/users/"), "/groups")
			out := []map[string]string{}
			for _, gp := range f.userPaths[u] {
				out = append(out, map[string]string{"id": "g", "path": gp})
			}
			_ = json.NewEncoder(w).Encode(out)
		case strings.HasPrefix(p, "/users/") && r.Method == http.MethodPut:
			f.puts = append(f.puts, p)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL, withOnboarding)
	return f, d
}

func TestEnsureIntegrationClientCreatesAndAdopts(t *testing.T) {
	f, d := newFakeIntegrationKC(t)
	spec := identity.IntegrationClientSpec{ClientID: "backend-1", DisplayName: "Backend"}
	ic, err := d.EnsureIntegrationClient(t.Context(), spec)
	if err != nil || ic.Secret != "s3cr3t" || ic.ServiceAccountUserID != "sa-user-1" {
		t.Fatalf("create = %+v, %v", ic, err)
	}
	c := f.clients["backend-1"]
	if c.PublicClient || !c.ServiceAccountsEnabled || c.StandardFlowEnabled || c.DirectAccessGrantsEnabled ||
		c.Attributes[HostClientMarkerAttr] != "true" || len(c.OptionalClientScopes) != 0 || !sameSet(c.DefaultClientScopes, integrationDefaultScopes) {
		t.Errorf("client = %+v, want confidential, service account only, marked, organization a default scope", c)
	}
	again, err := d.EnsureIntegrationClient(t.Context(), spec)
	if err != nil || again.Secret != "" || again.ServiceAccountUserID != "sa-user-1" || len(f.clients) != 1 {
		t.Errorf("adopt = %+v, %v (clients %d)", again, err, len(f.clients))
	}
}

func TestEnsureIntegrationClientRefusals(t *testing.T) {
	f, d := newFakeIntegrationKC(t)
	spec := identity.IntegrationClientSpec{ClientID: "backend-2", DisplayName: "B"}
	if _, err := d.EnsureIntegrationClient(t.Context(), identity.IntegrationClientSpec{}); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("empty spec = %v, want ErrInvalidInput", err)
	}
	// Unmarked, and a marked browser client, are never adopted.
	f.clients["backend-2"] = kcClient{ClientID: "backend-2", ID: "x", Enabled: true, ServiceAccountsEnabled: true, DefaultClientScopes: integrationDefaultScopes}
	if _, err := d.EnsureIntegrationClient(t.Context(), spec); !errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("unmarked = %v, want ErrClientConflict", err)
	}
	f.clients["backend-2"] = kcClient{ClientID: "backend-2", ID: "x", Enabled: true, PublicClient: true, StandardFlowEnabled: true,
		Attributes: map[string]string{HostClientMarkerAttr: "true"}, DefaultClientScopes: hostDefaultScopes, OptionalClientScopes: hostOptionalScopes}
	if _, err := d.EnsureIntegrationClient(t.Context(), spec); !errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("browser client = %v, want ErrClientConflict", err)
	}
	// A registration that returns no secret, and a client with no service account.
	f.noSecret = true
	if _, err := d.EnsureIntegrationClient(t.Context(), identity.IntegrationClientSpec{ClientID: "backend-3"}); err == nil {
		t.Error("registration without a secret was accepted")
	}
	f.noSecret = false
	f.saUser = ""
	if _, err := d.EnsureIntegrationClient(t.Context(), identity.IntegrationClientSpec{ClientID: "backend-4"}); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("no service account = %v, want ErrNotFound", err)
	}
}

func TestIntegrationClientNeedsOnboardingAccount(t *testing.T) {
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL)
	if _, err := d.EnsureIntegrationClient(t.Context(), identity.IntegrationClientSpec{ClientID: "x"}); !errors.Is(err, ErrOnboardingDisabled) {
		t.Errorf("EnsureIntegrationClient = %v", err)
	}
	if _, err := d.TenantOrgID(t.Context(), uuid.New()); !errors.Is(err, ErrOnboardingDisabled) {
		t.Errorf("TenantOrgID = %v", err)
	}
}

func TestTenantOrgID(t *testing.T) {
	f, d := newFakeIntegrationKC(t)
	tn := uuid.New()
	f.orgs["t-"+tn.String()] = "org-1"
	if id, err := d.TenantOrgID(t.Context(), tn); err != nil || id != "org-1" {
		t.Errorf("TenantOrgID = %q, %v", id, err)
	}
	if _, err := d.TenantOrgID(t.Context(), uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("unknown tenant = %v", err)
	}
	if _, err := d.TenantOrgID(t.Context(), uuid.Nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("nil tenant = %v", err)
	}
}

func TestTenantGroupIDs(t *testing.T) {
	_, d := newFakeIntegrationKC(t)
	tn := uuid.New()
	root := "/t/" + tn.String()
	ids, err := d.TenantGroupIDs(t.Context(), tn, []string{root + "/admins", root + "/admins", root + "/ou/x"})
	if err != nil || len(ids) != 2 {
		t.Fatalf("TenantGroupIDs = %v, %v, want two distinct ids", ids, err)
	}
	for name, p := range map[string]string{
		"root": root, "other tenant": "/t/" + uuid.NewString() + "/admins", "dotdot": root + "/../x", "dot": root + "/./x",
		"bad chars": root + "/a b", "missing": root + "/missing", "other group": root + "/other",
	} {
		if _, err := d.TenantGroupIDs(t.Context(), tn, []string{p}); !errors.Is(err, identity.ErrNotFound) {
			t.Errorf("%s = %v, want ErrNotFound", name, err)
		}
	}
	if _, err := d.TenantGroupIDs(t.Context(), uuid.Nil, nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("nil tenant = %v", err)
	}
}

func TestBindServiceAccountIsIdempotent(t *testing.T) {
	f, d := newFakeIntegrationKC(t)
	for i := range 2 {
		if err := d.BindServiceAccount(t.Context(), "u1", "org-1", []string{"g1", "g2"}); err != nil {
			t.Fatalf("bind %d = %v", i+1, err)
		}
	}
	if len(f.userOrgs["u1"]) != 1 || len(f.puts) != 4 {
		t.Errorf("orgs %v puts %v, want one org and the group PUTs repeated", f.userOrgs, f.puts)
	}
	if err := d.BindServiceAccount(t.Context(), "", "org-1", nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("empty user = %v", err)
	}
}

func TestHasForeignMembership(t *testing.T) {
	f, d := newFakeIntegrationKC(t)
	tn := uuid.New()
	own := "/t/" + tn.String() + "/admins"
	f.userOrgs["u1"], f.userPaths["u1"] = []string{"org-1"}, []string{own}
	if got, err := d.HasForeignMembership(t.Context(), tn, "org-1", "u1"); err != nil || got {
		t.Errorf("own org and group = %v, %v, want false", got, err)
	}
	f.userOrgs["u1"] = []string{"org-1", "org-2"}
	if got, err := d.HasForeignMembership(t.Context(), tn, "org-1", "u1"); err != nil || !got {
		t.Errorf("other org = %v, %v, want true", got, err)
	}
	f.userOrgs["u1"], f.userPaths["u1"] = []string{"org-1"}, []string{own, "/t/" + uuid.NewString() + "/admins"}
	if got, err := d.HasForeignMembership(t.Context(), tn, "org-1", "u1"); err != nil || !got {
		t.Errorf("other tenant's group = %v, %v, want true", got, err)
	}
}

// A read the account is denied is an error, never "no foreign membership".
func TestHasForeignMembershipRefusesWhenItCannotRead(t *testing.T) {
	f, d := newFakeIntegrationKC(t)
	f.denyOrgs = true
	if got, err := d.HasForeignMembership(t.Context(), uuid.New(), "org-1", "u1"); err == nil || got {
		t.Errorf("denied read = %v, %v, want an error", got, err)
	}
	srv := httptest.NewServer(http.NotFoundHandler())
	t.Cleanup(srv.Close)
	nd, _ := directoryFor(t, srv.URL)
	if _, err := nd.HasForeignMembership(t.Context(), uuid.New(), "org-1", "u1"); !errors.Is(err, ErrOnboardingDisabled) {
		t.Errorf("no onboarding account = %v", err)
	}
}

// Every failure step returns an error, never a partial success.
func TestIntegrationClientEveryFailureStepIsAnError(t *testing.T) {
	spec := identity.IntegrationClientSpec{ClientID: "backend-f", DisplayName: "B"}
	tn := uuid.New()
	for name, tc := range map[string]struct {
		fail   map[string]int
		reg400 bool
		adopt  bool // the client exists first
		call   func(d *Directory) error
	}{
		"registration 500":            {fail: map[string]int{"POST clients-registrations": 500}, call: func(d *Directory) error { _, err := d.EnsureIntegrationClient(t.Context(), spec); return err }},
		"registration 400 not in use": {reg400: true, call: func(d *Directory) error { _, err := d.EnsureIntegrationClient(t.Context(), spec); return err }},
		"adopt lookup 500":            {adopt: true, fail: map[string]int{"GET /clients": 500}, call: func(d *Directory) error { _, err := d.EnsureIntegrationClient(t.Context(), spec); return err }},
		"service account read 500":    {fail: map[string]int{"GET /service-account-user": 500}, call: func(d *Directory) error { _, err := d.EnsureIntegrationClient(t.Context(), spec); return err }},
		"organization search 500":     {fail: map[string]int{"GET /organizations": 500}, call: func(d *Directory) error { _, err := d.TenantOrgID(t.Context(), tn); return err }},
		"user groups 500":             {fail: map[string]int{"GET /groups": 500}, call: func(d *Directory) error { _, err := d.HasForeignMembership(t.Context(), tn, "o", "u1"); return err }},
		"org member add 500":          {fail: map[string]int{"POST /members": 500}, call: func(d *Directory) error { return d.BindServiceAccount(t.Context(), "u1", "org-1", nil) }},
		"group PUT 500":               {fail: map[string]int{"PUT /groups/g1": 500}, call: func(d *Directory) error { return d.BindServiceAccount(t.Context(), "u1", "org-1", []string{"g1"}) }},
	} {
		t.Run(name, func(t *testing.T) {
			f, d := newFakeIntegrationKC(t)
			if tc.adopt {
				if _, err := d.EnsureIntegrationClient(t.Context(), spec); err != nil {
					t.Fatal(err)
				}
			}
			f.fail, f.reg400 = tc.fail, tc.reg400
			if err := tc.call(d); err == nil {
				t.Error("the failure was swallowed")
			}
		})
	}
}

// Rule 8 fails closed on the user-groups read (TICK-823 item 6, carried from
// the PR #1113 review). The organizations read succeeds and names only the
// tenant's own organization, so the groups read alone decides: when it is
// denied (401 or 403), HasForeignMembership must return an error, never
// "no foreign membership" (false, nil). A swallowed denial would let the
// operator bind a service account that sits in another tenant's group.
func TestHasForeignMembershipFailsClosedOnDeniedGroupsRead(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusUnauthorized} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			f, d := newFakeIntegrationKC(t)
			tn := uuid.New()
			f.userOrgs["u1"] = []string{"org-1"}
			f.userPaths["u1"] = []string{"/t/" + uuid.NewString() + "/admins"} // a foreign group the read would show
			// Control: with the read allowed, the foreign group is found.
			if got, err := d.HasForeignMembership(t.Context(), tn, "org-1", "u1"); err != nil || !got {
				t.Fatalf("control: readable foreign group = %v, %v, want true, nil", got, err)
			}
			f.fail = map[string]int{"GET /users/u1/groups": status}
			got, err := d.HasForeignMembership(t.Context(), tn, "org-1", "u1")
			if err == nil {
				t.Fatalf("groups read %d = %v, nil; want an error, never false, nil", status, got)
			}
			if got {
				t.Errorf("groups read %d = true with error %v; want false with the error", status, err)
			}
		})
	}
}
