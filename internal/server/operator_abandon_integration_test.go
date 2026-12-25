//go:build integration

package server_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// S75 P18-04 (TICK-1525; ADR-018): POST .../tenants/{tenant}/abandon through
// the real handler, the real onboard.PGStore as nava_onboard and a real
// PostgreSQL. Only Keycloak's removal is faked; internal/identitystack runs
// the whole cancel against a real one.

func abandonPath(tenant uuid.UUID) string {
	return tenantsListPath + "/" + tenant.String() + "/abandon"
}

// fakeRemover is the Keycloak side of the cancel. The hooks run first; then
// checkErr and removeErr are the answers.
type fakeRemover struct {
	checks, removes     []keycloak.TenantRemoval
	onCheck, onRemove   func(keycloak.TenantRemoval)
	checkErr, removeErr error
}

func (f *fakeRemover) CheckTenantRemoval(_ context.Context, r keycloak.TenantRemoval) error {
	f.checks = append(f.checks, r)
	if f.onCheck != nil {
		f.onCheck(r)
	}
	return f.checkErr
}

func (f *fakeRemover) RemoveTenant(_ context.Context, r keycloak.TenantRemoval) (keycloak.RemovalReport, error) {
	f.removes = append(f.removes, r)
	if f.onRemove != nil {
		f.onRemove(r)
	}
	return keycloak.RemovalReport{}, f.removeErr
}

// abEnv is idEnv plus a handler with the cancel route on.
type abEnv struct {
	*idEnv
	ab    http.Handler
	store *onboard.PGStore // the cancel's: two slots
	kc    *fakeRemover
}

