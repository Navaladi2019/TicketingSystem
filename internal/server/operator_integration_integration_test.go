//go:build integration

package server_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// S24 P8-17 (TICK-822; ADR-007 D4, D13; rules 6 and 8). fakeIntegrationState
// answers like the Keycloak adapter: create returns the secret once, adopt of
// a marked client returns none, and a service account keeps the organizations
// and groups it was given.

type fakeIntegrationState struct {
	mu       sync.Mutex
	clients  map[string]bool // clientId -> marked
	orgs     map[string][]string
	groups   map[string][]string
	binds    int
	loseOnce bool
	// onBind runs at the start of every bind, with no lock held.
	onBind func()
}

func (f *fakeHostAdmin) integ() *fakeIntegrationState {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.is == nil {
		f.is = &fakeIntegrationState{clients: map[string]bool{}, orgs: map[string][]string{}, groups: map[string][]string{}}
	}
	return f.is
}

func (f *fakeHostAdmin) EnsureIntegrationClient(_ context.Context, spec identity.IntegrationClientSpec) (identity.IntegrationClient, error) {
	s := f.integ()
	s.mu.Lock()
	defer s.mu.Unlock()
	uid := "sa-" + spec.ClientID
	if marked, ok := s.clients[spec.ClientID]; ok {
		if !marked {
			return identity.IntegrationClient{}, identity.ErrClientConflict
		}
		return identity.IntegrationClient{ServiceAccountUserID: uid}, nil
	}
	s.clients[spec.ClientID] = true
	if s.loseOnce {
		s.loseOnce = false
		return identity.IntegrationClient{}, errors.New("connection lost after create")
	}
	return identity.IntegrationClient{ServiceAccountUserID: uid, Secret: "one-time-secret-" + spec.ClientID}, nil
}

func (f *fakeHostAdmin) TenantOrgID(_ context.Context, tenantID uuid.UUID) (string, error) {
	return "org-" + tenantID.String(), nil
}

func (f *fakeHostAdmin) HasForeignMembership(_ context.Context, _ uuid.UUID, orgID, user string) (bool, error) {
	s := f.integ()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, o := range s.orgs[user] {
		if o != orgID {
			return true, nil
		}
	}
	return false, nil
}

