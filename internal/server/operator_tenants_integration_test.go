//go:build integration

package server_test

import (
	"bytes"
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
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/keycloak/keycloaktest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity/pgstore"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// S63 P16-03 (TICK-1491; ADR-016 D1, D2): the operator lists tenants and looks
// one up, as nava_tenant_list, in read-only transactions.

const tenantsListPath = "/api/v1/operator/tenants"

type listedTenant struct {
	ID           string   `json:"id"`
	DisplayName  *string  `json:"display_name"`
	State        string   `json:"state"`
	StateVersion int64    `json:"state_version"`
	Domains      []string `json:"domains"`
	// CleanupPending is a pointer: it must be on every row.
	CleanupPending *bool  `json:"cleanup_pending"`
	CreatedAt      string `json:"created_at"`
}

type tenantsPage struct {
	Tenants   []listedTenant `json:"tenants"`
	NextAfter string         `json:"next_after"`
}

// seedListTenants adds three tenants to the two the env has, so five exist:
// two created at the same instant, one still provisioning, one with two
// domains. It returns their ids, oldest first.
func (v *idEnv) seedListTenants(t *testing.T) (same1, same2, provisioning uuid.UUID) {
	t.Helper()
	base := time.Now().UTC().Add(time.Hour).Truncate(time.Second)
	same1, same2, provisioning = uuid.New(), uuid.New(), uuid.New()
	for _, c := range []struct {
		id    uuid.UUID
		state string
		name  any
		at    time.Time
	}{
		{same1, "active", "Same One", base},
		{same2, "active", nil, base},
		{provisioning, "provisioning", nil, base.Add(time.Minute)},
	} {
		execTenant(t, v.e.super, platformtest.Create, c.id,
			"INSERT INTO tenants (id, state, display_name, created_at) VALUES ($1, $2, $3, $4)", c.id, c.state, c.name, c.at)
	}
	for tenant, domains := range map[uuid.UUID][]string{
		same1: {"zeta.same.test", "alpha.same.test"}, same2: {"two.same.test"}, provisioning: {"half.test"},
	} {
		for _, d := range domains {
			execTenant(t, v.e.super, platformtest.Update, tenant, "INSERT INTO tenant_email_domain (tenant_id, domain) VALUES ($1, $2)", tenant, d)
		}
	}
	return same1, same2, provisioning
}

func (v *idEnv) listTenants(t *testing.T, query string) (*tenantsPage, int, string) {
	t.Helper()
	path := tenantsListPath
	if query != "" {
		path += "?" + query
	}
	rec := v.call(t, http.MethodGet, path, v.operatorToken(t), "", "")
	var page tenantsPage
	if rec.Code == http.StatusOK {
		if err := json.Unmarshal(rec.Body.Bytes(), &page); err != nil {
			t.Fatalf("list body: %v: %s", err, rec.Body)
		}
	}
	return &page, rec.Code, rec.Body.String()
}

// covers: listTenants 200
// Pages of 2 over 5 tenants, two created at the same instant: no gap and no
// repeat, newest first, the last page has no next_after.
func TestListTenantsPagesWithoutGapOrRepeat(t *testing.T) {
	v := newIDEnv(t, nil)
	v.seedListTenants(t)
	var seen []string
	after := ""
	for i := 0; i < 10; i++ {
		q := "limit=2"
		if after != "" {
			q += "&after=" + after
		}
		page, code, body := v.listTenants(t, q)
		if code != http.StatusOK {
			t.Fatalf("page %d = %d %s", i, code, body)
		}
		for _, tn := range page.Tenants {
			seen = append(seen, tn.ID)
		}
		if page.NextAfter == "" {
			if len(page.Tenants) == 0 {
				t.Fatalf("empty last page")
			}
			break
		}
		if len(page.Tenants) != 2 || page.NextAfter != page.Tenants[1].ID {
			t.Fatalf("page %d = %+v", i, page)
		}
		after = page.NextAfter
	}
	if len(seen) != 5 {
		t.Fatalf("saw %d tenants, want 5: %v", len(seen), seen)
	}
	seenSet := map[string]bool{}
	for _, id := range seen {
		if seenSet[id] {
			t.Errorf("tenant %s repeated", id)
		}
		seenSet[id] = true
	}
	for _, id := range []uuid.UUID{v.e.a.id, v.e.b.id} {
		if !seenSet[id.String()] {
			t.Errorf("tenant %s missing", id)
		}
	}
	all, _, _ := v.listTenants(t, "")
	if len(all.Tenants) != 5 || all.NextAfter != "" {
		t.Fatalf("default page = %d tenants, next %q", len(all.Tenants), all.NextAfter)
	}
	if !slices.IsSortedFunc(all.Tenants, func(a, b listedTenant) int {
		if c := strings.Compare(b.CreatedAt, a.CreatedAt); c != 0 {
			return c
		}
		return strings.Compare(b.ID, a.ID)
	}) {
		t.Errorf("not ordered created_at DESC, id DESC: %+v", all.Tenants)
	}
}

// covers: listTenants 200
// Each filter and both; provisioning is shown with its state; a tenant with
// two domains appears once, its domains sorted; an unowned domain is empty;
// the domain is lower-cased first.
func TestListTenantsFilters(t *testing.T) {
	v := newIDEnv(t, nil)
	same1, _, prov := v.seedListTenants(t)

	page, _, _ := v.listTenants(t, "state=provisioning")
	if len(page.Tenants) != 1 || page.Tenants[0].ID != prov.String() || page.Tenants[0].State != "provisioning" || page.Tenants[0].DisplayName != nil {
		t.Errorf("provisioning = %+v", page.Tenants)
	}
	page, _, _ = v.listTenants(t, "state=active")
	if len(page.Tenants) != 4 {
		t.Errorf("active = %d, want 4", len(page.Tenants))
	}
	page, _, _ = v.listTenants(t, "state=suspended")
	if len(page.Tenants) != 0 {
		t.Errorf("suspended = %d, want 0", len(page.Tenants))
	}
	page, _, _ = v.listTenants(t, "domain=ALPHA.same.test")
	if len(page.Tenants) != 1 || page.Tenants[0].ID != same1.String() ||
		!slices.Equal(page.Tenants[0].Domains, []string{"alpha.same.test", "zeta.same.test"}) || page.Tenants[0].StateVersion != 1 ||
		page.Tenants[0].DisplayName == nil || *page.Tenants[0].DisplayName != "Same One" {
		t.Errorf("domain = %+v", page.Tenants)
	}
	page, _, _ = v.listTenants(t, "domain=alpha.same.test&state=provisioning")
	if len(page.Tenants) != 0 {
		t.Errorf("both filters = %+v, want none", page.Tenants)
	}
	page, _, _ = v.listTenants(t, "domain=half.test&state=provisioning")
	if len(page.Tenants) != 1 || page.Tenants[0].ID != prov.String() {
		t.Errorf("both filters = %+v", page.Tenants)
	}
	page, code, body := v.listTenants(t, "domain=nobody.example")
	if code != http.StatusOK || page.Tenants == nil || len(page.Tenants) != 0 || !strings.Contains(body, `"tenants":[]`) {
		t.Errorf("unowned domain = %d %s", code, body)
	}
}

// covers: listTenants 400
// A bad limit or state, a malformed after: 400 validation_failed; an after that
// names no tenant: 400 invalid_cursor.
func TestListTenantsRefusesBadInput(t *testing.T) {
	v := newIDEnv(t, nil)
	for _, c := range []struct {
		query string
		code  problem.Code
	}{
		{"limit=0", problem.ValidationFailed},
		{"limit=201", problem.ValidationFailed},
		{"limit=-1", problem.ValidationFailed},
		{"limit=many", problem.ValidationFailed},
		{"state=deleted", problem.ValidationFailed},
		{"domain=a%00b", problem.ValidationFailed},
		{"domain=%ff", problem.ValidationFailed},
		{"after=not-a-uuid", problem.ValidationFailed},
		{"after=" + uuid.NewString(), problem.InvalidCursor},
	} {
		rec := v.call(t, http.MethodGet, tenantsListPath+"?"+c.query, v.operatorToken(t), "", "")
		wantStatus(t, rec, http.StatusBadRequest, c.code)
	}
}

// covers: listTenants 401
// covers: listTenants 403
// covers: getTenant 401
// covers: getTenant 403
// No token, a forged one, the operator audience from a user without the role
// or off the allow-list: 401. A tenant token (a tenant admin's too): 403.
func TestTenantListRoutesRefuseNonOperators(t *testing.T) {
	v := newIDEnv(t, nil)
	noRole := v.realm.Mint(t, keycloaktest.Token{Subject: operatorSub, Audiences: []string{"nava-operator-api"}})
	unlisted := v.realm.Mint(t, keycloaktest.Token{Subject: "someone-else", Audiences: []string{"nava-operator-api"}, RealmRoles: []string{"nava-operator"}})
	for _, path := range []string{tenantsListPath, tenantsListPath + "/" + v.e.a.id.String()} {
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
			{"tenant user token", v.tenantToken(t, "a-user", "tenant-a", "org-a"), 403, problem.Forbidden},
		} {
			rec := v.call(t, http.MethodGet, path, c.token, "", "")
			if rec.Code != c.status || problemCode(rec) != c.code {
				t.Errorf("%s %s = %d %s, want %d %s", path, c.name, rec.Code, rec.Body, c.status, c.code)
			}
			if strings.Contains(rec.Body.String(), v.e.b.id.String()) {
				t.Errorf("%s %s names a tenant: %s", path, c.name, rec.Body)
			}
		}
	}
}

