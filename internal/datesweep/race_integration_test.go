//go:build integration

package datesweep_test

import (
	"context"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/records/pipeline"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// CI-10, the race (TICK-1581): a save writes a due date, which starts the
// workflow itself, and still holds the record's lock when a sweep that read
// the record before the save reaches it. The sweep waits for the save to
// commit, and the record starts once, for the date the save left.
//
//   - another due date: the sweep's page has the old date. Fired without the
//     record lock, the sweep starts the old date as well: two starts.
//   - the same due date, cleared and set again in the save: the sweep finds
//     the save's fired row. Without Fire's fired-row check it runs into the
//     primary key, and the record counts as failed.
func TestCI10SaveHoldsTheRecordLockWhileASweepReachesIt(t *testing.T) {
	e := migrated(t)
	now := at("2027-03-31")
	for _, tc := range []struct {
		name  string
		old   string   // the unfired due date the sweep's page reads
		saves []string // the dates the save's transaction writes, in turn
	}{
		{"another due date", "2027-03-30", []string{"2027-03-31"}},
		{"the same due date", "2027-03-31", []string{"2028-03-31", "2027-03-31"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newTenant(t, e, "UTC")
			d := publishDue(t, e, f, "P0D", "", nil)
			r := create(t, e, f, map[string]any{"end_date": tc.old})

			// The save runs once the sweep has read its page, and stays open
			// until the sweep waits for the record or has gone past it.
			held, release := make(chan int, 1), make(chan struct{})
			releaseOnce := sync.OnceFunc(func() { close(release) })
			saved := make(chan error, 1)
			var saving sync.WaitGroup
			defer saving.Wait()
			defer releaseOnce()
			save := func() {
				defer close(held)
				saved <- tenancy.InTenantTx(context.Background(), e.app, f.id, func(tx pgx.Tx) error {
					version := recordVersionIn(t, tx, r)
					for _, date := range tc.saves {
						res, err := newPipeline(e, func() time.Time { return now }).Write(context.Background(), tx, pipeline.Command{
							Op: pipeline.OpUpdate, EntityKey: entityKey, RecordID: r, ExpectedVersion: version,
							Data: map[string]any{"end_date": date}, Actor: f.principal, Source: pipeline.SourceUser})
						if err != nil {
							return err
						}
						version = res.Version
					}
					var pid int
					if err := tx.QueryRow(context.Background(), "SELECT pg_backend_pid()").Scan(&pid); err != nil {
						return err
					}
					held <- pid
					<-release
					return nil
				})
			}

			s := sweeper(e, now, nil)
			pid := 0
			datesweep.SetAfterPage(s, func(uuid.UUID) {
				if pid == 0 {
					saving.Go(save)
					pid = <-held // 0 when the save failed
				}
			})
			type outcome struct {
				res datesweep.Result
				err error
			}
			swept := make(chan outcome, 1)
			reached := make(chan int, 1)
			datesweep.SetFailRecord(s, func(uuid.UUID) error { reached <- pid; return nil })
			saving.Go(func() {
				res, err := s.Sweep(asTenant(f.id))
				swept <- outcome{res, err}
			})

			var got *outcome
			waited := false
			select {
			case o := <-swept:
				got = &o
			case holder := <-reached:
				if holder == 0 {
					break
				}
				deadline := time.After(30 * time.Second)
				poll := time.NewTicker(20 * time.Millisecond)
				defer poll.Stop()
				for got == nil && !waited {
					select {
					case o := <-swept:
						got = &o
					case <-poll.C:
						waited = count(t, e.super, `SELECT count(*) FROM pg_stat_activity
							WHERE usename = 'nava_worker' AND $1 = ANY (pg_blocking_pids(pid))`, holder) > 0
					case <-deadline:
						t.Fatal("the sweep neither waited for the record nor ended")
					}
				}
			}
			releaseOnce()
			if err := <-saved; err != nil {
				t.Fatalf("save: %v", err)
			}
			if got == nil {
				o := <-swept
				got = &o
			}
			if got.err != nil {
				t.Fatalf("sweep: %v", got.err)
			}
			if !waited {
				t.Error("the sweep did not wait for the save's record lock")
			}
			want := []string{tc.saves[len(tc.saves)-1] + " started"}
			if rows := fired(t, e, r, d.id); !slices.Equal(rows, want) {
				t.Errorf("fired %v, want %v", rows, want)
			}
			if n := starts(t, e, d.version, r); n != 1 {
				t.Errorf("%d starts, want 1", n)
			}
			if got.res.Started != 0 || got.res.Failed != 0 {
				t.Errorf("the sweep started %d and failed %d records, want 0 and 0: the save started it", got.res.Started, got.res.Failed)
			}

			// The next sweep finds nothing left to do.
			if res := sweep(t, e, f, now); res.Started != 0 || res.Failed != 0 {
				t.Errorf("the next sweep: %+v, want nothing started or failed", res)
			}
			if n := starts(t, e, d.version, r); n != 1 {
				t.Errorf("%d starts after the next sweep, want 1", n)
			}
		})
	}
}

// recordVersionIn is the record's version as tx sees it.
func recordVersionIn(t *testing.T, tx pgx.Tx, id uuid.UUID) int64 {
	t.Helper()
	var v int64
	if err := tx.QueryRow(context.Background(), `SELECT version FROM records WHERE id = $1`, id).Scan(&v); err != nil {
		t.Errorf("read version: %v", err)
	}
	return v
}