func newAbEnv(t *testing.T) *abEnv {
	t.Helper()
	v := &abEnv{idEnv: newIDEnv(t, nil), kc: &fakeRemover{}}
	var err error
	if v.store, err = onboard.NewPGStore(roleLoginPool(t, "nava_onboard", 4), onboard.NewRegistry(v.e.pool)); err != nil {
		t.Fatal(err)
	}
	a, err := onboard.NewAbandoner(v.store, v.kc, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	v.ab = limitsHandler(t, v.idEnv, server.WithOperatorAbandon(a))
	return v
}

func postAbandon(t *testing.T, h http.Handler, token, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (v *abEnv) cancel(t *testing.T, tenant uuid.UUID, body string) *httptest.ResponseRecorder {
	t.Helper()
	return postAbandon(t, v.ab, v.operatorToken(t), abandonPath(tenant), body)
}

func cancelBody(domain string) string {
	return `{"confirm_domain":"` + domain + `","reason_code":"wrong_details","reference":"TICK-1525/9"}`
}

// failedSetup is a setup that Keycloak refused: provisioning, its domains
// claimed.
func (v *abEnv) failedSetup(t *testing.T, key string, domains ...string) uuid.UUID {
	t.Helper()
	id := derivedTenantID(key)
	v.dir.createErr = errors.New("keycloak refused the settings")
	defer func() { v.dir.createErr = nil }()
	body := onboardJSON(domains[0])
	if len(domains) > 1 {
		all, _ := json.Marshal(domains)
		body = strings.Replace(body, fmt.Sprintf(`"email_domains":[%q]`, domains[0]), `"email_domains":`+string(all), 1)
	}
	wantStatus(t, v.call(t, http.MethodPost, tenantsListPath, v.operatorToken(t), key, body), http.StatusInternalServerError, problem.InternalError)
	if state, _ := v.tenantRow(t, id); state != "provisioning" {
		t.Fatalf("the failed setup is %s", state)
	}
	return id
}

func (v *abEnv) entries(t *testing.T, id uuid.UUID) []platformtest.Entry {
	t.Helper()
	e, err := platformtest.Entries(t.Context(), v.e.super, subjects.PlatformTenant, id.String())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func (v *abEnv) owned(t *testing.T, id uuid.UUID) int {
	t.Helper()
	return v.count(t, "SELECT count(*) FROM tenant_email_domain WHERE tenant_id = $1", id)
}

// nothingWritten returns a check that no table onboarding writes and no
// platform entry changed, and that tenant's state is as it was.
func (v *abEnv) nothingWritten(t *testing.T, tenant uuid.UUID) func(what string) {
	t.Helper()
	state, ver := v.tenantRow(t, tenant)
	before := v.footprint(t)
	audit, err := platformtest.Count(t.Context(), v.e.super)
	if err != nil {
		t.Fatal(err)
	}
	return func(what string) {
		t.Helper()
		sameFootprint(t, before, v.footprint(t))
		if s, vv := v.tenantRow(t, tenant); s != state || vv != ver {
			t.Errorf("%s: tenant is %s v%d, was %s v%d", what, s, vv, state, ver)
		}
		if n, err := platformtest.Count(t.Context(), v.e.super); err != nil || n != audit {
			t.Errorf("%s: %d platform entries, were %d (%v)", what, n, audit, err)
		}
	}
}

// halfCancelled checks a cancel that stopped after step 1: abandoned, its
// domains claimed, one state_change entry since n.
func (v *abEnv) halfCancelled(t *testing.T, id uuid.UUID, n, domains int) {
	t.Helper()
	got := v.entries(t, id)[n:]
	if state, ver := v.tenantRow(t, id); state != "abandoned" || ver != 2 || v.owned(t, id) != domains || len(got) != 1 || got[0].Action != "state_change" {
		t.Errorf("half cancelled: %s v%d, %d domains, entries %+v; want abandoned v2, %d, one state_change", state, ver, v.owned(t, id), got, domains)
	}
}

// covers: abandonTenant 200
// covers: onboardTenant 201
// The whole path: a setup that Keycloak refused, after it had bound; the
// cancel answers {id, state, state_version}; step 0 sees it provisioning and
// step 2 abandoned with both domains still claimed; both calls get both
// domains and the row's created_at. Two entries by the operator, the second
// lists the domains (CI-10). The history shows the reason. Then the same
// domain is set up under a new key, and the live tenants are untouched (CI-4).
func TestAbandonTenantFreesTheDomainForANewSetup(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test", "acme-two.test")
	if err := v.store.Bind(t.Context(), id, "https://kc/realms/nava", "org-acme", "idp-acme"); err != nil {
		t.Fatal(err)
	}
	n := len(v.entries(t, id))
	seen := func(want string) func(keycloak.TenantRemoval) {
		return func(keycloak.TenantRemoval) {
			if state, _ := v.tenantRow(t, id); state != want || v.owned(t, id) != 2 {
				t.Errorf("Keycloak called with the tenant %s and %d domains, want %s and 2", state, v.owned(t, id), want)
			}
		}
	}
	v.kc.onCheck, v.kc.onRemove = seen("provisioning"), seen("abandoned")

	rec := v.cancel(t, id, cancelBody("ACME.test"))
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel = %d %s", rec.Code, rec.Body)
	}
	var raw map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil || len(raw) != 3 || raw["id"] != id.String() || raw["state"] != "abandoned" || raw["state_version"] != float64(2) {
		t.Errorf("body = %s", rec.Body)
	}
	var created time.Time
	if err := v.e.super.QueryRow(t.Context(), "SELECT created_at FROM tenants WHERE id = $1", id).Scan(&created); err != nil {
		t.Fatal(err)
	}
	if len(v.kc.checks) != 1 || len(v.kc.removes) != 1 {
		t.Fatalf("%d checks, %d removals, want 1 and 1", len(v.kc.checks), len(v.kc.removes))
	}
	for _, r := range []keycloak.TenantRemoval{v.kc.checks[0], v.kc.removes[0]} {
		if r.TenantID != id || !r.CreatedAt.Equal(created) || !slices.Equal(r.Domains, []string{"acme-two.test", "acme.test"}) {
			t.Errorf("Keycloak got %+v", r)
		}
	}
	if state, ver := v.tenantRow(t, id); state != "abandoned" || ver != 2 || v.owned(t, id) != 0 ||
		v.count(t, "SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = $1", id) != 0 {
		t.Errorf("after: %s v%d, %d domains", state, ver, v.owned(t, id))
	}
	got := v.entries(t, id)[n:]
	if len(got) != 2 || got[0].Action != "state_change" || got[1].Action != "update" {
		t.Fatalf("entries = %+v, want a state_change and an update", got)
	}
	for _, e := range got {
		if e.ActorSystem != "operator:"+operatorSub || e.Source != "system" || strings.Contains(e.Detail, "@") {
			t.Errorf("entry = %+v", e)
		}
	}
	if !strings.Contains(got[1].Detail, "acme.test") || !strings.Contains(got[1].Detail, "acme-two.test") {
		t.Errorf("the update does not list the freed domains: %s", got[1].Detail)
	}
	hist := v.history(t, id, "").Entries
	if e := hist[1]; e.BeforeState != "provisioning" || e.AfterState != "abandoned" || e.ReasonCode != "wrong_details" || e.Reference != "TICK-1525/9" {
		t.Errorf("history shows %+v", e)
	}

	rec = v.call(t, http.MethodPost, tenantsListPath, v.operatorToken(t), "corrected", onboardJSON("acme.test"))
	if rec.Code != http.StatusCreated {
		t.Fatalf("setup with the freed domain = %d %s", rec.Code, rec.Body)
	}
	if state, _ := v.tenantRow(t, derivedTenantID("corrected")); state != "active" {
		t.Errorf("the corrected tenant is %s", state)
	}
	v.wantUntouched(t, v.e.a.id)
	v.wantUntouched(t, v.e.b.id)
}

// covers: abandonTenant 200
// Repeating a finished cancel is 200 and writes nothing, whatever domain is
// typed; its Keycloak call names no domain, so it cannot search for people of
// the tenant that has the domain now (CI-11).
func TestAbandonTenantRepeatWritesNothing(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	if rec := v.cancel(t, id, cancelBody("acme.test")); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if rec := v.call(t, http.MethodPost, tenantsListPath, v.operatorToken(t), "corrected", onboardJSON("acme.test")); rec.Code != http.StatusCreated {
		t.Fatal(rec.Body)
	}
	unchanged := v.nothingWritten(t, id)
	for _, typed := range []string{"acme.test", id.String()} {
		rec := v.cancel(t, id, cancelBody(typed))
		if rec.Code != http.StatusOK || decodeState(t, rec).StateVersion != 2 {
			t.Errorf("repeat = %d %s", rec.Code, rec.Body)
		}
	}
	unchanged("repeat")
	if len(v.kc.checks) != 1 {
		t.Errorf("step 0 ran %d times, want once: a repeat skips it", len(v.kc.checks))
	}
	for _, r := range v.kc.removes[1:] {
		if len(r.Domains) != 0 {
			t.Errorf("a repeat after the domains were freed searches %v", r.Domains)
		}
	}
	if v.owned(t, derivedTenantID("corrected")) != 1 {
		t.Error("the repeat took the corrected tenant's domain")
	}
}

// covers: abandonTenant 200
// covers: abandonTenant 503
// Keycloak fails in step 2: 503 abandon_incomplete, the tenant abandoned and
// neither of its two domains freed. The list says so. Repeating finishes it.
func TestAbandonTenantIncompleteThenRepeat(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test", "acme-two.test")
	n := len(v.entries(t, id))
	v.kc.removeErr = errors.New("keycloak: 502")
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusServiceUnavailable, problem.AbandonIncomplete)
	v.halfCancelled(t, id, n, 2)
	wantStatus(t, v.call(t, http.MethodPost, tenantsListPath, v.operatorToken(t), "corrected", onboardJSON("acme.test")), http.StatusConflict, problem.DomainClaimed)
	v.wantListed(t, id, true)

	v.kc.removeErr = nil
	if rec := v.cancel(t, id, cancelBody(id.String())); rec.Code != http.StatusOK {
		t.Fatalf("repeat = %d %s", rec.Code, rec.Body)
	}
	if got := v.entries(t, id)[n:]; v.owned(t, id) != 0 || len(got) != 2 || got[1].Action != "update" {
		t.Errorf("after the repeat: %d domains, entries %+v", v.owned(t, id), got)
	}
	v.wantListed(t, id, false)
}

// wantListed checks the list, filtered by abandoned, and the lookup both show
// the tenant as abandoned with cleanup_pending, and that the live tenants say
// false.
func (v *abEnv) wantListed(t *testing.T, id uuid.UUID, pending bool) {
	t.Helper()
	page, code, body := v.listTenants(t, "state=abandoned")
	if code != http.StatusOK || len(page.Tenants) != 1 || page.Tenants[0].ID != id.String() || page.Tenants[0].State != "abandoned" ||
		page.Tenants[0].CleanupPending == nil || *page.Tenants[0].CleanupPending != pending {
		t.Errorf("list of abandoned = %d %s, want only %s with cleanup_pending %v", code, body, id, pending)
	}
	rec := v.call(t, http.MethodGet, tenantsListPath+"/"+id.String(), v.operatorToken(t), "", "")
	var one listedTenant
	if err := json.Unmarshal(rec.Body.Bytes(), &one); err != nil || one.State != "abandoned" || one.CleanupPending == nil || *one.CleanupPending != pending {
		t.Errorf("lookup = %d %s, want abandoned with cleanup_pending %v", rec.Code, rec.Body, pending)
	}
	all, _, _ := v.listTenants(t, "")
	for _, tn := range all.Tenants {
		if tn.CleanupPending == nil || (tn.State != "abandoned" && *tn.CleanupPending) {
			t.Errorf("%s tenant %s: cleanup_pending %v", tn.State, tn.ID, tn.CleanupPending)
		}
	}
}

// covers: listTenants 200
// covers: getTenant 200
// Only an abandoned tenant is waiting for its clean-up: a provisioning one
// with domains is not.
func TestListTenantsCleanupPendingIsForAbandonedOnly(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	page, _, body := v.listTenants(t, "state=provisioning")
	if len(page.Tenants) != 1 || page.Tenants[0].CleanupPending == nil || *page.Tenants[0].CleanupPending {
		t.Errorf("provisioning = %s, want cleanup_pending false", body)
	}
	v.kc.removeErr = errors.New("down")
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusServiceUnavailable, problem.AbandonIncomplete)
	v.wantListed(t, id, true)
}

