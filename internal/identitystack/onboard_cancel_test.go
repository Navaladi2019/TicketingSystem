//go:build identitystack

package identitystack

// TICK-1525 (S75 P18-04; ADR-018): cancelling a failed setup against the real
// Keycloak. CI-6, CI-8 with a real cancel, and CI-11 go through nava-onboard's
// own route and database (make stack-test-onboard). CI-7 runs the cancel in
// process, through a proxy that fails one Keycloak call at a time.

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// cancelTenant posts the cancel to nava-onboard and requires the status.
func cancelTenant(t *testing.T, token string, tenant uuid.UUID, domain string, want int) {
	t.Helper()
	code, b, stderr := operatorPostRaw(t, token, uuid.NewString(), "/api/v1/operator/tenants/"+tenant.String()+"/abandon",
		fmt.Appendf(nil, `{"confirm_domain":%q,"reason_code":"wrong_details"}`, domain))
	if code != want {
		t.Fatalf("cancel of %s: %d %.300s %.300s, want %d", tenant, code, b, stderr, want)
	}
}

// tenantRow is "state|bindings|domains" of a tenant.
func tenantRow(t *testing.T, tenant uuid.UUID) string {
	t.Helper()
	return psqlSuper(t, fmt.Sprintf("SELECT t.state || '|' || (SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = t.id) || '|' || "+
		"(SELECT count(*) FROM tenant_email_domain WHERE tenant_id = t.id) FROM tenants t WHERE t.id = '%s'", tenant))
}

func requireRow(t *testing.T, tenant uuid.UUID, want string) {
	t.Helper()
	if got := tenantRow(t, tenant); got != want {
		t.Fatalf("tenant %s: state|bindings|domains = %q, want %q", tenant, got, want)
	}
}

// stopSetupAt makes the database refuse one tenant's write to a table, so its
// setup stops there with every earlier step done. The trigger names the one
// tenant; release (or Cleanup) removes it.
func stopSetupAt(t *testing.T, tenant uuid.UUID, table string) (release func()) {
	t.Helper()
	schema := "stop_" + strings.ReplaceAll(tenant.String(), "-", "")
	event, col := "INSERT", "tenant_id"
	if table == "tenants" {
		event, col = "UPDATE", "id" // the activation
	}
	psqlSuper(t, fmt.Sprintf("CREATE SCHEMA %[1]s; "+
		"CREATE FUNCTION %[1]s.stop() RETURNS trigger LANGUAGE plpgsql AS 'BEGIN RAISE EXCEPTION ''stopped by the test''; END'; "+
		"CREATE TRIGGER %[1]s BEFORE %[2]s ON public.%[3]s FOR EACH ROW WHEN (NEW.%[4]s = '%[5]s') EXECUTE FUNCTION %[1]s.stop()",
		schema, event, table, col, tenant))
	release = sync.OnceFunc(func() { psqlSuper(t, "DROP SCHEMA "+schema+" CASCADE") })
	t.Cleanup(release)
	return release
}

// secondKey is a new key for the same customer, and the tenant it makes.
func secondKey(t *testing.T) (key string, tenant uuid.UUID) {
	t.Helper()
	key = uuid.NewString()
	tenant = onboard.TenantID(operatorSub, key)
	cleanupTenantOrg(t, tenant, onboard.Alias(tenant))
	return key, tenant
}

// mustFailSetup sends a setup that has to stop with want and leave the tenant
// provisioning.
func mustFailSetup(t *testing.T, token, key string, tenant uuid.UUID, body []byte, want int) {
	t.Helper()
	if code, b := onboardPost(t, token, key, body); code != want {
		t.Fatalf("setup of %s: %d %.300s, want %d", tenant, code, b, want)
	}
	if got := tenantRow(t, tenant); !strings.HasPrefix(got, "provisioning|") {
		t.Fatalf("after the stopped setup: %q, want provisioning", got)
	}
}

