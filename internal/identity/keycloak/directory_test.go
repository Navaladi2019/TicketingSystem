package keycloak

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

const secretEmail = "carol.private@tenant-a.test"

//nolint:gochecknoglobals // read-only test fixture
var dirTenantA = uuid.MustParse("00000000-0000-4000-8000-0000000000a1")

type noRegistry struct{}

func (noRegistry) UserKeycloakID(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "", ErrRegistryNotFound
}

func (noRegistry) GroupKeycloakID(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "", ErrRegistryNotFound
}

func (noRegistry) BoundIdPAliases(context.Context, uuid.UUID) ([]string, error) {
	return []string{"idp-a"}, nil
}

func (noRegistry) TenantOwnsEmailDomain(_ context.Context, _ uuid.UUID, domain string) (bool, error) {
	return domain == "tenant-a.test", nil
}

type userRegistry struct{ noRegistry }

func (userRegistry) UserKeycloakID(context.Context, uuid.UUID, uuid.UUID) (string, error) {
	return "u-1", nil
}

func withUser(c *DirectoryConfig) { c.Registry = userRegistry{} }

func withOnboarding(c *DirectoryConfig) {
	c.Onboarding = &ClientCredentials{ClientID: "nava-onboarding", ClientSecret: "s"}
	c.IdPs = func(context.Context, uuid.UUID) (IdPSpec, error) {
		return IdPSpec{ProviderID: "oidc", Config: map[string]string{"clientId": "x"}}, nil
	}
}

// recordedInvites is an InviteWriter that keeps what it was asked to write.
type recordedInvites struct {
	mu   sync.Mutex
	rows []recordedInvite
}

type recordedInvite struct {
	tenant  uuid.UUID
	email   string
	expires time.Time
}

func (r *recordedInvites) RecordInvite(_ context.Context, tenant uuid.UUID, email string, exp time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.rows = append(r.rows, recordedInvite{tenant, email, exp})
	return nil
}

func withInvites(r *recordedInvites) func(*DirectoryConfig) {
	return func(c *DirectoryConfig) { c.Invites = r }
}

func directoryFor(t *testing.T, baseURL string, opts ...func(*DirectoryConfig)) (*Directory, *tracetest.InMemoryExporter) {
	t.Helper()
	spans := tracetest.NewInMemoryExporter()
	cfg, err := config.Load(func(string) (string, bool) { return "", false })
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), cfg.Telemetry, telemetry.WithSpanExporter(spans))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	out, err := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
	if err != nil {
		t.Fatal(err)
	}
	dc := DirectoryConfig{
		BaseURL: baseURL, Runtime: ClientCredentials{ClientID: "nava-platform", ClientSecret: "s"}, Registry: noRegistry{},
	}
	for _, o := range opts {
		o(&dc)
	}
	d, err := NewDirectory(dc, out)
	if err != nil {
		t.Fatal(err)
	}
	return d, spans
}

