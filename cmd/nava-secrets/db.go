package main

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
)

// connect opens the database of NAVA_SECRETS_DATABASE_URL and checks the role.
// No error shows the URL, which holds a password.
func connect(ctx context.Context, lookup config.LookupFunc) (*pgxpool.Pool, error) {
	url, _ := lookup("NAVA_SECRETS_DATABASE_URL")
	if url == "" {
		return nil, refuse("NAVA_SECRETS_DATABASE_URL: required")
	}
	cfg, err := poolConfig(url, dialer())
	if err != nil {
		return nil, err
	}
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot create the PostgreSQL pool")
	}
	if err := assertRole(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return pool, nil
}

// poolConfig asks for one connection: secrets are changed one at a time.
// QueryExecModeExec keeps statements unnamed, for PgBouncer's transaction mode.
func poolConfig(url string, d *net.Dialer) (*pgxpool.Config, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, refuse("NAVA_SECRETS_DATABASE_URL is not a valid PostgreSQL connection string")
	}
	cfg.MaxConns = 1
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec
	cfg.ConnConfig.ConnectTimeout = 5 * time.Second
	cfg.ConnConfig.DialFunc = d.DialContext
	return cfg, nil
}

// dialer notices a dead server after about 25 s. The settings are here and not
// in the URL, because pgx would send libpq's keepalives_* to the server, which
// doesn't know them (ADR-023 D12).
func dialer() *net.Dialer {
	return &net.Dialer{
		Timeout:         5 * time.Second,
		KeepAliveConfig: net.KeepAliveConfig{Enable: true, Idle: 10 * time.Second, Interval: 5 * time.Second, Count: 3},
	}
}

// assertRole refuses any role but nava_rekey, whose rights keep this command
// away from the encrypted values.
func assertRole(ctx context.Context, pool *pgxpool.Pool) error {
	var role string
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT current_user::text, current_user = 'nava_rekey' AND NOT rolbypassrls AND NOT rolsuper
		FROM pg_roles WHERE rolname = current_user`).Scan(&role, &ok); err != nil {
		return fmt.Errorf("cannot connect to PostgreSQL or read the role: %w", err)
	}
	if !ok {
		return refuse("nava-secrets must connect as nava_rekey without BYPASSRLS or SUPERUSER; connected as %q", role)
	}
	return nil
}
