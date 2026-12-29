//go:build integration

// TICK-1883 (ADR-024 D5, PLAN-024 D-24-13) against a real PostgreSQL: what a
// sweep starts after workflowdefs.Store.SetEnabled switched a date.due
// workflow on again. The clock is the real one, because the switch compares
// the database's now() with switched_off_at; the tenant's date is never the
// UTC date.

package datesweep_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowdefs"
)

// zoneOffUTC is a zone whose date is not the UTC date for at least an hour
// from now.
func zoneOffUTC() string {
	if time.Now().UTC().Hour() >= 11 {
		return "Etc/GMT-14" // tomorrow, from 10:00 UTC
	}
	return "Etc/GMT+12" // yesterday, until noon UTC
}

func TestSwitchedOnAgainStartsOnlyWhatItShould(t *testing.T) {
	e := migrated(t)
	zone := zoneOffUTC()
	now := time.Now()
	today, err := datesweep.Today(now, zone)
	if err != nil {
		t.Fatal(err)
	}
	if utc, _ := datesweep.Today(now, "UTC"); utc.Equal(today) {
		t.Fatalf("%s has the UTC date", zone)
	}
	day := func(n int) string { return today.AddDate(0, 0, n).Format("2006-01-02") }
	// The first instant of the tenant's day.
	const midnight = `(SELECT date_trunc('day', now() AT TIME ZONE t.time_zone) AT TIME ZONE t.time_zone FROM tenants t WHERE t.id = workflow_definitions.tenant_id)`

	for _, tc := range []struct {
		name, offAt string
		swept       string         // swept_through when switched off; "" is an unswept include_already_due
		want        map[string]int // starts per due date, after today's and tomorrow's sweeps
	}{
		{"off and on within the tenant's day", midnight, day(-1), map[string]int{day(-1): 1, day(0): 1, day(1): 1}},
		{"across the tenant's midnight", midnight + ` - interval '1 millisecond'`, day(-1), map[string]int{day(-1): 0, day(0): 0, day(1): 1}},
		{"off for days", midnight + ` - interval '4 days'`, day(-4), map[string]int{day(-3): 0, day(-1): 0, day(0): 0, day(1): 1}},
		{"off for days, already due included and unswept", midnight + ` - interval '4 days'`, "", map[string]int{day(-40): 1, day(0): 1, day(1): 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTenant(t, e, zone)
			d := publishDue(t, e, f, "P0D", "", nil)
			if tc.swept != "" {
				mustExec(t, e.super, `UPDATE date_sweep_state SET sweep_from = $2::date, swept_through = $3::date WHERE definition_id = $1`, d.id, day(-30), tc.swept)
			}
			recs := map[string]uuid.UUID{}
			for due := range tc.want {
				recs[due] = create(t, e, f, map[string]any{"end_date": due})
			}
			switchOffAt(t, e, d.id, tc.offAt)
			sweep(t, e, f, now)
			if n := starts(t, e, d.version, uuid.Nil); n != 0 {
				t.Fatalf("%d starts while off", n)
			}
			if h := liveChains(t, e, f.id); h != 0 {
				t.Fatalf("%d live chains before the switch, want none", h)
			}

			if err := tenancy.InTenantTx(context.Background(), e.app, f.id, func(tx pgx.Tx) error {
				var key string
				if err := tx.QueryRow(context.Background(), `SELECT key FROM workflow_definitions WHERE id = $1`, d.id).Scan(&key); err != nil {
					return err
				}
				changed, err := workflowdefs.Store{}.SetEnabled(context.Background(), tx, f.id, key, true, f.principal.PrincipalID)
				if err == nil && !changed {
					t.Error("switching on changed nothing")
				}
				return err
			}); err != nil {
				t.Fatal(err)
			}
			if h := liveChains(t, e, f.id); h != 1 {
				t.Errorf("%d live chains after the switch, want 1", h)
			}
			for range 2 { // the second sweep of a day starts nothing again
				sweep(t, e, f, now)
			}
			if n := starts(t, e, d.version, recs[day(1)]); n != 0 {
				t.Errorf("the record due tomorrow started today")
			}
			sweep(t, e, f, now.AddDate(0, 0, 1))
			for due, want := range tc.want {
				if n := starts(t, e, d.version, recs[due]); n != want {
					t.Errorf("due %s (today is %s): %d starts, want %d", due, day(0), n, want)
				}
			}
		})
	}
}

// liveChains is 1 while the tenant has a booked sweep.
func liveChains(t *testing.T, e itEnv, tenant uuid.UUID) int {
	t.Helper()
	return count(t, e.super, `SELECT count(*) FROM date_sweep_head WHERE tenant_id = $1 AND next_outbox_id IS NOT NULL`, tenant)
}
