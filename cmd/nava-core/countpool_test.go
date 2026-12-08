package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// The count pool (TICK-1099): optional, so none without its DSN or without
// tenant resolution; countMaxConns wide and fully open while idle unless the
// DSN says otherwise; nava_app only; a bad DSN is refused without echoing it.
// pgxpool connects lazily, so nothing here needs a server.
func TestNewCountPool(t *testing.T) {
	const app = "postgres://nava_app:hunter2@pgbouncer:5432/nava"
	const count = "postgres://nava_app:hunter2@pgbouncer:5432/nava_count"
	issuers := []string{"http://keycloak:8080/realms/nava"}
	type got struct {
		db       string
		max, min int32
		mode     pgx.QueryExecMode
	}
	open := func(t *testing.T, deps config.Dependencies) (got, error) {
		t.Helper()
		p, err := newCountPool(t.Context(), newTel(t), config.Config{Deps: deps})
		if err != nil || p == nil {
			return got{}, err
		}
		t.Cleanup(p.Close)
		c := p.Config()
		return got{c.ConnConfig.Database, c.MaxConns, c.MinConns, c.ConnConfig.DefaultQueryExecMode}, nil
	}

	for name, deps := range map[string]config.Dependencies{
		"no count DSN": {OIDCIssuers: issuers, DatabaseURL: app},
		"no issuers":   {DatabaseURL: app, CountDatabaseURL: count},
		"no database":  {OIDCIssuers: issuers, CountDatabaseURL: count},
	} {
		if g, err := open(t, deps); err != nil || g.db != "" {
			t.Errorf("%s: database %q, %v; want no pool, no error", name, g.db, err)
		}
	}

	g, err := open(t, config.Dependencies{OIDCIssuers: issuers, DatabaseURL: app, CountDatabaseURL: count})
	if err != nil || g.db != "nava_count" || g.max != countMaxConns || g.min != countMaxConns || g.mode != pgx.QueryExecModeExec {
		t.Errorf("own DSN: %+v, %v; want nava_count, max and min %d, exec mode for PgBouncer", g, err, countMaxConns)
	}
	if g, err := open(t, config.Dependencies{OIDCIssuers: issuers, DatabaseURL: app, CountDatabaseURL: count + "?pool_max_conns=3"}); err != nil || g.max != 3 || g.min != 3 {
		t.Errorf("pool_max_conns=3: %+v, %v; want max and min 3", g, err)
	}
	if g, err := open(t, config.Dependencies{OIDCIssuers: issuers, DatabaseURL: app, CountDatabaseURL: count + "?pool_min_conns=2"}); err != nil || g.max != countMaxConns || g.min != 2 {
		t.Errorf("pool_min_conns=2: %+v, %v; want max %d, min 2", g, err, countMaxConns)
	}

	// Startup refuses a count pool that logs in as anything but nava_app.
	for _, dsn := range []string{
		"postgres://nava_owner:hunter2@pgbouncer:5432/nava_count",
		"postgres://nava_migrator:hunter2@pgbouncer:5432/nava_count",
	} {
		if _, err := open(t, config.Dependencies{OIDCIssuers: issuers, DatabaseURL: app, CountDatabaseURL: dsn}); !errors.Is(err, tenancy.ErrAllocatorRole) ||
			!strings.Contains(err.Error(), "count pool") || strings.Contains(err.Error(), "hunter2") {
			t.Errorf("non-nava_app login: %v; want tenancy.ErrAllocatorRole naming the count pool, without the password", err)
		}
	}

	_, err = open(t, config.Dependencies{OIDCIssuers: issuers, DatabaseURL: app, CountDatabaseURL: "postgres://nava_app:hunter2@pgbouncer:notaport/nava_count"})
	if err == nil || strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), "pgbouncer") {
		t.Errorf("bad DSN: %v; want an error that does not quote it", err)
	}
}
