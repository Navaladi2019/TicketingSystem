package recordports

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/entitytypes"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
)

// DateSweepRecords is the date sweep's datesweep.Records (TICK-1577): the
// sweep may not import the pipeline (D-3-6), so the worker hands it this.
// Both methods run in the caller's transaction, which the sweep opened for
// the guard's tenant.
type DateSweepRecords struct{}

// Effective returns the record's effective values under its entity type's
// current schema, as Reader.Read does. A record the tenant does not have is
// found false.
func (DateSweepRecords) Effective(ctx context.Context, tx pgx.Tx, tenant, record uuid.UUID) (map[string]any, bool, error) {
	rec, err := pipeline.Get(ctx, tx, tenant, record)
	if errors.Is(err, pipeline.ErrNotFound) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	cur, curVersion, err := (entitytypes.Store{}).Current(ctx, tx, rec.EntityKey)
	if err != nil {
		return nil, false, fmt.Errorf("recordports: read definition: %w", err)
	}
	values, _, err := pipeline.EffectiveUnder(ctx, tx, entitytypes.Store{}, rec.EntityKey, rec, curVersion, cur)
	if err != nil {
		return nil, false, err
	}
	return values, true, nil
}

// AuditSuppressed writes the audit entry of a start the claim suppressed,
// as source system: the sweep is the platform, not a workflow or a person.
func (DateSweepRecords) AuditSuppressed(ctx context.Context, tx pgx.Tx, c cascade.Claim) error {
	return pipeline.AuditSuppressed(ctx, tx, c, pipeline.Event{Source: pipeline.SourceSystem})
}
