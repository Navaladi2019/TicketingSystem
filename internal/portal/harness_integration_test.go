//go:build integration

// TICK-1536 (S70 P17-10; ADR-017 D4, D7, D10, D15, D18; E1-9, E1-10; E2-1,
// E2-2): nava-portal's operations through the real handler, connected as
// nava_portal, against a real PostgreSQL. scripts/ci/test-integration.sh sets
// NAVA_TEST_PG_URL and runs the packages one at a time.

package portal

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/api"
	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
)

const (
	hostA    = "acme.portal.test"
	hostB    = "beta.portal.test"
	proxyIP  = "10.9.8.7:40000"
	testBits = 4
	openDoc  = `{"enabled": true, "methods": {"email": true}, "registration": "open"}`
	closed   = `{"enabled": true, "methods": {"email": true}}` // invite-only
	approval = `{"enabled": true, "methods": {"email": true}, "registration": "approval"}`
)

func superConfig(t *testing.T) *pgx.ConnConfig {
	t.Helper()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// cluster rebuilds the manifest roles and databases, runs the real migrations,
// and returns a function that connects to the platform database as a role ("" is
// the superuser).
func cluster(t *testing.T) func(role string) *pgx.ConnConfig {
	t.Helper()
	ctx := t.Context()
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.ConnectConfig(ctx, superConfig(t))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = admin.Close(context.WithoutCancel(ctx)) }()
	exec := func(sql string) {
		t.Helper()
		if _, err := admin.Exec(ctx, sql); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
	}
	ident := func(s string) string { return pgx.Identifier{s}.Sanitize() }
	rows, err := admin.Query(ctx, "SELECT datname FROM pg_database WHERE datname LIKE 'nava_tpl_%'")
	if err != nil {
		t.Fatal(err)
	}
	templates, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	for _, n := range templates {
		exec("ALTER DATABASE " + ident(n) + " WITH IS_TEMPLATE false")
		exec("DROP DATABASE " + ident(n))
	}
	for _, d := range m.DatabaseNames() {
		exec("DROP DATABASE IF EXISTS " + ident(d) + " WITH (FORCE)")
	}
	for _, r := range m.RoleNames() {
		exec("DROP ROLE IF EXISTS " + ident(r))
	}
	log := slog.New(slog.DiscardHandler)
	password := func(role string) (string, bool) { return "test-pw-" + role, true }
	if _, err := roles.Run(ctx, superConfig(t), m, password, log); err != nil {
		t.Fatalf("db-roles: %v", err)
	}
	as := func(role string) *pgx.ConnConfig {
		c := superConfig(t).Copy()
		c.Database = m.PlatformDatabase
		if role != "" {
			c.User, c.Password = role, "test-pw-"+role
		}
		return c
	}
	gt, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := migrate.Run(ctx, as(m.Owner()), db.Migrations(), m, am, gt, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return as
}

func rolePool(t *testing.T, cfg *pgx.ConnConfig) *pgxpool.Pool {
	t.Helper()
	pc, err := pgxpool.ParseConfig(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		t.Fatal(err)
	}
	pc.ConnConfig.User, pc.ConnConfig.Password, pc.ConnConfig.Database = cfg.User, cfg.Password, cfg.Database
	pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	pc.MaxConns = 5
	p, err := pgxpool.NewWithConfig(t.Context(), pc)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

// outbox is the Mailer of the tests: it keeps what it is given.
type outbox struct {
	mu   sync.Mutex
	sent []mail.Message
}

func (o *outbox) Enqueue(_ context.Context, m mail.Message) bool {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.sent = append(o.sent, m)
	return true
}

// take returns the mails since the last call.
func (o *outbox) take() []mail.Message {
	o.mu.Lock()
	defer o.mu.Unlock()
	out := o.sent
	o.sent = nil
	return out
}

// logBuffer is a bytes.Buffer that requests in parallel may log to.
type logBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *logBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *logBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

type env struct {
	h     http.Handler
	opts  Options
	as    func(role string) *pgx.ConnConfig
	super *pgx.Conn
	mail  *outbox
	log   *logBuffer
	a, b  uuid.UUID

	mu sync.Mutex
	ip int
}

func newEnv(t *testing.T, change ...func(*Options)) *env {
	t.Helper()
	as := cluster(t)
	super, err := pgx.ConnectConfig(t.Context(), as(""))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = super.Close(context.Background()) })
	e := &env{as: as, super: super, mail: &outbox{}, log: &logBuffer{}, a: uuid.New(), b: uuid.New()}
	e.seed(t, func() {
		if _, err := platformtest.ExecTenants(t.Context(), e.super, platformtest.Create, []any{e.a, e.b},
			"INSERT INTO tenants (id, state, display_name) VALUES ($1, 'active', 'Acme'), ($2, 'active', 'Beta')", e.a, e.b); err != nil {
			t.Fatal(err)
		}
		e.exec(t, "INSERT INTO portal_address (host, tenant_id) VALUES ($1, $2), ($3, $4)", hostA, e.a, hostB, e.b)
	})
	e.settings(t, e.a, openDoc)
	e.settings(t, e.b, openDoc)

	files, err := api.Files.ReadFile("errors.yaml")
	if err != nil {
		t.Fatal(err)
	}
	reg, err := problem.LoadRegistry(files)
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.New(t.Context(), config.Telemetry{})
	if err != nil {
		t.Fatal(err)
	}
	session, err := portalcookie.ParseKey("c3Nzc3Nzc3Nzc3Nzc3Nzc3Nzc3Nzc3Nzc3Nzc3Nzc3M=")
	if err != nil {
		t.Fatal(err)
	}
	e.opts = Options{
		Pool:       rolePool(t, as("nava_portal")),
		Hosts:      portalhost.Rules{Domain: "portal.test", TrustedProxies: []netip.Prefix{netip.MustParsePrefix("10.9.0.0/16")}},
		SessionKey: session, CodeKey: testCodeKey(t, "c"), PuzzleBits: testBits, NewCodesPerDay: 2000,
		Mail: e.mail, Registry: reg, Log: slog.New(slog.NewJSONHandler(e.log, nil)), Telemetry: tel,
	}
	for _, f := range change {
		f(&e.opts)
	}
	e.h = e.handler(t, e.opts)
	return e
}

