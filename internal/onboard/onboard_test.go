package onboard

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
)

type fakeStore struct {
	mu        sync.Mutex
	rows      map[uuid.UUID][]byte
	active    map[uuid.UUID]bool
	suspended map[uuid.UUID]bool
	bindings  map[uuid.UUID]string
	completes int
	binds     int
	domains   map[string]uuid.UUID
	failOnce  error
	lockHeld  map[uuid.UUID]*sync.Mutex
	// held answers each TenantLock.Held call, numbered from 1 per Onboard;
	// nil is "still held".
	held      func(call int) error
	heldCalls int
	abandoned map[uuid.UUID]bool
	onBind    func()

	names []string // display name of each created row, in order

	adminGroups map[uuid.UUID]string
	adminWrites int
	adminErr    error

	auditorGroups map[uuid.UUID]string
	auditorWrites int

	seeded   map[uuid.UUID]entitytypes.SeedInput // by version id
	seedErr  error
	seedFail int // fail the Nth call (1-based), once
	seedCall int

	chains             map[uuid.UUID]bool
	chainErr           error
	chainCalls         int
	chainAfterActivate bool
}

func newStore() *fakeStore {
	return &fakeStore{rows: map[uuid.UUID][]byte{}, active: map[uuid.UUID]bool{}, suspended: map[uuid.UUID]bool{}, bindings: map[uuid.UUID]string{}, lockHeld: map[uuid.UUID]*sync.Mutex{}, domains: map[string]uuid.UUID{}, adminGroups: map[uuid.UUID]string{}, auditorGroups: map[uuid.UUID]string{}, chains: map[uuid.UUID]bool{}, abandoned: map[uuid.UUID]bool{}}
}

// fakeLock is a TenantLock over a mutex; held, when set, answers Held.
type fakeLock struct {
	unlock func()
	held   func() error
}

func (l *fakeLock) Held(context.Context) error {
	if l.held == nil {
		return nil
	}
	return l.held()
}

func (l *fakeLock) Release() { l.unlock() }

func (s *fakeStore) Lock(_ context.Context, id uuid.UUID) (TenantLock, error) {
	s.mu.Lock()
	m := s.lockHeld[id]
	if m == nil {
		m = &sync.Mutex{}
		s.lockHeld[id] = m
	}
	s.mu.Unlock()
	m.Lock()
	return &fakeLock{unlock: m.Unlock, held: func() error {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.heldCalls++
		if s.held == nil {
			return nil
		}
		return s.held(s.heldCalls)
	}}, nil
}

func (s *fakeStore) Begin(_ context.Context, id uuid.UUID, hash []byte, domains []string, displayName string) (State, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.rows[id]; !ok {
		s.names = append(s.names, displayName)
	}
	if h, ok := s.rows[id]; ok {
		if s.abandoned[id] {
			return State{}, ErrAbandoned
		}
		if string(h) != string(hash) {
			return State{}, ErrKeyReuse
		}
		return State{Active: s.active[id] && !s.suspended[id], Suspended: s.suspended[id]}, nil
	}
	for _, d := range domains {
		if owner, taken := s.domains[d]; taken && owner != id {
			return State{}, ErrDomainClaimed
		}
	}
	for _, d := range domains {
		s.domains[d] = id
	}
	s.rows[id] = hash
	return State{}, nil
}

func (s *fakeStore) Bind(_ context.Context, id uuid.UUID, _, orgID, _ string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failOnce != nil {
		err := s.failOnce
		s.failOnce = nil
		return err
	}
	if s.onBind != nil {
		s.onBind()
	}
	if s.abandoned[id] {
		return ErrAbandoned
	}
	s.bindings[id] = orgID
	s.binds++
	return nil
}

func (s *fakeStore) RecordAdminGroup(_ context.Context, id uuid.UUID, kc string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.adminErr != nil {
		return s.adminErr
	}
	s.adminGroups[id] = kc // one row per tenant: a retry overwrites, never adds
	s.adminWrites++
	return nil
}

func (s *fakeStore) RecordAuditorGroup(_ context.Context, id uuid.UUID, kc string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.auditorGroups[id] = kc
	s.auditorWrites++
	return nil
}

func (s *fakeStore) SeedEntityType(_ context.Context, id uuid.UUID, in entitytypes.SeedInput) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seedCall++
	if s.seedErr != nil {
		return false, s.seedErr
	}
	if s.seedFail == s.seedCall {
		return false, errors.New("crash")
	}
	if s.seeded == nil {
		s.seeded = map[uuid.UUID]entitytypes.SeedInput{}
	}
	if _, ok := s.seeded[in.VersionID]; ok {
		return false, nil
	}
	s.seeded[in.VersionID] = in
	return true, nil
}

func (s *fakeStore) Activate(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.active[id] {
		return ErrNotProvisioning
	}
	s.active[id] = true
	s.completes++
	return nil
}

