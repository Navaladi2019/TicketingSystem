package datesweep

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// The sweep's bounds (ADR-019 D11, annex 2; TICK-1577).
const (
	// DefaultLimit is how many records one run settles, all definitions
	// together, before it stops; the next run continues.
	DefaultLimit = 20000
	// DefaultPageSize is the most records one page reads.
	DefaultPageSize = 500
	// DefaultFailureCap is how many failed records stop a definition for
	// the run.
	DefaultFailureCap = 1000
	// heartbeatEvery is how many records go between two heartbeats, beside
	// the one after each page.
	heartbeatEvery = 50
	// overlapDays re-reads the days before swept_through, for a save that
	// straddles midnight (SP-4).
	overlapDays = 2
)

// The field index states the sweep may read (D11: ready, promoting or
// demoting); backfilling and removing stop the definition for the run.
func readable(state string) bool {
	return state == "ready" || state == "promoting" || state == "demoting"
}

// Records is the sweep's port to the records pipeline. Only the pipeline's
// allowed importers may reach it (D-3-6), so the worker passes
// internal/workflow/recordports.DateSweepRecords.
type Records interface {
	// Effective returns the record's effective values under its entity
	// type's current schema (pipeline.EffectiveUnder), read in tx. found is
	// false for a record the tenant does not have.
	Effective(ctx context.Context, tx pgx.Tx, tenant, record uuid.UUID) (values map[string]any, found bool, err error)
	// AuditSuppressed writes, in tx, the audit entry of a start the claim
	// suppressed (pipeline.AuditSuppressed, source system).
	AuditSuppressed(ctx context.Context, tx pgx.Tx, c cascade.Claim) error
}

// ErrNoRecords is a Sweeper or Activities with no Records port.
var ErrNoRecords = errors.New("datesweep: no records port")

// Sweeper is one tenant's sweep: it finds the records due for each current
// date.due definition and fires each once (Fire, with ClaimRootStart). The
// tenant comes from the worker guard's context only. Every query names
// tenant_id beside RLS.
type Sweeper struct {
	// Pool is a nava_worker pool.
	Pool *pgxpool.Pool
	// Records reads a record and audits a suppressed start; required.
	Records Records
	// Now is the clock today is taken from, once per Sweep; nil is
	// time.Now.
	Now func() time.Time
	// Log and Metrics may be nil.
	Log     *slog.Logger
	Metrics *Metrics
	// Heartbeat, when set, is called after each page and every
	// heartbeatEvery records, with nothing to record.
	Heartbeat func()

	limit      int
	pageSize   int
	failureCap int
	failRecord func(record uuid.UUID) error
	afterPage  func(definition uuid.UUID)
}

// Result counts what one Sweep did. It stays in the worker: the activity
// returns none of it.
type Result struct {
	Started, Skipped, Refused, Failed int
}

// target is one definition being swept: what was read at the start of the
// sweep, the window, and how far this run got.
type target struct {
	definition, version, entity uuid.UUID
	trigger                     Trigger

	// The state row as read, for the conditional finish.
	sweepFrom, sweptThrough *time.Time
	lastCompleted           time.Time

	// The window on the field's bare column, as midnight UTC: (lo, hi]; a
	// nil lo is no lower bound.
	lo  *time.Time
	hi  time.Time
	key uuid.UUID // the registry row's id: rfv_ts.field_id

	storage  string // as read on the first page
	after    time.Time
	afterID  uuid.UUID
	failures int
	done     bool // every page was read
	stopped  bool // stopped for this run
}

