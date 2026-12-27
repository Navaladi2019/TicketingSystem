//go:build integration

// The store functions against a real PostgreSQL, migrated with the real
// migrations and reached as the real nava_app role under row-level security.
// make test-integration sets NAVA_TEST_PG_URL to the shared cluster's
// superuser; this package drops and recreates the manifest's databases and
// roles there, so it runs with the other shared-cluster packages one at a time.

package secret_test

import (
	"context"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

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
)

// The roles that may read the encrypted columns don't exist yet (nava_inbound
// comes with S34, nava_worker's rights with S86). These two have the rights and
// the policies that RFC-049 §5 gives them.
const (
	inboundReader  = "secret_test_inbound"
	outboundReader = "secret_test_outbound"
)

func testPassword(role string) (string, bool) { return "test-pw-" + role, true }

type itEnv struct {
	super      *pgxpool.Pool // the platform database as superuser: seeding and reading back
	app        *pgxpool.Pool
	appRR      *pgxpool.Pool // its transactions are REPEATABLE READ
	appSerial  *pgxpool.Pool // SERIALIZABLE
	readers    map[secret.Pair]*pgxpool.Pool
}

//nolint:gochecknoglobals // one migrated cluster per package run
var (
	envOnce sync.Once
	envErr  error
	shared  itEnv
)

func migrated(t *testing.T) itEnv {
	t.Helper()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	envOnce.Do(func() { shared, envErr = setup(url) })
	if envErr != nil {
		t.Fatal(envErr)
	}
	return shared
}

func setup(url string) (itEnv, error) {
	ctx := context.Background()
	super, err := pgx.ParseConfig(url)
	if err != nil {
		return itEnv{}, err
	}
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		return itEnv{}, err
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		return itEnv{}, err
	}
	conn, err := pgx.ConnectConfig(ctx, super)
	if err != nil {
		return itEnv{}, err
	}
	defer func() { _ = conn.Close(ctx) }()
	for _, d := range m.DatabaseNames() {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)"); err != nil {
			return itEnv{}, err
		}
	}
	for _, r := range append(m.RoleNames(), inboundReader, outboundReader) {
		if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize()); err != nil {
			return itEnv{}, err
		}
	}
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, super, m, testPassword, log); err != nil {
		return itEnv{}, err
	}
	owner := super.Copy()
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = testPassword(m.Owner())
	if _, err := migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		return itEnv{}, err
	}

	pool := func(role, isolation string) *pgxpool.Pool {
		cfg, perr := pgxpool.ParseConfig(url)
		if perr != nil {
			err = perr
			return nil
		}
		cfg.ConnConfig.Database = m.PlatformDatabase
		cfg.MaxConns = 12
		if role != "" {
			cfg.ConnConfig.User = role
			cfg.ConnConfig.Password, _ = testPassword(role)
			if role != outboundReader { // both modes: with a described statement, and as behind PgBouncer
				cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
			}
		}
		if isolation != "" {
			cfg.ConnConfig.RuntimeParams["default_transaction_isolation"] = isolation
		}
		p, perr := pgxpool.NewWithConfig(ctx, cfg)
		if perr != nil {
			err = perr
		}
		return p
	}
	e := itEnv{super: pool("", "")}
	if err != nil {
		return itEnv{}, err
	}
	for role, limit := range map[string][2]string{
		inboundReader:  {"inbound_hmac", "inbound:%"},
		outboundReader: {"ai_model_key", "outbound:%"},
	} {
		pw, _ := testPassword(role)
		if _, err := e.super.Exec(ctx, strings.NewReplacer("$role", role, "$pw", pw, "$kind", limit[0], "$kek", limit[1]).Replace(`
			CREATE ROLE $role LOGIN PASSWORD '$pw';
			GRANT CONNECT ON DATABASE `+pgx.Identifier{m.PlatformDatabase}.Sanitize()+` TO $role;
			GRANT USAGE ON SCHEMA public TO $role;
			GRANT SELECT ON tenant_secret, tenant_secret_key TO $role;
			CREATE POLICY $role_s ON tenant_secret FOR SELECT TO $role
				USING (tenant_id = NULLIF(current_setting('app.' || 'tenant_id', true), '')::uuid AND kind = '$kind');
			CREATE POLICY $role_k ON tenant_secret_key FOR SELECT TO $role
				USING (tenant_id = NULLIF(current_setting('app.' || 'tenant_id', true), '')::uuid AND kek_id LIKE '$kek')`),
			pgx.QueryExecModeSimpleProtocol); err != nil {
			return itEnv{}, err
		}
	}
	e.app, e.appRR, e.appSerial = pool("nava_app", ""), pool("nava_app", "repeatable read"), pool("nava_app", "serializable")
	e.readers = map[secret.Pair]*pgxpool.Pool{
		secret.PairInbound: pool(inboundReader, ""), secret.PairOutbound: pool(outboundReader, ""),
	}
	return e, err
}

// customer is one tenant with one user, whose context is the actor.
type customer struct {
	tenant, principal uuid.UUID
	ctx               context.Context //nolint:containedctx // carries the principal, as a request's does
}

func newCustomer(t *testing.T, e itEnv) customer {
	t.Helper()
	c := customer{tenant: uuid.New(), principal: uuid.New()}
	conn, err := e.super.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	if _, err := platformtest.ExecTenant(t.Context(), conn.Conn(), platformtest.Create, c.tenant,
		"INSERT INTO tenants (id, state) VALUES ($1, 'active')", c.tenant); err != nil {
		t.Fatal(err)
	}
	if _, err := conn.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at)
		VALUES ($1, $2, $3, true, now())`, c.tenant, c.principal, "kc-"+c.principal.String()); err != nil {
		t.Fatal(err)
	}
	c.ctx = identity.NewContext(t.Context(), identity.Principal{TenantID: c.tenant, PrincipalID: c.principal, Kind: identity.PrincipalKindUser})
	return c
}

// testKey is one generated key pair, read back from its files.
type testKey struct {
	public secret.PublicKey
	opener *open.Opener
}

func newKey(t *testing.T, pair secret.Pair) testKey {
	t.Helper()
	pub, prv, _, err := open.GenerateKey(pair)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for name, data := range map[string][]byte{"pub": pub, "prv": prv} {
		if err := os.WriteFile(dir+"/"+name, data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	var k testKey
	if k.public, err = secret.ReadPublicFile(dir+"/pub", pair); err != nil {
		t.Fatal(err)
	}
	if k.opener, err = open.ReadPrivateFile(dir+"/prv", pair); err != nil {
		t.Fatal(err)
	}
	return k
}
