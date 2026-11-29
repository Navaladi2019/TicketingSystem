//go:build integration

package schemabackfill_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/schemabackfill"
)

// The Slot and Admitted activities on their own, through the probe (one
// attempt, no retry), against a real PostgreSQL: every branch the pool-wide
// cap (TICK-1208) depends on, including the ones a run reaches only after a
// crash.

// takeSlots holds slots 0..n-1 on a superuser connection of its own, as
// other jobs' Slots would, until the test ends.
func takeSlots(t *testing.T, e itEnv, n int) {
	t.Helper()
	ctx := context.Background()
	conn, err := e.super.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for k := range n {
		if _, err := conn.Exec(ctx, `SELECT pg_advisory_lock($1::int4, $2::int4)`, schemabackfill.SlotLockClass, k); err != nil {
			t.Fatal(err)
		}
	}
	t.Cleanup(func() {
		// Closing the session frees the locks; the connection never goes
		// back to the pool holding them.
		_ = conn.Hijack().Close(ctx)
		noSlotsHeld(t, e)
	})
}

// oneSlot is probe options with the cap at 1 and a fast beat.
func oneSlot(log *bytes.Buffer) probeOpts {
	return probeOpts{log: log, acts: func(a *schemabackfill.Activities) {
		a.Slots = 1
		a.SlotBeat = 50 * time.Millisecond
	}}
}

// The crash window AR-TICK-1208-01 accepts: a job already running whose
// holder died finds every slot taken. Slot fails, retryably, with a WARN
// line, and changes nothing.
func TestSlotOfARunningJobWithNoFreeSlotIsLost(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	for _, state := range []string{"filling", "running"} {
		t.Run(state, func(t *testing.T) {
			_, j := jobAt(t, e, state)
			takeSlots(t, e, 1)
			var log bytes.Buffer
			out, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(&log))
			if err == nil || noJob(err) || !strings.Contains(err.Error(), "lost its slot") {
				t.Fatalf("slot = %s, %v; want the retryable lost-slot error", out, err)
			}
			if !strings.Contains(log.String(), "running without a slot") {
				t.Errorf("no WARN line for a job running without a slot; log: %s", log.String())
			}
			if s := job(t, e, j); s.state != state {
				t.Errorf("state = %s, want %s unchanged", s.state, state)
			}
		})
	}
}

// A job that ended while it waited for a slot (a newer job superseded it)
// ends the workflow even with every slot taken; a pending one stays pending.
func TestSlotWithNoFreeSlot(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	takeSlots(t, e, 1)
	for _, state := range []string{"superseded", "done", "failed_records"} {
		t.Run(state, func(t *testing.T) {
			_, j := jobAt(t, e, state)
			out, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(nil))
			if err != nil || !strings.Contains(string(out), `"ended"`) {
				t.Fatalf("slot = %s, %v; want ended", out, err)
			}
		})
	}
	t.Run("pending", func(t *testing.T) {
		_, j := jobAt(t, e, "pending")
		out, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(nil))
		if err != nil || strings.Contains(string(out), `"ended"`) {
			t.Fatalf("slot = %s, %v; want an empty result (stay pending)", out, err)
		}
		if s := job(t, e, j); s.state != "pending" {
			t.Errorf("state = %s, want pending", s.state)
		}
	})
	t.Run("no row", func(t *testing.T) {
		_, j := jobAt(t, e, "pending")
		mustExec(t, e.super, `DELETE FROM schema_backfills WHERE tenant_id = $1`, j.Tenant)
		if _, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(nil)); !noJob(err) {
			t.Fatalf("slot with no row = %v, want ErrTypeNoJob", err)
		}
	})
}

// With a slot free: a job already over gives it back and ends; a missing
// row is ErrTypeNoJob from the admission; either way no slot stays held.
func TestSlotGivesTheSlotBackWhenNotAdmitted(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	_, j := jobAt(t, e, "superseded")
	out, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(nil))
	if err != nil || !strings.Contains(string(out), `"ended"`) {
		t.Fatalf("slot of an ended job = %s, %v; want ended", out, err)
	}
	noSlotsHeld(t, e)

	_, j = jobAt(t, e, "pending")
	mustExec(t, e.super, `DELETE FROM schema_backfills WHERE tenant_id = $1`, j.Tenant)
	if _, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(nil)); !noJob(err) {
		t.Fatalf("slot with no row = %v, want ErrTypeNoJob", err)
	}
	noSlotsHeld(t, e)
}