const (
	zoneSQL = `SELECT time_zone FROM tenants WHERE id = $1`
	// The tenant's current date.due definitions that are switched on
	// (ADR-024 D5), with their state.
	targetsSQL = `SELECT s.definition_id, v.id, v.body->'trigger', v.trigger_entity_definition_id,
    s.sweep_from, s.swept_through, s.last_completed_at
FROM date_sweep_state s
JOIN workflow_definitions d ON d.tenant_id = s.tenant_id AND d.id = s.definition_id
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE s.tenant_id = $1 AND v.trigger_on = '` + def.OnDateDue + `' AND d.enabled
ORDER BY s.definition_id`
	// The field's index registry row, read in the page's snapshot.
	registrySQL = `SELECT id, state, storage, value_type FROM record_index_fields
WHERE tenant_id = $1 AND entity_definition_id = $2 AND field_key = $3`
	// finishSQL moves the state only where a publish has not reset it
	// since the sweep read it.
	finishSQL = `UPDATE date_sweep_state SET swept_through = greatest(swept_through, $3::date), last_completed_at = now()
WHERE tenant_id = $1 AND definition_id = $2
  AND sweep_from IS NOT DISTINCT FROM $4::date AND swept_through IS NOT DISTINCT FROM $5::date
  AND last_completed_at = $6`
	// Per record, READ COMMITTED: the lock, then the definition's current
	// version, none once it is switched off.
	lockRecordSQL     = `SELECT id FROM records WHERE tenant_id = $1 AND id = $2 FOR UPDATE`
	currentVersionSQL = `SELECT v.id FROM workflow_definitions d
JOIN workflow_definition_versions v ON v.tenant_id = d.tenant_id AND v.definition_id = d.id AND v.version = d.current_version
WHERE d.tenant_id = $1 AND d.id = $2 AND v.trigger_on = '` + def.OnDateDue + `' AND d.enabled`
)

// pageSQL is the page query for storage: "side" reads rfv_ts by field_id,
// "slot" reads records.px_ts_1 by entity type (ADR-006-A3). Both compare
// the bare column with computed bounds, page by (date, record id), and leave
// out fired records with NOT EXISTS. The fired probe's due_value is bounded
// by $8 and $9, the window's dates, passed as parameters: under RLS the
// equality with the column's date is a filter (timezone() is not
// leakproof), and the bounds keep the probe an index range (P19-02 note).
//
// The OFFSET 0 in the NOT EXISTS keeps the probe a per-row SubPlan on
// date_trigger_fired_pkey: without it the planner may turn the subquery into
// an anti join and, for an unbounded window (lo -infinity, as the trial
// run's count and an "include already due" first sweep have), read the whole
// fired table with a sequential scan.
//
// $1 tenant, $2 field id or entity type, $3 and $4 the window (lo, hi],
// $5 and $6 the last (date, record) read, $7 definition, $8 and $9 the
// window as dates, $10 the page size.
func pageSQL(storage string) string {
	alias, col, id, key, from := "v", "v.value", "v.record_id", "v.field_id", "rfv_ts v"
	if storage == "slot" {
		alias, col, id, key, from = "r", "r.px_ts_1", "r.id", "r.entity_definition_id", "records r"
	}
	return `SELECT ` + col + `, ` + id + ` FROM ` + from + `
WHERE ` + alias + `.tenant_id = $1 AND ` + key + ` = $2
  AND ` + col + ` > $3 AND ` + col + ` <= $4
  AND (` + col + `, ` + id + `) > ($5::timestamptz, $6::uuid)
  AND NOT EXISTS (SELECT 1 FROM date_trigger_fired f
      WHERE f.tenant_id = $1 AND f.record_id = ` + id + ` AND f.definition_id = $7
        AND f.due_value > $8::date AND f.due_value <= $9::date
        AND f.due_value = (` + col + ` AT TIME ZONE 'UTC')::date
      OFFSET 0)
ORDER BY ` + col + `, ` + id + `
LIMIT $10`
}

// pageOrderOnSQL and pageOrderOffSQL go round pageSQL and countSQL. With
// enable_sort off the planner reads the window's index in date order and stops
// at the LIMIT (an incremental sort within one date stays allowed). Without it,
// on a records table that VACUUM has not caught up with, it may read and probe
// every due record through a bitmap or sequential scan, then sort.
// SET LOCAL ends with the transaction; CountDue, which runs inside a publish,
// puts it back at once.
const (
	pageOrderOnSQL  = "SET LOCAL enable_sort = off"
	pageOrderOffSQL = "SET LOCAL enable_sort = on"
)

// errVersionChanged stops a definition: its current version is not the one
// the sweep started with.
var errVersionChanged = errors.New("datesweep: the definition's current version changed")

