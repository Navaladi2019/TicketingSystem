//go:build integration

// nava-secrets against a real PostgreSQL, migrated with the real migrations,
// as the real nava_rekey role, beside customers' requests as nava_app. make
// test-integration sets NAVA_TEST_PG_URL to the shared cluster's superuser;
// this package drops and recreates the manifest's databases and roles there,
// so it runs with the other shared-cluster packages one at a time.

package main

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/secret/open"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// reader may read the encrypted columns in its tenant, as nava_inbound and
// nava_worker will (S34, S86).
const reader = "secrets_test_reader"

func testPassword(role string) (string, bool) { return "test-pw-" + role, true }

//nolint:gochecknoglobals // one migrated cluster per package run
var (
	envOnce  sync.Once
	envErr   error
	platform string // the platform database's name
)

func roleURL(role string) string {
	u, err := url.Parse(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		panic(err)
	}
	u.Path = "/" + platform
	if role != "" {
		pw, _ := testPassword(role)
		u.User = url.UserPassword(role, pw)
	}
	return u.String()
}

func setup() error {
	ctx := context.Background()
	super, err := pgx.ParseConfig(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		return err
	}
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		return err
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		return err
	}
	conn, err := pgx.ConnectConfig(ctx, super)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(ctx) }()
	for _, d := range m.DatabaseNames() {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)"); err != nil {
			return err
		}
	}
	for _, r := range append(m.RoleNames(), reader) {
		if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize()); err != nil {
			return err
		}
	}
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, super, m, testPassword, log); err != nil {
		return err
	}
	owner := super.Copy()
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = testPassword(m.Owner())
	if _, err := migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		return err
	}
	platform = m.PlatformDatabase
	sup, err := pgx.Connect(ctx, roleURL(""))
	if err != nil {
		return err
	}
	defer func() { _ = sup.Close(ctx) }()
	pw, _ := testPassword(reader)
	const own = "USING (tenant_id = NULLIF(current_setting('app.' || 'tenant_id', true), '')::uuid);"
	_, err = sup.Exec(ctx, `CREATE ROLE `+reader+` LOGIN PASSWORD '`+pw+`';
		GRANT CONNECT ON DATABASE `+pgx.Identifier{platform}.Sanitize()+` TO `+reader+`;
		GRANT USAGE ON SCHEMA public TO `+reader+`;
		GRANT SELECT ON tenant_secret, tenant_secret_key TO `+reader+`;
		CREATE POLICY test_reader_s ON tenant_secret FOR SELECT TO `+reader+` `+own+`
		CREATE POLICY test_reader_k ON tenant_secret_key FOR SELECT TO `+reader+` `+own, pgx.QueryExecModeSimpleProtocol)
	return err
}

// store is an empty secret store with one customer.
type store struct {
	super, app, reader *pgxpool.Pool
	tenant             uuid.UUID
	ctx                context.Context //nolint:containedctx // carries the customer's user, as a request's does
}

func newStore(t *testing.T) *store {
	t.Helper()
	if os.Getenv("NAVA_TEST_PG_URL") == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	envOnce.Do(func() { envErr = setup() })
	if envErr != nil {
		t.Fatal(envErr)
	}
	s := &store{super: openPool(t, "", nil), app: openPool(t, "nava_app", nil), reader: openPool(t, reader, nil)}
	s.exec(t, "TRUNCATE tenant_secret, tenant_secret_key")
	s.tenant, s.ctx = s.customer(t)
	return s
}

