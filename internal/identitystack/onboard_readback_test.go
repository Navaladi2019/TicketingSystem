//go:build identitystack

package identitystack

// TICK-1524 (S75 P18-03; ADR-018 D6): CI-8 against the real realm `nava`.
// The organization loses its domain between the create and the read-back
// (through the Directory's test hook), check 4 stops a setup that reuses such
// an organization, the clean-up after a cancelled setup deletes only what
// this run created, and each domain_claimed from Keycloak logs the holder's
// alias, never the domain. The database is the fake ci8Store: the setup's
// checks against real PostgreSQL are in internal/db/dbtest.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// ci8Store is an in-memory onboard.Store. abandoned makes Bind (and Begin on
// a repeat) answer ErrAbandoned, as PGStore does for a cancelled tenant.
type ci8Store struct {
	mu        sync.Mutex
	hash      []byte
	active    bool
	abandoned bool
	bound     string
	domains   map[string]uuid.UUID
	// onBind, when set, runs at the start of Bind.
	onBind func()
}

type noopLock struct{}

func (noopLock) Held(context.Context) error { return nil }
func (noopLock) Release()                   {}

func (s *ci8Store) Lock(context.Context, uuid.UUID) (onboard.TenantLock, error) {
	return noopLock{}, nil
}

func (s *ci8Store) Begin(_ context.Context, id uuid.UUID, h []byte, domains []string, _ string) (onboard.State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hash == nil {
		s.hash = h
		for _, d := range domains {
			s.domains[d] = id
		}
	}
	return onboard.State{Active: s.active}, nil
}

func (s *ci8Store) Bind(_ context.Context, _ uuid.UUID, _, orgID, _ string) error {
	if s.onBind != nil {
		s.onBind()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.abandoned {
		return onboard.ErrAbandoned
	}
	s.bound = orgID
	return nil
}

func (s *ci8Store) RecordAdminGroup(context.Context, uuid.UUID, string) error   { return nil }
func (s *ci8Store) RecordAuditorGroup(context.Context, uuid.UUID, string) error { return nil }
func (s *ci8Store) SeedAuditChain(context.Context, uuid.UUID) error             { return nil }
func (s *ci8Store) SeedEntityType(context.Context, uuid.UUID, entitytypes.SeedInput) (bool, error) {
	return true, nil
}

func (s *ci8Store) Activate(context.Context, uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.active = true
	return nil
}

func (s *ci8Store) isActive() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

func (s *ci8Store) TenantOwnsEmailDomain(_ context.Context, id uuid.UUID, d string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.domains[d] == id, nil
}

// syncBuf is a log sink safe for concurrent writes.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (b *syncBuf) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.Write(p)
}

func (b *syncBuf) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.b.String()
}

// warns are the WARN lines logged so far, decoded.
func (b *syncBuf) warns(t *testing.T) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, l := range strings.Split(strings.TrimSpace(b.String()), "\n") {
		var m map[string]any
		if l == "" || json.Unmarshal([]byte(l), &m) != nil {
			continue
		}
		if m["level"] == "WARN" {
			out = append(out, m)
		}
	}
	return out
}

// ci8 is one setup: a tenant derived from a fresh key, its domain, the real
// Directory, the fake store and the service.
type ci8 struct {
	op     identity.Operator
	key    string
	tenant uuid.UUID
	domain string
	dir    *keycloak.Directory
	st     *ci8Store
	svc    *onboard.Service
	logs   *syncBuf
}

func newCI8(t *testing.T, wrap func(*keycloak.Directory) onboard.Directory) *ci8 {
	t.Helper()
	c := &ci8{op: identity.Operator{PrincipalID: "ci8-op-" + uuid.NewString()}, key: uuid.NewString(), logs: &syncBuf{}}
	c.tenant = onboard.TenantID(c.op.PrincipalID, c.key)
	c.domain = "ci8-" + c.tenant.String()[:8] + ".test"
	cleanupTenantOrg(t, c.tenant, onboard.Alias(c.tenant))
	specs := onboard.NewSpecs()
	c.dir = newDirectory(t, newRegistry(), true, specs.Source)
	c.st = &ci8Store{domains: map[string]uuid.UUID{}}
	var dir onboard.Directory = c.dir
	if wrap != nil {
		dir = wrap(c.dir)
	}
	svc, err := onboard.New(onboard.Options{
		Store: c.st, Directory: dir, Finder: c.dir, Domains: c.st, ACL: noACL{}, Actions: noActions{}, Index: noIndex{}, Specs: specs, Resolver: publicResolver{},
		Issuer: baseURL() + "/realms/nava", Log: slog.New(slog.NewJSONHandler(c.logs, nil)),
	})
	if err != nil {
		t.Fatal(err)
	}
	c.svc = svc
	return c
}