// Sweep runs one sweep of the guard's tenant. It works out today once, from
// Now in the tenant's zone, reads the current date.due definitions with
// their state, and goes round them a page each until each is finished,
// stopped, or the run's limit is reached. A record that fails is logged and
// counted, and does not fail the sweep; a page that cannot be read does. A
// definition whose every page was read with no failure and no stop moves its
// swept_through to today, unless a publish reset its state meanwhile.
func (s *Sweeper) Sweep(ctx context.Context) (Result, error) {
	var res Result
	tenant, ok := workerguard.TenantFromContext(ctx)
	if !ok {
		return res, tenancy.ErrNoTenant
	}
	if s.Records == nil {
		return res, ErrNoRecords
	}
	var (
		zone    string
		targets []*target
	)
	err := workerguard.InTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, zoneSQL, tenant).Scan(&zone); err != nil {
			return fmt.Errorf("datesweep: read time zone: %w", err)
		}
		var err error
		targets, err = readTargets(ctx, tx, tenant)
		return err
	})
	if err != nil {
		return res, err
	}
	today, err := Today(s.now(), zone)
	if err != nil {
		return res, err
	}
	for _, t := range targets {
		t.window(today)
	}

	remaining := s.limitOr()
	for remaining > 0 {
		var active []*target
		for _, t := range targets {
			if !t.done && !t.stopped {
				active = append(active, t)
			}
		}
		if len(active) == 0 {
			break
		}
		// Each definition gets an even share of what is left, so none waits
		// for another.
		per := min(s.pageSizeOr(), max(1, remaining/len(active)))
		for _, t := range active {
			if remaining <= 0 {
				break
			}
			settled, err := s.page(ctx, tenant, t, today, min(per, remaining), &res)
			remaining -= settled
			if err != nil {
				return res, err
			}
		}
	}
	for _, t := range targets {
		if !t.done || t.stopped || t.failures > 0 {
			continue
		}
		if err := s.finish(ctx, tenant, t, today); err != nil {
			return res, err
		}
	}
	return res, nil
}

func readTargets(ctx context.Context, tx pgx.Tx, tenant uuid.UUID) ([]*target, error) {
	rows, err := tx.Query(ctx, targetsSQL, tenant)
	if err != nil {
		return nil, fmt.Errorf("datesweep: read definitions: %w", err)
	}
	out, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (*target, error) {
		t := &target{}
		var raw []byte
		if err := r.Scan(&t.definition, &t.version, &raw, &t.entity, &t.sweepFrom, &t.sweptThrough, &t.lastCompleted); err != nil {
			return nil, err
		}
		var tr def.Trigger
		if err := json.Unmarshal(raw, &tr); err != nil || tr.On != def.OnDateDue || tr.Field == "" {
			// A version the code cannot read is not swept; the stuck-sweep
			// alert reports it from last_completed_at.
			t.stopped = true
			return t, nil
		}
		t.trigger = Trigger{DefinitionID: t.definition, VersionID: t.version, Field: tr.Field,
			OffsetDays: tr.OffsetDays(), When: tr.When}
		return t, nil
	})
	if err != nil {
		return nil, fmt.Errorf("datesweep: read definitions: %w", err)
	}
	return out, nil
}

// window sets t's bounds on the field for today: due dates in
// (max(sweep_from, swept_through - 2 days), today], minus the offset.
func (t *target) window(today time.Time) {
	var lowDue *time.Time
	if t.sweepFrom != nil {
		v := *t.sweepFrom
		lowDue = &v
	}
	if t.sweptThrough != nil {
		v := t.sweptThrough.AddDate(0, 0, -overlapDays)
		if lowDue == nil || v.After(*lowDue) {
			lowDue = &v
		}
	}
	if lowDue != nil {
		lo := midnight(lowDue.AddDate(0, 0, -t.trigger.OffsetDays))
		t.lo = &lo
		t.after = lo
	}
	t.hi = midnight(today.AddDate(0, 0, -t.trigger.OffsetDays))
}

func midnight(d time.Time) time.Time {
	y, m, day := d.Date()
	return time.Date(y, m, day, 0, 0, 0, 0, time.UTC)
}

// row is one due record a page read.
type row struct {
	date time.Time
	id   uuid.UUID
}