// customer adds a tenant with one user and returns the context of a request.
func (s *store) customer(t *testing.T) (uuid.UUID, context.Context) {
	t.Helper()
	tenant, user := uuid.New(), uuid.New()
	conn, err := s.super.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := platformtest.ExecTenant(t.Context(), conn.Conn(), platformtest.Create, tenant,
		"INSERT INTO tenants (id, state) VALUES ($1, 'active')", tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at)
		VALUES ($1, $2, $3, true, now())`, tenant, user, "kc-"+user.String()); err != nil {
		t.Fatal(err)
	}
	return tenant, identity.NewContext(t.Context(), identity.Principal{TenantID: tenant, PrincipalID: user, Kind: identity.PrincipalKindUser})
}

// openPool connects as role, or as the superuser for "".
func openPool(t *testing.T, role string, tracer pgx.QueryTracer) *pgxpool.Pool {
	t.Helper()
	cfg, err := pgxpool.ParseConfig(roleURL(role))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 8
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.ConnConfig.Tracer = tracer
	p, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(p.Close)
	return p
}

func (s *store) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := s.super.Exec(t.Context(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (s *store) one(t *testing.T, sql string, args ...any) string {
	t.Helper()
	var v string
	if err := s.super.QueryRow(t.Context(), sql, args...).Scan(&v); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return v
}

// request runs one customer request in a transaction of its own.
func (s *store) request(pool *pgxpool.Pool, fn func(pgx.Tx) error) error {
	return tenancy.InTenantTx(s.ctx, pool, s.tenant, fn)
}

func sealerFor(t *testing.T, keys ...keyFiles) *secret.Sealer {
	t.Helper()
	var pubs []secret.PublicKey
	for _, k := range keys {
		p, err := secret.ReadPublicFile(k.public, k.pair)
		if err != nil {
			t.Fatal(err)
		}
		pubs = append(pubs, p)
	}
	s, err := secret.NewSealer(pubs...)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// bothFile is a private file with several keys, as a service has during a
// rotation.
func bothFile(t *testing.T, keys ...keyFiles) string {
	t.Helper()
	var all []byte
	for _, k := range keys {
		b, err := os.ReadFile(k.private)
		if err != nil {
			t.Fatal(err)
		}
		all = append(all, b...)
	}
	path := filepath.Join(t.TempDir(), "both.pem")
	if err := os.WriteFile(path, all, 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func openerFor(t *testing.T, keys ...keyFiles) *open.Opener {
	t.Helper()
	o, err := open.ReadPrivateFile(bothFile(t, keys...), keys[0].pair)
	if err != nil {
		t.Fatal(err)
	}
	return o
}

func value(s string) secret.Value {
	v, err := secret.NewValue([]byte(s))
	if err != nil {
		panic(err)
	}
	return v
}

func kindOf(pair secret.Pair) secret.Kind { return secret.Kind(kindsOf(pair)[0]) }

func (s *store) put(t *testing.T, sealer *secret.Sealer, kind secret.Kind) secret.Ref {
	t.Helper()
	var id secret.Ref
	if err := s.request(s.app, func(tx pgx.Tx) (err error) {
		id, err = sealer.Put(s.ctx, tx, kind, value("secret"))
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return id
}

func (s *store) replace(pool *pgxpool.Pool, sealer *secret.Sealer, id secret.Ref, kind secret.Kind) error {
	return s.request(pool, func(tx pgx.Tx) error { return sealer.Replace(s.ctx, tx, id, kind, value("secret")) })
}

func (s *store) load(id secret.Ref, kind secret.Kind) (secret.Sealed, error) {
	var out []secret.Sealed
	err := s.request(s.reader, func(tx pgx.Tx) (err error) {
		out, err = secret.Load(s.ctx, tx, kind, id)
		return err
	})
	if err != nil {
		return secret.Sealed{}, err
	}
	return out[0], nil
}

// opens checks that a service holding the opener's keys can use the secret.
func (s *store) opens(o *open.Opener, id secret.Ref, kind secret.Kind) error {
	sealed, err := s.load(id, kind)
	if err != nil {
		return err
	}
	v, err := o.Open(s.ctx, sealed)
	if err != nil {
		return err
	}
	return v.Expose(func(b []byte) error {
		if string(b) != "secret" {
			return fmt.Errorf("opened to %q", b)
		}
		return nil
	})
}

// wraps lists a secret's wraps, "old@1 new@1", with the names given.
func (s *store) wraps(t *testing.T, id secret.Ref, names map[string]string) string {
	t.Helper()
	w := s.one(t, "SELECT coalesce(string_agg(kek_id || '@' || secret_version, ' '), 'none') FROM tenant_secret_key WHERE secret_id = $1", id)
	parts := strings.Fields(w)
	for i, p := range parts {
		kek, version, _ := strings.Cut(p, "@")
		if n, ok := names[kek]; ok {
			parts[i] = n + "@" + version
		}
	}
	// The order of names, not of the random KEK ids.
	out := ""
	for _, n := range []string{"old", "new", "pod", "none"} {
		for _, p := range parts {
			if strings.HasPrefix(p, n) {
				out = strings.TrimSpace(out + " " + p)
			}
		}
	}
	return out
}

// all is every row of both tables, byte for byte, of the kinds of one pair.
func (s *store) all(t *testing.T, pair secret.Pair) string {
	t.Helper()
	return s.one(t, `SELECT coalesce((SELECT string_agg(s::text, E'\n' ORDER BY s.id) FROM tenant_secret s WHERE kind = ANY($1::text[])), '') || E'\n' ||
		coalesce((SELECT string_agg(k::text, E'\n' ORDER BY k.secret_id, k.kek_id) FROM tenant_secret_key k JOIN tenant_secret s ON s.id = k.secret_id
			WHERE s.kind = ANY($1::text[])), '')`, kindsOf(pair))
}

// newTestRotator is the command's rotator on its own connection. The tracer
// steps it, and its log goes to the buffer.
func newTestRotator(t *testing.T, tracer pgx.QueryTracer) (*rotator, *bytes.Buffer) {
	t.Helper()
	cfg, err := poolConfig(roleURL("nava_rekey"), dialer())
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.Tracer = tracer
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	var out bytes.Buffer
	r := newRotator(pool, slog.New(slog.NewJSONHandler(&out, nil)))
	r.wait = 10 * time.Millisecond
	return r, &out
}

// gate stops the first statement that starts with match, before it is sent,
// until open is called, or for 40 s when a test has failed.
type gate struct {
	match   string
	once    sync.Once
	reached chan struct{}
	release chan struct{}
}

func newGate(match string) *gate {
	return &gate{match: match, reached: make(chan struct{}), release: make(chan struct{})}
}

func (g *gate) open() { close(g.release) }

func (g *gate) TraceQueryStart(ctx context.Context, _ *pgx.Conn, d pgx.TraceQueryStartData) context.Context {
	if strings.HasPrefix(d.SQL, g.match) {
		g.once.Do(func() {
			close(g.reached)
			select {
			case <-g.release:
			case <-time.After(40 * time.Second):
			}
		})
	}
	return ctx
}

func (g *gate) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}

func (g *gate) wait(t *testing.T) {
	t.Helper()
	select {
	case <-g.reached:
	case <-time.After(20 * time.Second):
		t.Fatalf("no statement %q came", g.match)
	}
}

// waits returns once a session of role waits for a lock.
func (s *store) waits(t *testing.T, role string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
		if s.one(t, "SELECT count(*)::text FROM pg_stat_activity WHERE usename = $1 AND wait_event_type = 'Lock'", role) != "0" {
			return
		}
	}
	t.Fatalf("no session of %s waits for a lock", role)
}