// covers: abandonTenant 409
// An account or IdP tied elsewhere. Found in step 0: the tenant stays
// provisioning and nothing is written. Found in step 2: it is abandoned, its
// domains claimed. A repeat then finishes it.
func TestAbandonTenantConflict(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	n := len(v.entries(t, id))
	conflict := fmt.Errorf("kc: %w", keycloak.ErrRemovalConflict)
	unchanged := v.nothingWritten(t, id)
	v.kc.checkErr = conflict
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusConflict, problem.AbandonConflict)
	unchanged("conflict in step 0")
	if len(v.kc.removes) != 0 {
		t.Error("a conflict in step 0 was followed by a removal")
	}

	v.kc.checkErr, v.kc.removeErr = nil, conflict
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusConflict, problem.AbandonConflict)
	v.halfCancelled(t, id, n, 1)
	v.kc.removeErr = nil
	if rec := v.cancel(t, id, cancelBody("acme.test")); rec.Code != http.StatusOK || v.owned(t, id) != 0 {
		t.Errorf("repeat = %d %s", rec.Code, rec.Body)
	}
}

// covers: abandonTenant 409
// A live tenant, active or suspended, is never cancelled (CI-4): no Keycloak
// call, nothing written.
func TestAbandonTenantRefusesALiveTenant(t *testing.T) {
	v := newAbEnv(t)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	for _, state := range []string{"active", "suspended"} {
		if state == "suspended" {
			if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != http.StatusOK {
				t.Fatal(rec.Body)
			}
		}
		unchanged := v.nothingWritten(t, a)
		wantStatus(t, v.cancel(t, a, cancelBody("a.test")), http.StatusConflict, problem.TenantNotAbandonable)
		unchanged(state)
	}
	if len(v.kc.checks)+len(v.kc.removes) != 0 {
		t.Error("Keycloak was called for a live tenant")
	}
}

