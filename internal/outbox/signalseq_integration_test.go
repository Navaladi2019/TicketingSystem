//go:build integration

// CI-17 (ADR-012 D11) and ADR-021 CI-16, the producers' side: every signal
// takes its number from its target's own workflow_ref.signal_seq. The delivery
// order is in internal/relay/signalseq_integration_test.go, the migrations and
// grants in internal/db/dbtest/signal_seq_test.go.

package outbox_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// refOnlySignal stands in for a producer with no record (the AI producers of
// S38): it locks only the workflow_ref, takes the next number and writes the
// signal row. It never touches records.
func refOnlySignal(ctx context.Context, tx pgx.Tx, tenant, ref uuid.UUID, kind string) (id uuid.UUID, seq int64, err error) {
	if err := tx.QueryRow(ctx, `UPDATE workflow_ref SET signal_seq = signal_seq + 1
		WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NULL RETURNING signal_seq`, tenant, ref).Scan(&seq); err != nil {
		return uuid.Nil, 0, err
	}
	id = uuid.Must(uuid.NewV7())
	_, err = tx.Exec(ctx, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, causation_id)
		VALUES ($1, $2, 'approve', $3, $4, $5, $1)`, id, tenant, "ref-only:"+id.String(), kind+":"+ref.String(), seq)
	return id, seq, err
}

func signalSeq(t *testing.T, conn *pgx.Conn, tenant, ref uuid.UUID) int64 {
	t.Helper()
	var n int64
	if err := conn.QueryRow(context.Background(),
		"SELECT signal_seq FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2", tenant, ref).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// openInterpreterRun is an open nava.interpreter run on record.
func openInterpreterRun(t *testing.T, conn *pgx.Conn, tenant, record, ref uuid.UUID) {
	t.Helper()
	mustExec(t, conn, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, $2, $3, $4)",
		tenant, ref, record, outbox.InterpreterKind)
}

func interpreterSignal(record uuid.UUID, dedupe string) outbox.Entry {
	return outbox.Entry{Kind: outbox.InterpreterSignalKind, KindVersion: outbox.InterpreterKindVersion, DedupeKey: dedupe,
		RecordID:  record,
		Target:    outbox.TargetSignal{Kind: outbox.InterpreterKind, SignalName: outbox.InterpreterSignalKind},
		Causation: depth0(), Payload: []byte(`{"signal":"` + uuid.NewString() + `"}`)}
}

// bump is the write pipeline's version bump, once per save.
func bump(ctx context.Context, tx pgx.Tx, record uuid.UUID) (int64, error) {
	var v int64
	err := tx.QueryRow(ctx, bumpSQL, record).Scan(&v)
	return v, err
}

// A start has number 0 and leaves its counter at 0, whatever the record's
// version; a save's signal then takes the version (the cut-over rule), and
// the counter follows it.
func TestCI17_StartIsZeroAndSignalsFollowTheCounter(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	tenant, record := uuid.New(), uuid.New()
	seedRecord(t, e.super, tenant, record)
	first, err := enqueue(ctx, e.app, tenant, start(record, "first")) // version 1
	if err != nil {
		t.Fatal(err)
	}
	second, err := enqueue(ctx, e.app, tenant, start(record, "second")) // version 2
	if err != nil {
		t.Fatal(err)
	}
	for _, id := range []uuid.UUID{first, second} {
		if seq, counter := outboxRow(t, e.super, tenant, id).targetSeq, signalSeq(t, e.super, tenant, id); seq != 0 || counter != 0 {
			t.Errorf("start: target_seq %d, signal_seq %d; want 0 and 0", seq, counter)
		}
	}
	mustExec(t, e.super, "UPDATE workflow_ref SET closed_at = now() WHERE tenant_id = $1 AND outbox_id = $2", tenant, first)

	sig, err := enqueue(ctx, e.app, tenant, signal(record, "v3")) // version 3
	if err != nil {
		t.Fatal(err)
	}
	if seq, counter := outboxRow(t, e.super, tenant, sig).targetSeq, signalSeq(t, e.super, tenant, second); seq != 3 || counter != 3 {
		t.Errorf("first signal: target_seq %d, signal_seq %d; want 3 and 3", seq, counter)
	}
	// Past the version, the counter alone decides.
	mustExec(t, e.super, "UPDATE workflow_ref SET signal_seq = 10 WHERE tenant_id = $1 AND outbox_id = $2", tenant, second)
	sig, err = enqueue(ctx, e.app, tenant, signal(record, "v4")) // version 4
	if err != nil {
		t.Fatal(err)
	}
	if seq := outboxRow(t, e.super, tenant, sig).targetSeq; seq != 11 {
		t.Errorf("signal with the counter at 10 and the record at 4: target_seq %d, want 11", seq)
	}
	// A repeat of a dedupe key takes no number.
	if _, err := enqueue(ctx, e.app, tenant, signal(record, "v4")); err != nil {
		t.Fatal(err)
	}
	if n := signalSeq(t, e.super, tenant, second); n != 11 {
		t.Errorf("signal_seq %d after a duplicate, want 11", n)
	}
}

// ADR-021 CI-16: two signals from one save to one run get different numbers,
// through EnqueueAtVersion and EnqueueSignal alike, as each producer role.
func TestCI16_TwoSignalsFromOneSaveGetDifferentNumbers(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	for _, p := range []struct {
		role string
		pool *pgxpool.Pool
	}{{"nava_app", e.app}, {"nava_worker", e.worker}} {
		t.Run(p.role, func(t *testing.T) {
			tenant, record, run := uuid.New(), uuid.New(), uuid.New()
			seedRecord(t, e.super, tenant, record)
			openInterpreterRun(t, e.super, tenant, record, run)
			var ids [3]uuid.UUID
			err := tenancy.InTenantTx(ctx, p.pool, tenant, func(tx pgx.Tx) error {
				v, err := bump(ctx, tx, record)
				if err != nil {
					return err
				}
				if ids[0], err = outbox.EnqueueSignal(ctx, tx, run, interpreterSignal(record, "one"), v); err != nil {
					return err
				}
				if ids[1], err = outbox.EnqueueSignal(ctx, tx, run, interpreterSignal(record, "two"), v); err != nil {
					return err
				}
				note := signal(record, "three")
				note.Target = outbox.TargetSignal{Kind: outbox.InterpreterKind, SignalName: "approve"}
				ids[2], err = outbox.EnqueueAtVersion(ctx, tx, note, v)
				return err
			})
			if err != nil {
				t.Fatal(err)
			}
			for i, id := range ids {
				if seq := outboxRow(t, e.super, tenant, id).targetSeq; seq != int64(i+1) {
					t.Errorf("signal %d: target_seq %d, want %d", i+1, seq, i+1)
				}
			}
		})
	}
}

// A producer that locks only the workflow_ref leaves the record alone: same
// version and same row version (ctid and xmin), so no 412 on a user's save.
func TestCI17_RefOnlyProducerLeavesTheRecordAlone(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	tenant, record := uuid.New(), uuid.New()
	seedRecord(t, e.super, tenant, record)
	run, err := enqueue(ctx, e.app, tenant, start(record, "start"))
	if err != nil {
		t.Fatal(err)
	}
	row := func() string {
		var s string
		if err := e.super.QueryRow(ctx, "SELECT ctid::text || ' ' || xmin::text || ' ' || r::text FROM records r WHERE tenant_id = $1 AND id = $2",
			tenant, record).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := row()
	if err := tenancy.InTenantTx(ctx, e.app, tenant, func(tx pgx.Tx) error {
		_, _, err := refOnlySignal(ctx, tx, tenant, run, approval)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if after := row(); after != before {
		t.Errorf("the record changed:\n before %s\n after  %s", before, after)
	}
}

// Two concurrent producers on one target never share a number: a save and a
// producer with no record race 50 times.
func TestCI17_ConcurrentProducersNeverShareANumber(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	tenant, record := uuid.New(), uuid.New()
	seedRecord(t, e.super, tenant, record)
	run, err := enqueue(ctx, e.app, tenant, start(record, "start"))
	if err != nil {
		t.Fatal(err)
	}
	const rounds = 50
	for i := range rounds {
		gate, errs := make(chan struct{}), make(chan error, 2)
		go func() {
			<-gate
			_, err := enqueue(ctx, e.app, tenant, signal(record, fmt.Sprintf("save-%d", i)))
			errs <- err
		}()
		go func() {
			<-gate
			errs <- tenancy.InTenantTx(ctx, e.worker, tenant, func(tx pgx.Tx) error {
				_, _, err := refOnlySignal(ctx, tx, tenant, run, approval)
				return err
			})
		}()
		close(gate)
		for range 2 {
			if err := <-errs; err != nil {
				t.Fatalf("round %d: %v", i, err)
			}
		}
	}
	if rows, distinct := count(t, e.super, "SELECT count(*) FROM outbox WHERE tenant_id = $1", tenant),
		count(t, e.super, "SELECT count(DISTINCT target_seq) FROM outbox WHERE tenant_id = $1", tenant); rows != 2*rounds+1 || distinct != rows {
		t.Errorf("%d rows with %d distinct numbers, want %d and as many", rows, distinct, 2*rounds+1)
	}
}

// waitForLock returns once n sessions of role wait on a lock.
func waitForLock(t *testing.T, conn *pgx.Conn, role string, n int) {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for count(t, conn, "SELECT count(*) FROM pg_stat_activity WHERE usename = $1 AND wait_event_type = 'Lock'", role) != n {
		if time.Now().After(deadline) {
			t.Fatalf("%s never had %d sessions waiting on a lock", role, n)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// The lock order is record, then workflow_ref. A save that already holds its
// record waits for a producer that holds only the workflow_ref; that one never
// asks for the record, so it commits and both finish, in number order.
func TestCI17_LockOrderDoesNotDeadlock(t *testing.T) {
	e := migrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tenant, record := uuid.New(), uuid.New()
	seedRecord(t, e.super, tenant, record)
	run, err := enqueue(ctx, e.app, tenant, start(record, "start"))
	if err != nil {
		t.Fatal(err)
	}

	recordHeld, refHeld := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	saved, direct := make(chan error, 1), make(chan error, 1)
	var savedID, directID uuid.UUID
	go func() {
		saved <- tenancy.InTenantTx(ctx, e.app, tenant, func(tx pgx.Tx) error {
			v, err := bump(ctx, tx, record)
			if err != nil {
				return err
			}
			close(recordHeld)
			<-refHeld
			savedID, err = outbox.EnqueueAtVersion(ctx, tx, signal(record, "save"), v)
			return err
		})
	}()
	go func() {
		direct <- tenancy.InTenantTx(ctx, e.worker, tenant, func(tx pgx.Tx) error {
			<-recordHeld
			var err error
			directID, _, err = refOnlySignal(ctx, tx, tenant, run, approval)
			close(refHeld)
			if err != nil {
				return err
			}
			<-release
			return nil
		})
	}()
	waitForLock(t, e.super, "nava_app", 1) // the save, on the workflow_ref
	close(release)
	if err := errors.Join(<-direct, <-saved); err != nil {
		t.Fatal(err)
	}
	if a, b := outboxRow(t, e.super, tenant, directID).targetSeq, outboxRow(t, e.super, tenant, savedID).targetSeq; a != 1 || b != 2 {
		t.Errorf("numbers %d and %d, want 1 (the ref-only producer) and 2 (the save)", a, b)
	}
}

// A run that closes while a save waits for its row is not signalled: the
// save gets ErrNoOpenWorkflow and no row, and may still commit.
func TestCI17_RunClosedWhileWaitingIsNotSignalled(t *testing.T) {
	e := migrated(t)
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	tenant, record, run := uuid.New(), uuid.New(), uuid.New()
	seedRecord(t, e.super, tenant, record)
	openInterpreterRun(t, e.super, tenant, record, run)

	refHeld, release := make(chan struct{}), make(chan struct{})
	closing := make(chan error, 1)
	go func() {
		closing <- tenancy.InTenantTx(ctx, e.worker, tenant, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, "UPDATE workflow_ref SET closed_at = now() WHERE tenant_id = $1 AND outbox_id = $2", tenant, run); err != nil {
				return err
			}
			close(refHeld)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
	}()
	select {
	case <-refHeld:
	case err := <-closing:
		t.Fatalf("close the run: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		done <- tenancy.InTenantTx(ctx, e.app, tenant, func(tx pgx.Tx) error {
			v, err := bump(ctx, tx, record)
			if err != nil {
				return err
			}
			if _, err := outbox.EnqueueSignal(ctx, tx, run, interpreterSignal(record, "late"), v); !errors.Is(err, outbox.ErrNoOpenWorkflow) {
				return fmt.Errorf("EnqueueSignal = %w, want ErrNoOpenWorkflow", err)
			}
			return nil
		})
	}()
	waitForLock(t, e.super, "nava_app", 1)
	close(release)
	if err := errors.Join(<-closing, <-done); err != nil {
		t.Fatal(err)
	}
	if n := count(t, e.super, "SELECT count(*) FROM outbox WHERE tenant_id = $1", tenant); n != 0 {
		t.Errorf("%d outbox rows, want 0", n)
	}
	if v := version(t, e.super, tenant, record); v != 1 {
		t.Errorf("version %d, want 1: the save itself goes ahead", v)
	}
}

// A producer in tenant A never moves tenant B's counter, not even where both
// tenants hold a record and a run of the same ids.
func TestCI17_SignalNumbersAreTheTenantsOwn(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	a, b, record, run := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for _, tenant := range []uuid.UUID{a, b} {
		seedRecord(t, e.super, tenant, record)
		openInterpreterRun(t, e.super, tenant, record, run)
	}
	for _, pool := range []*pgxpool.Pool{e.app, e.worker} {
		if err := tenancy.InTenantTx(ctx, pool, a, func(tx pgx.Tx) error {
			v, err := bump(ctx, tx, record)
			if err != nil {
				return err
			}
			if _, err := outbox.EnqueueSignal(ctx, tx, run, interpreterSignal(record, uuid.NewString()), v); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, "UPDATE workflow_ref SET signal_seq = 99 WHERE tenant_id = $1", b)
			if err == nil && tag.RowsAffected() != 0 {
				err = fmt.Errorf("tenant A moved %d of B's counters", tag.RowsAffected())
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if x, y := signalSeq(t, e.super, a, run), signalSeq(t, e.super, b, run); x != 2 || y != 0 {
		t.Errorf("signal_seq: A %d, B %d; want 2 and 0", x, y)
	}
}