// covers: getTenant 200
// covers: getTenant 400
// covers: getTenant 404
// One tenant, the list's shape, ETag = state_version; a path that is not a
// UUID is 400; an unknown tenant is 404.
func TestGetTenant(t *testing.T) {
	v := newIDEnv(t, nil)
	_, _, prov := v.seedListTenants(t)
	op := v.operatorToken(t)
	rec := v.call(t, http.MethodGet, tenantsListPath+"/"+prov.String(), op, "", "")
	if rec.Code != http.StatusOK || rec.Header().Get("ETag") != `"1"` {
		t.Fatalf("get = %d etag %q: %s", rec.Code, rec.Header().Get("ETag"), rec.Body)
	}
	var got listedTenant
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || got.ID != prov.String() || got.State != "provisioning" ||
		!slices.Equal(got.Domains, []string{"half.test"}) || got.StateVersion != 1 {
		t.Errorf("tenant = %v %+v", err, got)
	}
	// The ETag follows state_version: provisioning to active makes it 2.
	execTenant(t, v.e.super, platformtest.StateChange, prov, "UPDATE tenants SET state = 'active' WHERE id = $1", prov)
	rec = v.call(t, http.MethodGet, tenantsListPath+"/"+prov.String(), op, "", "")
	got = listedTenant{}
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil || rec.Header().Get("ETag") != `"2"` || got.StateVersion != 2 || got.State != "active" {
		t.Errorf("after activation = %v etag %q %+v", err, rec.Header().Get("ETag"), got)
	}
	wantStatus(t, v.call(t, http.MethodGet, tenantsListPath+"/not-a-uuid", op, "", ""), http.StatusBadRequest, problem.ValidationFailed)
	wantStatus(t, v.call(t, http.MethodGet, tenantsListPath+"/"+uuid.NewString(), op, "", ""), http.StatusNotFound, problem.NotFound)
}