// fakeKeycloak answers exactly the calls InviteUser makes for a new email.
func fakeKeycloak(t *testing.T) *httptest.Server {
	t.Helper()
	root := rootPath(dirTenantA)
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-root","name":%q,"path":%q}`, dirTenantA.String(), root)
	})
	mux.HandleFunc("GET /admin/realms/nava/users", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("POST /admin/realms/nava/users", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "http://x/admin/realms/nava/users/u-new")
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("PUT /admin/realms/nava/users/u-new/groups/g-root", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

// After InviteUser no exported span carries the email or a Keycloak user id in
// its URL attributes (TICK-94 item 2).
func TestInviteUserSpansCarryNoEmailOrUserID(t *testing.T) {
	t.Parallel()
	srv := fakeKeycloak(t)
	d, spans := directoryFor(t, srv.URL, withInvites(&recordedInvites{}))
	if err := d.InviteUser(t.Context(), dirTenantA, secretEmail); err != nil {
		t.Fatal(err)
	}
	got := spans.GetSpans()
	if len(got) == 0 {
		t.Fatal("no spans exported")
	}
	for _, s := range got {
		for _, a := range s.Attributes {
			v := a.Value.String()
			if strings.Contains(v, secretEmail) || strings.Contains(v, "u-new") || strings.Contains(v, "%40") {
				t.Errorf("span %q attribute %s = %q leaks an email or user id", s.Name, a.Key, v)
			}
			if (a.Key == "url.query" || a.Key == "http.url") && v != "" {
				t.Errorf("span %q carries %s = %q", s.Name, a.Key, v)
			}
		}
		if strings.Contains(s.Name, secretEmail) {
			t.Errorf("span name %q leaks the email", s.Name)
		}
	}
}

// InviteUser against a connection that drops returns an error with no email
// and no query string. The fake answers the token and group calls, then closes
// the connection on GET /users?email=..., so the request that carries the
// email is the one that fails (and the test asserts it was received).
func TestInviteUserDroppedConnectionErrorHasNoEmailOrQuery(t *testing.T) {
	t.Parallel()
	var gotLookup atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-root","name":%q,"path":%q}`, dirTenantA.String(), rootPath(dirTenantA))
	})
	mux.HandleFunc("GET /admin/realms/nava/users", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("email") == secretEmail {
			gotLookup.Store(true)
		}
		conn, _, err := w.(http.Hijacker).Hijack()
		if err == nil {
			_ = conn.Close()
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL)
	err := d.InviteUser(t.Context(), dirTenantA, secretEmail)
	if err == nil {
		t.Fatal("InviteUser over a dropped connection succeeded")
	}
	if !gotLookup.Load() {
		t.Fatal("the server never received GET /users?email=...: the test does not reach the request that carries the email")
	}
	for _, bad := range []string{secretEmail, "carol", "%40", "?", "email=", "exact="} {
		if strings.Contains(err.Error(), bad) {
			t.Errorf("error %q contains %q", err, bad)
		}
	}
}

// A Keycloak error body that quotes the email never reaches the error.
func TestStatusErrorDropsResponseBody(t *testing.T) {
	t.Parallel()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusConflict)
		fmt.Fprintf(w, `{"errorMessage":"User exists with same email %s"}`, secretEmail)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL)
	err := d.InviteUser(t.Context(), dirTenantA, secretEmail)
	if !errors.Is(err, identity.ErrAlreadyExists) {
		t.Fatalf("err = %v, want ErrAlreadyExists", err)
	}
	if strings.Contains(err.Error(), "carol") {
		t.Errorf("error %q quotes the response body", err)
	}
}

func TestDirectoryRefusesBadInput(t *testing.T) {
	t.Parallel()
	d, _ := directoryFor(t, "http://127.0.0.1:1")
	ctx := t.Context()
	for name, err := range map[string]error{
		"invite nil tenant": d.InviteUser(ctx, uuid.Nil, "a@b.test"),
		"invite bad email":  d.InviteUser(ctx, dirTenantA, "not an email"),
		"invite display":    d.InviteUser(ctx, dirTenantA, "Eve <eve@b.test>"),
		"disable nil":       d.DisableUser(ctx, uuid.Nil, uuid.New()),
		"set members nil":   d.SetGroupMembers(ctx, uuid.Nil, uuid.New(), nil),
	} {
		if !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%s: err = %v, want ErrInvalidInput", name, err)
		}
	}
	if _, _, err := d.ChangesSince(ctx, uuid.Nil, ""); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("changes nil tenant: err = %v", err)
	}
	// Unknown ids from the registry are not found, with no HTTP call (port 1
	// is closed, so a call would be a different error).
	if err := d.DisableUser(ctx, dirTenantA, uuid.New()); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("disable unknown principal: err = %v, want ErrNotFound", err)
	}
	if err := d.SetGroupMembers(ctx, dirTenantA, uuid.New(), nil); !errors.Is(err, identity.ErrNotFound) {
		t.Errorf("set members unknown group: err = %v, want ErrNotFound", err)
	}
	// Onboarding is off on a runtime-only Directory.
	if _, err := d.CreateTenantOrg(ctx, dirTenantA, "tenant-a", nil); !errors.Is(err, ErrOnboardingDisabled) {
		t.Errorf("CreateTenantOrg without onboarding: err = %v", err)
	}
}

