package entitytypes

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
	"github.com/Navaladi2019/TicketingSystem/internal/metadata"
)

// ExternalAccessError is a publish refused because of the tenant's
// external_access_settings (ADR-017 D17, ADR-017-E1 E1-6). Nothing was written.
type ExternalAccessError struct {
	Violations []externalaccess.Violation
}

func (e *ExternalAccessError) Error() string {
	return fmt.Sprintf("entitytypes: external access settings refuse the publish (%d violations)", len(e.Violations))
}

// externalAccessLock is the advisory lock a publish and the settings write
// (S70) both take, in this order: the lock, then the settings read. $1 is the
// tenant id. Without it a publish and a settings write could each pass the
// other's check.
const externalAccessLock = `SELECT pg_advisory_xact_lock(hashtextextended('external_access:' || $1::text, 0))`

// checkExternalAccess takes the lock, reads the tenant's settings and checks
// the new version against them. It applies while outside access is off.
func checkExternalAccess(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, next *metadata.Compiled) error {
	if _, err := tx.Exec(ctx, externalAccessLock, tenantID); err != nil {
		return fmt.Errorf("entitytypes: lock external access settings: %w", err)
	}
	var doc []byte
	err := tx.QueryRow(ctx, `SELECT doc FROM external_access_settings WHERE tenant_id = $1`, tenantID).Scan(&doc)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("entitytypes: read external access settings: %w", err)
	}
	s, err := externalaccess.ParseSettings(doc)
	if err != nil {
		return err
	}
	if v := externalaccess.Check(s, key, next); len(v) > 0 {
		return &ExternalAccessError{Violations: v}
	}
	return nil
}