// The answer holds only the listed fields, and a list call writes nothing:
// the platform tables are as they were and nava_onboard still sees one tenant.
func TestTenantListAnswersOnlyTheListedFieldsAndWritesNothing(t *testing.T) {
	v := newIDEnv(t, nil)
	v.seedListTenants(t)
	before := v.footprint(t)
	auditBefore, err := platformtest.Count(t.Context(), v.e.super)
	if err != nil {
		t.Fatal(err)
	}
	rec := v.call(t, http.MethodGet, tenantsListPath, v.operatorToken(t), "", "")
	if rec.Code != http.StatusOK {
		t.Fatal(rec.Body)
	}
	var raw struct {
		Tenants []map[string]any `json:"tenants"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err != nil {
		t.Fatal(err)
	}
	want := []string{"cleanup_pending", "created_at", "display_name", "domains", "id", "state", "state_version"}
	for _, tn := range raw.Tenants {
		keys := make([]string, 0, len(tn))
		for k := range tn {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		if !slices.Equal(keys, want) {
			t.Errorf("fields = %v, want %v", keys, want)
		}
	}
	v.getOne(t)
	sameFootprint(t, before, v.footprint(t))
	if n, err := platformtest.Count(t.Context(), v.e.super); err != nil || n != auditBefore {
		t.Errorf("platform audit entries %d -> %d (%v): a read wrote an entry", auditBefore, n, err)
	}
	// nava_onboard, as before, sees only the tenant of its transaction.
	pool := roleLoginPool(t, "nava_onboard", 1)
	var n int
	if err := pool.QueryRow(t.Context(), "SELECT count(*) FROM tenants").Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n > 1 {
		t.Errorf("nava_onboard sees %d tenants without a tenant context, want at most 1", n)
	}
}

func serveGet(t *testing.T, h http.Handler, token, path string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	req.Header.Set("Authorization", "Bearer "+token)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func (v *idEnv) getOne(t *testing.T) {
	t.Helper()
	if rec := v.call(t, http.MethodGet, tenantsListPath+"/"+v.e.a.id.String(), v.operatorToken(t), "", ""); rec.Code != http.StatusOK {
		t.Fatalf("get = %d %s", rec.Code, rec.Body)
	}
}

// The log line of a list call names the operator, never a tenant's name or
// domain.
func TestTenantListLogsTheOperatorNotTheTenant(t *testing.T) {
	v := newIDEnv(t, nil)
	v.seedListTenants(t)
	var buf bytes.Buffer
	log := slog.New(slog.NewTextHandler(&buf, &slog.HandlerOptions{Level: slog.LevelDebug}))
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tel.Shutdown(context.Background()) })
	adapter := v.realm.Resolver(t, pgstore.New(v.e.pool), operatorSub)
	h, err := newTestHandler(log, tel, adapter, pgstore.New(v.e.pool), server.WithOperator(adapter, nil), server.OperatorOnly(),
		server.WithOperatorTenantList(roleLoginPool(t, "nava_tenant_list", 2)))
	if err != nil {
		t.Fatal(err)
	}
	op := v.operatorToken(t)
	for _, c := range []struct {
		path   string
		status int
	}{
		{tenantsListPath + "?domain=alpha.same.test", http.StatusOK},
		{tenantsListPath + "/" + v.e.a.id.String(), http.StatusOK},
		{tenantsListPath + "/" + uuid.NewString(), http.StatusNotFound},
		{tenantsListPath + "?after=" + uuid.NewString(), http.StatusBadRequest},
		{tenantsListPath + "?limit=2", http.StatusOK},
	} {
		if rec := serveGet(t, h, op, c.path); rec.Code != c.status {
			t.Fatalf("%s = %d %s, want %d", c.path, rec.Code, rec.Body, c.status)
		}
	}
	logs := buf.String()
	if n := strings.Count(logs, "operator="+operatorSub); n != 5 {
		t.Fatalf("%d log lines name the operator, want one per call (5): %s", n, logs)
	}
	if !strings.Contains(logs, "count=2") || strings.Contains(logs, "count=3") {
		t.Errorf("a page of 2 must log count=2: %s", logs)
	}
	if !strings.Contains(logs, "tenant_id="+v.e.a.id.String()) {
		t.Errorf("the lookup line does not name the tenant read: %s", logs)
	}
	for _, want := range []string{"outcome=ok", "outcome=not_found", "outcome=invalid_cursor"} {
		if !strings.Contains(logs, want) {
			t.Errorf("no log line has %s: %s", want, logs)
		}
	}
	for _, secret := range []string{"Same One", "alpha.same.test", "zeta.same.test", "half.test"} {
		if strings.Contains(logs, secret) {
			t.Errorf("a log line carries %q", secret)
		}
	}
}

// covers: listTenants 500
// covers: getTenant 500
// A database failure is 500 with no cause in the body.
func TestTenantListDatabaseDownIs500(t *testing.T) {
	v := newIDEnv(t, nil)
	dead := roleLoginPool(t, "nava_tenant_list", 1)
	dead.Close()
	h := limitsHandler(t, v, server.WithOperatorTenantList(dead))
	for _, path := range []string{tenantsListPath, tenantsListPath + "/" + v.e.a.id.String()} {
		rec := serveGet(t, h, v.operatorToken(t), path)
		wantStatus(t, rec, http.StatusInternalServerError, problem.InternalError)
		if strings.Contains(rec.Body.String(), "closed") {
			t.Errorf("500 body leaks the cause: %s", rec.Body)
		}
	}
}

// covers: listTenants 501
// covers: getTenant 501
// Without WithOperatorTenantList (nava-core, or nava-onboard before it is
// configured) the routes answer 501 and read nothing.
func TestTenantListNotConfiguredIs501(t *testing.T) {
	v := newIDEnv(t, nil)
	h := limitsHandler(t, v)
	for _, path := range []string{tenantsListPath, tenantsListPath + "/" + v.e.a.id.String()} {
		wantStatus(t, serveGet(t, h, v.operatorToken(t), path), http.StatusNotImplemented, problem.NotImplemented)
	}
}

// The list role cannot write: a write through its pool is refused whatever
// the handler does (the grants are pinned by the catalogue gate; this is the
// handler's pool).
func TestTenantListPoolIsReadOnly(t *testing.T) {
	pool := roleLoginPool(t, "nava_tenant_list", 1)
	_, err := pool.Exec(t.Context(), fmt.Sprintf("UPDATE tenants SET display_name = 'x' WHERE id = '%s'", uuid.Nil))
	var pe *pgconn.PgError
	if !errors.As(err, &pe) || pe.Code != "42501" {
		t.Fatalf("the list role's write = %v, want SQLSTATE 42501", err)
	}
	// The handler's own transactions are read-only whatever the role may do.
	if got, err := server.TenantListTransactionReadOnly(t.Context(), pool); err != nil || got != "on" {
		t.Errorf("transaction_read_only = %q (%v), want on", got, err)
	}
}