func TestSubtreeRules(t *testing.T) {
	t.Parallel()
	other := uuid.MustParse("00000000-0000-4000-8000-0000000000b1")
	for path, want := range map[string]bool{
		"/t/" + dirTenantA.String():             true,
		"/t/" + dirTenantA.String() + "/ou/eng": true,
		"/t/" + other.String():                  false,
		"/t/" + other.String() + "/ou/eng":      false,
		"/t/" + dirTenantA.String() + "x":       false, // prefix of a longer id
		"/t":                                    false,
		"/other/t/" + dirTenantA.String():       false,
	} {
		if got := inTenant(dirTenantA, path); got != want {
			t.Errorf("inTenant(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestDigestIsStableAndSensitive(t *testing.T) {
	t.Parallel()
	a := identity.DirectoryChanges{Users: []identity.DirectoryUser{{KeycloakUserID: "u1", Email: "a@b.test", Enabled: true}}}
	b := a
	b.Users = []identity.DirectoryUser{{KeycloakUserID: "u1", Email: "a@b.test", Enabled: false}}
	da1, _ := digestOf(a)
	da2, _ := digestOf(a)
	db, _ := digestOf(b)
	if da1 != da2 || da1 == db {
		t.Errorf("digests: a=%s a=%s b=%s", da1, da2, db)
	}
}

func TestNewDirectoryValidates(t *testing.T) {
	t.Parallel()
	cfg, _ := config.Load(func(string) (string, bool) { return "", false })
	tel, err := telemetry.New(t.Context(), cfg.Telemetry)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	out, _ := telemetry.NewOutboundClient(tel, telemetry.EgressAny, telemetry.OutboundOptions{})
	run := ClientCredentials{ClientID: "r", ClientSecret: "s"}
	for name, c := range map[string]DirectoryConfig{
		"no base":          {Runtime: run, Registry: noRegistry{}},
		"query in base":    {BaseURL: "http://h?x=1", Runtime: run, Registry: noRegistry{}},
		"no runtime":       {BaseURL: "http://h", Registry: noRegistry{}},
		"no registry":      {BaseURL: "http://h", Runtime: run},
		"same account":     {BaseURL: "http://h", Runtime: run, Registry: noRegistry{}, Onboarding: &run},
		"empty onboarding": {BaseURL: "http://h", Runtime: run, Registry: noRegistry{}, Onboarding: &ClientCredentials{}},
	} {
		if _, err := NewDirectory(c, out); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	if _, err := NewDirectory(DirectoryConfig{BaseURL: "http://h", Runtime: run, Registry: noRegistry{}}, nil); err == nil {
		t.Error("nil outbound client accepted")
	}
}

// existingUserServer serves one existing user with the given groups and
// federated links, and records whether anything was written.
func existingUserServer(t *testing.T, groups, links string) (*httptest.Server, *atomic.Bool) {
	t.Helper()
	var wrote atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-root","name":%q,"path":%q}`, dirTenantA.String(), rootPath(dirTenantA))
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String()+"/admins", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-admins","name":"admins","path":%q}`, rootPath(dirTenantA)+"/admins")
	})
	mux.HandleFunc("GET /admin/realms/nava/users", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `[{"id":"u-1","email":%q}]`, secretEmail)
	})
	mux.HandleFunc("GET /admin/realms/nava/users/u-1/groups", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, groups) })
	mux.HandleFunc("GET /admin/realms/nava/users/u-1/federated-identity", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, links)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			wrote.Store(true)
		}
		w.WriteHeader(http.StatusNoContent)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv, &wrote
}

func TestInviteExistingUserRules(t *testing.T) {
	t.Parallel()
	inA := fmt.Sprintf(`[{"id":"g","path":"/t/%s/ou/eng"}]`, dirTenantA)
	inB := `[{"id":"g","path":"/t/0b000000-0000-4000-8000-00000000000b"}]`
	for _, c := range []struct {
		name, groups, links string
		want                error
	}{
		{"already in the tenant", inA, `[]`, nil},
		{"local user in no tenant (operator)", `[]`, `[]`, identity.ErrInviteRefused},
		{"local user of another tenant", inB, `[]`, identity.ErrInviteRefused},
		{"federated to the tenant, in no group", `[]`, `[{"identityProvider":"idp-a"}]`, nil},
		{"federated to another tenant's IdP", `[]`, `[{"identityProvider":"idp-b"}]`, identity.ErrInviteRefused},
		{"federated to both", `[]`, `[{"identityProvider":"idp-a"},{"identityProvider":"idp-b"}]`, identity.ErrInviteRefused},
		{"federated to the tenant but in another tenant's group", inB, `[{"identityProvider":"idp-a"}]`, identity.ErrInviteRefused},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv, wrote := existingUserServer(t, c.groups, c.links)
			d, _ := directoryFor(t, srv.URL)
			err := d.InviteUser(t.Context(), dirTenantA, secretEmail)
			if c.want == nil {
				if err != nil || !wrote.Load() {
					t.Fatalf("err = %v, wrote = %v, want accepted", err, wrote.Load())
				}
				return
			}
			if !errors.Is(err, c.want) || wrote.Load() {
				t.Fatalf("err = %v, wrote = %v, want %v and no write", err, wrote.Load(), c.want)
			}
		})
	}
}

// An address in a domain the tenant does not own creates no user.
func TestInviteUnownedDomainIsRefusedWithoutWrite(t *testing.T) {
	t.Parallel()
	var wrote atomic.Bool
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-root","path":%q}`, rootPath(dirTenantA))
	})
	mux.HandleFunc("GET /admin/realms/nava/users", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, `[]`) })
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { wrote.Store(true) })
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL)
	if err := d.InviteUser(t.Context(), dirTenantA, "squatter@tenant-b.test"); !errors.Is(err, identity.ErrInviteRefused) {
		t.Fatalf("err = %v, want ErrInviteRefused", err)
	}
	if wrote.Load() {
		t.Error("a write was made")
	}
}