// covers: abandonTenant 409
// Lost race: the setup goes active between the checks and step 1. 409, no
// Keycloak write, and the tenant stays active with its domain.
func TestAbandonTenantLosesTheRaceToActivate(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	v.kc.onCheck = func(keycloak.TenantRemoval) {
		execTenant(t, v.e.super, platformtest.StateChange, id, "UPDATE tenants SET state = 'active' WHERE id = $1", id)
	}
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusConflict, problem.TenantNotAbandonable)
	if state, ver := v.tenantRow(t, id); state != "active" || ver != 2 || v.owned(t, id) != 1 || len(v.kc.removes) != 0 {
		t.Errorf("after the race: %s v%d, %d domains, %d removals", state, ver, v.owned(t, id), len(v.kc.removes))
	}
}

// covers: abandonTenant 409
// covers: abandonTenant 503
// covers: abandonTenant 404
// covers: abandonTenant 422
// The order of the refusals: a bad body before the tenant is looked up, no
// slot, then a busy lock, before 404. None waits, none writes.
func TestAbandonTenantOrderOfRefusals(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	unknown := uuid.New()
	unchanged := v.nothingWritten(t, id)
	lock := func(k uuid.UUID) onboard.TenantLock {
		l, err := v.store.Lock(t.Context(), k)
		if err != nil {
			t.Fatal(err)
		}
		return l
	}

	wantStatus(t, v.cancel(t, unknown, cancelBody("acme.test")), http.StatusNotFound, problem.NotFound)
	wantStatus(t, v.cancel(t, uuid.Nil, cancelBody("acme.test")), http.StatusNotFound, problem.NotFound)

	busy, busyUnknown := lock(id), lock(unknown)
	// Both slots are taken: 503 with Retry-After, before the lock is tried.
	rec := v.cancel(t, id, cancelBody("acme.test"))
	wantStatus(t, rec, http.StatusServiceUnavailable, problem.RetryLater)
	if rec.Header().Get("Retry-After") == "" {
		t.Error("retry_later without Retry-After")
	}
	wantStatus(t, v.cancel(t, unknown, `{}`), http.StatusUnprocessableEntity, problem.InvalidAbandonRequest)
	busyUnknown.Release()
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusConflict, problem.TenantBusy)
	busy.Release()
	busyUnknown = lock(unknown)
	wantStatus(t, v.cancel(t, unknown, cancelBody("acme.test")), http.StatusConflict, problem.TenantBusy)
	wantStatus(t, v.cancel(t, unknown, `{"reason_code":"other"}`), http.StatusUnprocessableEntity, problem.InvalidAbandonRequest)
	busyUnknown.Release()

	unchanged("refusals")
	if len(v.kc.checks)+len(v.kc.removes) != 0 {
		t.Error("a refusal called Keycloak")
	}
	if rec := v.cancel(t, id, cancelBody("acme.test")); rec.Code != http.StatusOK {
		t.Errorf("after the refusals = %d %s", rec.Code, rec.Body)
	}
}

