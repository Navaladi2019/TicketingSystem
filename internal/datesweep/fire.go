package datesweep

import (
	"context"
	"errors"
	"fmt"
	"time"
	_ "time/tzdata" // tenant zones resolve the same on every host, with or without a zoneinfo database

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/condition"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Trigger is a published date.due trigger at its current version (ADR-019
// D11): the definition, the version to start, the entity's top-level date
// property Field, the offset in days and the optional when.
type Trigger struct {
	DefinitionID, VersionID uuid.UUID
	Field                   string
	OffsetDays              int
	When                    *condition.Node // nil = always
}

// Claimer claims a start key. Its bool is true when the start was claimed, as
// cascade.ClaimStart's is. A save passes cascade.ClaimStart, so the start
// keeps the write's cause and depth; only the sweep begins a new count (I9).
type Claimer func(ctx context.Context, tx pgx.Tx, k cascade.Key) (cascade.Claim, bool, error)

// Outcome is what Fire did. The first three are date_trigger_fired.outcome.
type Outcome string

const (
	// Started means the fired row is written and the start queued.
	Started Outcome = "started"
	// Skipped means when was false. The row is written, so the date is decided
	// once and never checked again.
	Skipped Outcome = "skipped"
	// Refused means the claim was refused as a loop. The cascade_cycle entry is
	// written and the row too, so the sweep does not start it later.
	Refused Outcome = "refused"
	// AlreadyFired means a row for this record, definition and date exists.
	// Nothing is written.
	AlreadyFired Outcome = "already_fired"
)

// dateLayout is the one form of a date value DueValue accepts (JSON Schema
// format: date).
const dateLayout = "2006-01-02"

// Today is the tenant's date at now in zone, as midnight UTC, so it compares
// with DueValue's dates. zone is an IANA name (tenants.time_zone,
// ADR-013-A1); "" and "Local" are refused, as tenantsettings refuses them.
func Today(now time.Time, zone string) (time.Time, error) {
	if zone == "" || zone == "Local" {
		return time.Time{}, fmt.Errorf("datesweep: unknown time zone %q", zone)
	}
	loc, err := time.LoadLocation(zone)
	if err != nil {
		return time.Time{}, fmt.Errorf("datesweep: unknown time zone %q: %w", zone, err)
	}
	y, m, d := now.In(loc).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, time.UTC), nil
}

// DueValue is record[field] as a date at midnight UTC. false when the field
// is absent, null or not a string of the form 2027-03-31.
func DueValue(record map[string]any, field string) (time.Time, bool) {
	s, ok := record[field].(string)
	if !ok || len(s) != len(dateLayout) {
		return time.Time{}, false
	}
	v, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, false
	}
	return v, true
}

// IsDue reports whether value plus offsetDays is on or before today.
func IsDue(value time.Time, offsetDays int, today time.Time) bool {
	return !value.AddDate(0, 0, offsetDays).After(today)
}

const (
	firedSQL = `SELECT EXISTS (SELECT 1 FROM date_trigger_fired
WHERE tenant_id = $1 AND record_id = $2 AND definition_id = $3 AND due_value = $4)`
	insertFiredSQL = `INSERT INTO date_trigger_fired (tenant_id, record_id, definition_id, due_value, outcome)
VALUES ($1, $2, $3, $4, $5)`
)

// Fire fires trigger t for the record recordID whose date is value, in tx,
// once per (record, definition, value) (ADR-019 D11):
//
//  1. a fired row for that key exists: AlreadyFired;
//  2. when is false on record (the effective values): the row is written
//     as Skipped;
//  3. claim refuses the start: suppressed is called (the cascade_cycle
//     entry) and the row is written as Refused;
//  4. otherwise the row is written as Started and the start enqueued
//     through outbox.EnqueueStart with outbox.InterpreterStart.
//
// by is the run whose write set the date, or uuid.Nil: outbox.EnqueueStart's.
//
// The caller holds the record's row lock, so two firings of one key are
// serialized and step 1 is exact. The tenant comes from tx, never from the
// caller. Any error leaves tx to be rolled back.
func Fire(ctx context.Context, tx pgx.Tx, t Trigger, recordID uuid.UUID, value time.Time,
	record map[string]any, by uuid.UUID, claim Claimer, suppressed func(cascade.Claim) error) (Outcome, error) {
	if claim == nil || suppressed == nil {
		return "", errors.New("datesweep: Fire needs a claimer and a suppressed callback")
	}
	tenant, err := tenancy.TenantOf(ctx, tx)
	if err != nil {
		return "", fmt.Errorf("datesweep: %w", err)
	}
	var fired bool
	if err := tx.QueryRow(ctx, firedSQL, tenant, recordID, t.DefinitionID, value).Scan(&fired); err != nil {
		return "", fmt.Errorf("datesweep: read fired row: %w", err)
	}
	if fired {
		return AlreadyFired, nil
	}
	insert := func(o Outcome) (Outcome, error) {
		if _, err := tx.Exec(ctx, insertFiredSQL, tenant, recordID, t.DefinitionID, value, string(o)); err != nil {
			return "", fmt.Errorf("datesweep: write fired row: %w", err)
		}
		return o, nil
	}
	if t.When != nil && !t.When.Holds(record) {
		return insert(Skipped)
	}
	c, claimed, err := claim(ctx, tx, cascade.Key{RecordID: recordID, DefinitionID: t.DefinitionID})
	if err != nil {
		return "", fmt.Errorf("datesweep: claim start: %w", err)
	}
	if !claimed {
		if err := suppressed(c); err != nil {
			return "", err
		}
		return insert(Refused)
	}
	o, err := insert(Started)
	if err != nil {
		return "", err
	}
	if _, err := outbox.EnqueueStart(ctx, tx, c, by, outbox.InterpreterStart(c, t.VersionID)); err != nil {
		return "", fmt.Errorf("datesweep: enqueue start: %w", err)
	}
	return o, nil
}