func TestDisableUserRefusesAnyGroupOutsideTheTenant(t *testing.T) {
	t.Parallel()
	for name, path := range map[string]string{
		"other tenant":        "/t/0b000000-0000-4000-8000-00000000000b/ou/x",
		"top-level t":         "/t",
		"other tenant's root": "/t/0b000000-0000-4000-8000-00000000000b",
	} {
		t.Run(name, func(t *testing.T) {
			groups := fmt.Sprintf(`[{"id":"a","path":"/t/%s"},{"id":"b","path":%q}]`, dirTenantA, path)
			srv, wrote := existingUserServer(t, groups, `[]`)
			d, _ := directoryFor(t, srv.URL, withUser)
			if err := d.DisableUser(t.Context(), dirTenantA, uuid.New()); !errors.Is(err, identity.ErrInviteRefused) {
				t.Fatalf("err = %v, want ErrInviteRefused", err)
			}
			if wrote.Load() {
				t.Error("a write was made")
			}
		})
	}
}

func TestIdPConfigAllowList(t *testing.T) {
	t.Parallel()
	ok := IdPSpec{ProviderID: "oidc", Config: map[string]string{"clientId": "x", "tokenUrl": "https://idp.example.com/t"}}
	if err := checkIdPConfig(ok); err != nil {
		t.Errorf("allowed config refused: %v", err)
	}
	for _, key := range []string{"kc.org.domain", "kc.org.broker.redirect.mode.email-matches", "hideOnLoginPage", "trustEmail", "postBrokerLoginFlowAlias", "authenticateByDefault"} {
		bad := IdPSpec{ProviderID: "oidc", Config: map[string]string{"clientId": "x", key: "v"}}
		if err := checkIdPConfig(bad); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("key %q: err = %v, want ErrInvalidInput", key, err)
		}
	}
	if err := checkIdPConfig(IdPSpec{ProviderID: "saml", Config: map[string]string{"clientId": "x"}}); err == nil {
		t.Error("an OIDC key is allowed on a SAML IdP")
	}
}

// If the IdP create fails other than with a 409 the server-derived alias is
// deleted (the create may have landed though the reply was lost); on a 409 it
// is not, because the IdP is not ours. The organization is removed either way.
func TestCreateTenantOrgRollsBackIdP(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name        string
		idpExists   bool // the derived alias exists before the call
		status      int  // answer to the IdP create
		wantErr     error
		wantIdPDel  bool
		wantOrgMade bool
		wantOrgGone bool
	}{
		{name: "server error on a fresh alias", status: http.StatusInternalServerError, wantIdPDel: true, wantOrgMade: true, wantOrgGone: true},
		{name: "conflict on a fresh alias", status: http.StatusConflict, wantOrgMade: true, wantOrgGone: true},
		// TICK-1485: a 400 on a fresh alias is a refusal of the settings.
		{name: "settings refused on a fresh alias", status: http.StatusBadRequest, wantErr: identity.ErrInvalidInput, wantOrgMade: true, wantOrgGone: true},
		// Keycloak answers 400, not 409, for a bad config on an existing
		// alias: the live IdP must survive, and nothing is written.
		{name: "existing idp, create returns 400", idpExists: true, status: http.StatusBadRequest, wantErr: identity.ErrAlreadyExists},
	} {
		t.Run(c.name, func(t *testing.T) {
			var delIdP, madeOrg, delOrg atomic.Bool
			var idpMade atomic.Bool
			mux := http.NewServeMux()
			mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
			})
			idpPath := "/admin/realms/nava/identity-provider/instances/" + TenantIdPAlias(dirTenantA)
			mux.HandleFunc("GET "+idpPath, func(w http.ResponseWriter, _ *http.Request) {
				if c.idpExists || idpMade.Load() {
					fmt.Fprintf(w, `{"alias":%q,"organizationLinks":[]}`, TenantIdPAlias(dirTenantA))
					return
				}
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, kcIdPNotFound)
			})
			mux.HandleFunc("POST /admin/realms/nava/organizations", func(w http.ResponseWriter, _ *http.Request) {
				madeOrg.Store(true)
				w.Header().Set("Location", "http://x/admin/realms/nava/organizations/org-1")
				w.WriteHeader(http.StatusCreated)
			})
			mux.HandleFunc("POST /admin/realms/nava/identity-provider/instances", func(w http.ResponseWriter, _ *http.Request) {
				idpMade.Store(c.status == http.StatusInternalServerError) // the create landed, the reply failed
				w.WriteHeader(c.status)
				if c.status == http.StatusBadRequest {
					fmt.Fprint(w, `{"errorMessage":"bad clientSecret hunter2-secret"}`)
				}
			})
			mux.HandleFunc("DELETE "+idpPath, func(w http.ResponseWriter, _ *http.Request) {
				delIdP.Store(true)
				w.WriteHeader(http.StatusNoContent)
			})
			mux.HandleFunc("DELETE /admin/realms/nava/organizations/org-1", func(w http.ResponseWriter, _ *http.Request) {
				delOrg.Store(true)
				w.WriteHeader(http.StatusNoContent)
			})
			// The read-back (ADR-018 D6): the organization holds no domain, and none
			// was asked for.
			mux.HandleFunc("GET /admin/realms/nava/organizations/org-1", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, `{"id":"org-1","domains":[]}`)
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			d, _ := directoryFor(t, srv.URL, withOnboarding)
			_, err := d.CreateTenantOrg(t.Context(), dirTenantA, "tenant-a", nil)
			if err == nil {
				t.Fatal("CreateTenantOrg succeeded")
			}
			if c.wantErr != nil && !errors.Is(err, c.wantErr) {
				t.Errorf("err = %v, want %v", err, c.wantErr)
			}
			if c.status != http.StatusBadRequest && errors.Is(err, identity.ErrInvalidInput) {
				t.Errorf("status %d became ErrInvalidInput: %v", c.status, err)
			}
			if strings.Contains(err.Error(), "hunter2-secret") {
				t.Errorf("Keycloak's message leaked: %v", err)
			}
			if delIdP.Load() != c.wantIdPDel || madeOrg.Load() != c.wantOrgMade || delOrg.Load() != c.wantOrgGone {
				t.Errorf("idp deleted %v (want %v), org created %v (want %v), org deleted %v (want %v)",
					delIdP.Load(), c.wantIdPDel, madeOrg.Load(), c.wantOrgMade, delOrg.Load(), c.wantOrgGone)
			}
		})
	}
}

