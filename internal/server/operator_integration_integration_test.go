//go:build integration

package server_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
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
	hasErr   error
	bindErr  error
	loseOnce bool
	// onBind runs at the start of every bind, with no lock held.
	onBind func()
	// afterCreate runs right after a create, with no lock held.
	afterCreate func()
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
	if s.afterCreate != nil {
		hook := s.afterCreate
		s.afterCreate = nil
		s.mu.Unlock()
		hook()
		s.mu.Lock()
	}
	if s.loseOnce {
		s.loseOnce = false
		return identity.IntegrationClient{}, errors.New("connection lost after create")
	}
	return identity.IntegrationClient{ServiceAccountUserID: uid, Secret: "one-time-secret-" + spec.ClientID}, nil
}

func (f *fakeHostAdmin) TenantOrgID(_ context.Context, tenantID uuid.UUID) (string, error) {
	return "org-" + tenantID.String(), nil
}

// TenantGroupIDs resolves "/t/<tenant>/admins" to a made-up Keycloak id; any
// other path is unknown.
func (f *fakeHostAdmin) TenantGroupIDs(_ context.Context, tenantID uuid.UUID, paths []string) ([]string, error) {
	var out []string
	for _, p := range paths {
		switch p {
		case "/t/" + tenantID.String() + "/admins":
			out = append(out, "kc-"+tenantID.String()+"-admins")
		default:
			return nil, identity.ErrNotFound
		}
	}
	return out, nil
}

