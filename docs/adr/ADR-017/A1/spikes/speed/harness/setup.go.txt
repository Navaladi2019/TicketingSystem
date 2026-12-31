package main

// The database: roles and migrations as nava-core's jobs run them, RFC-059
// section 6 on one copy (nava) and not on the other (nava_base, case 4's
// "before"), and the data of section 7 in both.

import (
	"context"
	_ "embed"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

//go:embed sql/schema.sql
var schemaSQL string

//go:embed sql/seed.sql
var seedSQL string

//go:embed sql/groups_seed.sql
var groupsSeedSQL string

const (
	baseDB  = "nava_base"
	portalH = "big.portal.example"
)

func password(role string) (string, bool) { return "spike-" + role, true }

func tenantID(n int) uuid.UUID { return id("tenant" + strconv.Itoa(n)) }

func (e *env) connect(ctx context.Context, database, role string) (*pgx.Conn, error) {
	cfg := e.super.Copy()
	cfg.Database = database
	// A vacuum right after an unflushed commit marks no page all-visible, and
	// every index-only scan then also reads the table.
	cfg.RuntimeParams["synchronous_commit"] = "on"
	if role != "" {
		cfg.User = role
		cfg.Password, _ = password(role)
	}
	return pgx.ConnectConfig(ctx, cfg)
}

// pool is a nava_app pool as nava-core opens it: unnamed statements
// (QueryExecModeExec), so every plan is made for its own values.
func (e *env) pool(ctx context.Context, database string, conns int32, tracer pgx.QueryTracer) (*pgxpool.Pool, error) {
	return e.poolWith(ctx, database, conns, tracer, nil)
}

func (e *env) poolWith(ctx context.Context, database string, conns int32, tracer pgx.QueryTracer, onConnect func(context.Context, *pgx.Conn) error) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(e.dsn)
	if err != nil {
		return nil, err
	}
	cfg.ConnConfig.Database, cfg.ConnConfig.User = database, "nava_app"
	cfg.ConnConfig.Password, _ = password("nava_app")
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.ConnConfig.Tracer = tracer
	cfg.MaxConns, cfg.MinConns, cfg.AfterConnect = conns, conns, onConnect
	return pgxpool.NewWithConfig(ctx, cfg)
}

func (e *env) setup(ctx context.Context, n int) error {
	if n < 10000 || n%10000 != 0 {
		return fmt.Errorf("-tickets %d: want a multiple of 10,000", n)
	}
	took := map[string]float64{}
	step := func(name string, f func() error) error {
		start := time.Now()
		if err := f(); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		took[name] = time.Since(start).Seconds()
		fmt.Printf("%-28s %8.1f s\n", name, took[name])
		return nil
	}
	if err := step("roles and migrations", func() error { return e.migrate(ctx) }); err != nil {
		return err
	}
	if err := step("copy to nava_base", func() error {
		c, err := pgx.ConnectConfig(ctx, e.super)
		if err != nil {
			return err
		}
		defer func() { _ = c.Close(ctx) }()
		for _, q := range []string{"DROP DATABASE IF EXISTS nava_base WITH (FORCE)", "CREATE DATABASE nava_base TEMPLATE nava OWNER nava_migrator", "ALTER DATABASE nava_base SET jit = off", "GRANT CONNECT ON DATABASE nava_base TO nava_app"} {
			if _, err := c.Exec(ctx, q); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		return err
	}
	if err := step("section 6 schema on nava", func() error {
		c, err := e.connect(ctx, e.platform, "")
		if err != nil {
			return err
		}
		defer func() { _ = c.Close(ctx) }()
		_, err = c.Exec(ctx, "SET ROLE nava_migrator;\n"+schemaSQL)
		return err
	}); err != nil {
		return err
	}
	for _, d := range []string{e.platform, baseDB} {
		if err := step("data in "+d, func() error { return e.seed(ctx, d, n) }); err != nil {
			return err
		}
	}
	return e.save("setup", map[string]any{"tickets_large_tenant": n, "tickets_other_tenants": n, "seconds": took})
}

func (e *env) migrate(ctx context.Context) error {
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		return err
	}
	c, err := pgx.ConnectConfig(ctx, e.super)
	if err != nil {
		return err
	}
	if _, err := c.Exec(ctx, "DROP DATABASE IF EXISTS nava_base WITH (FORCE)"); err != nil {
		return err
	}
	for _, d := range m.DatabaseNames() {
		if _, err := c.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)"); err != nil {
			return err
		}
	}
	for _, r := range m.RoleNames() {
		if _, err := c.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize()); err != nil {
			return err
		}
	}
	_ = c.Close(ctx)
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, e.super.Copy(), m, password, log); err != nil {
		return err
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		return err
	}
	owner := e.super.Copy()
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = password(m.Owner())
	if m.PlatformDatabase != e.platform || m.Owner() != "nava_migrator" {
		return fmt.Errorf("database %s, owner %s: not what schema.sql expects", m.PlatformDatabase, m.Owner())
	}
	_, err = migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1})
	return err
}