// A 400 from the token endpoint during the provider create is our own service
// account failing, not the customer's settings: it is not ErrInvalidInput.
func TestCreateTenantOrgTokenRefusalIsNotInvalidInput(t *testing.T) {
	t.Parallel()
	var tokens atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		if tokens.Add(1) == 1 {
			fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
			return
		}
		w.WriteHeader(http.StatusBadRequest)
	})
	idpPath := "/admin/realms/nava/identity-provider/instances/" + TenantIdPAlias(dirTenantA)
	mux.HandleFunc("GET "+idpPath, func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, kcIdPNotFound)
	})
	mux.HandleFunc("POST /admin/realms/nava/organizations", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://x/admin/realms/nava/organizations/org-1")
		w.WriteHeader(http.StatusCreated)
	})
	// The cached token is refused, so do() fetches a new one: that fetch is a 400.
	mux.HandleFunc("POST /admin/realms/nava/identity-provider/instances", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	})
	mux.HandleFunc("DELETE /admin/realms/nava/organizations/org-1", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	// The read-back (ADR-018 D6): the organization holds no domain, and none
	// was asked for.
	mux.HandleFunc("GET /admin/realms/nava/organizations/org-1", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":"org-1","domains":[]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL, withOnboarding)
	_, err := d.CreateTenantOrg(t.Context(), dirTenantA, "tenant-a", nil)
	if err == nil || errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("err = %v, want a non-ErrInvalidInput failure", err)
	}
}