func (c *ci8) onboard(ctx context.Context) error {
	_, err := c.svc.Onboard(ctx, c.op, c.key, []byte("h"), onboard.Request{
		AdminEmail:   "admin@" + c.domain,
		EmailDomains: []string{c.domain},
		IdP: onboard.IdPRequest{ProviderID: "oidc", DisplayName: "CI-8", Config: map[string]string{
			"clientId": "nava-broker", "clientSecret": "dev-only-broker-secret", "clientAuthMethod": "client_secret_post",
			"authorizationUrl": "https://idp.example.org/auth", "tokenUrl": "https://idp.example.org/token",
			"jwksUrl": "https://idp.example.org/jwks", "useJwksUrl": "true",
		}},
	})
	return err
}

// checkLog checks the WARN lines: one, with the tenant id and holder alias
// ("" for none), and never the domain.
func (c *ci8) checkLog(t *testing.T, holder string) {
	t.Helper()
	w := c.logs.warns(t)
	if len(w) != 1 {
		t.Fatalf("WARN lines %v, want one", w)
	}
	if w[0]["tenant_id"] != c.tenant.String() {
		t.Errorf("WARN tenant_id = %v, want %s", w[0]["tenant_id"], c.tenant)
	}
	got, has := w[0]["holder_alias"]
	if holder == "" && has || holder != "" && got != holder {
		t.Errorf("WARN holder_alias = %v (present %v), want %q", got, has, holder)
	}
	if strings.Contains(c.logs.String(), c.domain) {
		t.Errorf("a log line names the domain: %s", c.logs)
	}
}

// setOrgDomains replaces an organization's domains with the admin API.
func setOrgDomains(t *testing.T, orgID string, domains ...string) {
	t.Helper()
	code, b := adminRealm(t, "nava", http.MethodGet, "/organizations/"+orgID, nil)
	if code != http.StatusOK {
		t.Fatalf("read org %s: %d %s", orgID, code, b)
	}
	var org map[string]any
	if err := json.Unmarshal(b, &org); err != nil {
		t.Fatal(err)
	}
	doms := make([]map[string]any, 0, len(domains))
	for _, d := range domains {
		doms = append(doms, map[string]any{"name": d, "verified": false})
	}
	org["domains"] = doms
	if code, b := adminRealm(t, "nava", http.MethodPut, "/organizations/"+orgID, org); code != http.StatusNoContent {
		t.Fatalf("set domains of org %s: %d %s", orgID, code, b)
	}
}

// holderOrg creates an organization with alias t-<new uuid>, as a cancelled
// tenant's, and deletes it at the end.
func holderOrg(t *testing.T, domains ...string) (id, alias string) {
	t.Helper()
	alias = "t-" + uuid.NewString()
	id = createOrg(t, alias)
	t.Cleanup(func() { adminRealm(t, "nava", http.MethodDelete, "/organizations/"+id, nil) })
	if len(domains) > 0 {
		setOrgDomains(t, id, domains...)
	}
	return id, alias
}

func idpExists(t *testing.T, tenant uuid.UUID) bool {
	t.Helper()
	code, _ := adminRealm(t, "nava", http.MethodGet, "/identity-provider/instances/"+keycloak.TenantIdPAlias(tenant), nil)
	return code == http.StatusOK
}