// holderPID waits up to 10 s for a session to hold slot 0 and returns its
// backend pid.
func holderPID(t *testing.T, e itEnv) int {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var pid int
		err := e.super.QueryRow(context.Background(), `SELECT pid FROM pg_locks WHERE locktype = 'advisory'
			AND classid = ($1::bigint)::oid AND objid = 0 AND objsubid = 2 AND granted`, schemabackfill.SlotLockClass).Scan(&pid)
		if err == nil {
			return pid
		}
		if !errors.Is(err, pgx.ErrNoRows) || time.Now().After(deadline) {
			t.Fatalf("no slot holder after 10 s: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// waitState waits up to 10 s for the job to reach state: a Slot takes its
// lock before its admission commits.
func waitState(t *testing.T, e itEnv, j schemabackfill.Job, state string) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for job(t, e, j).state != state {
		if time.Now().After(deadline) {
			t.Fatalf("job = %s after 10 s, want %s", job(t, e, j).state, state)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Why option A: a holder whose connection dies (a crashed worker, a killed
// backend) frees its slot. Slot returns the connection error, to be retried;
// pg_locks shows the slot free; and the next pending job takes it, is
// admitted, and gives it back by itself once its job is no longer active.
func TestSlotConnectionLostFreesTheSlot(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	_, ja := jobAt(t, e, "pending")
	errA := make(chan error, 1)
	go func() {
		_, err := runActivity(t, e, ja, schemabackfill.SlotActivity, oneSlot(nil))
		errA <- err
	}()
	pid := holderPID(t, e)
	waitState(t, e, ja, "filling")
	mustExec(t, e.super, `SELECT pg_terminate_backend($1)`, pid)
	err := <-errA
	if err == nil || noJob(err) || !strings.Contains(err.Error(), "slot connection") {
		t.Fatalf("slot after its backend was killed = %v, want the retryable connection error", err)
	}
	noSlotsHeld(t, e)

	_, jb := jobAt(t, e, "pending")
	errB := make(chan error, 1)
	go func() {
		_, err := runActivity(t, e, jb, schemabackfill.SlotActivity, oneSlot(nil))
		errB <- err
	}()
	holderPID(t, e)
	waitState(t, e, jb, "filling") // admitted after A's slot was freed
	setState(t, e, jb, "done")
	if err := <-errB; err != nil {
		t.Fatalf("slot of a job that ended while held = %v, want a clean release", err)
	}
	noSlotsHeld(t, e)
}

// A held slot whose job row disappears (the state read fails) lets go with
// ErrTypeNoJob.
func TestSlotLetsGoWhenTheJobRowIsGone(t *testing.T) {
	e := migrated(t)
	noSlotsHeld(t, e)
	_, j := jobAt(t, e, "pending")
	errc := make(chan error, 1)
	go func() {
		_, err := runActivity(t, e, j, schemabackfill.SlotActivity, oneSlot(nil))
		errc <- err
	}()
	holderPID(t, e)
	waitState(t, e, j, "filling")
	mustExec(t, e.super, `DELETE FROM schema_backfills WHERE tenant_id = $1`, j.Tenant)
	if err := <-errc; !noJob(err) {
		t.Fatalf("slot after its job row was deleted = %v, want ErrTypeNoJob", err)
	}
	noSlotsHeld(t, e)
}

// Admitted: filling and running are admitted, pending and ended are not, no
// row is ErrTypeNoJob.
func TestAdmitted(t *testing.T) {
	e := migrated(t)
	for state, want := range map[string]bool{"pending": false, "filling": true, "running": true, "done": false, "superseded": false} {
		t.Run(state, func(t *testing.T) {
			_, j := jobAt(t, e, state)
			out, err := runActivity(t, e, j, schemabackfill.AdmittedActivity, probeOpts{})
			if err != nil || strings.Contains(string(out), `"admitted"`) != want {
				t.Fatalf("admitted = %s, %v; want admitted %v", out, err, want)
			}
		})
	}
	_, j := jobAt(t, e, "running")
	mustExec(t, e.super, `DELETE FROM schema_backfills WHERE tenant_id = $1`, j.Tenant)
	if _, err := runActivity(t, e, j, schemabackfill.AdmittedActivity, probeOpts{}); !noJob(err) {
		t.Fatalf("admitted with no row = %v, want ErrTypeNoJob", err)
	}
}

// A Slot that cannot open its connection fails, to be retried, and takes
// nothing.
func TestSlotConnectFailureIsRetried(t *testing.T) {
	e := migrated(t)
	_, j := jobAt(t, e, "pending")
	cfg, err := pgxpool.ParseConfig("postgres://nava_worker@127.0.0.1:1/nava?connect_timeout=2")
	if err != nil {
		t.Fatal(err)
	}
	dead, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(dead.Close)
	o := oneSlot(nil)
	o.acts = func(a *schemabackfill.Activities) { a.SlotConn, a.Slots = dead.Config().ConnConfig.Copy(), 1 }
	_, err = runActivity(t, e, j, schemabackfill.SlotActivity, o)
	if err == nil || noJob(err) || !strings.Contains(err.Error(), "connect") {
		t.Fatalf("slot with no database = %v, want the retryable connect error", err)
	}
	if s := job(t, e, j); s.state != "pending" {
		t.Errorf("state = %s, want pending", s.state)
	}
}

// A Slot with no SlotConn fails and takes nothing: there is no fallback to
// the pool's path, which through PgBouncer is the transaction pool.
func TestSlotWithoutASlotConnectionFails(t *testing.T) {
	e := migrated(t)
	_, j := jobAt(t, e, "pending")
	o := oneSlot(nil)
	o.acts = func(a *schemabackfill.Activities) { a.SlotConn, a.Slots = nil, 1 }
	_, err := runActivity(t, e, j, schemabackfill.SlotActivity, o)
	if err == nil || noJob(err) || !strings.Contains(err.Error(), "no slot connection configured") {
		t.Fatalf("slot with no slot connection = %v, want the configuration error", err)
	}
	if s := job(t, e, j); s.state != "pending" {
		t.Errorf("state = %s, want pending", s.state)
	}
}
