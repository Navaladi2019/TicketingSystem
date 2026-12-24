//go:build integration

// TICK-1537 (S70 P17-11; ADR-017 D7): the operator gives a tenant its support
// address and retires it, as nava_onboard, in the tenant's own transaction.

package server_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

const addressesPath = "/api/v1/operator/portal-addresses"

type addressBody struct {
	Host      string  `json:"host"`
	TenantID  string  `json:"tenant_id"`
	RetiredAt *string `json:"retired_at"`
}

// addressEnv is the operator's handler with the routes on, over v's database.
type addressEnv struct {
	*idEnv
	h http.Handler
}

func newAddressEnv(t *testing.T) *addressEnv {
	t.Helper()
	v := newIDEnv(t, nil)
	return &addressEnv{idEnv: v, h: limitsHandler(t, v, server.WithOperatorPortalAddresses(roleLoginPool(t, "nava_onboard", 2), "portal.example"))}
}

func serveAddress(t *testing.T, h http.Handler, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), method, path, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (a *addressEnv) give(t *testing.T, tenant uuid.UUID, slug string) *httptest.ResponseRecorder {
	t.Helper()
	return serveAddress(t, a.h, http.MethodPost, addressesPath, a.operatorToken(t), `{"tenant_id":"`+tenant.String()+`","slug":"`+slug+`"}`)
}

func (a *addressEnv) retire(t *testing.T, tenant uuid.UUID, host string) *httptest.ResponseRecorder {
	t.Helper()
	return serveAddress(t, a.h, http.MethodPost, addressesPath+"/"+host+":retire", a.operatorToken(t), `{"tenant_id":"`+tenant.String()+`"}`)
}

// entries counts the tenant's platform entries.
func (a *addressEnv) entries(t *testing.T, tenant uuid.UUID) int {
	t.Helper()
	return len(a.history(t, tenant, "limit=200").Entries)
}

// A tenant gets one address; retired, it is never given out again, to any
// tenant. Repeats change nothing. Each change is one platform entry.
//
// covers: createPortalAddress 200 201 409
// covers: retirePortalAddress 200 404
// covers: listPortalAddresses 200
func TestPortalAddressLifeCycle(t *testing.T) {
	v := newAddressEnv(t)
	a, b := v.e.a.id, v.e.b.id
	startA, startB := v.entries(t, a), v.entries(t, b)
	got := oaDecode[addressBody](t, v.give(t, a, "acme"), http.StatusCreated)
	if got.Host != "acme.portal.example" || got.TenantID != a.String() || got.RetiredAt != nil {
		t.Errorf("created = %+v", got)
	}
	oaDecode[addressBody](t, v.give(t, a, "acme"), http.StatusOK)
	wantStatus(t, v.give(t, a, "acme-2"), http.StatusConflict, problem.TenantHasAddress)
	wantStatus(t, v.give(t, b, "acme"), http.StatusConflict, problem.HostTaken)
	wantStatus(t, v.retire(t, b, "acme.portal.example"), http.StatusNotFound, problem.NotFound) // not B's
	if n := v.entries(t, a) - startA; n != 1 {
		t.Errorf("%d entries after one address, want 1", n)
	}
	first := oaDecode[addressBody](t, v.retire(t, a, "ACME.portal.example"), http.StatusOK)
	again := oaDecode[addressBody](t, v.retire(t, a, "acme.portal.example"), http.StatusOK)
	if first.RetiredAt == nil || again.RetiredAt == nil || *first.RetiredAt != *again.RetiredAt {
		t.Errorf("retired = %+v, then %+v", first, again)
	}
	for _, tenant := range []uuid.UUID{a, b} {
		wantStatus(t, v.give(t, tenant, "acme"), http.StatusConflict, problem.HostTaken)
	}
	oaDecode[addressBody](t, v.give(t, a, "acme-2"), http.StatusCreated)
	if na, nb := v.entries(t, a)-startA, v.entries(t, b)-startB; na != 3 || nb != 0 {
		t.Errorf("entries = %d and %d, want 3 for the tenant (two given, one retired) and 0 for the other", na, nb)
	}
	list := oaDecode[struct{ Items []addressBody }](t, serveAddress(t, v.h, http.MethodGet, addressesPath+"?tenant_id="+a.String(), v.operatorToken(t), ""), http.StatusOK)
	if len(list.Items) != 2 || list.Items[0].Host != "acme-2.portal.example" || list.Items[1].RetiredAt == nil {
		t.Errorf("list = %+v, want the live one first", list.Items)
	}
}

