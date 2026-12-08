package tenancy

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// Canceller returns a function that sends PostgreSQL a cancel request for
// the statement tx's connection is running (pgconn.PgConn.CancelRequest),
// without cancelling any context: a cancelled context closes a busy pgx
// connection. Call it on a transaction InTenantTx began without
// BeginInFirstBatch, after its first statement, so the connection is the
// transaction's. The cancel reaches whatever the connection runs when it
// lands; the caller makes sure that is still its own statement (TICK-1099,
// ADR-006-A6 S9).
func Canceller(tx pgx.Tx) func(context.Context) error {
	pc := tx.Conn().PgConn()
	return pc.CancelRequest
}

// CloseConn closes tx's connection, so InTenantTx's rollback fails and its
// Release destroys the connection instead of returning it to the pool. It is
// for a connection that a cancel request may still reach (ADR-006-A6 S9 (3)).
func CloseConn(ctx context.Context, tx pgx.Tx) error {
	return tx.Conn().Close(ctx)
}