// covers: abandonTenant 503
// Keycloak is down in step 0: 503 retry_later, still provisioning, nothing
// written.
func TestAbandonTenantKeycloakDownBeforeTheFirstWrite(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	unchanged := v.nothingWritten(t, id)
	v.kc.checkErr = errors.New("keycloak: dial tcp: refused")
	wantStatus(t, v.cancel(t, id, cancelBody("acme.test")), http.StatusServiceUnavailable, problem.RetryLater)
	unchanged("keycloak down")
	if len(v.kc.removes) != 0 {
		t.Error("a removal followed a failed check")
	}
}

// covers: abandonTenant 422
// Each bad body, and a domain that is not the tenant's, another tenant's
// included: 422 invalid_abandon_request with a pointer, no value echoed, and
// nothing written.
func TestAbandonTenantBadBody(t *testing.T) {
	v := newAbEnv(t)
	v.addDomain(t, v.e.b.id, "b.test")
	id := v.failedSetup(t, "wrong", "acme.test")
	unchanged := v.nothingWritten(t, id)
	for _, c := range []struct{ name, body, pointer, rule string }{
		{"no domain", `{"reason_code":"other"}`, "/confirm_domain", "required"},
		{"empty domain", `{"confirm_domain":"","reason_code":"other"}`, "/confirm_domain", "required"},
		{"domain of the wrong type", `{"confirm_domain":7,"reason_code":"other"}`, "/confirm_domain", "type"},
		{"null domain", `{"confirm_domain":null,"reason_code":"other"}`, "/confirm_domain", "type"},
		{"long domain", `{"confirm_domain":"` + strings.Repeat("a", 254) + `","reason_code":"other"}`, "/confirm_domain", "maxLength"},
		{"wrong domain", `{"confirm_domain":"nope.test","reason_code":"other"}`, "/confirm_domain", "mismatch"},
		{"another tenant's domain", `{"confirm_domain":"b.test","reason_code":"other"}`, "/confirm_domain", "mismatch"},
		{"the tenant's id", `{"confirm_domain":"` + id.String() + `","reason_code":"other"}`, "/confirm_domain", "mismatch"},
		{"no reason", `{"confirm_domain":"acme.test"}`, "/reason_code", "required"},
		{"unknown reason", `{"confirm_domain":"acme.test","reason_code":"boredom"}`, "/reason_code", "enum"},
		{"a suspend reason", `{"confirm_domain":"acme.test","reason_code":"nonpayment"}`, "/reason_code", "enum"},
		{"reason of the wrong type", `{"confirm_domain":"acme.test","reason_code":["other"]}`, "/reason_code", "type"},
		{"bad reference", `{"confirm_domain":"acme.test","reason_code":"other","reference":"has space"}`, "/reference", "pattern"},
		{"long reference", `{"confirm_domain":"acme.test","reason_code":"other","reference":"` + strings.Repeat("x", 65) + `"}`, "/reference", "pattern"},
		{"reference of the wrong type", `{"confirm_domain":"acme.test","reason_code":"other","reference":7}`, "/reference", "type"},
		{"reference shaped like a secret", `{"confirm_domain":"acme.test","reason_code":"other","reference":"AKIA` + strings.Repeat("A", 16) + `"}`, "/reference", "secret"},
		{"unknown member", `{"confirm_domain":"acme.test","reason_code":"other","state":"active"}`, "", "unknown_member"},
		{"no body", ``, "", ""},
		{"not an object", `[]`, "", ""},
		{"duplicate member", `{"confirm_domain":"acme.test","reason_code":"other","reason_code":"other"}`, "", ""},
		{"invalid UTF-8", "{\"confirm_domain\":\"\xff\",\"reason_code\":\"other\"}", "", ""},
	} {
		rec := v.cancel(t, id, c.body)
		if c.name == "no body" && rec.Code == http.StatusBadRequest {
			continue // the spec's required body, refused before the handler
		}
		if rec.Code != http.StatusUnprocessableEntity || problemCode(rec) != problem.InvalidAbandonRequest {
			t.Errorf("%s = %d %s", c.name, rec.Code, rec.Body)
			continue
		}
		errs := problemErrors(rec)
		if len(errs) != 1 || (c.pointer != "" && errs[0].Pointer != c.pointer) || (c.rule != "" && errs[0].Rule != c.rule) {
			t.Errorf("%s: errors = %+v, want %s %s", c.name, errs, c.pointer, c.rule)
		}
		for _, value := range []string{"nope.test", "b.test", "acme.test", "boredom", "AKIA"} {
			if strings.Contains(rec.Body.String(), value) {
				t.Errorf("%s: the refusal echoes %q", c.name, value)
			}
		}
	}
	unchanged("bad bodies")
	if len(v.kc.checks)+len(v.kc.removes) != 0 {
		t.Error("a bad body reached Keycloak")
	}
}