// The IdP that the rollback finds linked to another organization is never
// deleted, whatever the create said.
func TestCreateTenantOrgRollbackSparesAnIdPLinkedElsewhere(t *testing.T) {
	t.Parallel()
	var delIdP atomic.Bool
	var reads atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	idpPath := "/admin/realms/nava/identity-provider/instances/" + TenantIdPAlias(dirTenantA)
	mux.HandleFunc("GET "+idpPath, func(w http.ResponseWriter, _ *http.Request) {
		// Absent at the pre-check; by rollback time it is linked elsewhere.
		if reads.Add(1) == 1 {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, kcIdPNotFound)
			return
		}
		fmt.Fprint(w, `{"organizationLinks":[{"organizationId":"someone-else"}]}`)
	})
	mux.HandleFunc("POST /admin/realms/nava/organizations", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Location", "http://x/admin/realms/nava/organizations/org-1")
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("POST /admin/realms/nava/identity-provider/instances", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	mux.HandleFunc("DELETE "+idpPath, func(w http.ResponseWriter, _ *http.Request) { delIdP.Store(true) })
	mux.HandleFunc("DELETE /admin/realms/nava/organizations/org-1", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	// The read-back (ADR-018 D6): the organization holds no domain, and none
	// was asked for.
	mux.HandleFunc("GET /admin/realms/nava/organizations/org-1", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"id":"org-1","domains":[]}`)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL, withOnboarding)
	if _, err := d.CreateTenantOrg(t.Context(), dirTenantA, "tenant-a", nil); err == nil {
		t.Fatal("CreateTenantOrg succeeded")
	}
	if delIdP.Load() {
		t.Error("an IdP linked to another organization was deleted")
	}
}

func TestIdPConfigRefusesUnsafeURLs(t *testing.T) {
	t.Parallel()
	bad := []string{
		"http://169.254.169.254/", "https://10.0.0.5/", "https://127.0.0.1/", "https://[::1]/", "https://[::ffff:10.0.0.1]/",
		"https://100.64.0.1/", "https://[fd00::1]/", "https://0.0.0.0/", "https://localhost/", "https://a.localhost/",
		"https://keycloak/", "https://u:p@idp.example.com/", "https://2130706433/", "https://0x7f.1/", "https://0x7f.0xa/", "https://10.0xa/", "https://[::127.0.0.1]/", "ftp://idp.example.com/",
		"//idp.example.com/", "", "https:///x", "https://metadata.internal/",
	}
	for key := range idpURLKeys {
		for _, v := range bad {
			spec := IdPSpec{ProviderID: "oidc", Config: map[string]string{key: v}}
			if key == "singleSignOnServiceUrl" || key == "singleLogoutServiceUrl" {
				spec.ProviderID = "saml"
			}
			if err := checkIdPConfig(spec); !errors.Is(err, identity.ErrInvalidInput) {
				t.Errorf("%s=%q: err = %v, want ErrInvalidInput", key, v, err)
			}
		}
	}
	good := IdPSpec{ProviderID: "oidc", Config: map[string]string{"jwksUrl": "https://login.example.com:8443/certs", "issuer": "https://8.8.8.8/"}}
	if err := checkIdPConfig(good); err != nil {
		t.Errorf("public URL refused: %v", err)
	}
}

// Keycloak refuses an organization whose domain is already linked with a 400.
// Only that refusal is ErrDomainLinked: any other 400 stays an opaque error,
// and nothing is created either way.
func TestCreateTenantOrgDomainLinked(t *testing.T) {
	t.Parallel()
	for _, c := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"duplicate domain", http.StatusBadRequest, `{"errorMessage":"Domain a.test is already linked to organization 1f in realm nava"}`, true},
		{"other 400", http.StatusBadRequest, `{"errorMessage":"Organization name is invalid"}`, false},
		{"400 without body", http.StatusBadRequest, ``, false},
		{"same text on a 409", http.StatusConflict, `{"errorMessage":"Domain a.test is already linked to organization 1f in realm nava"}`, false},
		{"same text on a 500", http.StatusInternalServerError, `{"errorMessage":"Domain a.test is already linked to organization 1f in realm nava"}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			var idpPosts atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
			})
			mux.HandleFunc("GET /admin/realms/nava/identity-provider/instances/"+TenantIdPAlias(dirTenantA), func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(http.StatusNotFound)
				fmt.Fprint(w, kcIdPNotFound)
			})
			mux.HandleFunc("POST /admin/realms/nava/organizations", func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(c.status)
				fmt.Fprint(w, c.body)
			})
			mux.HandleFunc("POST /admin/realms/nava/identity-provider/instances", func(w http.ResponseWriter, _ *http.Request) {
				idpPosts.Add(1)
				w.WriteHeader(http.StatusCreated)
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			d, _ := directoryFor(t, srv.URL, withOnboarding)
			_, err := d.CreateTenantOrg(t.Context(), dirTenantA, "tenant-a", []string{"a.test"})
			if err == nil {
				t.Fatal("CreateTenantOrg succeeded")
			}
			if got := errors.Is(err, ErrDomainLinked); got != c.want {
				t.Errorf("errors.Is(ErrDomainLinked) = %v, want %v (err = %v)", got, c.want, err)
			}
			if idpPosts.Load() != 0 {
				t.Error("an IdP was created after the organization was refused")
			}
		})
	}
}

