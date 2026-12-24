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

// checkExternalAccess takes the lock, reads the tenant's settings and checks
// the new version against them. It applies while outside access is off.
func checkExternalAccess(ctx context.Context, tx pgx.Tx, tenantID uuid.UUID, key string, next *metadata.Compiled) error {
	// The type's own row is locked before this: the settings write takes only
	// this lock and must never lock a type's row after it.
	if err := externalaccess.Lock(ctx, tx, tenantID); err != nil {
		return fmt.Errorf("entitytypes: %w", err)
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
