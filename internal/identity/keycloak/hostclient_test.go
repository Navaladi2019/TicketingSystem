package keycloak

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// fakeClients is the part of Keycloak EnsureHostClient calls: the token
// endpoint, POST /clients (201, or 409 on a known clientId) and GET /clients.
type fakeClients struct {
	mu      sync.Mutex
	clients map[string]kcClient
	posts   int
	deletes int
}

func newFakeClients(t *testing.T) (*fakeClients, *httptest.Server) {
	t.Helper()
	f := &fakeClients{clients: map[string]kcClient{}}
	mux := http.NewServeMux()
	mux.HandleFunc("/realms/nava/protocol/openid-connect/token", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":300}`)
	})
	// The client registration service: 201, or 400 for a known clientId, as
	// Keycloak answers it.
	mux.HandleFunc("/realms/nava/clients-registrations/default", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		f.posts++
		var c kcClient
		if r.Method != http.MethodPost || json.NewDecoder(r.Body).Decode(&c) != nil {
			http.Error(w, "bad", http.StatusBadRequest)
			return
		}
		if _, ok := f.clients[c.ClientID]; ok {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_client_metadata","error_description":"Client `+c.ClientID+` already exists"}`)
			return
		}
		f.clients[c.ClientID] = c
		w.WriteHeader(http.StatusCreated)
	})
	// view-clients: the admin read the adoption uses. POST here would be
	// manage-clients, which the onboarding account does not hold.
	mux.HandleFunc("/admin/realms/nava/clients", func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.Method {
		case http.MethodGet:
			out := []kcClient{}
			if c, ok := f.clients[r.URL.Query().Get("clientId")]; ok {
				out = append(out, c)
			}
			_ = json.NewEncoder(w).Encode(out)
		case http.MethodDelete:
			f.deletes++
		default:
			w.WriteHeader(http.StatusForbidden)
		}
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return f, srv
}

func hostSpec(_ string) identity.HostClientSpec {
	return identity.HostClientSpec{
		ClientID: "host-1", DisplayName: "Host", RedirectURIs: []string{"https://host.example/cb"},
		WebOrigins: []string{"https://host.example"},
	}
}

func hostDirectory(t *testing.T, srv *httptest.Server) *Directory {
	t.Helper()
	d, _ := directoryFor(t, srv.URL, withOnboarding)
	return d
}

func TestEnsureHostClientCreatesTheS1Shape(t *testing.T) {
	f, srv := newFakeClients(t)
	if err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h1")); err != nil {
		t.Fatalf("EnsureHostClient = %v", err)
	}
	c := f.clients["host-1"]
	if !c.PublicClient || !c.StandardFlowEnabled || c.DirectAccessGrantsEnabled || c.ImplicitFlowEnabled || c.ServiceAccountsEnabled {
		t.Errorf("flows = %+v, want public standard-flow only", c)
	}
	if c.Attributes[pkceMethodAttr] != "S256" || c.Attributes[HostClientMarkerAttr] != "true" {
		t.Errorf("attributes = %v", c.Attributes)
	}
	for _, s := range []string{"oauth2.device.authorization.grant.enabled", "oidc.ciba.grant.enabled", "standard.token.exchange.enabled"} {
		if v, ok := c.Attributes[s]; !ok || v != "false" {
			t.Errorf("%s = %q (sent: %v), want false", s, v, ok)
		}
	}
	if !slices.Equal(c.DefaultClientScopes, []string{"basic", "nava-idp", "nava-api-audience"}) ||
		!slices.Equal(c.OptionalClientScopes, []string{"organization"}) || slices.Contains(c.DefaultClientScopes, "organization") {
		t.Errorf("scopes default %v optional %v", c.DefaultClientScopes, c.OptionalClientScopes)
	}
}

// The retry after a crash between the Keycloak create and the row: Keycloak
// answers 409, the marked client of the same configuration is adopted, and the
// hash it carries comes back.
func TestEnsureHostClientAdoptsItsOwnEarlierCreate(t *testing.T) {
	f, srv := newFakeClients(t)
	d := hostDirectory(t, srv)
	if err := d.EnsureHostClient(t.Context(), hostSpec("h1")); err != nil {
		t.Fatal(err)
	}
	// The same configuration is adopted, whoever asks: who the replay belongs
	// to is the registry row's to say.
	for i := range 2 {
		if err := d.EnsureHostClient(t.Context(), hostSpec("h1")); err != nil {
			t.Fatalf("adopt %d = %v", i, err)
		}
	}
	if len(f.clients) != 1 || f.deletes != 0 {
		t.Errorf("clients %d deletes %d, want 1 and 0", len(f.clients), f.deletes)
	}
}

