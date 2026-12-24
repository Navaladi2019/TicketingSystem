package externalaccess

import (
	"context"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
)

// lockSharedSQL is the shared form of the tenant's outside-access lock. A
// change of the settings, the accepted domains or the invitations takes it
// exclusively under the same key (TICK-1537).
const lockSharedSQL = `SELECT pg_advisory_xact_lock_shared(hashtextextended('external_access:' || $1::text, 0))`

// LockShared holds the tenant's outside-access rules still until tx ends:
// whoever changes them waits, and other holders of the shared lock do not. A
// sign-in takes it before it reads any of them.
func LockShared(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) error {
	if _, err := tx.Exec(ctx, lockSharedSQL, tenant.String()); err != nil {
		return fmt.Errorf("externalaccess: shared lock: %w", err)
	}
	return nil
}