func TestEnsureAdminGroup(t *testing.T) {
	t.Parallel()
	for _, exists := range []bool{true, false} {
		t.Run(fmt.Sprintf("exists=%v", exists), func(t *testing.T) {
			t.Parallel()
			var created atomic.Int32
			mux := http.NewServeMux()
			mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
			})
			mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
				fmt.Fprintf(w, `{"id":"g-root","name":%q,"path":%q}`, dirTenantA.String(), rootPath(dirTenantA))
			})
			mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String()+"/admins", func(w http.ResponseWriter, _ *http.Request) {
				if !exists && created.Load() == 0 {
					w.WriteHeader(http.StatusNotFound)
					fmt.Fprint(w, kcGroupNotFound)
					return
				}
				fmt.Fprintf(w, `{"id":"g-admins","name":"admins","path":%q}`, rootPath(dirTenantA)+"/admins")
			})
			mux.HandleFunc("POST /admin/realms/nava/groups/g-root/children", func(w http.ResponseWriter, _ *http.Request) {
				created.Add(1)
				w.WriteHeader(http.StatusCreated)
			})
			srv := httptest.NewServer(mux)
			t.Cleanup(srv.Close)
			d, _ := directoryFor(t, srv.URL)
			id, err := d.EnsureAdminGroup(t.Context(), dirTenantA)
			if err != nil || id != "g-admins" {
				t.Fatalf("id = %q, %v", id, err)
			}
			if want := int32(map[bool]int{true: 0, false: 1}[exists]); created.Load() != want {
				t.Errorf("created %d groups, want %d", created.Load(), want)
			}
		})
	}
}

func TestEnsureAdminGroupRefusesNilTenant(t *testing.T) {
	t.Parallel()
	d, _ := directoryFor(t, "http://127.0.0.1:1")
	if _, err := d.EnsureAdminGroup(t.Context(), uuid.Nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Fatalf("err = %v", err)
	}
}

func TestEnsureAuditorGroupCreatesAuditorsNotAdmins(t *testing.T) {
	t.Parallel()
	var created atomic.Int32
	var body atomic.Value
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-root","name":%q,"path":%q}`, dirTenantA.String(), rootPath(dirTenantA))
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String()+"/auditors", func(w http.ResponseWriter, _ *http.Request) {
		if created.Load() == 0 {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, kcGroupNotFound)
			return
		}
		fmt.Fprintf(w, `{"id":"g-auditors","name":"auditors","path":%q}`, rootPath(dirTenantA)+"/auditors")
	})
	mux.HandleFunc("POST /admin/realms/nava/groups/g-root/children", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		body.Store(string(b))
		created.Add(1)
		w.WriteHeader(http.StatusCreated)
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	d, _ := directoryFor(t, srv.URL)
	id, err := d.EnsureAuditorGroup(t.Context(), dirTenantA)
	if err != nil || id != "g-auditors" {
		t.Fatalf("id = %q, %v", id, err)
	}
	if got, _ := body.Load().(string); !strings.Contains(got, `"auditors"`) {
		t.Errorf("created %q, want the auditors group", got)
	}
	if _, err := d.EnsureAuditorGroup(t.Context(), uuid.Nil); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("nil tenant: %v", err)
	}
}