// CI-6: a setup stopped after each of its steps is cancelled, and the same
// domain and admin are set up again with a new key: active, and the admin signs
// in. Also with the admin signed in during the failed setup, and with an
// account a sign-in left without a link or an organization.
func TestCancelThenSetUpAgainLive(t *testing.T) {
	stopGroupsync(t)
	type customer struct {
		name, email, pass string
		tenant            uuid.UUID
	}
	var done []customer
	for _, c := range []struct {
		name    string
		stopAt  string // the table whose write is refused
		account string // what the admin's sign-in left behind
	}{
		{name: "no organization", stopAt: ""},
		{name: "before the binding", stopAt: "tenant_identity_binding"},
		{name: "before the entity types", stopAt: "entity_definitions"},
		{name: "before the field indexes", stopAt: "record_index_fields"},
		{name: "before the admins group is recorded", stopAt: "tenant_admin_group"},
		{name: "before the auditors group is recorded", stopAt: "tenant_auditor_group"},
		{name: "before the access policy", stopAt: "acl_versions"},
		{name: "before the audit chain", stopAt: "audit_chain_head"},
		{name: "before the invite", stopAt: "pending_invite"},
		{name: "before the activation", stopAt: "tenants"},
		{name: "admin signed in", stopAt: "tenants", account: "signed in"},
		{name: "account with no link", stopAt: "tenants", account: "halfway"},
	} {
		// No subtest: the tenants live until the one group sync cycle below.
		t.Logf("stopped: %s", c.name)
		key, failed, domain, email := newOnboarding(t)
		realm, pass := "cx-"+failed.String()[:8], "dev-only-"+uuid.NewString()[:8]
		createIdPRealm(t, realm, email, pass)
		op, body := operatorToken(t), onboardBody(email, domain)

		if c.stopAt == "" {
			// Keycloak refuses the organization: another one holds the domain.
			id, _ := holderOrg(t, domain)
			mustFailSetup(t, op, key, failed, body, http.StatusConflict)
			adminRealm(t, "nava", http.MethodDelete, "/organizations/"+id, nil)
		} else {
			release := stopSetupAt(t, failed, c.stopAt)
			mustFailSetup(t, op, key, failed, body, http.StatusInternalServerError)
			release()
			if n := len(orgsByAlias(t, onboard.Alias(failed))); n != 1 {
				t.Fatalf("%d organizations after the stopped setup, want 1", n)
			}
		}
		switch c.account {
		case "signed in":
			pointIdPAt(t, keycloak.TenantIdPAlias(failed), realm)
			brokeredSignIn(t, keycloak.TenantIdPAlias(failed), email, pass)
		case "halfway":
			removalUser(t, email, false)
		}
		if c.account != "" && kcUserByEmail(t, email) == "" {
			t.Fatal("the fixture left no account: the case proves nothing")
		}

		cancelTenant(t, op, failed, domain, http.StatusOK)
		requireRow(t, failed, "abandoned|0|0")
		requireTenantGone(t, removalTenant{id: failed})
		if kcUserByEmail(t, email) != "" {
			t.Fatal("the failed setup's account is left")
		}

		newKey, tenant := secondKey(t)
		mustOnboard(t, op, newKey, body, http.StatusCreated, tenant)
		pointIdPAt(t, keycloak.TenantIdPAlias(tenant), realm)
		orgClaim(t, claims(t, brokeredSignIn(t, keycloak.TenantIdPAlias(tenant), email, pass)), onboard.Alias(tenant))
		done = append(done, customer{c.name, email, pass, tenant})
	}

	// One cycle places every admin; then each one's token resolves to the new
	// tenant. They sign in again, so no token has expired.
	groupsyncOnce(t)
	for _, c := range done {
		tok := brokeredSignIn(t, keycloak.TenantIdPAlias(c.tenant), c.email, c.pass)
		if code, me, raw := getMe(t, tok, "", nil); code != http.StatusOK || me.TenantID != c.tenant {
			t.Errorf("%s: GET /me = %d %s, want 200 in tenant %s", c.name, code, raw, c.tenant)
		}
	}
}

// lateOrganization gives a cancelled tenant an organization that holds the
// domain, as a setup that was still running when it was cancelled can.
func lateOrganization(t *testing.T, tenant uuid.UUID, domain string) {
	t.Helper()
	setOrgDomains(t, createOrg(t, onboard.Alias(tenant)), domain)
}