// page reads one page of t's due records and fires each. It returns how
// many records it settled. Only a page that cannot be read is an error.
func (s *Sweeper) page(ctx context.Context, tenant uuid.UUID, t *target, today time.Time, n int, res *Result) (int, error) {
	rows, err := s.readPage(ctx, tenant, t, n)
	if err != nil || t.stopped {
		return 0, err
	}
	if s.afterPage != nil {
		s.afterPage(t.definition)
	}
	s.heartbeat()
	if len(rows) < n {
		t.done = true
	}
	settled := 0
	for i, r := range rows {
		if i > 0 && i%heartbeatEvery == 0 {
			s.heartbeat()
		}
		t.after, t.afterID = r.date, r.id
		o, err := s.fireOne(ctx, tenant, t, r, today)
		switch {
		case errors.Is(err, errVersionChanged):
			t.stopped = true
			return settled, nil
		case ctx.Err() != nil:
			return settled, ctx.Err()
		case err != nil:
			t.failures++
			res.Failed++
			s.Metrics.recordFailed(ctx)
			s.log().WarnContext(ctx, "date sweep: record not fired",
				slog.String("tenant_id", tenant.String()), slog.String("definition_id", t.definition.String()),
				slog.String("record_id", r.id.String()), slog.String("reason", reason(err)))
			if t.failures >= s.failureCapOr() {
				t.stopped = true
				return settled, nil
			}
			continue
		}
		settled++
		switch o {
		case Started:
			res.Started++
		case Skipped:
			res.Skipped++
		case Refused:
			res.Refused++
		default:
			continue
		}
		s.Metrics.fired(ctx, o)
	}
	return settled, nil
}

// readPage reads the field's registry row and one page of due records in
// one REPEATABLE READ, read-only snapshot. An index that is not readable, or
// whose storage changed since the first page, stops t.
func (s *Sweeper) readPage(ctx context.Context, tenant uuid.UUID, t *target, n int) ([]row, error) {
	var out []row
	err := workerguard.InTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		return readPageIn(ctx, tx, tenant, t, n, &out)
	}, tenancy.ReadOnlySnapshot())
	return out, err
}

// readPageIn is readPage's work inside the transaction.
func readPageIn(ctx context.Context, tx pgx.Tx, tenant uuid.UUID, t *target, n int, out *[]row) error {
	var (
		key                       uuid.UUID
		state, storage, valueType string
	)
	switch err := tx.QueryRow(ctx, registrySQL, tenant, t.entity, t.trigger.Field).Scan(&key, &state, &storage, &valueType); {
	case errors.Is(err, pgx.ErrNoRows):
		t.stopped = true
		return nil
	case err != nil:
		return fmt.Errorf("datesweep: read field index: %w", err)
	}
	if valueType != "ts" || !readable(state) || (t.storage != "" && storage != t.storage) {
		t.stopped = true
		return nil
	}
	t.storage, t.key = storage, key
	pageKey := key
	if storage == "slot" {
		pageKey = t.entity
	}
	lo, loDate := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true},
		pgtype.Date{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	after := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	if t.lo != nil {
		lo, loDate = pgtype.Timestamptz{Time: *t.lo, Valid: true}, pgtype.Date{Time: *t.lo, Valid: true}
	}
	if t.lo != nil || !t.after.IsZero() {
		after = pgtype.Timestamptz{Time: t.after, Valid: true}
	}
	if _, err := tx.Exec(ctx, pageOrderOnSQL); err != nil {
		return fmt.Errorf("datesweep: set page order: %w", err)
	}
	rows, err := tx.Query(ctx, pageSQL(storage), tenant, pageKey, lo, t.hi, after, t.afterID, t.definition,
		loDate, pgtype.Date{Time: t.hi, Valid: true}, n)
	if err != nil {
		return fmt.Errorf("datesweep: read page: %w", err)
	}
	page, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (row, error) {
		var x row
		err := r.Scan(&x.date, &x.id)
		x.date = x.date.UTC()
		return x, err
	})
	if err != nil {
		return fmt.Errorf("datesweep: read page: %w", err)
	}
	*out = page
	return nil
}

// recordError is a failed record's error and the step it failed at. Only
// the step and an SQLSTATE are logged: a message could quote a value.
type recordError struct {
	step string
	err  error
}

