//go:build integration

package portal

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portal/oidc/oidctest"
)

// TestDoer is oidc.Doer.
type TestDoer interface {
	Do(r *http.Request) (*http.Response, error)
}

// NewTestCompanies makes the real adapter; company_wire_integration_test.go
// sets it.
var NewTestCompanies func(client TestDoer, secretsDir string) (Companies, error) //nolint:gochecknoglobals // breaks an import cycle, set once in init

// guardedClient is the client cmd/nava-portal gives the adapter.
func guardedClient(t *testing.T) TestDoer {
	t.Helper()
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	c, err := telemetry.NewOutboundClient(tel, telemetry.OutboundOptions{Egress: telemetry.EgressPublicOnly})
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func testCompanies(t *testing.T, client TestDoer, secretsDir string) Companies {
	t.Helper()
	c, err := NewTestCompanies(client, secretsDir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// named sends requests for a public name to a fake company, for the issuers we
// know by name.
type named struct {
	next  TestDoer
	hosts map[string]string // public name to the fake's address
}

func (n named) Do(r *http.Request) (*http.Response, error) {
	if to, ok := n.hosts[r.URL.Host]; ok {
		r.URL.Host = to
	}
	return n.next.Do(r)
}

// reach makes a handler that reaches these companies, with no memory of any
// earlier call.
func (e *env) reach(t *testing.T, secretsDir string, companies ...*oidctest.Company) {
	t.Helper()
	e.opts.Companies = testCompanies(t, oidctest.Client(t, companies...), secretsDir)
	e.h = e.handler(t, e.opts)
}

const (
	oidcOpen     = `{"enabled": true, "methods": {"email": true, "oidc": true}, "registration": "open"}`
	oidcClosed   = `{"enabled": true, "methods": {"email": true, "oidc": true}}`
	oidcApproval = `{"enabled": true, "methods": {"email": true, "oidc": true}, "registration": "approval"}`
	oidcConsent  = `{"enabled": true, "methods": {"email": true, "oidc": true}, "consent": {"version": "1", "text": "I agree."}}`
)

// conn is a connection to make: with a customer company, or the tenant's own.
type conn struct {
	customer        *uuid.UUID
	admits          bool // only without a customer
	listed, ssoOnly bool
	secretRef, name string
}

func (e *env) connect(t *testing.T, tenant uuid.UUID, issuer string, c conn) uuid.UUID {
	t.Helper()
	id := uuid.New()
	var admits *bool
	if c.customer == nil {
		admits = &c.admits
	}
	if c.name == "" {
		c.name = "Company"
	}
	e.seed(t, func() {
		e.exec(t, `INSERT INTO external_connection (tenant_id, id, customer_id, label, issuer, client_id, client_secret_ref, listed, sso_only, admits_new_people)
			VALUES ($1, $2, $3, $4, $5, $6, NULLIF($7, ''), $8, $9, $10)`,
			tenant, id, c.customer, c.name, issuer, oidctest.ClientID, c.secretRef, c.listed, c.ssoOnly, admits)
	})
	return id
}

// company is a fake company connected to tenant A as the customer company with
// the domain acme.example, and the handler that reaches it.
func (e *env) company(t *testing.T) (*oidctest.Company, uuid.UUID) {
	t.Helper()
	c := oidctest.New(t)
	customer := e.customer(t, e.a, "acme.example")
	id := e.connect(t, e.a, c.Issuer, conn{customer: &customer})
	e.reach(t, "", c)
	return c, id
}

// change writes to the database as an operator or administrator would.
func (e *env) change(t *testing.T, sql string, args ...any) {
	t.Helper()
	e.seed(t, func() { e.exec(t, sql, args...) })
}

func anaClaims(over ...map[string]any) map[string]any {
	c := map[string]any{"sub": "ana-1", "email": email}
	for _, o := range over {
		for k, v := range o {
			c[k] = v
		}
	}
	return c
}

func (e *env) get(t *testing.T, b *browser, host, path string) *httptest.ResponseRecorder {
	t.Helper()
	w := e.do(t, e.h, call{method: http.MethodGet, path: path, host: host, cookies: b.list()})
	b.keep(w)
	return w
}

// begin opens GET /portal/sso/start and returns where it leads.
func (e *env) begin(t *testing.T, b *browser, host string, id uuid.UUID) string {
	t.Helper()
	w := e.get(t, b, host, "/portal/sso/start?connection="+id.String())
	if w.Code != http.StatusFound {
		t.Fatalf("start = %d %s", w.Code, w.Body)
	}
	return w.Header().Get("Location")
}

func (e *env) back(t *testing.T, b *browser, host string, id uuid.UUID, q url.Values) *httptest.ResponseRecorder {
	t.Helper()
	return e.get(t, b, host, "/portal/sso/callback/"+id.String()+"?"+q.Encode())
}

// throughCompany signs in at the company and comes back.
func (e *env) throughCompany(t *testing.T, b *browser, host string, id uuid.UUID, c *oidctest.Company, claims map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	return e.back(t, b, host, id, c.Approve(t, e.begin(t, b, host, id), claims))
}

// wantRedirect wants a 302 to exactly to, with nothing else in the answer: a
// session cookie only when to is the page that says so.
func wantRedirect(t *testing.T, name string, w *httptest.ResponseRecorder, to string) {
	t.Helper()
	if w.Code != http.StatusFound || w.Header().Get("Location") != to || w.Body.Len() != 0 {
		t.Errorf("%s = %d to %q %s, want a 302 to %s", name, w.Code, w.Header().Get("Location"), w.Body, to)
	}
	b := &browser{}
	b.keep(w)
	if (b.session() != "") != (to == pageDone) {
		t.Errorf("%s: session cookie %q", name, b.session())
	}
}

// people is everything a refused sign-in must leave as it was. The state row is
// not in it: that stays used.
func (e *env) people(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{"principals", "external_identity", "external_consent", "external_session", "external_invitation"} {
		b.WriteString(table + ": " + scalar[string](t, e, "SELECT count(*) || ' ' || coalesce(md5(string_agg(x::text, '|' ORDER BY x::text)), '') FROM "+table+" x") + "\n")
	}
	return b.String()
}

// refused wants one sign-in to end in failed, for reason in the log, and
// nothing written.
func (e *env) refused(t *testing.T, name, reason string, f func() *httptest.ResponseRecorder) {
	t.Helper()
	before, from := e.people(t), len(e.log.String())
	wantRedirect(t, name, f(), pageFailed)
	if after := e.people(t); after != before {
		t.Errorf("%s wrote:\n%s\nbefore\n%s", name, after, before)
	}
	e.wantReason(t, name, from, reason)
}

func (e *env) wantReason(t *testing.T, name string, from int, reason string) {
	t.Helper()
	if log := e.log.String()[from:]; strings.Count(log, `"company sign-in refused"`) != 1 || !strings.Contains(log, `"reason":"`+reason+`"`) {
		t.Errorf("%s: want reason %s once in\n%s", name, reason, log)
	}
}

// sessionWorks asks nava-core's own check whether the browser's session holds.
func (e *env) sessionWorks(t *testing.T, b *browser, host string) bool {
	t.Helper()
	tok, ok := e.opts.SessionKey.Parse(b.session())
	if !ok {
		return false
	}
	_, why, found, err := portalsession.PGStore{Pool: rolePool(t, e.as("nava_app"))}.Check(t.Context(), tok, host)
	if err != nil {
		t.Fatal(err)
	}
	return found && why == ""
}

// whileHeld holds a tenant's outside-access lock as an administrator's change
// does, runs f, waits until f waits for the lock, writes the change and
// commits.
func (e *env) whileHeld(t *testing.T, tenant uuid.UUID, change string, args []any, f func() *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	t.Helper()
	admin, tx := e.hold(t, tenant)
	if _, err := tx.Exec(t.Context(), change, args...); err != nil {
		t.Fatal(err)
	}
	done := make(chan *httptest.ResponseRecorder, 1)
	go func() { done <- f() }()
	eventually(t, "waiting for the administrator", func() bool {
		return scalar[bool](t, e, "SELECT EXISTS (SELECT 1 FROM pg_stat_activity WHERE $1::int = ANY (pg_blocking_pids(pid)))", int64(admin.PgConn().PID()))
	})
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
	return <-done
}

// hold takes the exclusive form of a tenant's outside-access lock.
func (e *env) hold(t *testing.T, tenant uuid.UUID) (*pgx.Conn, pgx.Tx) {
	t.Helper()
	admin, err := pgx.ConnectConfig(t.Context(), e.as(""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = admin.Close(context.Background()) })
	if _, err := admin.Exec(t.Context(), "SET session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	tx, err := admin.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))", tenant.String()); err != nil {
		t.Fatal(err)
	}
	return admin, tx
}