func TestEnsureHostClientNeverAdoptsAnUnmarkedOrDifferentClient(t *testing.T) {
	for name, mutate := range map[string]func(*kcClient){
		"no marker":          func(c *kcClient) { delete(c.Attributes, HostClientMarkerAttr) },
		"marker not true":    func(c *kcClient) { c.Attributes[HostClientMarkerAttr] = "false" },
		"other redirect":     func(c *kcClient) { c.RedirectURIs = []string{"https://evil.example/cb"} },
		"extra redirect":     func(c *kcClient) { c.RedirectURIs = append(c.RedirectURIs, "https://evil.example/cb") },
		"other origin":       func(c *kcClient) { c.WebOrigins = []string{"https://evil.example"} },
		"confidential":       func(c *kcClient) { c.PublicClient = false },
		"direct grants":      func(c *kcClient) { c.DirectAccessGrantsEnabled = true },
		"no pkce":            func(c *kcClient) { c.Attributes[pkceMethodAttr] = "" },
		"organization dflt":  func(c *kcClient) { c.DefaultClientScopes = append(c.DefaultClientScopes, "organization") },
		"disabled":           func(c *kcClient) { c.Enabled = false },
		"device login":       func(c *kcClient) { c.Attributes["oauth2.device.authorization.grant.enabled"] = "true" },
		"ciba":               func(c *kcClient) { c.Attributes["oidc.ciba.grant.enabled"] = "true" },
		"token exchange":     func(c *kcClient) { c.Attributes["standard.token.exchange.enabled"] = "true" },
		"a switch not false": func(c *kcClient) { c.Attributes["oidc.ciba.grant.enabled"] = "" },
	} {
		t.Run(name, func(t *testing.T) {
			f, srv := newFakeClients(t)
			d := hostDirectory(t, srv)
			if err := d.EnsureHostClient(t.Context(), hostSpec("h1")); err != nil {
				t.Fatal(err)
			}
			c := f.clients["host-1"]
			mutate(&c)
			f.clients["host-1"] = c
			before, _ := json.Marshal(c)
			if err := d.EnsureHostClient(t.Context(), hostSpec("h1")); !errors.Is(err, identity.ErrClientConflict) {
				t.Fatalf("err = %v, want ErrClientConflict", err)
			}
			after, _ := json.Marshal(f.clients["host-1"])
			if string(before) != string(after) || f.deletes != 0 {
				t.Errorf("the existing client changed or was deleted")
			}
		})
	}
}

// A client registered before the switches were sent has none of them, and
// Keycloak's default is off (ADR-007-A4 A4-15).
func TestEnsureHostClientAdoptsAClientWithoutTheSwitches(t *testing.T) {
	f, srv := newFakeClients(t)
	d := hostDirectory(t, srv)
	if err := d.EnsureHostClient(t.Context(), hostSpec("h1")); err != nil {
		t.Fatal(err)
	}
	c := f.clients["host-1"]
	c.Attributes = map[string]string{pkceMethodAttr: "S256", HostClientMarkerAttr: "true"}
	f.clients["host-1"] = c
	if err := d.EnsureHostClient(t.Context(), hostSpec("h1")); err != nil {
		t.Errorf("err = %v, want the client adopted", err)
	}
}

func TestEnsureHostClientNeedsTheOnboardingAccountAndAValidSpec(t *testing.T) {
	_, srv := newFakeClients(t)
	d, _ := directoryFor(t, srv.URL)
	if err := d.EnsureHostClient(t.Context(), hostSpec("h")); !errors.Is(err, ErrOnboardingDisabled) {
		t.Errorf("no onboarding account: %v", err)
	}
	d = hostDirectory(t, srv)
	for _, s := range []identity.HostClientSpec{
		{},
	} {
		if err := d.EnsureHostClient(t.Context(), s); !errors.Is(err, identity.ErrInvalidInput) {
			t.Errorf("spec %+v: %v, want ErrInvalidInput", s, err)
		}
	}
}

func TestEnsureHostClientErrorNamesNoBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/token") {
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":300}`)
			return
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = io.WriteString(w, "secret-body")
	}))
	t.Cleanup(srv.Close)
	err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h"))
	if err == nil || strings.Contains(err.Error(), "secret-body") || errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("err = %v", err)
	}
}