// covers: abandonTenant 400
// A tenant that is not a UUID is 400 validation_failed.
func TestAbandonTenantBadPath(t *testing.T) {
	v := newAbEnv(t)
	wantStatus(t, postAbandon(t, v.ab, v.operatorToken(t), tenantsListPath+"/not-a-uuid/abandon", cancelBody("a.test")), http.StatusBadRequest, problem.ValidationFailed)
}

// covers: abandonTenant 401
// covers: abandonTenant 403
// No token, a forged one, the operator audience without the role or off the
// allow-list: 401. A tenant token: 403, its own tenant or not. Nothing is
// written.
func TestAbandonTenantRefusesNonOperators(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	unchanged := v.nothingWritten(t, id)
	noRole := v.realm.Mint(t, keycloaktest.Token{Subject: operatorSub, Audiences: []string{"nava-operator-api"}})
	unlisted := v.realm.Mint(t, keycloaktest.Token{Subject: "someone-else", Audiences: []string{"nava-operator-api"}, RealmRoles: []string{"nava-operator"}})
	for _, c := range []struct {
		name, token string
		status      int
		code        problem.Code
	}{
		{"no token", "", 401, problem.InvalidToken},
		{"forged token", "a.b.c", 401, problem.InvalidToken},
		{"operator audience without the role", noRole, 401, problem.InvalidToken},
		{"role but not on the allow-list", unlisted, 401, problem.InvalidToken},
		{"tenant admin token", v.tenantToken(t, "a-admin", "tenant-a", "org-a"), 403, problem.Forbidden},
	} {
		for _, target := range []uuid.UUID{id, v.e.a.id} {
			rec := postAbandon(t, v.ab, c.token, abandonPath(target), cancelBody("acme.test"))
			if rec.Code != c.status || problemCode(rec) != c.code {
				t.Errorf("%s = %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, c.code)
			}
		}
	}
	unchanged("refused callers")
	if len(v.kc.checks)+len(v.kc.removes) != 0 {
		t.Error("a refused caller reached Keycloak")
	}
}

// covers: abandonTenant 501
// Without WithOperatorAbandon (nava-core) the route answers 501.
func TestAbandonTenantNotConfiguredIs501(t *testing.T) {
	v := newAbEnv(t)
	wantStatus(t, postAbandon(t, v.h, v.operatorToken(t), abandonPath(v.e.a.id), cancelBody("a.test")), http.StatusNotImplemented, problem.NotImplemented)
}

// killWaiting takes a row lock, runs call, waits until a nava_onboard
// statement like sql waits on that lock and ends its connection: the
// transaction can never commit.
func (v *abEnv) killWaiting(t *testing.T, lockSQL string, id uuid.UUID, sql string, call func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	ctx := context.Background()
	conn, err := pgx.ConnectConfig(ctx, v.e.super.Config().Copy())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, lockSQL, id); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- call() }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		var n int
		// platform-entry: none (ends a waiting backend, writes nothing)
		if err := v.e.super.QueryRow(ctx, `SELECT count(pg_terminate_backend(pid)) FROM pg_stat_activity
			WHERE usename = 'nava_onboard' AND wait_event_type = 'Lock' AND query LIKE $1`, sql).Scan(&n); err != nil {
			t.Fatal(err)
		}
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("no statement like %q waits on the lock", sql)
		}
	}
	return <-done
}