func (f *fakeHostAdmin) BindServiceAccount(_ context.Context, user, orgID string, kcGroups []string) error {
	s := f.integ()
	if s.onBind != nil {
		s.onBind()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.binds++
	for _, o := range s.orgs[user] {
		if o == orgID {
			goto groups
		}
	}
	s.orgs[user] = append(s.orgs[user], orgID)
groups:
	for _, g := range kcGroups {
		if !contains(s.groups[user], g) {
			s.groups[user] = append(s.groups[user], g)
		}
	}
	return nil
}

func contains(l []string, v string) bool {
	for _, x := range l {
		if x == v {
			return true
		}
	}
	return false
}

func integrationBody(clientID string, tenant uuid.UUID, groups ...uuid.UUID) string {
	gs := make([]string, 0, len(groups))
	for _, g := range groups {
		gs = append(gs, `"`+g.String()+`"`)
	}
	return `{"client_id":"` + clientID + `","display_name":"Sample backend","kind":"integration","tenant_id":"` + tenant.String() +
		`","groups":[` + strings.Join(gs, ",") + `],"redirect_uris":[],"web_origins":[]}`
}

// covers: registerEmbeddingClient 201
// 201 with the secret once; the row is kind integration; the tenant is in the
// audit entry and the secret is in neither the audit entry nor the registry.
func TestRegisterIntegrationClientReturnsSecretOnceAndBindsOneTenant(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a := v.operatorToken(t), v.e.a
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", integrationBody("host-backend", a.id, a.adminGroup))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"client_secret":"one-time-secret-host-backend"`) ||
		!strings.Contains(rec.Body.String(), `"tenant_id":"`+a.id.String()+`"`) {
		t.Fatalf("= %d %s, want 201 with the secret and tenant", rec.Code, rec.Body)
	}
	if got := v.count(t, `SELECT count(*) FROM embedding_client_registry WHERE client_id = 'host-backend' AND kind = 'integration' AND state = 'active'`); got != 1 {
		t.Errorf("integration registry rows = %d, want 1", got)
	}
	s := v.hosts.integ()
	if len(s.orgs["sa-host-backend"]) != 1 || s.orgs["sa-host-backend"][0] != "org-"+a.id.String() || len(s.groups["sa-host-backend"]) != 1 || s.groups["sa-host-backend"][0] != "a-admins" {
		t.Errorf("memberships = %v %v, want org of A and its admins group", s.orgs, s.groups)
	}
	if n := v.count(t, `SELECT count(*) FROM platform_audit_log WHERE subject_key = 'host-backend' AND detail::text LIKE '%'||$1||'%'`, a.id.String()); n != 1 {
		t.Errorf("audit entries naming the tenant = %d, want 1", n)
	}
	if n := v.count(t, `SELECT count(*) FROM platform_audit_log WHERE detail::text LIKE '%one-time-secret%'`); n != 0 {
		t.Errorf("audit entries holding the secret = %d, want 0", n)
	}
}

// covers: registerEmbeddingClient 201
// Replay with the same key and body: 201, the same body without the secret and
// with the rotate note; one client, one row, one membership, one audit entry.
func TestRegisterIntegrationClientReplayHasNoSecret(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a := v.operatorToken(t), v.e.a
	body := integrationBody("host-replay", a.id, a.adminGroup)
	v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body)
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body)
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), "client_secret") || !strings.Contains(rec.Body.String(), "secret_note") {
		t.Fatalf("replay = %d %s, want 201 without the secret and with the note", rec.Code, rec.Body)
	}
	if n, _, _, _ := v.platformEntries(t, "host-replay"); n != 1 {
		t.Errorf("audit entries = %d, want 1", n)
	}
	if v.registryRows(t, "host-replay") != 1 || len(v.hosts.integ().orgs["sa-host-replay"]) != 1 {
		t.Errorf("rows or memberships doubled")
	}
}

// Rule 6: the crash-replay order. The process dies right after the Keycloak
// create: no registry row and no membership exist. The replay inserts the
// registry row BEFORE any membership is added (checked inside the bind), so a
// group sync in the gap can never record the service account as kind user.
func TestRegisterIntegrationClientCrashReplayInsertsRegistryRowBeforeMembership(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a := v.operatorToken(t), v.e.a
	s := v.hosts.integ()
	s.loseOnce = true
	body := integrationBody("host-crash", a.id, a.adminGroup)
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body); rec.Code < 500 {
		t.Fatalf("crashed create = %d, want a 5xx", rec.Code)
	}
	if v.registryRows(t, "host-crash") != 0 || s.binds != 0 {
		t.Fatalf("after the crash: rows = %d, binds = %d, want 0 and 0", v.registryRows(t, "host-crash"), s.binds)
	}
	rowAtBind := -1
	s.onBind = func() { rowAtBind = v.registryRows(t, "host-crash") }
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body)
	if rec.Code != http.StatusCreated || strings.Contains(rec.Body.String(), "client_secret") {
		t.Fatalf("replay = %d %s, want 201 without the secret", rec.Code, rec.Body)
	}
	if rowAtBind != 1 {
		t.Errorf("registry rows when the membership was added = %d, want 1 (row before membership)", rowAtBind)
	}
	if v.registryRows(t, "host-crash") != 1 || len(s.orgs["sa-host-crash"]) != 1 || s.binds != 1 {
		t.Errorf("rows = %d, orgs = %v, binds = %d, want one of each", v.registryRows(t, "host-crash"), s.orgs, s.binds)
	}
	if n, _, _, _ := v.platformEntries(t, "host-crash"); n != 1 {
		t.Errorf("audit entries = %d, want 1", n)
	}
}

