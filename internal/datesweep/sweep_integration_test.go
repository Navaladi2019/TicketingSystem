//go:build integration

package datesweep_test

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

func str(s string) *string { return &s }

// CI-10: a due record fires once over ten sweeps; again after a renewal;
// after 5 days of downtime; and across midnight in the tenant's zone, with a
// save open across it. Tenant B's records due the same day are never seen.
// Each start is a root: a new origin at depth 0, never the record's (I9).
func TestCI10FiresOnceAndNeverSeesAnotherTenant(t *testing.T) {
	e := migrated(t)
	a, b := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	da, db := publishDue(t, e, a, "P0D", "", nil), publishDue(t, e, b, "P0D", "", nil)
	ra := create(t, e, a, map[string]any{"end_date": "2027-03-31"})
	rb := create(t, e, b, map[string]any{"end_date": "2027-03-31"})

	for range 10 {
		sweep(t, e, a, at("2027-03-31"))
	}
	if got := fired(t, e, ra, da.id); !slices.Equal(got, []string{"2027-03-31 started"}) {
		t.Fatalf("after ten sweeps: fired %v, want one started row", got)
	}
	if n := starts(t, e, da.version, ra); n != 1 {
		t.Fatalf("%d starts after ten sweeps, want 1", n)
	}
	if got, n := fired(t, e, rb, db.id), starts(t, e, db.version, uuid.Nil); len(got) != 0 || n != 0 {
		t.Fatalf("tenant B: fired %v, %d starts; tenant A's sweep must never see B", got, n)
	}
	var origin *uuid.UUID
	var startOrigin uuid.UUID
	var depth int16
	if err := e.super.QueryRow(context.Background(), `SELECT r.causation_origin_id, o.causation_id, o.causation_depth
		FROM outbox o JOIN records r ON r.id = (o.payload->>'record_id')::uuid
		WHERE o.kind = 'nava.interpreter' AND o.payload->>'definition_version_id' = $1`, da.version.String()).
		Scan(&origin, &startOrigin, &depth); err != nil {
		t.Fatal(err)
	}
	if depth != 0 || origin == nil || startOrigin == *origin || startOrigin.Version() != 7 {
		t.Errorf("start causation %s depth %d (record origin %v): want a new UUIDv7 origin at depth 0", startOrigin, depth, origin)
	}
	if got := sweptThrough(t, e, a, da); got != "2027-03-31" {
		t.Errorf("swept_through %q, want 2027-03-31", got)
	}

	// A renewal: a new date fires again, once.
	update(t, e, a, ra, map[string]any{"end_date": "2028-03-31"}, earlyClock, pipeline.SourceUser)
	sweep(t, e, a, at("2028-03-31"))
	sweep(t, e, a, at("2028-03-31"))
	if got := fired(t, e, ra, da.id); !slices.Equal(got, []string{"2027-03-31 started", "2028-03-31 started"}) {
		t.Fatalf("after the renewal: fired %v", got)
	}

	// Five days with no sweep: the next one covers them all.
	down := create(t, e, a, map[string]any{"end_date": "2028-04-02"})
	sweep(t, e, a, at("2028-04-07"))
	if got := fired(t, e, down, da.id); !slices.Equal(got, []string{"2028-04-02 started"}) {
		t.Errorf("after 5 days of downtime: fired %v", got)
	}

	// Midnight in the tenant's zone: Asia/Kolkata is UTC+5:30.
	k := newTenant(t, e, "Asia/Kolkata")
	dk := publishDue(t, e, k, "P0D", "", nil)
	rk := create(t, e, k, map[string]any{"end_date": "2028-05-01"})
	sweep(t, e, k, time.Date(2028, 4, 30, 18, 29, 0, 0, time.UTC)) // 23:59 on 30 April there
	if got := fired(t, e, rk, dk.id); len(got) != 0 {
		t.Fatalf("one minute before the tenant's midnight: fired %v", got)
	}
	// A save that sets a date due today is open across the next sweep: the
	// sweep cannot see it; the run after it does. The sweep starts once
	// Write has returned, and the save commits only after the sweep.
	ctx := context.Background()
	var open uuid.UUID
	written := make(chan error, 1)
	release := make(chan struct{})
	releaseOnce := sync.OnceFunc(func() { close(release) })
	defer releaseOnce() // a failed sweep must not leave the save open
	saved := make(chan error, 1)
	go func() {
		saved <- tenancy.InTenantTx(ctx, e.app, k.id, func(tx pgx.Tx) error {
			res, err := newPipeline(e, earlyClock).Write(ctx, tx, pipeline.Command{Op: pipeline.OpCreate, EntityKey: entityKey,
				Data: map[string]any{"title": "open", "end_date": "2028-05-01"}, Actor: k.principal, Source: pipeline.SourceUser})
			open = res.RecordID
			written <- err
			if err != nil {
				return err
			}
			<-release
			return nil
		})
	}()
	if err := <-written; err != nil {
		t.Fatal(err)
	}
	sweep(t, e, k, time.Date(2028, 4, 30, 18, 31, 0, 0, time.UTC)) // 00:01 on 1 May there
	releaseOnce()
	if err := <-saved; err != nil {
		t.Fatal(err)
	}
	if got := fired(t, e, rk, dk.id); !slices.Equal(got, []string{"2028-05-01 started"}) {
		t.Errorf("one minute after the tenant's midnight: fired %v", got)
	}
	if got := fired(t, e, open, dk.id); len(got) != 0 {
		t.Errorf("the save still open during the sweep was fired: %v", got)
	}
	sweep(t, e, k, time.Date(2028, 4, 30, 19, 30, 0, 0, time.UTC))
	if got := fired(t, e, open, dk.id); !slices.Equal(got, []string{"2028-05-01 started"}) {
		t.Errorf("the next sweep after the save committed: fired %v", got)
	}
	if got := sweptThrough(t, e, k, dk); got != "2028-05-01" {
		t.Errorf("Kolkata swept_through %q, want the tenant's date 2028-05-01", got)
	}
}