// covers: abandonTenant 500
// covers: abandonTenant 503
// CI-3: step 1 does not commit: 500, no Keycloak write, nothing written. Step
// 3 does not commit: 503 abandon_incomplete with the domains claimed. A
// repeat is 200.
func TestAbandonTenantTransactionLost(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	n := len(v.entries(t, id))
	op := v.operatorToken(t)
	call := func() *httptest.ResponseRecorder {
		return postAbandon(t, v.ab, op, abandonPath(id), cancelBody("acme.test"))
	}

	unchanged := v.nothingWritten(t, id)
	rec := v.killWaiting(t, "SELECT 1 FROM tenants WHERE id = $1 FOR UPDATE", id, "%UPDATE tenants%", call)
	wantStatus(t, rec, http.StatusInternalServerError, problem.InternalError)
	unchanged("step 1 lost")
	if len(v.kc.removes) != 0 {
		t.Fatal("Keycloak was changed although step 1 never committed")
	}

	// platform-entry: none (a row lock and a pg_stat_activity filter, not a write)
	rec = v.killWaiting(t, "SELECT 1 FROM tenant_email_domain WHERE tenant_id = $1 FOR UPDATE", id, "%DELETE FROM tenant_email_domain%", call)
	wantStatus(t, rec, http.StatusServiceUnavailable, problem.AbandonIncomplete)
	v.halfCancelled(t, id, n, 1)

	if rec := call(); rec.Code != http.StatusOK || v.owned(t, id) != 0 {
		t.Errorf("repeat = %d %s, %d domains", rec.Code, rec.Body, v.owned(t, id))
	}
}