// Keycloak answers a registration it refuses for another reason with 400 too:
// only the "already exists" text is adoption, anything else is an error and
// nothing is read.
func TestEnsureHostClientOtherRegistrationRefusalIsNotAdopted(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":300}`)
		case strings.Contains(r.URL.Path, "/clients-registrations/"):
			w.WriteHeader(http.StatusForbidden)
			_, _ = io.WriteString(w, `{"error":"insufficient_scope"}`)
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
	}))
	t.Cleanup(srv.Close)
	err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h"))
	if err == nil || errors.Is(err, identity.ErrClientConflict) || errors.Is(err, identity.ErrAlreadyExists) {
		t.Errorf("err = %v, want a plain error", err)
	}
}

// Any 400 is looked up: a 400 for another reason, with no client of that id,
// is reported as the 400, with Keycloak's own words in the error.
func TestEnsureHostClientOther400IsReportedWithKeycloaksWords(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":300}`)
		case strings.Contains(r.URL.Path, "/clients-registrations/"):
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, `{"error":"invalid_client_metadata","error_description":"Invalid redirect uri"}`)
		default:
			_, _ = io.WriteString(w, `[]`)
		}
	}))
	t.Cleanup(srv.Close)
	err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h"))
	if err == nil || errors.Is(err, identity.ErrClientConflict) || errors.Is(err, identity.ErrAlreadyExists) ||
		!strings.Contains(err.Error(), "invalid_client_metadata: Invalid redirect uri") {
		t.Errorf("err = %v, want the 400 with Keycloak's words", err)
	}
}

// regServer answers the token endpoint, the registration service with reg
// (called with the 0-based attempt) and GET /clients with list.
func regServer(t *testing.T, reg func(w http.ResponseWriter, attempt int), list func(w http.ResponseWriter)) *httptest.Server {
	t.Helper()
	attempt := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/token"):
			_, _ = io.WriteString(w, `{"access_token":"tok","expires_in":300}`)
		case strings.Contains(r.URL.Path, "/clients-registrations/"):
			reg(w, attempt)
			attempt++
		default:
			list(w)
		}
	}))
	t.Cleanup(srv.Close)
	return srv
}

func inUse(w http.ResponseWriter, _ int) {
	w.WriteHeader(http.StatusBadRequest)
	_, _ = io.WriteString(w, `{"error":"invalid_client_metadata","error_description":"Client Identifier in use"}`)
}

// A clientId that Keycloak reports in use but the lookup does not return, or
// returns under another id, is a conflict, never an adoption.
func TestEnsureHostClientInUseWithoutAMatchingClientIsAConflict(t *testing.T) {
	for name, body := range map[string]string{"none": `[]`, "other id": `[{"clientId":"someone-else"}]`} {
		srv := regServer(t, inUse, func(w http.ResponseWriter) { _, _ = io.WriteString(w, body) })
		if err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h")); !errors.Is(err, identity.ErrClientConflict) {
			t.Errorf("%s: %v, want ErrClientConflict", name, err)
		}
	}
}

func TestEnsureHostClientLookupFailureIsAnError(t *testing.T) {
	srv := regServer(t, inUse, func(w http.ResponseWriter) { w.WriteHeader(http.StatusInternalServerError) })
	err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h"))
	if err == nil || errors.Is(err, identity.ErrClientConflict) {
		t.Errorf("err = %v, want a plain error", err)
	}
}

// A 401 on the registration drops the cached token and retries once.
func TestEnsureHostClientRetriesOnceOnA401(t *testing.T) {
	srv := regServer(t, func(w http.ResponseWriter, attempt int) {
		if attempt == 0 {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.WriteHeader(http.StatusCreated)
	}, func(http.ResponseWriter) {})
	spec := hostSpec("h")
	spec.WebOrigins = nil
	if err := hostDirectory(t, srv).EnsureHostClient(t.Context(), spec); err != nil {
		t.Errorf("err = %v, want nil after the retry", err)
	}
}

func TestEnsureHostClientTokenFailureIsAnError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)
	if err := hostDirectory(t, srv).EnsureHostClient(t.Context(), hostSpec("h")); err == nil {
		t.Error("err = nil, want the token failure")
	}
}

// Keycloak's error text is bounded: a longer reply is dropped, not logged.
func TestRegistrationMessageIsCappedAt256Characters(t *testing.T) {
	long := `{"error":"invalid_client_metadata","error_description":"` + strings.Repeat("x", 300) + `"}`
	if got := registrationMessage([]byte(long)); got != "" {
		t.Errorf("message of %d characters, want it dropped", len(got))
	}
	if got := registrationMessage([]byte(`{"error":"e","error_description":"d"}`)); got != "e: d" {
		t.Errorf("message = %q, want e: d", got)
	}
	if got := registrationMessage([]byte(`not json`)); got != "" {
		t.Errorf("message = %q for a non-JSON body, want empty", got)
	}
}
