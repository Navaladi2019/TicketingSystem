// Command nava-db runs the platform database's one-shot jobs. It is a
// separate binary from nava-core, which never runs migrations.
//
//	nava-db roles    db-roles: as the bootstrap superuser, converge roles,
//	                 memberships, databases and the PgBouncer lookup to db/grants.yaml
//	nava-db migrate  as nava_migrator, directly to PostgreSQL (not PgBouncer):
//	                 apply the migrations, then generate every audited-table
//	                 writer's audit_log policies and grants from
//	                 db/audited-tables.yaml (ADR-004 R12), then the grant
//	                 manifest, then the catalogue gate (ADR-001 CI-1, CI-3,
//	                 CI-4; ADR-004 CI-A3)
//
//	nava-db precheck before an upgrade, as the bootstrap superuser (row-level
//	                 security hides other tenants from every other role): list
//	                 stored entity-type versions that use x-nava-filterable or
//	                 x-nava-searchable and that metadata.Compile now refuses
//	                 (TICK-893, ADR-006 D8), and each tenant whose stored
//	                 connector version this release does not have (TICK-1667,
//	                 ADR-023 D17); exits 1 when it lists any
//
// The connection comes from the libpq environment (PGHOST, PGPORT, PGUSER,
// ...). PGPASSWORD_FILE, when set, is read for the password, so a secret
// never has to sit in the environment. db-roles reads each LOGIN role's
// password from DBROLES_PASSWORD_<ROLE>.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"strings"
	"syscall"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/db"
	adaptercatalog "github.com/Navaladi2019/TicketingSystem/internal/adapter/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/logging"
	"github.com/Navaladi2019/TicketingSystem/internal/preupgrade"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	log := logging.New(os.Stdout, config.Log{Level: slog.LevelInfo, Format: config.FormatJSON})
	err := run(ctx, os.Args[1:], os.LookupEnv, log)
	stop()
	if err != nil {
		log.ErrorContext(ctx, "nava-db failed", slog.Any("error", err))
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, lookup config.LookupFunc, log *slog.Logger) error {
	if len(args) != 1 || (args[0] != "roles" && args[0] != "migrate" && args[0] != "precheck") {
		return errors.New("usage: nava-db roles|migrate|precheck")
	}
	m, a, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		return err
	}
	cfg, err := connConfig(lookup)
	if err != nil {
		return err
	}
	switch args[0] {
	case "roles":
		if cfg.Database == "" {
			cfg.Database = "postgres"
		}
		_, err = roles.Run(ctx, cfg, m, func(role string) (string, bool) {
			return lookup(roles.PasswordEnv(role))
		}, log)
	case "precheck":
		cfg.Database = m.PlatformDatabase
		err = precheck(ctx, cfg, log)
	case "migrate":
		var g *catalog.GlobalTables
		if g, err = catalog.ParseGlobalTables(db.GlobalTables()); err != nil {
			return err
		}
		cfg.Database = m.PlatformDatabase
		_, err = migrate.Run(ctx, cfg, db.Migrations(), m, a, g, log, migrate.Options{})
	}
	return err
}

func connConfig(lookup config.LookupFunc) (*pgx.ConnConfig, error) {
	// ParseConfig("") reads the PG* environment itself.
	cfg, err := pgx.ParseConfig("")
	if err != nil {
		return nil, err
	}
	if path, ok := lookup("PGPASSWORD_FILE"); ok && path != "" {
		b, err := os.ReadFile(path) //nolint:gosec // the path is the operator's own setting
		if err != nil {
			return nil, fmt.Errorf("PGPASSWORD_FILE: %w", err)
		}
		cfg.Password = strings.TrimRight(string(b), "\r\n")
	}
	return cfg, nil
}

// precheck lists the stored versions the new Compile refuses and the stored
// connector versions this release lacks, and fails when there are any, so an
// upgrade script stops before nava-db migrate. Both checks report before it
// fails.
func precheck(ctx context.Context, cfg *pgx.ConnConfig, log *slog.Logger) error {
	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close(context.WithoutCancel(ctx)) }()
	markers := checkMarkers(ctx, conn, log)
	connectors := checkConnectors(ctx, conn, log)
	if err := errors.Join(markers, connectors); err != nil {
		return err
	}
	log.InfoContext(ctx, "precheck ok: no stored version is refused")
	return nil
}

func checkMarkers(ctx context.Context, conn *pgx.Conn, log *slog.Logger) error {
	found, err := preupgrade.StoredMarkers(ctx, conn)
	if err != nil {
		return err
	}
	for _, f := range found {
		log.ErrorContext(ctx, "stored version is refused by Compile",
			slog.String("tenant_id", f.TenantID.String()), slog.String("definition_id", f.DefinitionID.String()),
			slog.String("key", f.Key), slog.Int("version", f.Version), slog.String("code", f.Code), slog.String("error", f.Err),
			slog.Any("paths", f.Paths))
	}
	if len(found) > 0 {
		return fmt.Errorf("precheck: %d stored version(s) are refused by metadata.Compile (a misplaced marker, or another fault in a version that uses a marker or a \\u escape); review each before upgrading", len(found))
	}
	return nil
}

func checkConnectors(ctx context.Context, conn *pgx.Conn, log *slog.Logger) error {
	found, err := preupgrade.StoredConnectors(ctx, conn, adaptercatalog.Has)
	if err != nil {
		return err
	}
	for _, c := range found {
		log.ErrorContext(ctx, "stored connector version is not in this release",
			slog.String("tenant_id", c.TenantID.String()), slog.String("adapter_key", c.Key), slog.Int("adapter_version", c.Version))
	}
	if len(found) > 0 {
		return fmt.Errorf("precheck: %d stored connector version(s) are not in this release; move each tenant to a version that is, before upgrading", len(found))
	}
	return nil
}