// CI-11, first half: the renewal workflow the start runs edits the record and
// writes the same date back. Neither its save nor any later sweep starts the
// workflow again.
func TestCI11RenewalEditOfTheSameDateDoesNotRestart(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "-P30D", "", nil)
	r := create(t, e, f, map[string]any{"end_date": "2027-04-30"})
	sweep(t, e, f, at("2027-03-31"))
	if n := starts(t, e, d.version, r); n != 1 {
		t.Fatalf("%d starts 30 days before, want 1", n)
	}
	today := func() time.Time { return at("2027-03-31") }
	update(t, e, f, r, map[string]any{"end_date": "2027-04-30", "note": "renewal sent"}, today, pipeline.SourceWorkflow)
	update(t, e, f, r, map[string]any{"note": "chased"}, today, pipeline.SourceWorkflow)
	for _, day := range []string{"2027-03-31", "2027-04-01", "2027-04-30"} {
		sweep(t, e, f, at(day))
	}
	if n := starts(t, e, d.version, r); n != 1 {
		t.Errorf("%d starts after the workflow's edits, want 1", n)
	}
	if got := fired(t, e, r, d.id); !slices.Equal(got, []string{"2027-04-30 started"}) {
		t.Errorf("fired %v, want the one row", got)
	}
}

// CI-15: three records due; one fails for three days of sweeps. The other two
// fire once, swept_through stays, and each failure is one log line with the
// tenant, definition and record ids and no date. Once fixed, the third fires
// once and swept_through moves.
func TestCI15OneFailingRecordHoldsSweptThrough(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	r1 := create(t, e, f, map[string]any{"end_date": "2027-03-29"})
	r2 := create(t, e, f, map[string]any{"end_date": "2027-03-30"})
	bad := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	logs := &logBuffer{}
	for _, day := range []string{"2027-03-31", "2027-04-01", "2027-04-02"} {
		s := sweeper(e, at(day), logs.logger())
		datesweep.SetFailRecord(s, func(id uuid.UUID) error {
			if id == bad {
				return errors.New("injected failure for 2027-03-31")
			}
			return nil
		})
		res, err := s.Sweep(asTenant(f.id))
		if err != nil {
			t.Fatalf("%s: one failing record failed the sweep: %v", day, err)
		}
		if res.Failed != 1 {
			t.Errorf("%s: %d failures counted, want 1", day, res.Failed)
		}
		if got := sweptThrough(t, e, f, d); got != "" {
			t.Fatalf("%s: swept_through moved to %q past a failing record", day, got)
		}
	}
	for _, r := range []uuid.UUID{r1, r2} {
		if n := starts(t, e, d.version, r); n != 1 || len(fired(t, e, r, d.id)) != 1 {
			t.Errorf("record %s: %d starts, fired %v; want once", r, n, fired(t, e, r, d.id))
		}
	}
	if got := fired(t, e, bad, d.id); len(got) != 0 {
		t.Errorf("the failing record was fired: %v", got)
	}
	var failures int
	for _, l := range logs.lines() {
		if l["record_id"] == nil {
			continue
		}
		failures++
		if l["tenant_id"] != f.id.String() || l["definition_id"] != d.id.String() || l["record_id"] != bad.String() {
			t.Errorf("failure line %v: want the tenant, definition and record ids", l)
		}
	}
	if failures != 3 {
		t.Errorf("%d failure lines, want 3 (one a sweep)", failures)
	}
	if regexp.MustCompile(`\d{4}-\d{2}-\d{2}`).MatchString(logs.text()) {
		t.Errorf("a log line carries a date:\n%s", logs.text())
	}
	sweep(t, e, f, at("2027-04-03"))
	if got := fired(t, e, bad, d.id); !slices.Equal(got, []string{"2027-03-31 started"}) {
		t.Errorf("once fixed: fired %v", got)
	}
	if got := sweptThrough(t, e, f, d); got != "2027-04-03" {
		t.Errorf("once fixed: swept_through %q, want 2027-04-03", got)
	}
	sweep(t, e, f, at("2027-04-04"))
	if n := starts(t, e, d.version, bad); n != 1 {
		t.Errorf("%d starts of the fixed record, want 1", n)
	}
}