func (f *fakeHostAdmin) HasForeignMembership(_ context.Context, _ uuid.UUID, orgID, user string) (bool, error) {
	s := f.integ()
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.hasErr != nil {
		return false, s.hasErr
	}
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
	if s.bindErr != nil {
		return s.bindErr
	}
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

// adminsPath is the path of a tenant's admins group.
func adminsPath(tn etTenant) string { return "/t/" + tn.id.String() + "/admins" }

func integrationBody(clientID string, tenant uuid.UUID, groups ...string) string {
	gs := make([]string, 0, len(groups))
	for _, g := range groups {
		gs = append(gs, `"`+g+`"`)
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
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", integrationBody("host-backend", a.id, adminsPath(a)))
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"client_secret":"one-time-secret-host-backend"`) ||
		!strings.Contains(rec.Body.String(), `"tenant_id":"`+a.id.String()+`"`) {
		t.Fatalf("= %d %s, want 201 with the secret and tenant", rec.Code, rec.Body)
	}
	if got := v.count(t, `SELECT count(*) FROM embedding_client_registry WHERE client_id = 'host-backend' AND kind = 'integration' AND state = 'active'`); got != 1 {
		t.Errorf("integration registry rows = %d, want 1", got)
	}
	if cc := rec.Header().Get("Cache-Control"); cc != "no-store" {
		t.Errorf("Cache-Control = %q, want no-store on the response that carries the secret", cc)
	}
	s := v.hosts.integ()
	if len(s.orgs["sa-host-backend"]) != 1 || s.orgs["sa-host-backend"][0] != "org-"+a.id.String() || len(s.groups["sa-host-backend"]) != 1 || s.groups["sa-host-backend"][0] != "kc-"+a.id.String()+"-admins" {
		t.Errorf("memberships = %v %v, want org of A and its admins group", s.orgs, s.groups)
	}
	es, err := platformtest.Entries(t.Context(), v.e.super, subjects.PlatformEmbeddingClientRegistry, "host-backend")
	if err != nil {
		t.Fatal(err)
	}
	if len(es) != 1 || !strings.Contains(es[0].Detail, a.id.String()) || strings.Contains(es[0].Detail, "one-time-secret") {
		t.Errorf("audit entries = %+v, want one naming the tenant and no secret", es)
	}
	if n := v.count(t, `SELECT (SELECT count(*) FROM embedding_client_registry r WHERE r::text LIKE '%one-time-secret%') +
		(SELECT count(*) FROM idempotency_keys k WHERE strpos(k::text, encode('one-time-secret', 'hex')) > 0)`); n != 0 {
		t.Errorf("%d rows of the registry or the idempotency store hold the secret, want 0", n)
	}
}

// covers: registerEmbeddingClient 201
// Replay with the same key and body: 201, the same body without the secret and
// with the rotate note; one client, one row, one membership, one audit entry.
func TestRegisterIntegrationClientReplayHasNoSecret(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a := v.operatorToken(t), v.e.a
	body := integrationBody("host-replay", a.id, adminsPath(a))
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
	body := integrationBody("host-crash", a.id, adminsPath(a))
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
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", integrationBody("host-two", a.id, adminsPath(a))); rec.Code != http.StatusCreated {
		t.Fatalf("A = %d %s", rec.Code, rec.Body)
	}
	s := v.hosts.integ()
	binds := s.binds
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k2", integrationBody("host-two", b.id, adminsPath(b)))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if s.binds != binds || contains(s.orgs["sa-host-two"], "org-"+b.id.String()) || contains(s.groups["sa-host-two"], "kc-"+b.id.String()+"-admins") {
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
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", integrationBody("host-hand", b.id, adminsPath(b)))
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
		"foreign group":  integrationBody("host-bad", a.id, adminsPath(b)),
		"unknown group":  integrationBody("host-bad", a.id, "/t/"+a.id.String()+"/nope"),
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
// No token is 401 and a tenant token is 403; nothing is written.
func TestRegisterIntegrationClientRefusesTenantToken(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a
	wantStatus(t, v.call(t, http.MethodPost, embeddingClientsPath, "", "k0", integrationBody("host-nope", a.id)), http.StatusUnauthorized, problem.InvalidToken)
	tok := v.tenantToken(t, "a-admin", "tenant-a", "org-a")
	wantStatus(t, v.call(t, http.MethodPost, embeddingClientsPath, tok, "k1", integrationBody("host-nope", a.id)), http.StatusForbidden, problem.Forbidden)
	if v.registryRows(t, "host-nope") != 0 || len(v.hosts.integ().clients) != 0 {
		t.Errorf("something was written")
	}
}

// R1: two identical requests run at once; the one that adopts the client
// inserts the row first. The call that created the client still returns the
// secret, and exactly one response carries it.
func TestRegisterIntegrationClientConcurrentIdenticalRequestsReturnTheSecretOnce(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a := v.operatorToken(t), v.e.a
	body := integrationBody("host-race", a.id, adminsPath(a))
	s := v.hosts.integ()
	// A creates the client and is held until B has adopted it and inserted the row.
	created, release := make(chan struct{}), make(chan struct{})
	s.afterCreate = func() { close(created); <-release }
	var wg sync.WaitGroup
	var recA, recB *httptest.ResponseRecorder
	wg.Add(1)
	go func() {
		defer wg.Done()
		recA = v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body)
	}()
	<-created
	recB = v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body)
	close(release)
	wg.Wait()
	withSecret := 0
	for _, rec := range []*httptest.ResponseRecorder{recA, recB} {
		if rec.Code != http.StatusCreated {
			t.Fatalf("= %d %s, want 201", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), "client_secret") {
			withSecret++
		}
	}
	if withSecret != 1 || !strings.Contains(recA.Body.String(), "client_secret") {
		t.Errorf("responses with the secret = %d (creator has it: %v), want exactly the creator", withSecret, strings.Contains(recA.Body.String(), "client_secret"))
	}
	if v.registryRows(t, "host-race") != 1 {
		t.Errorf("registry rows = %d, want 1", v.registryRows(t, "host-race"))
	}
}

// The same Idempotency-Key and a body that differs only in tenant_id: the row
// exists for A, so B is 409 whichever key was sent, and nothing is bound in B.
func TestRegisterIntegrationClientSameKeyOtherTenantIs409(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a, b := v.operatorToken(t), v.e.a, v.e.b
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "same-key", integrationBody("host-samekey", a.id, adminsPath(a))); rec.Code != http.StatusCreated {
		t.Fatalf("A = %d %s", rec.Code, rec.Body)
	}
	s := v.hosts.integ()
	binds := s.binds
	rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "same-key", integrationBody("host-samekey", b.id, adminsPath(b)))
	wantStatus(t, rec, http.StatusConflict, problem.EmbeddingClientExists)
	if s.binds != binds || contains(s.orgs["sa-host-samekey"], "org-"+b.id.String()) {
		t.Errorf("B got a membership: binds %d->%d, orgs %v", binds, s.binds, s.orgs)
	}
}

// A foreign check that cannot read refuses (500) and writes no row; a bind that
// fails after the row is written is 500 and the replay completes it, with no
// second row and no second audit entry.
func TestRegisterIntegrationClientErrorBranches(t *testing.T) {
	v := newIDEnv(t, nil)
	op, a := v.operatorToken(t), v.e.a
	s := v.hosts.integ()
	body := integrationBody("host-err", a.id, adminsPath(a))

	s.hasErr = errors.New("keycloak unreadable")
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body); rec.Code != http.StatusInternalServerError {
		t.Fatalf("unreadable foreign check = %d %s, want 500", rec.Code, rec.Body)
	}
	if v.registryRows(t, "host-err") != 0 {
		t.Errorf("a row was written although the foreign check could not read")
	}
	s.hasErr = nil

	s.bindErr = errors.New("keycloak down")
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body); rec.Code != http.StatusInternalServerError {
		t.Fatalf("failed bind = %d %s, want 500", rec.Code, rec.Body)
	}
	if v.registryRows(t, "host-err") != 1 || s.binds != 0 {
		t.Errorf("after the failed bind: rows %d binds %d, want 1 and 0", v.registryRows(t, "host-err"), s.binds)
	}
	s.bindErr = nil
	if rec := v.call(t, http.MethodPost, embeddingClientsPath, op, "k1", body); rec.Code != http.StatusCreated {
		t.Fatalf("replay = %d %s, want 201", rec.Code, rec.Body)
	}
	if n, _, _, _ := v.platformEntries(t, "host-err"); n != 1 || v.registryRows(t, "host-err") != 1 || s.binds != 1 {
		t.Errorf("audit entries %d rows %d binds %d, want one of each", n, v.registryRows(t, "host-err"), s.binds)
	}
}