// TenantOwnsEmailDomain is the fake nava_app read: only the tenant's own row.
func (s *fakeStore) TenantOwnsEmailDomain(_ context.Context, id uuid.UUID, d string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.domains[d] == id, nil
}

type fakeDir struct {
	mu   sync.Mutex
	orgs map[uuid.UUID]string
	// orgDomains are the domains each organization holds, by org id; search,
	// when set, answers OrgsByDomain instead.
	orgDomains map[string][]string
	search     func(domain string) ([]keycloak.TenantOrg, error)
	searches   []string
	deleted    []string
	deleteErr  error
	// finds counts FindTenantOrg calls; deleteCtxErr is the context error
	// DeleteTenantOrg saw.
	finds        int
	deleteCtxErr error
	creates      int
	invites      []string
	inviteErr    error
	createErr    error

	groupEnsures int
	auditEnsures int
	groupErr     error
	specSeen     keycloak.IdPSpec
	specs        *Specs
}

func (d *fakeDir) CreateTenantOrg(ctx context.Context, id uuid.UUID, _ string, domains []string) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.createErr != nil {
		return "", d.createErr
	}
	if _, ok := d.orgs[id]; ok {
		return "", identity.ErrAlreadyExists
	}
	spec, err := d.specs.Source(ctx, id)
	if err != nil {
		return "", err
	}
	d.specSeen = spec
	d.creates++
	d.orgs[id] = "org-" + id.String()
	if d.orgDomains == nil {
		d.orgDomains = map[string][]string{}
	}
	d.orgDomains[d.orgs[id]] = domains
	return d.orgs[id], nil
}

// OrgsByDomain finds the organizations whose domains hold domain; the alias
// of org-<id> is t-<id>.
func (d *fakeDir) OrgsByDomain(_ context.Context, domain string) ([]keycloak.TenantOrg, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.searches = append(d.searches, domain)
	if d.search != nil {
		return d.search(domain)
	}
	var out []keycloak.TenantOrg
	for org, doms := range d.orgDomains {
		for _, x := range doms {
			if x == domain {
				out = append(out, keycloak.TenantOrg{ID: org, Alias: "t-" + strings.TrimPrefix(org, "org-")})
			}
		}
	}
	return out, nil
}

func (d *fakeDir) DeleteTenantOrg(ctx context.Context, id uuid.UUID, orgID string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.deleted = append(d.deleted, orgID)
	d.deleteCtxErr = ctx.Err()
	if d.deleteErr != nil {
		return d.deleteErr
	}
	if d.orgs[id] == orgID {
		delete(d.orgs, id)
	}
	delete(d.orgDomains, orgID)
	return nil
}

func (d *fakeDir) InviteUser(_ context.Context, _ uuid.UUID, email string) error {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.invites = append(d.invites, email)
	return d.inviteErr
}

func (d *fakeDir) EnsureAdminGroup(_ context.Context, id uuid.UUID) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.groupEnsures++
	return "kc-admins-" + id.String(), d.groupErr
}

func (d *fakeDir) EnsureAuditorGroup(_ context.Context, id uuid.UUID) (string, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.auditEnsures++
	return "kc-auditors-" + id.String(), nil
}

func (d *fakeDir) FindTenantOrg(_ context.Context, id uuid.UUID, _ string) (string, bool, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.finds++
	o, ok := d.orgs[id]
	return o, ok, nil
}

type fakeResolver map[string][]string

func (r fakeResolver) LookupNetIP(_ context.Context, _, host string) ([]netip.Addr, error) {
	var out []netip.Addr
	for _, a := range r[host] {
		out = append(out, netip.MustParseAddr(a))
	}
	if len(out) == 0 {
		return nil, errors.New("no such host")
	}
	return out, nil
}

//nolint:gochecknoglobals // test fixtures
var okResolver = fakeResolver{"idp.example.org": {"93.184.216.34"}, "internal.example.org": {"10.0.0.5"}, "meta.example.org": {"169.254.169.254"}}