const settingsDoc = `{"enabled": true, "company_sharing": true, "methods": {"email": true}, "registration": "invite_only",
  "types": {"ticket": {"company_shared": true,
    "read": ["short_description", "description", "priority", "category", "impact", "tags", "site", "state", "requester"],
    "write": ["short_description", "description", "priority", "category", "impact", "tags", "site", "state"]}}}`

func (e *env) seed(ctx context.Context, database string, n int) error {
	c, err := e.connect(ctx, database, "")
	if err != nil {
		return err
	}
	defer func() { _ = c.Close(ctx) }()
	exec := func(q string, args ...any) error {
		if _, err := c.Exec(ctx, q, args...); err != nil {
			return fmt.Errorf("%.120s: %w", strings.TrimSpace(q), err)
		}
		return nil
	}
	stamped := database != baseDB
	app, err := e.pool(ctx, database, 1, nil)
	if err != nil {
		return err
	}
	defer app.Close()
	if err := exec("SET session_replication_role = replica"); err != nil {
		return err
	}
	if err := exec("CREATE TABLE spike_def (tn int PRIMARY KEY, tenant_id uuid NOT NULL, def uuid)"); err != nil {
		return err
	}
	for tn := range 100 {
		t, admin := tenantID(tn), id("staff"+strconv.Itoa(tn)+"/0")
		if err := exec("INSERT INTO tenants (id, state) VALUES ($1, 'active')", t); err != nil {
			return err
		}
		if err := exec("INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, synced_at, kind) VALUES ($1, $2, $3, true, now(), 'user')", t, admin, "spike-"+strconv.Itoa(tn)+"-0"); err != nil {
			return err
		}
		if err := tenancy.InTenantTx(ctx, app, t, func(tx pgx.Tx) error {
			_, err := entitytypes.Store{}.Create(ctx, tx, t, entitytypes.NewInput{Name: "Ticket", PublishedBy: admin, Definition: ticketDefinition()})
			return err
		}); err != nil {
			return err
		}
		if err := exec("INSERT INTO spike_def SELECT $1, tenant_id, id FROM entity_definitions WHERE tenant_id = $2", tn, t); err != nil {
			return err
		}
	}
	big := tenantID(0)
	if err := exec(`INSERT INTO acl_versions (tenant_id, entity_definition_id, version, rules, masks) SELECT $1, def, 1, $2::text::jsonb, '[]' FROM spike_def WHERE tn = 0`, big, ruleWrite); err != nil {
		return err
	}
	if err := exec(`INSERT INTO external_access_settings (tenant_id, doc) VALUES ($1, $2::text::jsonb)`, big, settingsDoc); err != nil {
		return err
	}
	if err := exec(`INSERT INTO portal_address (host, tenant_id) VALUES ($1, $2)`, portalH, big); err != nil {
		return err
	}
	seed := strings.ReplaceAll(seedSQL, ":N", strconv.Itoa(n))
	if stamped {
		seed = strings.NewReplacer("/*stamp column*/", ", shared_customer_id",
			"/*stamp value*/", ", CASE WHEN z.c IS NOT NULL THEN spike_id('company' || z.c) END").Replace(seed)
		seed += ";;" + groupsSeedSQL
	}
	for _, q := range strings.Split(seed, ";;") {
		if strings.TrimSpace(q) == "" {
			continue
		}
		if err := exec(q); err != nil {
			return err
		}
	}
	// What the triggers would have refused had they run, and the sizes.
	if stamped {
		var wrong, big, stampedN int
		if err := c.QueryRow(ctx, `SELECT count(*) FILTER (WHERE i.customer_id IS DISTINCT FROM r.shared_customer_id OR r.created_by IS DISTINCT FROM r.requester_id),
			count(*) FILTER (WHERE r.shared_customer_id = $1), count(*)
			FROM records r LEFT JOIN external_identity i ON i.tenant_id = r.tenant_id AND i.principal_id = r.requester_id WHERE r.shared_customer_id IS NOT NULL`, companyID(1)).Scan(&wrong, &big, &stampedN); err != nil {
			return err
		}
		if wrong != 0 || big != n/5 || stampedN != n/2 {
			return fmt.Errorf("seed: %d stamps the trigger would refuse, %d tickets at company 1, %d stamped", wrong, big, stampedN)
		}
	}
	if err := exec("SET session_replication_role = origin"); err != nil {
		return err
	}
	return exec("VACUUM (ANALYZE)")
}