// After 1,000 failures (2 here) a definition stops for this run, and the
// other definitions go on; failed records alone never fail the sweep.
func TestFailureCapStopsTheDefinition(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	other := publishDue(t, e, f, "P1D", "", nil)
	var recs []uuid.UUID
	for range 4 {
		recs = append(recs, create(t, e, f, map[string]any{"end_date": "2027-03-30"}))
	}
	s := sweeper(e, at("2027-03-31"), nil)
	datesweep.SetFailureCap(s, 2)
	failing := true
	datesweep.SetAfterPage(s, func(def uuid.UUID) { failing = def == d.id })
	datesweep.SetFailRecord(s, func(uuid.UUID) error {
		if failing {
			return errors.New("down")
		}
		return nil
	})
	res, err := s.Sweep(asTenant(f.id))
	if err != nil || res.Failed != 2 {
		t.Fatalf("Sweep = %+v, %v; want 2 failures (the cap) and no error", res, err)
	}
	if n := starts(t, e, other.version, uuid.Nil); n != len(recs) {
		t.Errorf("the other definition started %d, want %d", n, len(recs))
	}
	if got := sweptThrough(t, e, f, d); got != "" {
		t.Errorf("swept_through %q, want unchanged", got)
	}
}

// CI-16, sweep half: the save path fired the date and wrote refused (its
// start would have been a loop). The next sweep starts nothing.
func TestCI16RefusedBySaveIsNotStartedBySweep(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	r := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	refuse := func(context.Context, pgx.Tx, cascade.Key) (cascade.Claim, bool, error) {
		return cascade.Claim{}, false, nil
	}
	err := tenancy.InTenantTx(context.Background(), e.app, f.id, func(tx pgx.Tx) error {
		o, err := datesweep.Fire(context.Background(), tx, datesweep.Trigger{DefinitionID: d.id, VersionID: d.version, Field: "end_date"},
			r, time.Date(2027, 3, 31, 0, 0, 0, 0, time.UTC), map[string]any{}, uuid.Nil, refuse, func(cascade.Claim) error { return nil })
		if err == nil && o != datesweep.Refused {
			t.Errorf("save path outcome %s, want refused", o)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	sweep(t, e, f, at("2027-03-31"))
	sweep(t, e, f, at("2027-04-01"))
	if n := starts(t, e, d.version, r); n != 0 {
		t.Errorf("%d starts after the save wrote refused, want 0", n)
	}
	if got := fired(t, e, r, d.id); !slices.Equal(got, []string{"2027-03-31 refused"}) {
		t.Errorf("fired %v, want the save's refused row only", got)
	}
}

// CI-17, sweep half: sweep_from is the publish day. A record due the day
// before, or on it, never fires, the two-day overlap included; one due the
// day after does.
func TestCI17SweepFromIsAFloor(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", str("2027-03-31"))
	before := create(t, e, f, map[string]any{"end_date": "2027-03-30"})
	on := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	after := create(t, e, f, map[string]any{"end_date": "2027-04-01"})
	for _, day := range []string{"2027-03-31", "2027-04-01", "2027-04-02"} {
		sweep(t, e, f, at(day))
	}
	if got := append(fired(t, e, before, d.id), fired(t, e, on, d.id)...); len(got) != 0 {
		t.Errorf("records due on or before sweep_from fired: %v", got)
	}
	if got := fired(t, e, after, d.id); !slices.Equal(got, []string{"2027-04-01 started"}) {
		t.Errorf("the record due after sweep_from: fired %v", got)
	}
}

// CI-19, sweep half: when is false on the day: the row is skipped, nothing
// starts, and a later edit that makes when true starts nothing either.
func TestCI19WhenFalseIsSkippedOnce(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", `{"field": {"path": "/tier", "op": "eq", "value": "gold"}}`, nil)
	basic := create(t, e, f, map[string]any{"end_date": "2027-03-31"}) // tier defaults to basic
	gold := create(t, e, f, map[string]any{"end_date": "2027-03-31", "tier": "gold"})
	sweep(t, e, f, at("2027-03-31"))
	if got := fired(t, e, basic, d.id); !slices.Equal(got, []string{"2027-03-31 skipped"}) {
		t.Fatalf("basic: fired %v, want skipped", got)
	}
	if got := fired(t, e, gold, d.id); !slices.Equal(got, []string{"2027-03-31 started"}) {
		t.Fatalf("gold: fired %v, want started", got)
	}
	update(t, e, f, basic, map[string]any{"tier": "gold"}, earlyClock, pipeline.SourceUser)
	sweep(t, e, f, at("2027-04-01"))
	if n := starts(t, e, d.version, basic); n != 0 {
		t.Errorf("%d starts of the skipped record after when turned true, want 0", n)
	}
}

// CI-20: while the field's index is backfilling or removing the sweep fires
// nothing and swept_through stays; a storage change between two pages stops
// the definition. Nothing is lost once the index is readable again, from the
// side table or from the promoted slot.
func TestCI20IndexNotReadable(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	var recs []uuid.UUID
	for range 5 {
		recs = append(recs, create(t, e, f, map[string]any{"end_date": "2027-03-31"}))
	}
	for _, state := range []string{"backfilling", "removing"} {
		setIndex(t, e, f, state, "side")
		sweep(t, e, f, at("2027-03-31"))
		if n := starts(t, e, d.version, uuid.Nil); n != 0 {
			t.Fatalf("index %s: %d starts, want 0", state, n)
		}
		if got := sweptThrough(t, e, f, d); got != "" {
			t.Fatalf("index %s: swept_through %q, want unchanged", state, got)
		}
	}
	setIndex(t, e, f, "ready", "side")

	// The promote sweep copies the dates into px_ts_1 (written here with
	// triggers off, as the fixture stands in for it); storage flips to the
	// slot after the first page of two records.
	promote(t, e, f)
	s := sweeper(e, at("2027-03-31"), nil)
	datesweep.SetPageSize(s, 2)
	flipped := false
	datesweep.SetAfterPage(s, func(uuid.UUID) {
		if !flipped {
			flipped = true
			setIndex(t, e, f, "ready", "slot")
		}
	})
	if _, err := s.Sweep(asTenant(f.id)); err != nil {
		t.Fatal(err)
	}
	if n := starts(t, e, d.version, uuid.Nil); n != 2 {
		t.Errorf("storage changed after the first page: %d starts, want the first page's 2", n)
	}
	if got := sweptThrough(t, e, f, d); got != "" {
		t.Errorf("storage changed mid-run: swept_through %q, want unchanged", got)
	}
	// Readable again, from the slot: the other three fire, once.
	sweep(t, e, f, at("2027-03-31"))
	for _, r := range recs {
		if n := starts(t, e, d.version, r); n != 1 {
			t.Errorf("record %s: %d starts, want 1", r, n)
		}
	}
	if got := sweptThrough(t, e, f, d); got != "2027-03-31" {
		t.Errorf("swept_through %q, want 2027-03-31", got)
	}
}

// The size limit (20,000 in production; 10 here) stops a run, and the next
// continues. With 25 due in two definitions, three runs fire all 25 once,
// and neither definition waits for the other: each fires in the first run.
func TestSizeLimit(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	// d1 is due 30 days after the date: at 2027-03-31 the 15 February records
	// are due for it. d2 is due on the date, from 2027-03-01: the 10 records
	// of 21 to 30 March are due for it, the February ones are below its floor.
	d1 := publishDue(t, e, f, "P30D", "", nil)
	d2 := publishDue(t, e, f, "P0D", "", str("2027-03-01"))
	for i := 1; i <= 15; i++ {
		create(t, e, f, map[string]any{"end_date": time.Date(2027, 2, i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)})
	}
	for i := 21; i <= 30; i++ {
		create(t, e, f, map[string]any{"end_date": time.Date(2027, 3, i, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)})
	}
	firedOf := func(dd dueDef) int {
		return count(t, e.super, `SELECT count(*) FROM date_trigger_fired WHERE definition_id = $1`, dd.id)
	}
	for run := 1; run <= 3; run++ {
		s := sweeper(e, at("2027-03-31"), nil)
		datesweep.SetLimit(s, 10)
		res, err := s.Sweep(asTenant(f.id))
		if err != nil {
			t.Fatal(err)
		}
		if res.Started > 10 {
			t.Errorf("run %d started %d, over the limit of 10", run, res.Started)
		}
		if run == 1 && (firedOf(d1) == 0 || firedOf(d2) == 0) {
			t.Errorf("run 1: d1 fired %d, d2 %d; neither may wait for the other", firedOf(d1), firedOf(d2))
		}
		if run < 3 && sweptThrough(t, e, f, d1) != "" {
			t.Errorf("run %d: d1's swept_through moved before all its records fired", run)
		}
	}
	if firedOf(d1) != 15 || firedOf(d2) != 10 {
		t.Errorf("after three runs: d1 fired %d, d2 %d; want 15 and 10", firedOf(d1), firedOf(d2))
	}
	if n := count(t, e.super, `SELECT count(*) FROM (SELECT record_id, definition_id FROM date_trigger_fired
		WHERE tenant_id = $1 GROUP BY 1, 2 HAVING count(*) > 1) x`, f.id); n != 0 {
		t.Errorf("%d keys fired twice", n)
	}
}

// Ruling C3: the key holds the date, not the offset or the field. A record
// already fired for 2027-03-31 does not fire again after the offset changes;
// a new date does.
func TestOffsetChangeDoesNotRefire(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	r := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	sweep(t, e, f, at("2027-03-31"))
	v2 := publishVersion(t, superExec{e.super}, f, d.id, 2, "date.due", dueTrigger("-P30D", ""))
	// A republish that changed the offset resets the state (D11).
	mustExec(t, e.super, `UPDATE date_sweep_state SET sweep_from = NULL, swept_through = NULL, last_completed_at = now()
		WHERE definition_id = $1`, d.id)
	sweep(t, e, f, at("2027-04-01"))
	if n := starts(t, e, v2, r); n != 0 {
		t.Errorf("%d starts of version 2 for the date already fired, want 0", n)
	}
	update(t, e, f, r, map[string]any{"end_date": "2028-03-31"}, earlyClock, pipeline.SourceUser)
	sweep(t, e, f, at("2028-03-01"))
	if got := fired(t, e, r, d.id); !slices.Equal(got, []string{"2027-03-31 started", "2028-03-31 started"}) {
		t.Errorf("fired %v, want the new date once, 30 days early", got)
	}
	if n := starts(t, e, v2, r); n != 1 {
		t.Errorf("%d starts of version 2 for the new date, want 1", n)
	}
}

// A publish during a sweep resets the state to NULL. The sweep leaves it
// NULL, and the next sweep fires what is already due.
func TestPublishDuringSweepKeepsTheReset(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	mustExec(t, e.super, `UPDATE date_sweep_state SET swept_through = '2027-03-30' WHERE definition_id = $1`, d.id)
	old := create(t, e, f, map[string]any{"end_date": "2027-03-01"}) // before the window
	today := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	s := sweeper(e, at("2027-03-31"), nil)
	datesweep.SetAfterPage(s, func(uuid.UUID) {
		mustExec(t, e.super, `UPDATE date_sweep_state SET sweep_from = NULL, swept_through = NULL, last_completed_at = now()
			WHERE definition_id = $1`, d.id)
	})
	if _, err := s.Sweep(asTenant(f.id)); err != nil {
		t.Fatal(err)
	}
	if got := sweptThrough(t, e, f, d); got != "" {
		t.Fatalf("swept_through %q after a publish during the sweep, want it left NULL", got)
	}
	if n := starts(t, e, d.version, today); n != 1 {
		t.Errorf("%d starts of the record in the window, want 1", n)
	}
	sweep(t, e, f, at("2027-03-31"))
	if n := starts(t, e, d.version, old); n != 1 {
		t.Errorf("%d starts of the already-due record after the reset, want 1", n)
	}
}

// A new current version during the sweep stops the definition for this run;
// the next run fires under the new version.
func TestVersionChangeStopsTheDefinition(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	var recs []uuid.UUID
	for range 4 {
		recs = append(recs, create(t, e, f, map[string]any{"end_date": "2027-03-31"}))
	}
	s := sweeper(e, at("2027-03-31"), nil)
	datesweep.SetPageSize(s, 2)
	var v2 uuid.UUID
	datesweep.SetAfterPage(s, func(uuid.UUID) {
		if v2 == uuid.Nil {
			v2 = publishVersion(t, superExec{e.super}, f, d.id, 2, "date.due", dueTrigger("P0D", ""))
		}
	})
	if _, err := s.Sweep(asTenant(f.id)); err != nil {
		t.Fatal(err)
	}
	if n := starts(t, e, d.version, uuid.Nil) + starts(t, e, v2, uuid.Nil); n != 0 {
		t.Errorf("%d starts after the version changed, want 0", n)
	}
	if got := sweptThrough(t, e, f, d); got != "" {
		t.Errorf("swept_through %q, want unchanged", got)
	}
	sweep(t, e, f, at("2027-03-31"))
	if n := starts(t, e, v2, uuid.Nil); n != len(recs) {
		t.Errorf("%d starts under version 2, want %d", n, len(recs))
	}
}

// A record whose date changed after the page was read is not fired for the
// old date; a definition that is no longer a date trigger is not swept.
func TestRecordRecheckedUnderItsLock(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	r := create(t, e, f, map[string]any{"end_date": "2027-03-31"})
	s := sweeper(e, at("2027-03-31"), nil)
	datesweep.SetAfterPage(s, func(uuid.UUID) {
		update(t, e, f, r, map[string]any{"end_date": "2027-06-30"}, earlyClock, pipeline.SourceUser)
	})
	if _, err := s.Sweep(asTenant(f.id)); err != nil {
		t.Fatal(err)
	}
	if got := fired(t, e, r, d.id); len(got) != 0 {
		t.Errorf("fired %v for a date the record no longer has", got)
	}
	publishVersion(t, superExec{e.super}, f, d.id, 2, def.OnRecordUpdated, `{"on": "record.updated", "entity": "`+entityKey+`"}`)
	update(t, e, f, r, map[string]any{"end_date": "2027-03-31"}, earlyClock, pipeline.SourceUser)
	sweep(t, e, f, at("2027-04-01"))
	if got := fired(t, e, r, d.id); len(got) != 0 {
		t.Errorf("fired %v by a definition whose current version has no date trigger", got)
	}
}

// promote copies f's end_date values into px_ts_1, as the promote sweep
// would, with triggers off.
func promote(t *testing.T, e itEnv, f tenantFx) {
	t.Helper()
	ctx := context.Background()
	tx, err := e.super.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	for _, s := range []string{"SET LOCAL session_replication_role = replica",
		`UPDATE records r SET px_ts_1 = v.value FROM rfv_ts v
		WHERE v.tenant_id = r.tenant_id AND v.record_id = r.id AND v.field_id = $2 AND r.tenant_id = $1`} {
		var args []any
		if s[0] == 'U' {
			args = []any{f.id, f.field}
		}
		if _, err := tx.Exec(ctx, s, args...); err != nil {
			t.Fatal(err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

// A run the sweep starts has no starter, whoever set the date: the sweep begins
// a new cascade (ADR-024 D8, TICK-1946).
func TestTICK1946_SweepStartsWithNoStarters(t *testing.T) {
	e := migrated(t)
	f := newTenant(t, e, "UTC")
	d := publishDue(t, e, f, "P0D", "", nil)
	r := create(t, e, f, map[string]any{"title": "c"})
	update(t, e, f, r, map[string]any{"end_date": "2027-03-31"}, earlyClock, pipeline.SourceWorkflow)
	sweep(t, e, f, at("2027-03-31"))
	if n := starts(t, e, d.version, r); n != 1 {
		t.Fatalf("%d starts, want 1", n)
	}
	if n := count(t, e.super, `SELECT count(*) FROM workflow_ref WHERE tenant_id = $1 AND record_id = $2
		AND definition_version_id = $3 AND step_id IS NULL`, f.id, r, d.version); n != 1 {
		t.Errorf("%d runs that name their version and no step, want 1", n)
	}
	if n := count(t, e.super, `SELECT count(*) FROM workflow_ref WHERE tenant_id = $1 AND record_id = $2
		AND starter_version_ids = '{}' AND starter_step_ids = '{}'`, f.id, r); n != 1 {
		t.Errorf("%d runs with an empty chain of starters, want 1", n)
	}
}