// Rule 8: one tenant only. The client is registered for A; registering the
// same client_id for B is 409 and no membership is added in B.
func TestRegisterIntegrationClientForSecondTenantIs409AndAddsNoMembership(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a, b := v.operatorToken(t), v.e.a, v.e.b
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", integrationBody("host-two", a.id, a.adminGroup)); rec.Code != http.StatusCreated {
		t.Fatalf("A = %d %s", rec.Code, rec.Body)
	}
	s := v.hosts.integ()
	binds := s.binds
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k2", integrationBody("host-two", b.id, b.adminGroup))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if s.binds != binds || contains(s.orgs["sa-host-two"], "org-"+b.id.String()) || contains(s.groups["sa-host-two"], "b-admins") {
		t.Errorf("B got a membership: binds %d->%d, orgs %v, groups %v", binds, s.binds, s.orgs, s.groups)
	}
}

// Rule 8, the adversarial half: the registry row is missing but the service
// account already sits in A's organization (set by hand). Registering for B is
// 409 and adds nothing in B.
func TestRegisterIntegrationClientRefusesForeignMembershipAndAddsNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a, b := v.operatorToken(t), v.e.a, v.e.b
	s := v.hosts.integ()
	s.clients["host-hand"] = true
	s.orgs["sa-host-hand"] = []string{"org-" + a.id.String()}
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", integrationBody("host-hand", b.id, b.adminGroup))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if s.binds != 0 || contains(s.orgs["sa-host-hand"], "org-"+b.id.String()) {
		t.Errorf("a membership was added in B: binds %d, orgs %v", s.binds, s.orgs)
	}
	// Security review (PR #1113): the refusal must leave no active
	// integration row. Otherwise every later sync records the hand-placed
	// account in A as kind = integration, and the audit entry names B, a
	// tenant it was never bound to.
	if n := v.registryRows(t, "host-hand"); n != 0 {
		t.Errorf("registry rows after the foreign-membership 409 = %d, want 0", n)
	}
	if n, _, _, _ := v.platformEntries(t, "host-hand"); n != 0 {
		t.Errorf("audit entries after the foreign-membership 409 = %d, want 0", n)
	}
}

// covers: registerEmbeddingClient 400
// A missing tenant_id, an unknown tenant and a group of another tenant write
// nothing in the IdP or in Postgres.
func TestRegisterIntegrationClientRefusesBadTenantOrGroupsAndWritesNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a, b := v.operatorToken(t), v.e.a, v.e.b
	cases := map[string]string{
		"missing tenant": `{"client_id":"host-bad","display_name":"x","kind":"integration","redirect_uris":[],"web_origins":[]}`,
		"unknown tenant": integrationBody("host-bad", uuid.New()),
		"foreign group":  integrationBody("host-bad", a.id, b.adminGroup),
		"unknown group":  integrationBody("host-bad", a.id, uuid.New()),
		"with redirects": strings.Replace(integrationBody("host-bad", a.id), `"redirect_uris":[]`, `"redirect_uris":["https://h.example/cb"]`, 1),
	}
	for name, body := range cases {
		wantStatus(t, v.call(t, http.MethodPost, embeddingClientsPath, op, "bad-"+name, body), http.StatusBadRequest, problem.ValidationFailed)
	}
	s := v.hosts.integ()
	if len(s.clients) != 0 || s.binds != 0 || v.registryRows(t, "host-bad") != 0 {
		t.Errorf("something was written: clients %d, binds %d, rows %d", len(s.clients), s.binds, v.registryRows(t, "host-bad"))
	}
}

// covers: registerEmbeddingClient 401
// A tenant token is refused and nothing is written.
func TestRegisterIntegrationClientRefusesTenantToken(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a
	tok := v.tenantToken(t, "someone", "a", "org-a")
	rec := v.call(t, http.MethodPost, embeddingClientsPath, tok, "k1", integrationBody("host-nope", a.id))
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusUnauthorized {
		t.Fatalf("= %d, want 401 or 403", rec.Code)
	}
	if v.registryRows(t, "host-nope") != 0 || len(v.hosts.integ().clients) != 0 {
		t.Errorf("something was written")
	}
}