// CI-8 with a real cancel: an organization of the cancelled tenant holds the
// domain the corrected setup asks for.
func TestCancelHolderOfTheDomainLive(t *testing.T) {
	// failedAndCancelled is a cancelled tenant with a late organization.
	failedAndCancelled := func(t *testing.T) (cancelled uuid.UUID, domain string, body []byte) {
		t.Helper()
		key, cancelled, domain, email := newOnboarding(t)
		op, body := operatorToken(t), onboardBody(email, domain)
		release := stopSetupAt(t, cancelled, "tenants")
		mustFailSetup(t, op, key, cancelled, body, http.StatusInternalServerError)
		release()
		cancelTenant(t, op, cancelled, domain, http.StatusOK)
		return cancelled, domain, body
	}

	t.Run("repeat the cancel, then the same key goes active", func(t *testing.T) {
		cancelled, domain, body := failedAndCancelled(t)
		lateOrganization(t, cancelled, domain)
		op := operatorToken(t)
		key, tenant := secondKey(t)
		mustFailSetup(t, op, key, tenant, body, http.StatusConflict)
		if n := len(orgsByAlias(t, onboard.Alias(tenant))); n != 0 {
			t.Fatalf("the refused setup left %d organizations", n)
		}
		cancelTenant(t, op, cancelled, domain, http.StatusOK)
		requireTenantGone(t, removalTenant{id: cancelled})
		requireRow(t, tenant, "provisioning|0|1") // the repeat freed nothing of the new tenant
		mustOnboard(t, op, key, body, http.StatusCreated, tenant)
	})

	t.Run("crash before the read-back: cancel both, then a new key goes active", func(t *testing.T) {
		cancelled, domain, body := failedAndCancelled(t)
		op := operatorToken(t)
		key, crashed := secondKey(t)
		release := stopSetupAt(t, crashed, "tenant_identity_binding")
		mustFailSetup(t, op, key, crashed, body, http.StatusInternalServerError)
		release()
		orgs := orgsByAlias(t, onboard.Alias(crashed))
		if len(orgs) != 1 {
			t.Fatalf("organizations of the crashed setup: %v, want one", orgs)
		}
		setOrgDomains(t, orgs[0])
		lateOrganization(t, cancelled, domain)

		mustFailSetup(t, op, key, crashed, body, http.StatusConflict)
		cancelTenant(t, op, cancelled, domain, http.StatusOK)
		// The holder is gone, but every repeat reuses the organization without
		// its domain: the runbook's second row.
		mustFailSetup(t, op, key, crashed, body, http.StatusConflict)
		cancelTenant(t, op, crashed, domain, http.StatusOK)
		requireRow(t, crashed, "abandoned|0|0")
		requireTenantGone(t, removalTenant{id: crashed})

		newKey, tenant := secondKey(t)
		mustOnboard(t, op, newKey, body, http.StatusCreated, tenant)
	})
}

// CI-11: A is cancelled and its domain set up as B, with a person signed in and
// another whose sign-in stopped halfway. Repeating the cancel of A changes
// nothing of B, in Keycloak or in the database.
func TestCancelRepeatLeavesTheCorrectedTenantLive(t *testing.T) {
	stopGroupsync(t) // a cycle would place B's admin between the two readings
	key, a, domain, email := newOnboarding(t)
	realm, pass := "cx-"+a.String()[:8], "dev-only-"+uuid.NewString()[:8]
	createIdPRealm(t, realm, email, pass)
	op, body := operatorToken(t), onboardBody(email, domain)
	release := stopSetupAt(t, a, "tenants")
	mustFailSetup(t, op, key, a, body, http.StatusInternalServerError)
	release()
	cancelTenant(t, op, a, domain, http.StatusOK)

	newKey, b := secondKey(t)
	mustOnboard(t, op, newKey, body, http.StatusCreated, b)
	idp := keycloak.TenantIdPAlias(b)
	pointIdPAt(t, idp, realm)
	brokeredSignIn(t, idp, email, pass)
	admin, halfway := kcUserByEmail(t, email), removalUser(t, "halfway@"+domain, false)
	orgs := orgsByAlias(t, onboard.Alias(b))
	if admin == "" || len(orgs) != 1 {
		t.Fatalf("B's admin %q, organizations %v", admin, orgs)
	}
	rt := removalTenant{id: b, org: orgs[0], idp: idp}
	before, row := removalState(t, rt, admin, halfway), tenantRow(t, b)
	if row != "active|1|1" {
		t.Fatalf("B = %q, want active|1|1", row)
	}

	cancelTenant(t, op, a, domain, http.StatusOK)
	if after := removalState(t, rt, admin, halfway); after != before {
		t.Errorf("the repeat changed B in Keycloak:\nbefore %s\nafter  %s", before, after)
	}
	requireRow(t, b, row)
	brokeredSignIn(t, idp, email, pass)
}

// cancelStore is an in-memory onboard.AbandonStore for one tenant. It is also
// the Registry's word on who owns the domain.
type cancelStore struct {
	*memRegistry
	tenant uuid.UUID
	target onboard.AbandonTarget
}

func (s *cancelStore) TryLock(context.Context, uuid.UUID) (onboard.TenantLock, error) {
	return noopLock{}, nil
}

func (s *cancelStore) AbandonTarget(context.Context, uuid.UUID) (onboard.AbandonTarget, error) {
	return s.target, nil
}

func (s *cancelStore) MarkAbandoned(context.Context, onboard.AbandonRequest) (int64, error) {
	s.target.State = "abandoned"
	return 2, nil
}

func (s *cancelStore) ReleaseDomains(context.Context, uuid.UUID, identity.Operator) ([]string, error) {
	freed := s.target.Domains
	s.target.Domains, s.domain[s.tenant] = nil, nil
	return freed, nil
}

// failOnce proxies to Keycloak and answers 503, without forwarding, the first
// time each admin call is made (counted apart before and after the tenant is
// marked), one call per attempt.
type failOnce struct {
	proxy http.Handler
	mu    sync.Mutex
	phase func() string
	armed bool
	seen  map[string]bool
	calls []string
}