func newSvc(t *testing.T) (*Service, *fakeStore, *fakeDir) {
	t.Helper()
	st := newStore()
	specs := NewSpecs()
	dir := &fakeDir{orgs: map[uuid.UUID]string{}, specs: specs}
	svc, err := New(Options{Store: st, Directory: dir, Finder: dir, Domains: st, ACL: &fakeACL{}, Actions: &fakeActions{}, Index: noIndex{}, Specs: specs, Resolver: okResolver,
		Issuer: "https://kc/realms/nava", Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return svc, st, dir
}

func validReq() Request {
	return Request{
		AdminEmail:   "admin@acme.test",
		EmailDomains: []string{"acme.test"},
		IdP: IdPRequest{ProviderID: "oidc", DisplayName: "Acme", Config: map[string]string{
			"clientId": "c", "clientSecret": "s", "tokenUrl": "https://idp.example.org/token",
			"authorizationUrl": "https://idp.example.org/auth", "jwksUrl": "https://idp.example.org/jwks",
		}},
	}
}

//nolint:gochecknoglobals // test fixtures
var op1 = identity.Operator{PrincipalID: "op-1"}

func TestOnboardCreatesAndActivates(t *testing.T) {
	svc, st, dir := newSvc(t)
	res, err := svc.Onboard(t.Context(), op1, "key-1", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	if res.TenantID != TenantID("op-1", "key-1") || res.Replayed {
		t.Errorf("result = %+v", res)
	}
	if !st.active[res.TenantID] || st.bindings[res.TenantID] == "" || dir.creates != 1 || len(dir.invites) != 1 {
		t.Errorf("active=%v binding=%q creates=%d invites=%v", st.active[res.TenantID], st.bindings[res.TenantID], dir.creates, dir.invites)
	}
	if dir.specSeen.Config["validateSignature"] != "true" || dir.specSeen.Config["syncMode"] != "IMPORT" {
		t.Errorf("spec not pinned: %v", dir.specSeen.Config)
	}
}

func TestOnboardReplayOfActiveTenantChangesNothing(t *testing.T) {
	svc, _, dir := newSvc(t)
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if err != nil || !res.Replayed || dir.creates != 1 || len(dir.invites) != 1 {
		t.Fatalf("replay: %+v, %v, creates=%d invites=%d", res, err, dir.creates, len(dir.invites))
	}
}

// CI-9 (ADR-016): a replay for a suspended tenant is refused right after
// Begin: no Keycloak call, no write, not activated again. A different body is
// still key reuse.
func TestOnboardReplayOfSuspendedTenantIsRefused(t *testing.T) {
	svc, st, dir := newSvc(t)
	res, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	st.suspended[res.TenantID] = true
	type counts struct{ creates, invites, groups, auditors, binds, completes, chains, seeds int }
	now := func() counts {
		return counts{dir.creates, len(dir.invites), dir.groupEnsures, dir.auditEnsures, st.binds, st.completes, st.chainCalls, st.seedCall}
	}
	before := now()
	got, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if !errors.Is(err, ErrTenantSuspended) || got != (Result{}) {
		t.Fatalf("replay = %+v, %v; want ErrTenantSuspended", got, err)
	}
	if after := now(); after != before {
		t.Errorf("the refused replay did work: %+v, want %+v", after, before)
	}
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("other"), validReq()); !errors.Is(err, ErrKeyReuse) {
		t.Errorf("another body = %v, want ErrKeyReuse", err)
	}
}

func TestOnboardSameKeyDifferentBodyIsReuseAndCreatesNothing(t *testing.T) {
	svc, st, dir := newSvc(t)
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h1"), validReq()); err != nil {
		t.Fatal(err)
	}
	creates, completes := dir.creates, st.completes
	_, err := svc.Onboard(t.Context(), op1, "k", []byte("h2"), validReq())
	if !errors.Is(err, ErrKeyReuse) || dir.creates != creates || st.completes != completes || st.binds != 1 {
		t.Fatalf("err=%v creates %d->%d completes %d->%d", err, creates, dir.creates, completes, st.completes)
	}
}

// A failure between org creation and the binding insert leaves the tenant
// provisioning; the retry reuses the one org and writes the one binding.
func TestOnboardResumesAfterFailureBetweenOrgAndBinding(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.failOnce = errors.New("killed")
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err == nil {
		t.Fatal("first call should fail")
	}
	id := TenantID("op-1", "k")
	if st.active[id] || len(dir.orgs) != 1 {
		t.Fatalf("after failure: active=%v orgs=%d", st.active[id], len(dir.orgs))
	}
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	if dir.creates != 1 || len(dir.orgs) != 1 || st.completes != 1 || !st.active[id] {
		t.Errorf("creates=%d orgs=%d completes=%d active=%v", dir.creates, len(dir.orgs), st.completes, st.active[id])
	}
}

// A setup's tenant id is derived on the server (ADR-001-E3, ADR-018 D11):
// operator 2 replaying operator 1's key gets another tenant id and
// never touches operator 1's tenant.
func TestOnboardOperatorsDoNotShareTenants(t *testing.T) {
	svc, st, _ := newSvc(t)
	r1, err := svc.Onboard(t.Context(), op1, "shared", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	req2 := validReq()
	req2.AdminEmail, req2.EmailDomains = "admin@other.test", []string{"other.test"}
	r2, err := svc.Onboard(t.Context(), identity.Operator{PrincipalID: "op-2"}, "shared", []byte("h"), req2)
	if err != nil {
		t.Fatal(err)
	}
	if r1.TenantID == r2.TenantID || r2.Replayed {
		t.Fatalf("tenant ids %v %v replayed=%v", r1.TenantID, r2.TenantID, r2.Replayed)
	}
	if st.bindings[r1.TenantID] == st.bindings[r2.TenantID] {
		t.Error("tenants share an org")
	}
}

func TestOnboardInviteRefusedLooksLikeSuccess(t *testing.T) {
	svc, _, dir := newSvc(t)
	dir.inviteErr = identity.ErrInviteRefused
	res, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if err != nil || res.Replayed {
		t.Fatalf("refused invite: %+v, %v", res, err)
	}
}

// Activation is the last step: a failed invite leaves the tenant
// provisioning, and the retry completes it. A replay that fails again is an
// error, never a 200.
func TestOnboardInviteFailureLeavesProvisioningAndRetryCompletes(t *testing.T) {
	svc, st, dir := newSvc(t)
	id := TenantID("op-1", "k")
	dir.inviteErr = errors.New("keycloak down")
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err == nil {
		t.Fatal("want error")
	}
	if st.active[id] {
		t.Fatal("tenant is active after a failed invite")
	}
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err == nil {
		t.Fatal("a replay whose invite fails again must be an error")
	}
	if st.active[id] {
		t.Fatal("tenant is active after a second failed invite")
	}
	dir.inviteErr = nil
	res, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if err != nil || res.Replayed || !st.active[id] {
		t.Fatalf("retry: %+v, %v, active=%v", res, err, st.active[id])
	}
	if dir.creates != 1 || len(dir.invites) != 3 {
		t.Errorf("creates=%d invites=%d, want 1 and 3", dir.creates, len(dir.invites))
	}
}

// The domain is owned by another tenant: Bind skips it, the ownership read
// finds none of the tenant's own, nothing is invited and the tenant stays
// provisioning.
func TestOnboardDomainOwnedByAnotherTenant(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.domains["acme.test"] = uuid.New()
	_, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if !errors.Is(err, ErrDomainClaimed) || len(dir.invites) != 0 || st.active[TenantID("op-1", "k")] {
		t.Fatalf("err=%v invites=%d", err, len(dir.invites))
	}
}

func TestOnboardBindConflict(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.failOnce = ErrConflict
	_, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if !errors.Is(err, ErrConflict) || len(dir.invites) != 0 || st.active[TenantID("op-1", "k")] {
		t.Fatalf("err=%v invites=%d", err, len(dir.invites))
	}
}

func TestOnboardConcurrentSameTenantCreatesOneOrg(t *testing.T) {
	svc, _, dir := newSvc(t)
	var wg sync.WaitGroup
	for range 8 {
		wg.Go(func() {
			if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if dir.creates != 1 || len(dir.orgs) != 1 {
		t.Errorf("creates=%d orgs=%d, want 1", dir.creates, len(dir.orgs))
	}
}

func TestOnboardRejectsInvalidRequests(t *testing.T) {
	cases := map[string]struct {
		mut  func(*Request)
		want string
	}{
		"public domain":         {func(r *Request) { r.EmailDomains = []string{"gmail.com"}; r.AdminEmail = "a@gmail.com" }, "/email_domains"},
		"public domain upper":   {func(r *Request) { r.EmailDomains = []string{"GMAIL.com"}; r.AdminEmail = "a@gmail.com" }, "/email_domains"},
		"no domains":            {func(r *Request) { r.EmailDomains = nil }, "/email_domains"},
		"bad domain":            {func(r *Request) { r.EmailDomains = []string{"nodot"} }, "/email_domains"},
		"admin outside domains": {func(r *Request) { r.AdminEmail = "a@other.test" }, "/admin_email"},
		"bad admin":             {func(r *Request) { r.AdminEmail = "not an email" }, "/admin_email"},
		"bad provider":          {func(r *Request) { r.IdP.ProviderID = "ldap" }, "/identity_provider/provider_id"},
		"http url":              {func(r *Request) { r.IdP.Config["tokenUrl"] = "http://idp.example.org/token" }, "/identity_provider/config"},
		"private host":          {func(r *Request) { r.IdP.Config["jwksUrl"] = "https://internal.example.org/jwks" }, "/identity_provider/config"},
		"metadata ip":           {func(r *Request) { r.IdP.Config["authorizationUrl"] = "https://meta.example.org/x" }, "/identity_provider/config"},
		"literal loopback":      {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://127.0.0.1/token" }, "/identity_provider/config"},
		"literal link-local":    {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://[fe80::1]/token" }, "/identity_provider/config"},
		"unresolvable":          {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://nope.example.org/t" }, "/identity_provider/config"},
		"localhost":             {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://localhost/t" }, "/identity_provider/config"},
		"alias key":             {func(r *Request) { r.IdP.Config["alias"] = "idp-other-tenant" }, "/identity_provider/config"},
		"saml artifact url": {func(r *Request) {
			r.IdP.ProviderID = "saml"
			r.IdP.Config = map[string]string{"artifactResolutionServiceUrl": "https://internal.example.org/x"}
		}, "/identity_provider/config"},
		"unknown key":      {func(r *Request) { r.IdP.Config["kc.org.broker.redirect.mode.email-matches"] = "true" }, "/identity_provider/config"},
		"cgnat":            {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://100.64.0.1/t" }, "/identity_provider/config"},
		"nat64 private v4": {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://[64:ff9b::a00:1]/t" }, "/identity_provider/config"},
		"benchmark net":    {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://198.18.0.1/t" }, "/identity_provider/config"},
		"zero net":         {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://0.1.2.3/t" }, "/identity_provider/config"},
		"userinfo in url":  {func(r *Request) { r.IdP.Config["tokenUrl"] = "https://u:p@idp.example.org/t" }, "/identity_provider/config"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			svc, st, dir := newSvc(t)
			req := validReq()
			c.mut(&req)
			_, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), req)
			var fe *FieldError
			if !errors.As(err, &fe) || fe.Pointer != c.want || !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want field %s", err, c.want)
			}
			if len(st.rows) != 0 || dir.creates != 0 {
				t.Error("something was created for an invalid request")
			}
		})
	}
}

func TestOnboardOverridesSignatureAndSyncMode(t *testing.T) {
	svc, _, dir := newSvc(t)
	req := validReq()
	req.IdP.Config["syncMode"] = "FORCE"
	req.IdP.Config["validateSignature"] = "false"
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), req); err != nil {
		t.Fatal(err)
	}
	if c := dir.specSeen.Config; c["syncMode"] != "IMPORT" || c["validateSignature"] != "true" {
		t.Errorf("config = %v", c)
	}
}

func TestTenantIDIsStableAndPerOperator(t *testing.T) {
	a := TenantID("a", "k")
	if a != TenantID("a", "k") || TenantID("a", "k") == TenantID("b", "k") || TenantID("a", "k") == TenantID("a", "j") {
		t.Fatal("tenant id derivation")
	}
	if TenantID("ab", "c") == TenantID("a", "bc") {
		t.Fatal("principal and key run together")
	}
	if got := TenantID("a", "k").Version(); got != 5 {
		t.Errorf("version = %d, want 5", got)
	}
}

func TestSpecsSourceWithoutSpecFails(t *testing.T) {
	if _, err := NewSpecs().Source(t.Context(), uuid.New()); err == nil {
		t.Fatal("want error")
	}
}

// Keycloak refuses an organization with a linked domain before Bind runs: the
// service answers ErrDomainClaimed, not an opaque create error.
func TestOnboardKeycloakDomainLinkedIsDomainClaimed(t *testing.T) {
	svc, st, dir := newSvc(t)
	dir.createErr = fmt.Errorf("keycloak admin: create: %w", keycloak.ErrDomainLinked)
	_, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if !errors.Is(err, ErrDomainClaimed) {
		t.Fatalf("err = %v, want ErrDomainClaimed", err)
	}
	if len(st.bindings) != 0 || len(dir.invites) != 0 {
		t.Errorf("bindings=%v invites=%v after a refused onboarding", st.bindings, dir.invites)
	}
}

// Another tenant owns the domain: Begin refuses it, Keycloak is never called
// and no row is left for the refused tenant.
func TestOnboardRefusesADomainAnotherTenantOwnsBeforeKeycloak(t *testing.T) {
	svc, st, dir := newSvc(t)
	if _, err := svc.Onboard(t.Context(), op1, "a", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	creates := dir.creates
	_, err := svc.Onboard(t.Context(), op1, "b", []byte("h2"), validReq())
	if !errors.Is(err, ErrDomainClaimed) {
		t.Fatalf("err = %v, want ErrDomainClaimed", err)
	}
	if _, left := st.rows[TenantID("op-1", "b")]; left || dir.creates != creates {
		t.Errorf("row left = %v, creates %d -> %d", left, creates, dir.creates)
	}
}

func TestOnboardRecordsAdminGroupOnceAndRetryAddsNone(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.failOnce = errors.New("killed")
	_, _ = svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	// A replay of the active tenant touches nothing.
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	id := TenantID("op-1", "k")
	if len(st.adminGroups) != 1 || st.adminGroups[id] != "kc-admins-"+id.String() || st.adminWrites != 1 || dir.groupEnsures != 1 {
		t.Errorf("groups=%v writes=%d ensures=%d", st.adminGroups, st.adminWrites, dir.groupEnsures)
	}
}

func TestOnboardRecordsAuditorGroupOnce(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.failOnce = errors.New("killed")
	_, _ = svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	for range 2 {
		if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
			t.Fatal(err)
		}
	}
	id := TenantID("op-1", "k")
	if len(st.auditorGroups) != 1 || st.auditorGroups[id] != "kc-auditors-"+id.String() || st.auditorWrites != 1 || dir.auditEnsures != 1 {
		t.Errorf("groups=%v writes=%d ensures=%d", st.auditorGroups, st.auditorWrites, dir.auditEnsures)
	}
	if AuditorGroupID(id) == AdminGroupID(id) {
		t.Error("auditor and admin group ids must differ")
	}
}

func TestAdminGroupIDIsStableAndPerTenant(t *testing.T) {
	a, b := TenantID("op", "a"), TenantID("op", "b")
	if AdminGroupID(a) != uuid.NewSHA1(Namespace, []byte("admin-group:"+a.String())) || AdminGroupID(a) == AdminGroupID(b) || AdminGroupID(a) == a {
		t.Error("admin group id must be stable, per tenant, and not the tenant id")
	}
}

// The admin must not be invited, and the tenant not activated, when the admin
// group could not be created or recorded.
func TestOnboardAdminGroupFailureStopsBeforeInvite(t *testing.T) {
	for name, set := range map[string]func(*fakeStore, *fakeDir){
		"directory": func(_ *fakeStore, d *fakeDir) { d.groupErr = errors.New("kc down") },
		"store":     func(s *fakeStore, _ *fakeDir) { s.adminErr = errors.New("db down") },
		"missing":   func(s *fakeStore, _ *fakeDir) { s.adminErr = fmt.Errorf("record: %w", ErrAdminGroupMissing) },
	} {
		t.Run(name, func(t *testing.T) {
			svc, st, dir := newSvc(t)
			set(st, dir)
			if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err == nil {
				t.Fatal("want error")
			}
			if len(dir.invites) != 0 || st.completes != 0 {
				t.Errorf("invites=%v completes=%d", dir.invites, st.completes)
			}
		})
	}
}

// The log line for ErrAdminGroupMissing carries the tenant id and the Keycloak
// group id: the operator runbook relies on both.
func TestOnboardAdminGroupMissingLogsBothIDs(t *testing.T) {
	svc, st, _ := newSvc(t)
	var buf bytes.Buffer
	svc.o.Log = slog.New(slog.NewJSONHandler(&buf, nil))
	st.adminErr = fmt.Errorf("record: %w", ErrAdminGroupMissing)
	_, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if !errors.Is(err, ErrAdminGroupMissing) {
		t.Fatalf("err = %v, want ErrAdminGroupMissing", err)
	}
	var rec map[string]any
	if err := json.Unmarshal(buf.Bytes(), &rec); err != nil {
		t.Fatalf("log line %q: %v", buf.String(), err)
	}
	tenant := TenantID(op1.PrincipalID, "k").String()
	kc := "kc-admins-" + tenant
	if rec["level"] != "ERROR" || rec["tenant_id"] != tenant || rec["keycloak_group_id"] != kc {
		t.Errorf("log = %v, want ERROR with tenant_id %s and keycloak_group_id %s", rec, tenant, kc)
	}
}

func TestOnboardSeedsThreeTypesWithDeterministicIDs(t *testing.T) {
	svc, st, _ := newSvc(t)
	res, err := svc.Onboard(t.Context(), op1, "key-seed", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.seeded) != 3 {
		t.Fatalf("seeded %d types, want 3", len(st.seeded))
	}
	prefixes := map[string]string{"incident": "INC", "request": "REQ", "change": "CHG"}
	for key, prefix := range prefixes {
		in, ok := st.seeded[EntityVersionID(res.TenantID, key, 1)]
		if !ok {
			t.Fatalf("%s: version 1 not seeded under its UUIDv5 id", key)
		}
		if in.DefinitionID != EntityDefinitionID(res.TenantID, key) || in.Definition.NumberPrefix != prefix || in.Definition.Key != key {
			t.Errorf("%s: seeded %+v", key, in)
		}
	}
	if EntityDefinitionID(res.TenantID, "incident") == EntityDefinitionID(res.TenantID, "request") ||
		EntityDefinitionID(res.TenantID, "incident") == EntityDefinitionID(uuid.New(), "incident") ||
		EntityVersionID(res.TenantID, "incident", 1) == EntityVersionID(res.TenantID, "incident", 2) {
		t.Error("entity ids are not a stable function of (tenant, key, version)")
	}
}

// A crash between templates leaves the tenant provisioning with some types
// seeded; the retry finishes the rest and never duplicates.
func TestOnboardSeedCrashThenRetryGivesThreeTypesOnce(t *testing.T) {
	svc, st, _ := newSvc(t)
	st.seedFail = 2
	if _, err := svc.Onboard(t.Context(), op1, "key-crash", []byte("h"), validReq()); err == nil {
		t.Fatal("want the seed failure")
	}
	id := TenantID("op-1", "key-crash")
	if st.active[id] || len(st.seeded) != 1 {
		t.Fatalf("after crash: active=%v seeded=%d, want provisioning with 1", st.active[id], len(st.seeded))
	}
	if _, err := svc.Onboard(t.Context(), op1, "key-crash", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	if !st.active[id] || len(st.seeded) != 3 {
		t.Errorf("after retry: active=%v seeded=%d, want active with 3", st.active[id], len(st.seeded))
	}
	// The replay of the active tenant seeds nothing more.
	calls := st.seedCall
	if res, err := svc.Onboard(t.Context(), op1, "key-crash", []byte("h"), validReq()); err != nil || !res.Replayed || st.seedCall != calls {
		t.Errorf("replay: %+v, %v, seed calls %d -> %d", res, err, calls, st.seedCall)
	}
}

func TestOnboardSeedErrorStopsBeforeActivation(t *testing.T) {
	svc, st, dir := newSvc(t)
	st.seedErr = errors.New("db down")
	if _, err := svc.Onboard(t.Context(), op1, "key-err", []byte("h"), validReq()); err == nil {
		t.Fatal("want error")
	}
	if st.active[TenantID("op-1", "key-err")] || len(dir.invites) != 0 {
		t.Errorf("active=%v invites=%v, want a provisioning tenant with no invite", st.active[TenantID("op-1", "key-err")], dir.invites)
	}
}

func (s *fakeStore) SeedAuditChain(_ context.Context, id uuid.UUID) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.chainErr != nil {
		return s.chainErr
	}
	if s.active[id] {
		s.chainAfterActivate = true
	}
	s.chains[id] = true // one head per tenant: a retry overwrites, never adds
	s.chainCalls++
	return nil
}

// The audited writes (chain head and seal start row) commit while the tenant
// is provisioning, before Activate (TICK-441 activation order).
func TestOnboardSeedsAuditChainBeforeActivation(t *testing.T) {
	svc, st, _ := newSvc(t)
	res, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq())
	if err != nil {
		t.Fatal(err)
	}
	if !st.chains[res.TenantID] || st.chainCalls != 1 || st.chainAfterActivate {
		t.Errorf("chain=%v calls=%d afterActivate=%v, want seeded once, before Activate", st.chains[res.TenantID], st.chainCalls, st.chainAfterActivate)
	}
}

// A failed seed leaves the tenant provisioning; the retry seeds and activates.
func TestOnboardSeedFailureLeavesProvisioningAndRetryFinishes(t *testing.T) {
	svc, st, _ := newSvc(t)
	st.chainErr = errors.New("crash")
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err == nil {
		t.Fatal("want the seed error")
	}
	id := TenantID("op-1", "k")
	if st.active[id] {
		t.Fatal("tenant activated after a failed seed")
	}
	st.chainErr = nil
	if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
		t.Fatal(err)
	}
	if !st.active[id] || !st.chains[id] || st.chainAfterActivate {
		t.Errorf("active=%v chain=%v afterActivate=%v", st.active[id], st.chains[id], st.chainAfterActivate)
	}
}

// The dev allowance (TICK-967): default off, exact hosts only.
const standinPath = "/realms/standin-company/protocol/openid-connect/"

func standinConfig(host string) map[string]string {
	return map[string]string{
		"clientId": "c", "clientSecret": "s",
		"authorizationUrl": "http://" + host + standinPath + "auth", "tokenUrl": "http://" + host + standinPath + "token",
		"jwksUrl": "http://" + host + standinPath + "jwks",
	}
}

func TestBuildSpecDevHosts(t *testing.T) {
	ctx := t.Context()
	in := func(cfg map[string]string) IdPRequest { return IdPRequest{ProviderID: "oidc", Config: cfg} }
	res := fakeResolver{"keycloak": {"10.1.2.3"}}

	// Unset: the stand-in host is refused, as before.
	for _, hosts := range [][]string{nil, {}} {
		if _, ptr := buildSpec(ctx, res, hosts, in(standinConfig("keycloak:8080"))); ptr == "" {
			t.Errorf("hosts %v: stand-in host accepted with the setting unset", hosts)
		}
	}
	// On: the named host is accepted.
	hosts := []string{"keycloak:8080"}
	if _, ptr := buildSpec(ctx, res, hosts, in(standinConfig("keycloak:8080"))); ptr != "" {
		t.Errorf("named host refused at %s", ptr)
	}
	// On: every other private, loopback, link-local or look-alike host is still refused.
	for _, h := range []string{
		"keycloak", "keycloak:8081", "keycloak.:8080", "KEYCLOAK2:8080", "10.0.0.5", "10.0.0.5:8080", "127.0.0.1:8080", "localhost:8080",
		"[::1]:8080", "169.254.169.254", "169.254.169.254:8080", "192.168.1.1", "100.64.0.1", "evil.keycloak:8080", "keycloak:8080@10.0.0.5",
	} {
		if _, ptr := buildSpec(ctx, res, hosts, in(standinConfig(h))); ptr == "" {
			t.Errorf("host %q accepted with only keycloak:8080 allowed", h)
		}
	}
	// Mixed: one listed URL does not excuse another URL in the same config.
	mixed := standinConfig("keycloak:8080")
	mixed["jwksUrl"] = "http://10.0.0.5/jwks"
	if _, ptr := buildSpec(ctx, res, hosts, in(mixed)); ptr == "" {
		t.Error("an unlisted private jwksUrl was accepted next to listed URLs")
	}
	// The pinned settings still hold on the allowed path.
	spec, _ := buildSpec(ctx, res, hosts, in(standinConfig("keycloak:8080")))
	if spec.Config["validateSignature"] != "true" || spec.Config["syncMode"] != "IMPORT" {
		t.Errorf("spec not pinned: %v", spec.Config)
	}
}

// The path prefix (TICK-986): the listed host is accepted only under the
// stand-in realm. The admin-API path case lives in the keycloak package
// test (navalint forbids that literal here); both gates share the helper.
func TestBuildSpecDevHostsPathPrefix(t *testing.T) {
	ctx := t.Context()
	res := fakeResolver{"keycloak": {"10.1.2.3"}}
	hosts := []string{"keycloak:8080"}
	for _, key := range []string{"authorizationUrl", "tokenUrl", "jwksUrl"} {
		for _, path := range []string{
			"/realms/master/protocol/openid-connect/certs",
			"/realms/standin-company",
			"/realms/standin-company-evil/x",
			"/realms/standin-company/../master/x",
			"/realms/standin-company/%2e%2e/master/x",
			"/realms/standin-company/..;/master/x",
			"/realms/standin%2Dcompany/x",
			"/",
			"",
		} {
			cfg := standinConfig("keycloak:8080")
			cfg[key] = "http://keycloak:8080" + path
			if _, ptr := buildSpec(ctx, res, hosts, IdPRequest{ProviderID: "oidc", Config: cfg}); ptr == "" {
				t.Errorf("%s path %q accepted", key, path)
			}
		}
	}
}

func TestOnboardDisplayName(t *testing.T) {
	name := func(v string) *string { return &v }
	t.Run("absent writes no name", func(t *testing.T) {
		svc, st, _ := newSvc(t)
		if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), validReq()); err != nil {
			t.Fatal(err)
		}
		if len(st.names) != 1 || st.names[0] != "" {
			t.Errorf("names = %q, want one empty", st.names)
		}
	})
	t.Run("present is stored NFC and trimmed", func(t *testing.T) {
		svc, st, _ := newSvc(t)
		req := validReq()
		req.DisplayName = name("  Cafe" + string(rune(0x301)) + " ")
		if _, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), req); err != nil {
			t.Fatal(err)
		}
		if want := "Caf" + string(rune(0xE9)); len(st.names) != 1 || st.names[0] != want {
			t.Errorf("names = %q, want %q", st.names, want)
		}
	})
	for _, bad := range []string{"", "   ", "a@b", "a\x00b", strings.Repeat("x", 129)} {
		t.Run("refused "+bad, func(t *testing.T) {
			svc, st, dir := newSvc(t)
			req := validReq()
			req.DisplayName = name(bad)
			_, err := svc.Onboard(t.Context(), op1, "k", []byte("h"), req)
			var fe *FieldError
			if !errors.As(err, &fe) || fe.Pointer != "/display_name" || !errors.Is(err, ErrInvalid) {
				t.Fatalf("err = %v, want field /display_name", err)
			}
			if len(st.rows) != 0 || len(st.names) != 0 || dir.creates != 0 {
				t.Error("something was written or created for a refused name: no row, no Keycloak call")
			}
		})
	}
}

// TICK-1639 (ADR-017 D11): the issuer of a support page's company sign-in.
func TestCheckIssuer(t *testing.T) {
	t.Parallel()
	hosts := []string{"keycloak:8080"}
	for issuer, ok := range map[string]bool{
		"https://idp.example.org":                              true,
		"https://idp.example.org/tenant/":                      true,
		"http://idp.example.org":                               false,
		"https://idp.example.org?x":                            false,
		"https://idp.example.org#":                             false,
		"https://u@idp.example.org":                            false,
		"https://idp.example.org/a b":                          false,
		"https://internal.example.org":                         false,
		"https://meta.example.org":                             false,
		"https://169.254.169.254":                              false,
		"https://localhost":                                    false,
		"https://nowhere.example.org":                          false,
		"https:idp.example.org":                                false,
		"http://keycloak:8080/realms/standin-company":          true,
		"http://keycloak:8080/realms/standin-company/":         true,
		"http://keycloak:8080/realms/standin-company-2":        false,
		"http://keycloak:8080/realms/standin-company/../nava":  false,
		"http://keycloak:8080/realms/nava":                     false,
		"http://keycloak:8080":                                 false,
		"http://keycloak:8080/realms/standin-company?realms=x": false,
	} {
		if err := CheckIssuer(t.Context(), okResolver, hosts, issuer); (err == nil) != ok {
			t.Errorf("CheckIssuer(%q) = %v, want accepted %v", issuer, err, ok)
		}
		if ok && strings.HasPrefix(issuer, "http://") && CheckIssuer(t.Context(), okResolver, nil, issuer) == nil {
			t.Errorf("CheckIssuer(%q) accepted with no development host", issuer)
		}
	}
}
