package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// countMaxConns is the count pool's default width (TICK-1099): one
// connection per list whose budgeted count runs beside its page. A list that
// finds the pool full counts after its page, on its own transaction, so the
// width bounds how many lists overlap, never whether one completes.
// pool_max_conns in NAVA_COUNT_DATABASE_URL overrides it; PgBouncer's
// nava_count pool_size (deploy/compose/pgbouncer/pgbouncer.ini) must match.
const countMaxConns = 8

// The count pool keeps every connection open while idle (MinConns =
// MaxConns): a count whose connection must first dial and log in to
// PgBouncer takes longer than most pages, so it would always fall back to
// counting after the page. They are client connections to PgBouncer; a
// server connection is taken only while a count runs. pool_min_conns in the
// DSN overrides it.

// newCountPool opens the list count pool (TICK-1099): nava_app, behind a
// PgBouncer entry with a server pool of its own. A list holds its page's API
// pool connection while its count waits for this one; on the API pool, or on
// its PgBouncer server pool, a full pool would then wait on itself. It is
// optional: with NAVA_COUNT_DATABASE_URL unset it is nil, and every count
// runs after its page, as before.
func newCountPool(ctx context.Context, tel *telemetry.Telemetry, cfg config.Config) (*pgxpool.Pool, error) {
	dsn := cfg.Deps.CountDatabaseURL
	if dsn == "" || len(cfg.Deps.OIDCIssuers) == 0 || cfg.Deps.DatabaseURL == "" {
		return nil, nil
	}
	poolCfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		// The error quotes the connection string, which is a credential.
		return nil, errors.New("config: the count pool's connection string is not a valid PostgreSQL connection string")
	}
	// As the API pool (newResolver): unnamed statements for PgBouncer's
	// transaction mode, and a 5 s connect timeout.
	poolCfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	poolCfg.ConnConfig.ConnectTimeout = 5 * time.Second
	// The parsed config cannot tell pgxpool's default width from an explicit
	// pool_max_conns, so the DSN itself is asked.
	if !strings.Contains(dsn, "pool_max_conns") {
		poolCfg.MaxConns = countMaxConns
	}
	if !strings.Contains(dsn, "pool_min_conns") {
		poolCfg.MinConns = poolCfg.MaxConns
	}
	// nava_app only, as the allocator pool: another login fails startup here,
	// and every connection is checked for SUPERUSER and BYPASSRLS as it opens.
	if err := tenancy.AllocPoolConfig(poolCfg); err != nil {
		return nil, fmt.Errorf("config: count pool: %w", err)
	}
	return db.NewPool(ctx, poolCfg, tel)
}