// CI-8: an organization without its domain, both ways, and with a crash
// before the read-back.
func TestCI8OrganizationWithoutItsDomainLive(t *testing.T) {
	// (a) The domain moves to another organization (a cancelled tenant's)
	// between the create and the read-back: rolled back, 409 domain_claimed,
	// not active, the holder logged. Once that holder is gone (the cancel
	// repeated) the same key goes active.
	t.Run("lacks it: rolled back, then the same key goes active", func(t *testing.T) {
		c := newCI8(t, nil)
		holderID, holderAlias := holderOrg(t)
		c.dir.SetAfterOrgCreateHook(func(_ context.Context, orgID string) {
			setOrgDomains(t, orgID)
			setOrgDomains(t, holderID, c.domain)
		})
		if err := c.onboard(t.Context()); !errors.Is(err, onboard.ErrDomainClaimed) {
			t.Fatalf("Onboard = %v, want ErrDomainClaimed", err)
		}
		if n := len(orgsByAlias(t, onboard.Alias(c.tenant))); n != 0 || idpExists(t, c.tenant) || c.st.isActive() {
			t.Fatalf("after the read-back: %d organizations, IdP %v, active %v; want none, false, false", n, idpExists(t, c.tenant), c.st.isActive())
		}
		c.checkLog(t, holderAlias)
		c.dir.SetAfterOrgCreateHook(nil)
		adminRealm(t, "nava", http.MethodDelete, "/organizations/"+holderID, nil)
		if err := c.onboard(t.Context()); err != nil || !c.st.isActive() {
			t.Fatalf("the same key after the holder is gone = %v, active %v", err, c.st.isActive())
		}
	})

	// (b) It holds the domain: active.
	t.Run("holds it: active", func(t *testing.T) {
		c := newCI8(t, nil)
		var hooked string
		c.dir.SetAfterOrgCreateHook(func(_ context.Context, orgID string) { hooked = orgID })
		if err := c.onboard(t.Context()); err != nil || !c.st.isActive() {
			t.Fatalf("Onboard = %v, active %v", err, c.st.isActive())
		}
		if ids := orgsByAlias(t, onboard.Alias(c.tenant)); len(ids) != 1 || ids[0] != hooked {
			t.Fatalf("organizations %v, the hook saw %q", ids, hooked)
		}
		if len(c.logs.warns(t)) != 0 {
			t.Errorf("WARN lines on a clean setup: %s", c.logs)
		}
	})

	// (c) A crash before the read-back left the organization and its IdP
	// without the domain, which another organization holds: every retry
	// reuses it, and check 4 stops each one before the invite.
	t.Run("crash before the read-back: check 4 stops every retry", func(t *testing.T) {
		c := newCI8(t, nil)
		spec, _ := oidcSpec(t.Context(), c.tenant)
		dir := newDirectory(t, newRegistry(), true, func(context.Context, uuid.UUID) (keycloak.IdPSpec, error) { return spec, nil })
		orgID, err := dir.CreateTenantOrg(t.Context(), c.tenant, onboard.Alias(c.tenant), []string{c.domain})
		if err != nil {
			t.Fatal(err)
		}
		setOrgDomains(t, orgID)
		_, holderAlias := holderOrg(t, c.domain)
		for i := range 2 {
			if err := c.onboard(t.Context()); !errors.Is(err, onboard.ErrDomainClaimed) || c.st.isActive() {
				t.Fatalf("retry %d = %v, active %v; want ErrDomainClaimed, not active", i, err, c.st.isActive())
			}
			if c.st.bound != orgID {
				t.Fatalf("retry %d bound %q, want the reused organization %q", i, c.st.bound, orgID)
			}
		}
		w := c.logs.warns(t)
		if len(w) != 2 || w[0]["holder_alias"] != holderAlias || w[1]["holder_alias"] != holderAlias {
			t.Fatalf("WARN lines %v, want one per retry naming %s", w, holderAlias)
		}
		if strings.Contains(c.logs.String(), c.domain) {
			t.Errorf("a log line names the domain: %s", c.logs)
		}
	})

	// Keycloak refuses the create outright (another organization holds the
	// domain): 409, the holder logged.
	t.Run("refused create logs the holder", func(t *testing.T) {
		c := newCI8(t, nil)
		_, holderAlias := holderOrg(t, c.domain)
		if err := c.onboard(t.Context()); !errors.Is(err, onboard.ErrDomainClaimed) {
			t.Fatalf("Onboard = %v, want ErrDomainClaimed", err)
		}
		c.checkLog(t, holderAlias)
	})
}

