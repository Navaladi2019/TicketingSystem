package datesweep

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
)

// DefaultCountLimit is the most CountDue counts: past it the answer says
// "capped" (ADR-019 D11, the publish trial run).
const DefaultCountLimit = 10000

// DueCount is how many records a date.due definition would start for, as
// CountDue counts them.
type DueCount struct {
	// Count is at most the limit CountDue was given.
	Count int
	// Capped is true when more than the limit were due.
	Capped bool
}

// countSQL is the first sweep's page query, counted: the same text as the
// page of a window with no lower bound (pageSQL), so the number a trial run
// gives and what the first sweep reads cannot drift apart. $10 is the limit
// plus one.
func countSQL(storage string) string {
	return `SELECT count(*) FROM (` + pageSQL(storage) + `) due`
}

// CountDue counts the records of the tenant whose due date, with offsetDays,
// is today or earlier and that have not fired for the definition, whether or
// not the trigger's when holds: the records the first sweep reads when
// "include already due" is on (a window with no lower bound). It stops at
// limit (DefaultCountLimit when not positive) and reports Capped.
//
// definition is the definition's id, or uuid.Nil for one that does not exist
// yet (nothing has fired for it). entity is the trigger entity type's id and
// today the tenant's date (Today). tx must be the tenant's transaction; every
// query names tenant_id beside RLS.
//
// It returns nil, nil while the field's index is not readable: no registry
// row, or state backfilling or removing (the sweep stops the definition then
// too), or a registry row that is not a date.
func CountDue(ctx context.Context, tx pgx.Tx, tenant, definition, entity uuid.UUID, field string, offsetDays int, today time.Time, limit int) (*DueCount, error) {
	if limit <= 0 {
		limit = DefaultCountLimit
	}
	var (
		key                       uuid.UUID
		state, storage, valueType string
	)
	switch err := tx.QueryRow(ctx, registrySQL, tenant, entity, field).Scan(&key, &state, &storage, &valueType); {
	case errors.Is(err, pgx.ErrNoRows):
		return nil, nil
	case err != nil:
		return nil, fmt.Errorf("datesweep: read field index: %w", err)
	}
	if valueType != "ts" || !readable(state) {
		return nil, nil
	}
	pageKey := key
	if storage == "slot" {
		pageKey = entity
	}
	hi := midnight(today.AddDate(0, 0, -offsetDays))
	negTS := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	negDate := pgtype.Date{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	if _, err := tx.Exec(ctx, pageOrderOnSQL); err != nil {
		return nil, fmt.Errorf("datesweep: set page order: %w", err)
	}
	var n int
	if err := tx.QueryRow(ctx, countSQL(storage), tenant, pageKey, negTS, hi, negTS, uuid.Nil, definition,
		negDate, pgtype.Date{Time: hi, Valid: true}, limit+1).Scan(&n); err != nil {
		return nil, fmt.Errorf("datesweep: count due records: %w", err)
	}
	if _, err := tx.Exec(ctx, pageOrderOffSQL); err != nil {
		return nil, fmt.Errorf("datesweep: reset page order: %w", err)
	}
	if n > limit {
		return &DueCount{Count: limit, Capped: true}, nil
	}
	return &DueCount{Count: n}, nil
}