func (e *env) handler(t *testing.T, o Options) http.Handler {
	t.Helper()
	h, err := NewHandler(o)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func (e *env) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.super.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func scalar[T any](t *testing.T, e *env, sql string, args ...any) T {
	t.Helper()
	var v T
	if err := e.super.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// seed writes rows that an administrator or operator writes with an audit
// entry; the entry is not what these tests are about.
func (e *env) seed(t *testing.T, f func()) {
	t.Helper()
	e.exec(t, "SET session_replication_role = replica")
	f()
	e.exec(t, "RESET session_replication_role")
}

func (e *env) settings(t *testing.T, tenant uuid.UUID, doc string) {
	t.Helper()
	e.seed(t, func() {
		e.exec(t, `INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1, $2::text::jsonb)
			ON CONFLICT (tenant_id) DO UPDATE SET doc = excluded.doc, version = external_access_settings.version + 1`, tenant, doc)
	})
}

// customer makes a customer company with accepted domains.
func (e *env) customer(t *testing.T, tenant uuid.UUID, domains ...string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	e.seed(t, func() {
		e.exec(t, "INSERT INTO external_customer (tenant_id, id, name) VALUES ($1, $2, 'Customer')", tenant, id)
		for _, d := range domains {
			e.exec(t, "INSERT INTO external_customer_domain (tenant_id, domain, customer_id) VALUES ($1, $2, $3)", tenant, d, id)
		}
	})
	return id
}

func (e *env) invite(t *testing.T, tenant uuid.UUID, email string, customer *uuid.UUID) uuid.UUID {
	t.Helper()
	id := uuid.New()
	e.exec(t, "INSERT INTO external_invitation (tenant_id, id, email, customer_id, expires_at) VALUES ($1, $2, $3, $4, now() + interval '7 days')", tenant, id, email, customer)
	return id
}

// person makes an outside user who already has an identity.
func (e *env) person(t *testing.T, tenant uuid.UUID, email, state string, customer *uuid.UUID) (principal, identity uuid.UUID) {
	t.Helper()
	principal, identity = uuid.New(), uuid.New()
	_, domain, _ := strings.Cut(email, "@")
	e.exec(t, "INSERT INTO principals (tenant_id, id, kind, email, enabled, synced_at) VALUES ($1, $2, 'external', $3, true, now())", tenant, principal, email)
	e.exec(t, `INSERT INTO external_identity (tenant_id, id, principal_id, method, subject, customer_id, email_domain, state)
		VALUES ($1, $2, $3, 'email', $4, $5, $6, $7)`, tenant, identity, principal, email, customer, domain, state)
	return principal, identity
}

// rows is everything the portal can write, for "nothing written" checks.
func (e *env) rows(t *testing.T) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{
		"principals", "external_identity", "external_consent", "external_invitation",
		"external_challenge", "external_code_day", "external_bot_proof", "external_session",
	} {
		sum := scalar[string](t, e, "SELECT count(*) || ' ' || coalesce(md5(string_agg(x::text, '|' ORDER BY x::text)), '') FROM "+table+" x")
		b.WriteString(table + ": " + sum + "\n")
	}
	return b.String()
}

func (e *env) count(t *testing.T, table string, tenant uuid.UUID) int {
	t.Helper()
	return scalar[int](t, e, "SELECT count(*) FROM "+table+" WHERE tenant_id = $1", tenant)
}

type call struct {
	method, path, host, peer, ip, body string
	origins                            []string // nil is the host's own on a POST
	cookies                            []*http.Cookie
}

// do sends q from an address of its own unless q.ip names one, so only a test
// of the ceiling meets it.
func (e *env) do(t *testing.T, h http.Handler, q call) *httptest.ResponseRecorder {
	t.Helper()
	if q.host == "" {
		q.host = hostA
	}
	if q.peer == "" {
		q.peer = proxyIP
	}
	if q.ip == "" {
		e.mu.Lock()
		e.ip++
		q.ip = fmt.Sprintf("198.18.%d.%d", e.ip/250, e.ip%250)
		e.mu.Unlock()
	}
	if q.origins == nil && q.method == http.MethodPost {
		q.origins = []string{"https://" + q.host}
	}
	r := httptest.NewRequestWithContext(t.Context(), q.method, q.path, strings.NewReader(q.body))
	r.Host, r.RemoteAddr = q.host, q.peer
	r.Header.Set("X-Real-IP", q.ip)
	r.Header["Origin"] = q.origins
	if q.body != "" {
		r.Header.Set("Content-Type", "application/json")
	}
	for _, c := range q.cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func body(t *testing.T, v map[string]string) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// solved gets a puzzle from host and solves it.
func (e *env) solved(t *testing.T, host string) (puzzle, solution string) {
	t.Helper()
	w := e.do(t, e.h, call{method: http.MethodGet, path: "/portal/puzzle", host: host})
	var p struct {
		Puzzle string `json:"puzzle"`
		Bits   int    `json:"bits"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &p); err != nil || w.Code != http.StatusOK {
		t.Fatalf("puzzle = %d %s", w.Code, w.Body)
	}
	return p.Puzzle, solve(t, p.Puzzle, p.Bits)
}

// browser is one browser: what it keeps between requests.
type browser struct{ cookies map[string]*http.Cookie }

func (b *browser) keep(w *httptest.ResponseRecorder) {
	if b.cookies == nil {
		b.cookies = map[string]*http.Cookie{}
	}
	for _, c := range w.Result().Cookies() { //nolint:bodyclose // a recorder's body needs no close
		b.cookies[c.Name] = c
	}
}

func (b *browser) list() []*http.Cookie {
	var out []*http.Cookie
	for _, c := range b.cookies {
		if c.MaxAge >= 0 {
			out = append(out, c)
		}
	}
	return out
}

// session is the value of the browser's session cookie, or "".
func (b *browser) session() string {
	if c := b.cookies[portalcookie.Name]; c != nil && c.MaxAge >= 0 {
		return c.Value
	}
	return ""
}

func (e *env) ask(t *testing.T, b *browser, host, email string) *httptest.ResponseRecorder {
	t.Helper()
	puzzle, solution := e.solved(t, host)
	w := e.do(t, e.h, call{
		method: http.MethodPost, path: "/portal/code", host: host, cookies: b.list(),
		body: body(t, map[string]string{"email": email, "puzzle": puzzle, "solution": solution}),
	})
	b.keep(w)
	return w
}

func (e *env) verify(t *testing.T, b *browser, host, email, code string, consent ...string) *httptest.ResponseRecorder {
	t.Helper()
	fields := map[string]string{"email": email, "code": code}
	if len(consent) > 0 {
		fields["consent_version"] = consent[0]
	}
	w := e.do(t, e.h, call{method: http.MethodPost, path: "/portal/code/verify", host: host, cookies: b.list(), body: body(t, fields)})
	b.keep(w)
	return w
}

var codeInMail = regexp.MustCompile(`(?m)^[0-9A-Z]{8}$`) //nolint:gochecknoglobals // immutable

// code asks for a code and reads it from the one mail that must go out.
func (e *env) code(t *testing.T, b *browser, host, email string) string {
	t.Helper()
	e.mail.take()
	if w := e.ask(t, b, host, email); w.Code != http.StatusAccepted {
		t.Fatalf("ask for %s = %d %s", email, w.Code, w.Body)
	}
	sent := e.mail.take()
	if len(sent) != 1 {
		t.Fatalf("%d mails for %s, want 1", len(sent), email)
	}
	code := codeInMail.FindString(sent[0].Body)
	if code == "" {
		t.Fatalf("no code in %q", sent[0].Body)
	}
	return code
}

// signIn goes through both steps and wants a session.
func (e *env) signIn(t *testing.T, b *browser, host, email string) {
	t.Helper()
	w := e.verify(t, b, host, email, e.code(t, b, host, email))
	if w.Code != http.StatusOK || b.session() == "" || !strings.Contains(w.Body.String(), `"signed_in"`) {
		t.Fatalf("verify %s = %d %s, session %q", email, w.Code, w.Body, b.session())
	}
}

// later moves every challenge of the database back by d, as if it had passed.
func (e *env) later(t *testing.T, d string) {
	t.Helper()
	e.exec(t, "UPDATE external_challenge SET created_at = created_at - $1::text::interval, expires_at = expires_at - $1::text::interval", d)
}

var requestID = regexp.MustCompile(`urn:nava:request:[^"]+`) //nolint:gochecknoglobals // immutable

// answer is everything a visitor sees of w but the request id and the random
// value of a cookie.
func answer(w *httptest.ResponseRecorder) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%d\n", w.Code)
	for _, k := range []string{"Content-Type", "Content-Length", "Cache-Control", "Retry-After", "Vary", "Allow"} {
		fmt.Fprintf(&b, "%s: %q\n", k, w.Header().Values(k))
	}
	for _, c := range w.Result().Cookies() { //nolint:bodyclose // a recorder's body needs no close
		fmt.Fprintf(&b, "cookie %s (%d characters) %d\n", c.Name, len(c.Value), c.MaxAge)
	}
	for k := range w.Header() {
		switch k {
		case "Content-Type", "Content-Length", "Cache-Control", "Retry-After", "Vary", "Allow", "X-Request-Id", "Set-Cookie":
		default:
			fmt.Fprintf(&b, "%s: %q\n", k, w.Header().Values(k))
		}
	}
	b.WriteString(requestID.ReplaceAllString(w.Body.String(), "urn:nava:request:ID"))
	return b.String()
}

func problemCode(w *httptest.ResponseRecorder) string {
	var p struct {
		Code string `json:"code"`
	}
	_ = json.Unmarshal(w.Body.Bytes(), &p)
	return p.Code
}

func wantProblem(t *testing.T, name string, w *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	if w.Code != status || problemCode(w) != code || w.Header().Get("Content-Type") != "application/problem+json" {
		t.Errorf("%s = %d %s, want %d %s", name, w.Code, w.Body, status, code)
	}
}

// eventually polls ok for up to ten seconds.
func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(10 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("%s did not happen", what)
}