func (e *recordError) Error() string { return "datesweep: " + e.step + ": " + e.err.Error() }
func (e *recordError) Unwrap() error { return e.err }

func failed(step string, err error) error { return &recordError{step: step, err: err} }

// reason is the log form of a failed record's error: the step, and the
// SQLSTATE of a database error. Never a message, which could carry a date.
func reason(err error) string {
	step := "fire"
	if re, ok := errors.AsType[*recordError](err); ok {
		step = re.step
	}
	if pg, ok := errors.AsType[*pgconn.PgError](err); ok {
		return step + ": SQLSTATE " + pg.Code
	}
	return step
}

// fireOne settles one record in its own READ COMMITTED transaction: lock
// it, re-read its date and the definition's current version, and fire it
// if it is still due with the same date (ClaimRootStart: a new cause at
// depth 0). A record gone, or no longer due on that date, settles with no
// outcome. errVersionChanged stops the definition.
func (s *Sweeper) fireOne(ctx context.Context, tenant uuid.UUID, t *target, r row, today time.Time) (Outcome, error) {
	if s.failRecord != nil {
		if err := s.failRecord(r.id); err != nil {
			return "", failed("injected", err)
		}
	}
	var out Outcome
	err := workerguard.InTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		var id uuid.UUID
		switch err := tx.QueryRow(ctx, lockRecordSQL, tenant, r.id).Scan(&id); {
		case errors.Is(err, pgx.ErrNoRows):
			return nil // erased since the page was read
		case err != nil:
			return failed("lock record", err)
		}
		var version uuid.UUID
		switch err := tx.QueryRow(ctx, currentVersionSQL, tenant, t.definition).Scan(&version); {
		case errors.Is(err, pgx.ErrNoRows):
			return errVersionChanged
		case err != nil:
			return failed("read definition", err)
		case version != t.version:
			return errVersionChanged
		}
		values, found, err := s.Records.Effective(ctx, tx, tenant, r.id)
		if err != nil {
			return failed("read record", err)
		}
		if !found {
			return nil
		}
		value, ok := DueValue(values, t.trigger.Field)
		if !ok || !value.Equal(r.date) || !IsDue(value, t.trigger.OffsetDays, today) {
			return nil // the date changed: its new value is in the index
		}
		out, err = Fire(ctx, tx, t.trigger, r.id, value, values, uuid.Nil, cascade.ClaimRootStart, func(c cascade.Claim) error {
			return s.Records.AuditSuppressed(ctx, tx, c)
		})
		if err != nil {
			return failed("fire", err)
		}
		return nil
	})
	return out, err
}

// finish moves t's swept_through to today and last_completed_at to now,
// only where the state still holds what the sweep read: a publish during
// the sweep reset it, and the reset must stand.
func (s *Sweeper) finish(ctx context.Context, tenant uuid.UUID, t *target, today time.Time) error {
	date := func(p *time.Time) any {
		if p == nil {
			return nil
		}
		return pgtype.Date{Time: *p, Valid: true}
	}
	err := workerguard.InTenantTx(ctx, s.Pool, func(tx pgx.Tx) error {
		_, err := tx.Exec(ctx, finishSQL, tenant, t.definition, pgtype.Date{Time: today, Valid: true},
			date(t.sweepFrom), date(t.sweptThrough), t.lastCompleted)
		return err
	})
	if err != nil {
		return fmt.Errorf("datesweep: finish: %w", err)
	}
	return nil
}

func (s *Sweeper) now() time.Time {
	if s.Now != nil {
		return s.Now()
	}
	return time.Now()
}

func (s *Sweeper) heartbeat() {
	if s.Heartbeat != nil {
		s.Heartbeat()
	}
}

func (s *Sweeper) log() *slog.Logger {
	if s.Log == nil {
		return slog.New(slog.DiscardHandler)
	}
	return s.Log
}

func (s *Sweeper) limitOr() int      { return orDefault(s.limit, DefaultLimit) }
func (s *Sweeper) pageSizeOr() int   { return orDefault(s.pageSize, DefaultPageSize) }
func (s *Sweeper) failureCapOr() int { return orDefault(s.failureCap, DefaultFailureCap) }

func orDefault(n, d int) int {
	if n > 0 {
		return n
	}
	return d
}
