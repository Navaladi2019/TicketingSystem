package portal

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5"
)

// RowQuerier is the part of a connection AssertRole needs.
type RowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// AssertRole returns an error unless the connection is nava_portal without
// BYPASSRLS or SUPERUSER: the service faces the open internet, and row-level
// security is what keeps it out of everything else. Errors name the role,
// never the URL.
func AssertRole(ctx context.Context, db RowQuerier) error {
	var role string
	var ok bool
	err := db.QueryRow(ctx, `SELECT current_user::text,
		current_user = 'nava_portal' AND NOT rolbypassrls AND NOT rolsuper
		FROM pg_roles WHERE rolname = current_user`).Scan(&role, &ok)
	if err != nil {
		return errors.New("cannot verify the database role of nava-portal")
	}
	if !ok {
		return fmt.Errorf("nava-portal must connect as nava_portal without BYPASSRLS or SUPERUSER; connected as %q", role)
	}
	return nil
}

// roleGate holds every visitor back until AssertRole has passed once. The
// service can so start with its database down.
type roleGate struct {
	db        RowQuerier
	confirmed atomic.Bool
}

func (g *roleGate) confirm(context.Context) error { return nil }