// adoptMux serves a tenant whose auditors group already exists (adopted=true)
// or is created by the call (adopted=false), with the given member JSON.
func adoptMux(adopted bool, members string) http.Handler {
	var created atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("POST /realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(w, `{"access_token":"tok","expires_in":300}`)
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String(), func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"id":"g-root","name":%q,"path":%q}`, dirTenantA.String(), rootPath(dirTenantA))
	})
	mux.HandleFunc("GET /admin/realms/nava/group-by-path/t/"+dirTenantA.String()+"/auditors", func(w http.ResponseWriter, _ *http.Request) {
		if !adopted && created.Load() == 0 {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, kcGroupNotFound)
			return
		}
		fmt.Fprintf(w, `{"id":"g-auditors","name":"auditors","path":%q}`, rootPath(dirTenantA)+"/auditors")
	})
	mux.HandleFunc("POST /admin/realms/nava/groups/g-root/children", func(w http.ResponseWriter, _ *http.Request) {
		created.Add(1)
		w.WriteHeader(http.StatusCreated)
	})
	mux.HandleFunc("GET /admin/realms/nava/groups/g-auditors/members", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("first") != "" && r.URL.Query().Get("first") != "0" {
			fmt.Fprint(w, `[]`)
			return
		}
		fmt.Fprint(w, members)
	})
	return mux
}

func TestEnsureAuditorGroupWarnsWhenAdoptedWithMembers(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(adoptMux(true, `[{"id":"u1"},{"id":"u2"}]`))
	t.Cleanup(srv.Close)
	var buf bytes.Buffer
	d, _ := directoryFor(t, srv.URL, func(c *DirectoryConfig) {
		c.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
	})
	if id, err := d.EnsureAuditorGroup(t.Context(), dirTenantA); err != nil || id != "g-auditors" {
		t.Fatalf("id = %q, %v", id, err)
	}
	out := buf.String()
	if n := strings.Count(out, `"level":"WARN"`); n != 1 {
		t.Fatalf("warnings = %d, want 1: %s", n, out)
	}
	for _, want := range []string{`"tenant_id":"` + dirTenantA.String() + `"`, `"group_path":"` + rootPath(dirTenantA) + `/auditors"`, `"member_count":2`} {
		if !strings.Contains(out, want) {
			t.Errorf("log %s lacks %s", out, want)
		}
	}
}

func TestEnsureAuditorGroupNoWarningWhenCreatedOrEmpty(t *testing.T) {
	t.Parallel()
	for name, h := range map[string]http.Handler{
		"created":       adoptMux(false, `[{"id":"u1"}]`),
		"adopted empty": adoptMux(true, `[]`),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			srv := httptest.NewServer(h)
			t.Cleanup(srv.Close)
			var buf bytes.Buffer
			d, _ := directoryFor(t, srv.URL, func(c *DirectoryConfig) {
				c.Logger = slog.New(slog.NewJSONHandler(&buf, nil))
			})
			if _, err := d.EnsureAuditorGroup(t.Context(), dirTenantA); err != nil {
				t.Fatal(err)
			}
			if buf.Len() != 0 {
				t.Errorf("unexpected log: %s", buf.String())
			}
		})
	}
}

func TestIdPConfigDevHosts(t *testing.T) {
	t.Parallel()
	mk := func(u string) IdPSpec {
		return IdPSpec{ProviderID: "oidc", Config: map[string]string{"clientId": "x", "tokenUrl": u, "jwksUrl": u, "issuer": u}}
	}
	standin := "http://keycloak:8080/realms/standin-company/protocol/openid-connect/token"
	if err := checkIdPConfig(mk(standin)); !errors.Is(err, identity.ErrInvalidInput) {
		t.Errorf("setting unset: err = %v, want ErrInvalidInput", err)
	}
	hosts := []string{"keycloak:8080"}
	if err := checkIdPConfigWith(mk(standin), hosts); err != nil {
		t.Errorf("listed host refused: %v", err)
	}
	for _, u := range []string{
		"http://keycloak:8081/x", "http://keycloak/x", "http://10.0.0.5/x", "https://10.0.0.5/x", "http://127.0.0.1:8080/x",
		"http://localhost:8080/x", "http://169.254.169.254/x", "http://[::1]:8080/x", "http://keycloak:8080@10.0.0.5/x", "http://u:p@keycloak:8080/x",
		"ftp://keycloak:8080/x", "//keycloak:8080/x",
	} {
		if err := checkIdPConfigWith(mk(u), hosts); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%q with keycloak:8080 allowed: err = %v, want ErrInvalidInput", u, err)
		}
	}
}

// The path prefix (TICK-986): a listed host is allowed only under the
// stand-in realm, so a request cannot aim a URL at another realm.
func TestIdPConfigDevHostsPathPrefix(t *testing.T) {
	t.Parallel()
	mk := func(u string) IdPSpec {
		return IdPSpec{ProviderID: "oidc", Config: map[string]string{"clientId": "x", "tokenUrl": u, "jwksUrl": u}}
	}
	hosts := []string{"keycloak:8080"}
	for _, u := range []string{
		"http://keycloak:8080/realms/standin-company/protocol/openid-connect/certs",
		"http://keycloak:8080/realms/standin-company/",
	} {
		if err := checkIdPConfigWith(mk(u), hosts); err != nil {
			t.Errorf("%q refused: %v", u, err)
		}
	}
	for _, u := range []string{
		"http://keycloak:8080/realms/master/protocol/openid-connect/token",
		"http://keycloak:8080/realms/standin-company",
		"http://keycloak:8080/realms/standin-company-evil/x",
		"http://keycloak:8080/realms/standin-company/../master/x",
		"http://keycloak:8080/realms/standin-company/%2e%2e/master/x",
		"http://keycloak:8080/realms/standin-company/..%2fmaster/x",
		"http://keycloak:8080/realms/standin-company/..;/master/x",
		"http://keycloak:8080/realms/standin%2Dcompany/x",
		"http://keycloak:8080/%72ealms/standin-company/x",
		"http://keycloak:8080/realms//standin-company/x",
		"http://keycloak:8080/Realms/standin-company/x",
		"http://keycloak:8080/",
		"http://keycloak:8080",
		"http://keycloak:8080/admin/realms/standin-company/x",
	} {
		if err := checkIdPConfigWith(mk(u), hosts); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("%q accepted: err = %v, want ErrInvalidInput", u, err)
		}
	}
}