// failingDelete is the real Directory whose DeleteTenantOrg fails.
type failingDelete struct{ *keycloak.Directory }

func (failingDelete) DeleteTenantOrg(context.Context, uuid.UUID, string) error {
	return errors.New("keycloak unreachable")
}

// CI-8, clean-up: this run created the organization and the tenant is
// abandoned at Bind.
func TestCI8CleanUpAfterCancelLive(t *testing.T) {
	t.Run("organization and IdP deleted", func(t *testing.T) {
		c := newCI8(t, nil)
		c.st.abandoned = true
		if err := c.onboard(t.Context()); !errors.Is(err, onboard.ErrAbandoned) {
			t.Fatalf("Onboard = %v, want ErrAbandoned", err)
		}
		if n := len(orgsByAlias(t, onboard.Alias(c.tenant))); n != 0 || idpExists(t, c.tenant) {
			t.Fatalf("%d organizations, IdP %v left; want none", n, idpExists(t, c.tenant))
		}
	})

	t.Run("also when the request was cancelled meanwhile", func(t *testing.T) {
		c := newCI8(t, nil)
		ctx, cancel := context.WithCancel(t.Context())
		defer cancel()
		c.st.onBind = func() {
			c.st.mu.Lock()
			c.st.abandoned = true
			c.st.mu.Unlock()
			cancel()
		}
		if err := c.onboard(ctx); !errors.Is(err, onboard.ErrAbandoned) {
			t.Fatalf("Onboard = %v, want ErrAbandoned", err)
		}
		if n := len(orgsByAlias(t, onboard.Alias(c.tenant))); n != 0 || idpExists(t, c.tenant) {
			t.Fatalf("%d organizations, IdP %v left; want none", n, idpExists(t, c.tenant))
		}
	})

	t.Run("an IdP linked elsewhere is kept", func(t *testing.T) {
		c := newCI8(t, nil)
		spec, _ := oidcSpec(t.Context(), c.tenant)
		dir := newDirectory(t, newRegistry(), true, func(context.Context, uuid.UUID) (keycloak.IdPSpec, error) { return spec, nil })
		orgID, err := dir.CreateTenantOrg(t.Context(), c.tenant, onboard.Alias(c.tenant), []string{c.domain})
		if err != nil {
			t.Fatal(err)
		}
		idp := keycloak.TenantIdPAlias(c.tenant)
		other, _ := holderOrg(t)
		t.Cleanup(func() {
			adminRealm(t, "nava", http.MethodDelete, "/organizations/"+other+"/identity-providers/"+idp, nil)
		})
		if code, b := adminRealm(t, "nava", http.MethodDelete, "/organizations/"+orgID+"/identity-providers/"+idp, nil); code != http.StatusNoContent {
			t.Fatalf("unlink: %d %s", code, b)
		}
		if code, b := adminRealm(t, "nava", http.MethodPost, "/organizations/"+other+"/identity-providers", idp); code != http.StatusNoContent {
			t.Fatalf("link elsewhere: %d %s", code, b)
		}
		if err := dir.DeleteTenantOrg(t.Context(), c.tenant, orgID); err != nil {
			t.Fatal(err)
		}
		if n := len(orgsByAlias(t, onboard.Alias(c.tenant))); n != 0 {
			t.Errorf("%d organizations left, want 0", n)
		}
		if !idpExists(t, c.tenant) || orgIdPCount(t, other) != 1 {
			t.Errorf("the IdP linked elsewhere was deleted (exists %v, other org's IdPs %d)", idpExists(t, c.tenant), orgIdPCount(t, other))
		}
	})

	t.Run("a failed clean-up still answers ErrAbandoned", func(t *testing.T) {
		c := newCI8(t, func(d *keycloak.Directory) onboard.Directory { return failingDelete{d} })
		c.st.abandoned = true
		if err := c.onboard(t.Context()); !errors.Is(err, onboard.ErrAbandoned) {
			t.Fatalf("Onboard = %v, want ErrAbandoned", err)
		}
		if !strings.Contains(c.logs.String(), `"level":"ERROR"`) {
			t.Errorf("the failed clean-up was not logged: %s", c.logs)
		}
	})
}