func (f *failOnce) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if strings.HasPrefix(r.URL.Path, "/admin/") {
		call := f.phase() + " " + r.Method + " " + r.URL.RequestURI()
		f.mu.Lock()
		fail := f.armed && !f.seen[call]
		if fail {
			f.armed, f.seen[call] = false, true
			f.calls = append(f.calls, call)
		}
		f.mu.Unlock()
		if fail {
			w.WriteHeader(http.StatusServiceUnavailable)
			return
		}
	}
	f.proxy.ServeHTTP(w, r)
}

// CI-7: the cancel fails at each Keycloak call in turn. Before the tenant is
// marked nothing changes; after it, each failure is "not finished" with the
// domain still claimed; the repeat goes on, and the last one succeeds. What the
// route answers for the two errors, and that the domains stay in the database,
// is in internal/server (TestAbandonTenantIncompleteThenRepeat,
// TestAbandonTenantKeycloakDownBeforeTheFirstWrite).
func TestCancelResumesAfterEachFailedKeycloakCallLive(t *testing.T) {
	reg := newRegistry()
	rt := setUpTenant(t, newDirectory(t, reg, true, removalSpec), removalDomain(), "ann")
	reg.domain[rt.id] = []string{rt.domain}
	ann := rt.signIn(t, "ann")
	halfway := removalUser(t, "halfway@"+rt.domain, false)
	st := &cancelStore{memRegistry: reg, tenant: rt.id, target: onboard.AbandonTarget{
		State: "provisioning", CreatedAt: rt.in.CreatedAt, Domains: []string{rt.domain},
	}}

	kc, err := url.Parse(baseURL())
	if err != nil {
		t.Fatal(err)
	}
	f := &failOnce{
		proxy: &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(kc) }},
		phase: func() string { return st.target.State }, seen: map[string]bool{},
	}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	d, err := keycloak.NewDirectory(keycloak.DirectoryConfig{
		BaseURL: srv.URL, Runtime: runtimeCreds, Onboarding: &onboardingCreds, Registry: reg, IdPs: removalSpec,
	}, newOutbound(t))
	if err != nil {
		t.Fatal(err)
	}
	svc, err := onboard.NewAbandoner(st, d, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	req := onboard.AbandonRequest{
		TenantID: rt.id, Operator: identity.Operator{PrincipalID: "ci7"}, ConfirmDomain: rt.domain, ReasonCode: "other",
	}

	before := removalState(t, rt, ann, halfway)
	deadline := time.Now().Add(3 * time.Minute)
	for finished := false; !finished; {
		if time.Now().After(deadline) {
			t.Fatalf("no end after %d failed calls: %v", len(f.calls), f.calls)
		}
		marked, failed := st.target.State == "abandoned", len(f.calls)
		f.mu.Lock()
		f.armed = true
		f.mu.Unlock()
		_, err := svc.Abandon(t.Context(), req)
		if len(f.calls) == failed { // no call was left to fail
			if err != nil {
				t.Fatalf("with every call answered: %v", err)
			}
			finished = true
			continue
		}
		call := f.calls[failed]
		if len(st.target.Domains) != 1 {
			t.Fatalf("after %s failed: the domain is free", call)
		}
		if strings.HasPrefix(call, "provisioning ") {
			if marked || !errors.Is(err, onboard.ErrAbandonCheck) || st.target.State != "provisioning" {
				t.Fatalf("after %s failed: %v, state %s; want ErrAbandonCheck and provisioning", call, err, st.target.State)
			}
			if after := removalState(t, rt, ann, halfway); after != before {
				t.Fatalf("after %s failed Keycloak changed:\nbefore %s\nafter  %s", call, before, after)
			}
			continue
		}
		if !errors.Is(err, onboard.ErrAbandonIncomplete) || st.target.State != "abandoned" {
			t.Fatalf("after %s failed: %v, state %s; want ErrAbandonIncomplete and abandoned", call, err, st.target.State)
		}
	}
	if len(st.target.Domains) != 0 {
		t.Error("the finished cancel freed no domain")
	}
	requireTenantGone(t, rt)
	if userExists(t, ann) || userExists(t, halfway) {
		t.Error("an account of the failed setup is left")
	}
	// The control: every kind of write was failed once.
	for _, w := range []string{"PUT /admin/realms/nava/identity-provider/", "DELETE /admin/realms/nava/users/", "DELETE /admin/realms/nava/organizations/",
		"DELETE /admin/realms/nava/identity-provider/", "DELETE /admin/realms/nava/groups/"} {
		if !slices.ContainsFunc(f.calls, func(c string) bool { return strings.HasPrefix(c, "abandoned "+w) }) {
			t.Errorf("no failed call %q: %v", w, f.calls)
		}
	}
}
