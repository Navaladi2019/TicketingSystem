//go:build integration

package aitest

import (
	"context"
	"log/slog"
	"os"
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
)

// The tenants.
//
//nolint:gochecknoglobals // constants
var (
	TenantA = uuid.MustParse("0192f3a0-0000-7000-8000-00000000000a")
	TenantB = uuid.MustParse("0192f3a0-0000-7000-8000-00000000000b")
)

func testPassword(role string) (string, bool) { return "test-pw-" + role, true }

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

// Database is a migrated platform database with tenants A and B.
type Database struct {
	T      *testing.T
	Super  *pgx.Conn
	Worker *pgxpool.Pool
	name   string
}

// Pool connects as role. change can change the pool's settings.
func (d *Database) Pool(role string, change ...func(*pgxpool.Config)) *pgxpool.Pool {
	d.T.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		d.T.Fatal(err)
	}
	cfg.ConnConfig.User, cfg.ConnConfig.Database = role, d.name
	cfg.ConnConfig.Password, _ = testPassword(role)
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec // as the worker's, behind PgBouncer
	for _, f := range change {
		f(cfg)
	}
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		d.T.Fatal(err)
	}
	d.T.Cleanup(pool.Close)
	return pool
}

// Exec runs sql as the superuser.
func (d *Database) Exec(sql string, args ...any) {
	d.T.Helper()
	if _, err := d.Super.Exec(context.Background(), sql, args...); err != nil {
		d.T.Fatalf("%s: %v", sql, err)
	}
}

// Count is the number that sql returns, read as the superuser.
func (d *Database) Count(sql string, args ...any) (n int) {
	d.T.Helper()
	if err := d.Super.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		d.T.Fatalf("%s: %v", sql, err)
	}
	return n
}

// Migrated makes the database new, with its roles.
func Migrated(t *testing.T) *Database {
	t.Helper()
	ctx := context.Background()
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	d := &Database{T: t, name: m.PlatformDatabase}
	if d.Super, err = pgx.ConnectConfig(ctx, superConfig(t)); err != nil {
		t.Fatal(err)
	}
	for _, name := range m.DatabaseNames() {
		d.Exec("DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)")
	}
	for _, r := range m.RoleNames() {
		d.Exec("DROP ROLE IF EXISTS " + pgx.Identifier{r}.Sanitize())
	}
	_ = d.Super.Close(ctx)
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, superConfig(t), m, testPassword, log); err != nil {
		t.Fatalf("db-roles: %v", err)
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		t.Fatal(err)
	}
	owner := superConfig(t)
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = testPassword(m.Owner())
	if _, err := migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superConfig(t)
	super.Database = m.PlatformDatabase
	if d.Super, err = pgx.ConnectConfig(ctx, super); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Super.Close(context.Background()) })
	for _, id := range []uuid.UUID{TenantA, TenantB} {
		if _, err := platformtest.ExecTenant(ctx, d.Super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id); err != nil {
			t.Fatal(err)
		}
	}
	d.Worker = d.Pool("nava_worker")
	return d
}

// Spec is the agent version that Seed publishes.
const Spec = `{"model_role":"triage","prompt":"Triage.","tools":["get_subject"]}`

// Unchecked is Exec without foreign keys and triggers, for rows that have no
// history of their own.
func (d *Database) Unchecked(sql string, args ...any) {
	d.T.Helper()
	d.Exec("SET session_replication_role = replica")
	d.Exec(sql, args...)
	d.Exec("RESET session_replication_role")
}

// Seed gives each tenant the agent "triage", a model and AI switched on. The ids
// are all the tenant's, and so is that of its one person. A test that needs a
// record adds it with Unchecked: only tests may write that table (D-3-6).
func (d *Database) Seed() {
	d.T.Helper()
	d.Exec("SET session_replication_role = replica") // rows without their own history
	for _, id := range []uuid.UUID{TenantA, TenantB} {
		d.Exec(`INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, federated_links, synced_at)
			VALUES ($1, $1, $1::uuid::text, true, '[]', now())`, id)
		d.Exec("INSERT INTO agent_version (tenant_id, agent_key, version, source, spec) VALUES ($1, 'triage', 1, 'platform', $2)", id, Spec)
		d.Exec("INSERT INTO tenant_ai_settings (tenant_id, opt_in) VALUES ($1, true)", id)
		d.Exec(`INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by)
			VALUES ($1, $1, 1, 'triage', 'ai.openai_compatible', 'https://models.example.test/v1', 'm', $1)`, id)
	}
	d.Exec("RESET session_replication_role")
}
