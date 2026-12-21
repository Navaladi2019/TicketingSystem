//go:build integration

package server_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	dto "github.com/prometheus/client_model/go"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// S67 P16-07 (TICK-1495; ADR-016 D4, D8, D9, D10): the operator suspends and
// reactivates a tenant and reads its history, as nava_onboard, in the
// tenant's own transaction.

func statePath(tenant uuid.UUID) string { return tenantsListPath + "/" + tenant.String() + "/state" }
func auditPath(tenant uuid.UUID) string { return tenantsListPath + "/" + tenant.String() + "/audit" }

type tenantStateBody struct {
	ID           string `json:"id"`
	State        string `json:"state"`
	StateVersion int64  `json:"state_version"`
}

type auditEntryBody struct {
	ID          string `json:"id"`
	OccurredAt  string `json:"occurred_at"`
	Action      string `json:"action"`
	Actor       string `json:"actor"`
	BeforeState string `json:"before_state"`
	AfterState  string `json:"after_state"`
	ReasonCode  string `json:"reason_code"`
	Reference   string `json:"reference"`
}

type tenantAuditPage struct {
	Entries   []auditEntryBody `json:"entries"`
	NextAfter string           `json:"next_after"`
}

// putState sends PUT .../state with an If-Match (omitted when empty).
func putState(t *testing.T, h http.Handler, token string, tenant uuid.UUID, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPut, statePath(tenant), strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (v *idEnv) put(t *testing.T, tenant uuid.UUID, ifMatch, body string) *httptest.ResponseRecorder {
	t.Helper()
	return putState(t, v.h, v.operatorToken(t), tenant, ifMatch, body)
}

func suspendBody(domain string) string {
	return `{"state":"suspended","confirm_domain":"` + domain + `","reason_code":"nonpayment","reference":"TICK-1495/inv-7"}`
}

const reactivateBody = `{"state":"active","reason_code":"payment_received"}`

// stateChangeEntries counts the tenant's state_change entries, as the
// history route shows them (the table itself is named only by the audit
// package, A3-8).
func (v *idEnv) stateChangeEntries(t *testing.T, tenant uuid.UUID) int {
	t.Helper()
	n := 0
	for _, e := range v.history(t, tenant, "limit=200").Entries {
		if e.Action == "state_change" {
			n++
		}
	}
	return n
}

func (v *idEnv) tenantRow(t *testing.T, tenant uuid.UUID) (state string, version int64) {
	t.Helper()
	if err := v.e.super.QueryRow(t.Context(), `SELECT state, state_version FROM tenants WHERE id = $1`, tenant).Scan(&state, &version); err != nil {
		t.Fatal(err)
	}
	return state, version
}

// addDomain gives a tenant an email domain.
func (v *idEnv) addDomain(t *testing.T, tenant uuid.UUID, domain string) {
	t.Helper()
	execTenant(t, v.e.super, platformtest.Update, tenant, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, $2)", tenant, domain)
}

func decodeState(t *testing.T, rec *httptest.ResponseRecorder) tenantStateBody {
	t.Helper()
	var b tenantStateBody
	if err := json.Unmarshal(rec.Body.Bytes(), &b); err != nil {
		t.Fatalf("state body: %v: %s", err, rec.Body)
	}
	return b
}

// covers: setTenantState 200
// Suspend and reactivate: 200 with {id, state, state_version} and the ETag,
// one audit entry each, the version up by one each time, and the operator as
// the actor of the entry.
func TestSetTenantStateSuspendAndReactivate(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")

	rec := v.put(t, a, `"1"`, suspendBody("A.TEST"))
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("suspend = %d etag %q: %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	if got := decodeState(t, rec); got.ID != a.String() || got.State != "suspended" || got.StateVersion != 2 {
		t.Errorf("suspend body = %+v", got)
	}
	if state, ver := v.tenantRow(t, a); state != "suspended" || ver != 2 || v.stateChangeEntries(t, a) != 1 {
		t.Errorf("after suspend: %s v%d, %d entries", state, ver, v.stateChangeEntries(t, a))
	}
	rec = v.call(t, http.MethodGet, tenantsListPath+"/"+a.String(), v.operatorToken(t), "", "")
	if rec.Header().Get("ETag") != `"2"` {
		t.Errorf("getTenant ETag after suspend = %q", rec.Header().Get("ETag"))
	}

	rec = v.put(t, a, `"2"`, reactivateBody)
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"3"` {
		t.Fatalf("reactivate = %d etag %q: %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	if got := decodeState(t, rec); got.State != "active" || got.StateVersion != 3 {
		t.Errorf("reactivate body = %+v", got)
	}
	if v.stateChangeEntries(t, a) != 2 {
		t.Errorf("%d entries, want 2", v.stateChangeEntries(t, a))
	}

	hist := v.history(t, a, "")
	if len(hist.Entries) < 3 { // the two changes, then the fixture's own entries (a create and updates)
		t.Fatalf("history = %+v", hist.Entries)
	}
	re, su := hist.Entries[0], hist.Entries[1]
	if re.Action != "state_change" || re.BeforeState != "suspended" || re.AfterState != "active" || re.ReasonCode != "payment_received" || re.Reference != "" ||
		re.Actor != "operator:"+operatorSub {
		t.Errorf("reactivate entry = %+v", re)
	}
	if su.Action != "state_change" || su.BeforeState != "active" || su.AfterState != "suspended" || su.ReasonCode != "nonpayment" || su.Reference != "TICK-1495/inv-7" ||
		su.Actor != "operator:"+operatorSub {
		t.Errorf("suspend entry = %+v", su)
	}
}

// covers: setTenantState 200
// A retry (the answer was lost): the If-Match one lower than the version, for
// a tenant already in the target state, is 200 and writes nothing.
func TestSetTenantStateRetryWritesNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	rec := v.put(t, a, `"1"`, suspendBody("a.test"))
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"2"` {
		t.Fatalf("retry = %d etag %q: %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	if got := decodeState(t, rec); got.State != "suspended" || got.StateVersion != 2 {
		t.Errorf("retry body = %+v", got)
	}
	if state, ver := v.tenantRow(t, a); state != "suspended" || ver != 2 || v.stateChangeEntries(t, a) != 1 {
		t.Errorf("after retry: %s v%d, %d entries", state, ver, v.stateChangeEntries(t, a))
	}
	// A retry needs no domain either: nothing is changed.
	if rec := v.put(t, a, `"1"`, `{"state":"suspended","reason_code":"nonpayment"}`); rec.Code != http.StatusOK {
		t.Errorf("retry without the domain = %d %s", rec.Code, rec.Body)
	}
}

// covers: setTenantState 200
// Two suspends at once with the same If-Match: both 200, one change, one entry.
func TestSetTenantStateTwoAtOnce(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	op := v.operatorToken(t)
	var wg sync.WaitGroup
	recs := make([]*httptest.ResponseRecorder, 2)
	for i := range recs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			recs[i] = putState(t, v.h, op, a, `"1"`, suspendBody("a.test"))
		}()
	}
	wg.Wait()
	for i, rec := range recs {
		if rec.Code != http.StatusOK || decodeState(t, rec).State != "suspended" {
			t.Errorf("call %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	if state, ver := v.tenantRow(t, a); state != "suspended" || ver != 2 || v.stateChangeEntries(t, a) != 1 {
		t.Errorf("after two at once: %s v%d, %d entries, want suspended v2, 1", state, ver, v.stateChangeEntries(t, a))
	}
}

// covers: setTenantState 200
// A tenant with no email domain is confirmed by its id, in lower case.
func TestSetTenantStateNoDomainUsesTenantID(t *testing.T) {
	v := newIDEnv(t, nil)
	b := v.e.b.id
	wantStatus(t, v.put(t, b, `"1"`, suspendBody("not-the-id")), http.StatusUnprocessableEntity, problem.InvalidTenantStateChange)
	if rec := v.put(t, b, `"1"`, suspendBody(strings.ToUpper(b.String()))); rec.Code != http.StatusOK {
		t.Fatalf("suspend by id = %d %s", rec.Code, rec.Body)
	}
}

// covers: setTenantState 404
// An unknown tenant is 404, before the If-Match and the body are looked at.
func TestSetTenantStateUnknownTenant(t *testing.T) {
	v := newIDEnv(t, nil)
	wantStatus(t, v.put(t, uuid.New(), "", reactivateBody), http.StatusNotFound, problem.NotFound)
	wantStatus(t, v.put(t, uuid.New(), `"1"`, suspendBody("x.test")), http.StatusNotFound, problem.NotFound)
}

// covers: setTenantState 400
// A tenant that is not a UUID is 400 validation_failed.
func TestSetTenantStateBadPath(t *testing.T) {
	v := newIDEnv(t, nil)
	rec := v.call(t, http.MethodPut, tenantsListPath+"/not-a-uuid/state", v.operatorToken(t), "", reactivateBody)
	wantStatus(t, rec, http.StatusBadRequest, problem.ValidationFailed)
}

// covers: setTenantState 428
// No If-Match, or `*`: 428, and nothing is written.
func TestSetTenantStateNeedsIfMatch(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	for _, im := range []string{"", "*"} {
		wantStatus(t, v.put(t, a, im, suspendBody("a.test")), http.StatusPreconditionRequired, problem.IfMatchRequired)
	}
	v.wantUntouched(t, a)
}

func (v *idEnv) wantUntouched(t *testing.T, tenant uuid.UUID) {
	t.Helper()
	if state, ver := v.tenantRow(t, tenant); state != "active" || ver != 1 || v.stateChangeEntries(t, tenant) != 0 {
		t.Errorf("a refusal wrote: %s v%d, %d entries", state, ver, v.stateChangeEntries(t, tenant))
	}
}

// covers: setTenantState 409
// A tenant still provisioning is 409 tenant_provisioning, with a good body.
func TestSetTenantStateProvisioning(t *testing.T) {
	v := newIDEnv(t, nil)
	_, _, prov := v.seedListTenants(t)
	wantStatus(t, v.put(t, prov, `"1"`, suspendBody("half.test")), http.StatusConflict, problem.TenantProvisioning)
	wantStatus(t, v.put(t, prov, `"1"`, reactivateBody), http.StatusConflict, problem.TenantProvisioning)
	// A bad body is checked first.
	wantStatus(t, v.put(t, prov, `"1"`, `{"state":"active"}`), http.StatusUnprocessableEntity, problem.InvalidTenantStateChange)
	if state, ver := v.tenantRow(t, prov); state != "provisioning" || ver != 1 || v.stateChangeEntries(t, prov) != 0 {
		t.Errorf("a refusal wrote: %s v%d", state, ver)
	}
}

// covers: setTenantState 412
// A stale suspend after a reactivate (the tenant is active again), and the
// current version for a tenant already in the target state, are 412 with the
// current ETag; a malformed If-Match is a mismatch too. State is unchanged.
func TestSetTenantStateStale(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := v.put(t, a, `"2"`, reactivateBody); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	for _, c := range []struct{ name, ifMatch, body string }{
		{"stale suspend after a reactivate", `"1"`, suspendBody("a.test")},
		{"current version, already the target", `"3"`, reactivateBody},
		{"two lower, already the target", `"1"`, reactivateBody},
		{"ahead of the tenant", `"9"`, suspendBody("a.test")},
		{"malformed", `abc`, suspendBody("a.test")},
		{"weak form of the stale one", `W/"1"`, suspendBody("a.test")},
	} {
		rec := v.put(t, a, c.ifMatch, c.body)
		if rec.Code != http.StatusPreconditionFailed || problemCode(rec) != problem.VersionConflict || rec.Header().Get("ETag") != `"3"` {
			t.Errorf("%s = %d etag %q: %s", c.name, rec.Code, rec.Header().Get("ETag"), rec.Body)
		}
	}
	if state, ver := v.tenantRow(t, a); state != "active" || ver != 3 || v.stateChangeEntries(t, a) != 2 {
		t.Errorf("a refusal wrote: %s v%d, %d entries", state, ver, v.stateChangeEntries(t, a))
	}
}

// covers: setTenantState 422
// Each bad body is 422 invalid_tenant_state_change with a pointer, and writes
// nothing, the audit log included: a bad reason (a suspend reason on a
// reactivate too), reference, domain, another tenant's domain, a domain on a
// reactivate, an unknown member, a duplicate member, invalid UTF-8.
func TestSetTenantStateRefusals(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	v.addDomain(t, a, "a.test")
	v.addDomain(t, b, "b.test")
	for _, c := range []struct {
		name, body, pointer string
	}{
		{"unknown reason", `{"state":"suspended","confirm_domain":"a.test","reason_code":"boredom"}`, "/reason_code"},
		{"reactivate reason on suspend", `{"state":"suspended","confirm_domain":"a.test","reason_code":"payment_received"}`, "/reason_code"},
		{"no reason", `{"state":"suspended","confirm_domain":"a.test"}`, "/reason_code"},
		{"bad reference", `{"state":"suspended","confirm_domain":"a.test","reason_code":"security","reference":"has space"}`, "/reference"},
		{"long reference", `{"state":"suspended","confirm_domain":"a.test","reason_code":"security","reference":"` + strings.Repeat("x", 65) + `"}`, "/reference"},
		{"wrong domain", `{"state":"suspended","confirm_domain":"nope.test","reason_code":"security"}`, "/confirm_domain"},
		{"another tenant's domain", `{"state":"suspended","confirm_domain":"b.test","reason_code":"security"}`, "/confirm_domain"},
		{"no domain", `{"state":"suspended","reason_code":"security"}`, "/confirm_domain"},
		{"unknown state", `{"state":"deleted","reason_code":"other"}`, "/state"},
		{"unknown member", `{"state":"suspended","confirm_domain":"a.test","reason_code":"security","access_two_person":false}`, ""},
		{"duplicate member", `{"state":"suspended","confirm_domain":"a.test","reason_code":"security","reason_code":"other"}`, ""},
		{"invalid UTF-8", "{\"state\":\"suspended\",\"confirm_domain\":\"a.test\",\"reason_code\":\"security\",\"reference\":\"\xff\"}", ""},
	} {
		rec := v.put(t, a, `"1"`, c.body)
		if rec.Code != http.StatusUnprocessableEntity || problemCode(rec) != problem.InvalidTenantStateChange {
			t.Errorf("%s = %d %s", c.name, rec.Code, rec.Body)
			continue
		}
		if errs := problemErrors(rec); len(errs) == 0 || (c.pointer != "" && errs[0].Pointer != c.pointer) {
			t.Errorf("%s: errors = %+v, want pointer %q", c.name, errs, c.pointer)
		}
		for _, secret := range []string{"b.test", "a.test", "boredom"} {
			if strings.Contains(rec.Body.String(), secret) {
				t.Errorf("%s: the refusal echoes %q: %s", c.name, secret, rec.Body)
			}
		}
	}
	// On a reactivate: any confirm_domain, and the suspend reasons.
	if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	for _, body := range []string{
		`{"state":"active","reason_code":"payment_received","confirm_domain":"a.test"}`,
		`{"state":"active","reason_code":"nonpayment"}`,
	} {
		wantStatus(t, v.put(t, a, `"2"`, body), http.StatusUnprocessableEntity, problem.InvalidTenantStateChange)
	}
	if state, ver := v.tenantRow(t, a); state != "suspended" || ver != 2 || v.stateChangeEntries(t, a) != 1 {
		t.Errorf("refusals wrote: %s v%d, %d entries", state, ver, v.stateChangeEntries(t, a))
	}
	v.wantUntouched(t, b)
}

// covers: setTenantState 401
// covers: setTenantState 403
// covers: listTenantAudit 401
// covers: listTenantAudit 403
// No token, a forged one, the operator audience without the role or off the
// allow-list: 401. A tenant token, a suspended tenant's too: 403.
func TestTenantStateRoutesRefuseNonOperators(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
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
		{"tenant admin token", v.tenantToken(t, "b-admin", "tenant-b", "org-b"), 403, problem.Forbidden},
		{"suspended tenant's admin token", v.tenantToken(t, "a-admin", "tenant-a", "org-a"), 403, problem.Forbidden},
	} {
		for _, target := range []uuid.UUID{a, v.e.b.id} {
			rec := putState(t, v.h, c.token, target, `"2"`, reactivateBody)
			if rec.Code != c.status || problemCode(rec) != c.code {
				t.Errorf("PUT state %s = %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, c.code)
			}
			rec = v.call(t, http.MethodGet, auditPath(target), c.token, "", "")
			if rec.Code != c.status || problemCode(rec) != c.code {
				t.Errorf("GET audit %s = %d %s, want %d %s", c.name, rec.Code, rec.Body, c.status, c.code)
			}
		}
	}
	if state, ver := v.tenantRow(t, a); state != "suspended" || ver != 2 {
		t.Errorf("a refused caller changed the tenant: %s v%d", state, ver)
	}
}

// Suspending A leaves B's API working, and A's users get 403 tenant_suspended
// until it is reactivated (ADR-016 D5; the held-workflow case is the S67 kit).
func TestSuspendingALeavesBWorking(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	aTok := v.tenantToken(t, "a-admin", "tenant-a", "org-a")
	bTok := v.tenantToken(t, "b-admin", "tenant-b", "org-b")
	if rec := v.call(t, http.MethodGet, "/api/v1/me", aTok, "", ""); rec.Code != 200 {
		t.Fatalf("A before = %d %s", rec.Code, rec.Body)
	}
	if rec := v.put(t, a, `"1"`, suspendBody("a.test")); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	wantStatus(t, v.call(t, http.MethodGet, "/api/v1/me", aTok, "", ""), http.StatusForbidden, problem.TenantSuspended)
	if rec := v.call(t, http.MethodGet, "/api/v1/me", bTok, "", ""); rec.Code != 200 {
		t.Fatalf("B while A is suspended = %d %s", rec.Code, rec.Body)
	}
	if rec := v.put(t, a, `"2"`, reactivateBody); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if rec := v.call(t, http.MethodGet, "/api/v1/me", aTok, "", ""); rec.Code != 200 {
		t.Fatalf("A after reactivation = %d %s", rec.Code, rec.Body)
	}
	v.wantUntouched(t, v.e.b.id)
}

func (v *idEnv) history(t *testing.T, tenant uuid.UUID, query string) tenantAuditPage {
	t.Helper()
	path := auditPath(tenant)
	if query != "" {
		path += "?" + query
	}
	rec := v.call(t, http.MethodGet, path, v.operatorToken(t), "", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("history = %d %s", rec.Code, rec.Body)
	}
	var p tenantAuditPage
	if err := json.Unmarshal(rec.Body.Bytes(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// covers: listTenantAudit 200
// Newest first, two tenants seeded: only its own; pages of 1 with no gap or
// repeat; a member is absent when there is none; a read writes nothing.
func TestListTenantAudit(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	v.addDomain(t, a, "a.test")
	v.addDomain(t, b, "b.test")
	// The fixture's own entries (the create, the setup's updates) come with the tenant.
	seeded := len(v.history(t, a, "limit=200").Entries)
	for _, step := range []struct {
		tenant        uuid.UUID
		ifMatch, body string
	}{
		{a, `"1"`, suspendBody("a.test")}, {b, `"1"`, suspendBody("b.test")},
		{a, `"2"`, reactivateBody}, {b, `"2"`, reactivateBody}, {a, `"3"`, suspendBody("a.test")},
	} {
		if rec := v.put(t, step.tenant, step.ifMatch, step.body); rec.Code != 200 {
			t.Fatal(rec.Body)
		}
	}
	before := v.footprint(t)
	all := v.history(t, a, "")
	n := seeded + 3
	if len(all.Entries) != n || all.NextAfter != "" { // the fixture's entries + three changes
		t.Fatalf("A's history = %+v, want %d entries", all, n)
	}
	wantAfter := []string{"suspended", "active", "suspended"}
	for i, e := range all.Entries {
		if i < 3 && (e.Action != "state_change" || e.AfterState != wantAfter[i]) {
			t.Errorf("entry %d = %+v", i, e)
		}
	}
	if last := all.Entries[n-1]; last.Action != "create" || last.BeforeState != "" || last.ReasonCode != "" {
		t.Errorf("the create entry = %+v", last)
	}
	for i := 1; i < len(all.Entries); i++ {
		if all.Entries[i-1].OccurredAt < all.Entries[i].OccurredAt {
			t.Errorf("not newest first: %s before %s", all.Entries[i-1].OccurredAt, all.Entries[i].OccurredAt)
		}
	}
	rec := v.call(t, http.MethodGet, auditPath(a), v.operatorToken(t), "", "")
	var raw struct {
		Entries []map[string]any `json:"entries"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	if _, has := raw.Entries[n-1]["reason_code"]; has {
		t.Errorf("an absent member is present: %v", raw.Entries[n-1])
	}
	if strings.Contains(rec.Body.String(), b.String()) {
		t.Errorf("A's history names B: %s", rec.Body)
	}

	var seen []string
	after := ""
	for i := 0; i < 50; i++ {
		q := "limit=1"
		if after != "" {
			q += "&after=" + after
		}
		page := v.history(t, a, q)
		for _, e := range page.Entries {
			seen = append(seen, e.ID)
		}
		if page.NextAfter == "" {
			break
		}
		after = page.NextAfter
	}
	if len(seen) != n {
		t.Fatalf("pages saw %d entries, want %d: %v", len(seen), n, seen)
	}
	for i, e := range all.Entries {
		if seen[i] != e.ID {
			t.Errorf("page order differs at %d: %s vs %s", i, seen[i], e.ID)
		}
	}
	sameFootprint(t, before, v.footprint(t))
}

// covers: listTenantAudit 400
// A bad limit is 400 validation_failed; an `after` that is another tenant's
// entry, or no entry (the all-zero id included), is 400 invalid_cursor.
func TestListTenantAuditBadInput(t *testing.T) {
	v := newIDEnv(t, nil)
	a, b := v.e.a.id, v.e.b.id
	bEntries := v.history(t, b, "")
	if len(bEntries.Entries) == 0 {
		t.Fatal("B has no entry to use as a foreign cursor")
	}
	for _, q := range []string{"limit=0", "limit=201", "limit=x", "after=not-a-uuid"} {
		wantStatus(t, v.call(t, http.MethodGet, auditPath(a)+"?"+q, v.operatorToken(t), "", ""), http.StatusBadRequest, problem.ValidationFailed)
	}
	for _, q := range []string{"after=" + bEntries.Entries[0].ID, "after=" + uuid.NewString(), "after=" + uuid.Nil.String()} {
		wantStatus(t, v.call(t, http.MethodGet, auditPath(a)+"?"+q, v.operatorToken(t), "", ""), http.StatusBadRequest, problem.InvalidCursor)
	}
}

// covers: listTenantAudit 404
// An unknown tenant is 404.
func TestListTenantAuditUnknownTenant(t *testing.T) {
	v := newIDEnv(t, nil)
	wantStatus(t, v.call(t, http.MethodGet, auditPath(uuid.New()), v.operatorToken(t), "", ""), http.StatusNotFound, problem.NotFound)
}

// covers: setTenantState 500
// covers: listTenantAudit 500
// A database failure is 500 with no cause in the body.
func TestTenantStateDatabaseDownIs500(t *testing.T) {
	v := newIDEnv(t, nil)
	dead := roleLoginPool(t, "nava_onboard", 1)
	dead.Close()
	h := limitsHandler(t, v, server.WithOperatorTenantState(dead))
	rec := putState(t, h, v.operatorToken(t), v.e.a.id, `"1"`, reactivateBody)
	wantStatus(t, rec, http.StatusInternalServerError, problem.InternalError)
	wantStatus(t, serveGet(t, h, v.operatorToken(t), auditPath(v.e.a.id)), http.StatusInternalServerError, problem.InternalError)
}

// covers: setTenantState 501
// covers: listTenantAudit 501
// Without WithOperatorTenantState (nava-core) both routes answer 501.
func TestTenantStateNotConfiguredIs501(t *testing.T) {
	v := newIDEnv(t, nil)
	h := limitsHandler(t, v)
	wantStatus(t, putState(t, h, v.operatorToken(t), v.e.a.id, `"1"`, reactivateBody), http.StatusNotImplemented, problem.NotImplemented)
	wantStatus(t, serveGet(t, h, v.operatorToken(t), auditPath(v.e.a.id)), http.StatusNotImplemented, problem.NotImplemented)
}

// ADR-016 D8: the counter counts a change after its commit, only when a row
// changed, with no tenant label; both series start at 0; the WARN log line
// names the tenant, the target, the operator and the reason code.
func TestTenantStateAlertSignals(t *testing.T) {
	v := newIDEnv(t, nil)
	a := v.e.a.id
	v.addDomain(t, a, "a.test")
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	adapter := v.realm.Resolver(t, pgstore.New(v.e.pool), operatorSub)
	h, err := newTestHandler(log, tel, adapter, pgstore.New(v.e.pool), server.WithOperator(adapter, nil), server.OperatorOnly(),
		server.WithOperatorTenantState(roleLoginPool(t, "nava_onboard", 2)))
	if err != nil {
		t.Fatal(err)
	}
	counts := func() map[string]float64 {
		fams, err := tel.Registry.Gather()
		if err != nil {
			t.Fatal(err)
		}
		out := map[string]float64{}
		for _, f := range fams {
			if f.GetName() != "operator_tenant_state_changes_total" {
				continue
			}
			for _, m := range f.GetMetric() {
				if !onlyTo(m.GetLabel()) {
					t.Errorf("the counter has labels %v, want `to` only", m.GetLabel())
				}
				for _, l := range m.GetLabel() {
					if l.GetName() == "to" {
						out[l.GetValue()] = m.GetCounter().GetValue()
					}
				}
			}
		}
		return out
	}
	if got := counts(); len(got) != 2 || got["suspended"] != 0 || got["active"] != 0 {
		t.Fatalf("at start = %v", got)
	}
	op := v.operatorToken(t)
	// A refusal counts nothing.
	wantStatus(t, putState(t, h, op, a, `"1"`, suspendBody("wrong.test")), http.StatusUnprocessableEntity, problem.InvalidTenantStateChange)
	if got := counts(); got["suspended"] != 0 {
		t.Errorf("after a refusal = %v", got)
	}
	if rec := putState(t, h, op, a, `"1"`, suspendBody("a.test")); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if got := counts(); got["suspended"] != 1 || got["active"] != 0 {
		t.Errorf("after a suspend = %v", got)
	}
	// A retry writes nothing and counts nothing.
	if rec := putState(t, h, op, a, `"1"`, suspendBody("a.test")); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if got := counts(); got["suspended"] != 1 {
		t.Errorf("after a retry = %v", got)
	}
	if rec := putState(t, h, op, a, `"2"`, reactivateBody); rec.Code != 200 {
		t.Fatal(rec.Body)
	}
	if got := counts(); got["suspended"] != 1 || got["active"] != 1 {
		t.Errorf("after a reactivate = %v", got)
	}
	logs := buf.String()
	for _, want := range []string{`msg="tenant state changed"`, "level=WARN", "tenant_id=" + a.String(), "to=suspended", "to=active",
		"operator=" + operatorSub, "reason_code=nonpayment", "reason_code=payment_received"} {
		if !strings.Contains(logs, want) {
			t.Errorf("the logs lack %s: %s", want, logs)
		}
	}
	if n := strings.Count(logs, `msg="tenant state changed"`); n != 2 {
		t.Errorf("%d state-change log lines, want 2 (a retry and a refusal log none): %s", n, logs)
	}
	for _, leak := range []string{"a.test", "TICK-1495"} {
		if strings.Contains(logs, leak) {
			t.Errorf("the logs carry %q", leak)
		}
	}
}

func onlyTo(labels []*dto.LabelPair) bool {
	for _, l := range labels {
		switch l.GetName() {
		case "to", "otel_scope_name", "otel_scope_version", "otel_scope_schema_url", "job", "instance":
		default:
			return false
		}
	}
	return true
}

// A body that is not strict JSON (a duplicate member, invalid UTF-8) is 422
// before the handler's order of checks runs (strictBodyRefusals, as for
// .../limits): an unknown tenant or a missing If-Match does not change that.
// This pins it so it stays deliberate; api/paths/operator.yaml says so.
func TestSetTenantStateStrictBodyComesFirst(t *testing.T) {
	v := newIDEnv(t, nil)
	dup := `{"state":"active","reason_code":"other","reason_code":"other"}`
	bad := "{\"state\":\"active\",\"reason_code\":\"other\",\"reference\":\"\xff\"}"
	unknown := uuid.New()
	for _, c := range []struct {
		name    string
		tenant  uuid.UUID
		ifMatch string
		body    string
	}{
		{"unknown tenant, duplicate member", unknown, `"1"`, dup},
		{"no If-Match, duplicate member", v.e.a.id, "", dup},
		{"unknown tenant, invalid UTF-8", unknown, `"1"`, bad},
		{"no If-Match, invalid UTF-8", v.e.a.id, "", bad},
	} {
		wantStatus(t, v.put(t, c.tenant, c.ifMatch, c.body), http.StatusUnprocessableEntity, problem.InvalidTenantStateChange)
	}
	// The same checks with a valid body keep their order.
	wantStatus(t, v.put(t, unknown, `"1"`, reactivateBody), http.StatusNotFound, problem.NotFound)
	wantStatus(t, v.put(t, v.e.a.id, "", reactivateBody), http.StatusPreconditionRequired, problem.IfMatchRequired)
	v.wantUntouched(t, v.e.a.id)
}