// Every refusal, and that none writes anything.
//
// covers: listPortalAddresses 400 401 403 404
// covers: createPortalAddress 400 401 403 404 422
// covers: retirePortalAddress 400 401 403 404 422
func TestPortalAddressRefusals(t *testing.T) {
	v := newAddressEnv(t)
	op, tenantToken := v.operatorToken(t), v.tenantToken(t, "a-admin", "tenant-a", "org-a")
	id := v.e.a.id.String()
	list, retire := addressesPath+"?tenant_id="+id, addressesPath+"/acme.portal.example:retire"
	create := `{"tenant_id":"` + id + `","slug":"acme"}`
	abandoned := uuid.New()
	execTenant(t, v.e.super, platformtest.Create, abandoned, "INSERT INTO tenants (id, state) VALUES ($1, 'abandoned')", abandoned)
	before := v.e.rowCounts(t)
	for _, c := range []struct {
		method, path, token, body string
		status                    int
		code                      problem.Code
	}{
		{http.MethodGet, list, "", "", 401, problem.InvalidToken},
		{http.MethodPost, addressesPath, "", create, 401, problem.InvalidToken},
		{http.MethodPost, retire, "", create, 401, problem.InvalidToken},
		{http.MethodGet, list, tenantToken, "", 403, problem.Forbidden},
		{http.MethodPost, addressesPath, tenantToken, create, 403, problem.Forbidden},
		{http.MethodPost, retire, tenantToken, create, 403, problem.Forbidden},
		{http.MethodGet, addressesPath, op, "", 400, problem.ValidationFailed},
		{http.MethodGet, addressesPath + "?tenant_id=x", op, "", 400, problem.ValidationFailed},
		{http.MethodPost, addressesPath, op, "", 400, problem.ValidationFailed},
		{http.MethodPost, retire, op, "", 400, problem.ValidationFailed},
		{http.MethodGet, addressesPath + "?tenant_id=" + uuid.NewString(), op, "", 404, problem.NotFound},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"` + uuid.NewString() + `","slug":"acme"}`, 404, problem.NotFound},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"` + abandoned.String() + `","slug":"acme"}`, 404, problem.NotFound},
		{http.MethodPost, retire, op, `{"tenant_id":"` + id + `"}`, 404, problem.NotFound},
		{http.MethodPost, addressesPath + "/a%00b:retire", op, `{"tenant_id":"` + id + `"}`, 404, problem.NotFound},
		{http.MethodPost, retire, op, `{"tenant_id":1}`, 422, problem.InvalidPortalAddress},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"` + id + `","slug":"Acme"}`, 422, problem.InvalidPortalAddress},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"` + id + `","slug":"a.b"}`, 422, problem.InvalidPortalAddress},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"` + id + `","slug":"xn--80ak6aa92e"}`, 422, problem.InvalidPortalAddress},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"x","slug":"acme"}`, 422, problem.InvalidPortalAddress},
		{http.MethodPost, addressesPath, op, `{"tenant_id":"` + id + `","slug":"acme","host":"x"}`, 422, problem.InvalidPortalAddress},
		{http.MethodPost, retire, op, `{}`, 422, problem.InvalidPortalAddress},
	} {
		rec := serveAddress(t, v.h, c.method, c.path, c.token, c.body)
		if rec.Code != c.status || problemCode(rec) != c.code {
			t.Errorf("%s %s %s = %d %s, want %d %s", c.method, c.path, c.body, rec.Code, rec.Body, c.status, c.code)
		}
	}
	if after := v.e.rowCounts(t); strings.Join(before, " ") != strings.Join(after, " ") {
		t.Errorf("refused requests changed rows:\nbefore %v\nafter  %v", before, after)
	}
}

// With no portal domain, the state of every other process, the routes are 501;
// a database failure is 500.
//
// covers: listPortalAddresses 500 501
// covers: createPortalAddress 500 501
// covers: retirePortalAddress 500 501
func TestPortalAddressesOffAndBroken(t *testing.T) {
	v := newAddressEnv(t)
	id := v.e.a.id.String()
	off := limitsHandler(t, v.idEnv, server.WithOperatorPortalAddresses(roleLoginPool(t, "nava_onboard", 1), ""))
	send := func(h http.Handler, status int, code problem.Code) {
		t.Helper()
		op := v.operatorToken(t)
		wantStatus(t, serveAddress(t, h, http.MethodGet, addressesPath+"?tenant_id="+id, op, ""), status, code)
		wantStatus(t, serveAddress(t, h, http.MethodPost, addressesPath, op, `{"tenant_id":"`+id+`","slug":"acme"}`), status, code)
		wantStatus(t, serveAddress(t, h, http.MethodPost, addressesPath+"/acme.portal.example:retire", op, `{"tenant_id":"`+id+`"}`), status, code)
	}
	send(off, http.StatusNotImplemented, problem.NotImplemented)
	if _, err := v.e.super.Exec(t.Context(), "ALTER TABLE portal_address RENAME TO broken"); err != nil {
		t.Fatal(err)
	}
	send(v.h, http.StatusInternalServerError, problem.InternalError)
}