// covers: setTenantState 409
// An abandoned tenant cannot be suspended or reactivated: 409
// tenant_abandoned, nothing written.
func TestSetTenantStateAbandoned(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	if rec := v.cancel(t, id, cancelBody("acme.test")); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	unchanged := v.nothingWritten(t, id)
	for _, body := range []string{suspendBody(id.String()), reactivateBody} {
		wantStatus(t, v.put(t, id, `"2"`, body), http.StatusConflict, problem.TenantAbandoned)
	}
	unchanged("state change")
}

// Stale lookup: the identity lookup reads the binding each time, so the
// organization of a cancelled setup stops naming its tenant at once, and
// names the next tenant once that one is bound to it.
func TestAbandonedTenantsOrganizationResolvesNoMore(t *testing.T) {
	v := newAbEnv(t)
	id := v.failedSetup(t, "wrong", "acme.test")
	ids := pgstore.New(v.e.pool)
	const org = "org-reused"
	if err := v.store.Bind(t.Context(), id, v.realm.Issuer(), org, "idp-acme"); err != nil {
		t.Fatal(err)
	}
	if b, err := ids.Binding(t.Context(), v.realm.Issuer(), org); err != nil || b.TenantID != id {
		t.Fatalf("before the cancel: %+v, %v", b, err)
	}
	if rec := v.cancel(t, id, cancelBody("acme.test")); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	if b, err := ids.Binding(t.Context(), v.realm.Issuer(), org); !errors.Is(err, identity.ErrNoBinding) {
		t.Errorf("after the cancel: %+v, %v, want ErrNoBinding", b, err)
	}
	next := v.failedSetup(t, "corrected", "acme.test")
	if err := v.store.Bind(t.Context(), next, v.realm.Issuer(), org, "idp-next"); err != nil {
		t.Fatal(err)
	}
	if b, err := ids.Binding(t.Context(), v.realm.Issuer(), org); err != nil || b.TenantID != next {
		t.Errorf("after the organization was bound to the next tenant: %+v, %v, want %s", b, err, next)
	}
}
