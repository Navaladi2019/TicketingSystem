//go:build integration

// CI-17 (ADR-012 D11), the delivery side: signals numbered from
// workflow_ref.signal_seq reach their run first in, first out, whichever
// producer wrote them.

package relay

import (
	"context"
	"fmt"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// refOnlySignal stands in for a producer with no record (the AI producers of
// S38): in tx it locks only the run's workflow_ref, takes the next number and
// writes the signal row.
func (p *producer) refOnlySignal(ctx context.Context, tx pgx.Tx, run uuid.UUID) (uuid.UUID, error) {
	id := uuid.Must(uuid.NewV7())
	var seq int64
	if err := tx.QueryRow(ctx, `UPDATE workflow_ref SET signal_seq = signal_seq + 1
		WHERE tenant_id = $1 AND outbox_id = $2 AND closed_at IS NULL RETURNING signal_seq`, p.tenant, run).Scan(&seq); err != nil {
		return uuid.Nil, err
	}
	_, err := tx.Exec(ctx, `INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, causation_id)
		VALUES ($1, $2, 'approve', $3, $4, $5, $1)`, id, p.tenant, id.String(), "ticket.approval:"+run.String(), seq)
	return id, err
}

func (p *producer) inTx(fn func(ctx context.Context, tx pgx.Tx) error) {
	p.t.Helper()
	ctx := context.Background()
	if err := tenancy.InTenantTx(ctx, p.e.app, p.tenant, func(tx pgx.Tx) error { return fn(ctx, tx) }); err != nil {
		p.t.Fatal(err)
	}
}

func (p *producer) direct(run uuid.UUID) (id uuid.UUID) {
	p.t.Helper()
	p.inTx(func(ctx context.Context, tx pgx.Tx) (err error) {
		id, err = p.refOnlySignal(ctx, tx, run)
		return err
	})
	return id
}

// oldSignal is a signal as the release before signal_seq writes it: its
// number is the record's new version, and the counter is left alone.
func (p *producer) oldSignal(run uuid.UUID) uuid.UUID {
	p.t.Helper()
	id := uuid.Must(uuid.NewV7())
	mustExec(p.t, p.e.super, `WITH r AS (UPDATE records SET version = version + 1 WHERE tenant_id = $1 AND id = $2 RETURNING tenant_id, id, version),
		o AS (INSERT INTO outbox (id, tenant_id, kind, dedupe_key, target_key, target_seq, causation_id)
			SELECT $3::uuid, tenant_id, 'approve', $4, $5, version, $3::uuid FROM r)
		`+recordEntrySQL("update"), p.tenant, p.record, id, id.String(), "ticket.approval:"+run.String())
	return id
}

// wantDelivered claims and marks one row at a time until nothing is pending,
// and fails unless the rows came in the order want, with strictly rising
// numbers. A second row claimed beside the head is out of order.
func wantDelivered(t *testing.T, e env, want ...uuid.UUID) {
	t.Helper()
	r := newProbe(t, e.relay, Options{})
	var (
		got  []uuid.UUID
		last int64 = -1
	)
	for {
		cs, err := r.Claim(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(cs) == 0 {
			break
		}
		if len(cs) != 1 {
			t.Fatalf("%d rows of one run claimed at once, want 1: %+v", len(cs), cs)
		}
		if cs[0].TargetSeq <= last {
			t.Errorf("target_seq %d after %d", cs[0].TargetSeq, last)
		}
		last = cs[0].TargetSeq
		got = append(got, cs[0].ID)
		if err := r.MarkDispatched(context.Background(), cs[0]); err != nil {
			t.Fatal(err)
		}
	}
	if !slices.Equal(got, want) {
		t.Errorf("delivered %v, want %v", got, want)
	}
}

// Saves and a producer with no record share one sequence.
func TestCI17_SaveAndDirectSignalsAreFIFO(t *testing.T) {
	e := migrated(t)
	p := newProducer(t, e)
	run := p.start()
	wantDelivered(t, e, run, p.signal(), p.direct(run), p.direct(run), p.signal(), p.direct(run))
}

// A signal written right after its start, in the same transaction, waits for
// the start: the run exists when it arrives, so it is not marked dead. It goes
// through the real dispatcher.
func TestCI17_SignalRightAfterStartIsNotDead(t *testing.T) {
	for name, write := range map[string]func(p *producer, ctx context.Context, tx pgx.Tx, run uuid.UUID, version int64) error{
		"with no record": func(p *producer, ctx context.Context, tx pgx.Tx, run uuid.UUID, _ int64) error {
			_, err := p.refOnlySignal(ctx, tx, run)
			return err
		},
		"from the start's own save": func(p *producer, ctx context.Context, tx pgx.Tx, _ uuid.UUID, version int64) error {
			_, err := outbox.EnqueueAtVersion(ctx, tx, outbox.Entry{Kind: "approve", KindVersion: 1, DedupeKey: "same-save",
				RecordID: p.record, Target: outbox.TargetSignal{Kind: "ticket.approval", SignalName: "approve"},
				Causation: outbox.Causation{OriginID: uuid.New()}}, version)
			return err
		},
	} {
		t.Run(name, func(t *testing.T) {
			e := migrated(t)
			_, addr := startFrontend(t)
			p := newProducer(t, e)
			p.inTx(func(ctx context.Context, tx pgx.Tx) error {
				run, err := bumpAndEnqueue(ctx, tx, outbox.Entry{Kind: "ticket.approval", KindVersion: 1, DedupeKey: "start",
					RecordID: p.record, Target: outbox.TargetStart{Kind: "ticket.approval"},
					Causation: outbox.Causation{OriginID: uuid.New()}})
				if err != nil {
					return err
				}
				return write(p, ctx, tx, run, 1)
			})
			d, _, _ := dispatcherOn(t, e.relay, addr, Options{})
			for i := range 2 {
				if n, err := d.Poll(context.Background()); err != nil || n != 1 {
					t.Fatalf("poll %d claimed %d rows, %v; want 1", i+1, n, err)
				}
			}
			if n := count(t, e.super, "SELECT count(*) FROM outbox WHERE tenant_id = $1 AND dispatched_at IS NOT NULL AND dead_at IS NULL", p.tenant); n != 2 {
				t.Errorf("%d rows dispatched, want the start and the signal", n)
			}
		})
	}
}

// An open run as the migration leaves it: the counter at the record's
// version, with a record-era signal still pending. A new signal of either
// kind is delivered after it.
func TestCI17_SeededRunKeepsItsPendingSignalFirst(t *testing.T) {
	for _, kind := range []string{"direct", "save"} {
		t.Run(kind, func(t *testing.T) {
			e := migrated(t)
			p := newProducer(t, e)
			run := p.start()
			mustExec(t, e.super, "UPDATE outbox SET dispatched_at = now() WHERE id = $1", run)
			p.oldSignal(run)
			old := p.oldSignal(run)
			mustExec(t, e.super, "UPDATE outbox SET dispatched_at = now() WHERE tenant_id = $1 AND id <> $2 AND dispatched_at IS NULL", p.tenant, old)
			// The migration's seed.
			mustExec(t, e.super, `UPDATE workflow_ref w SET signal_seq = r.version FROM records r
				WHERE r.tenant_id = w.tenant_id AND r.id = w.record_id AND w.closed_at IS NULL AND w.tenant_id = $1`, p.tenant)
			next := p.signal
			if kind == "direct" {
				next = func() uuid.UUID { return p.direct(run) }
			}
			wantDelivered(t, e, old, next())
		})
	}
}

// The two releases side by side: a row written the old way between two new
// saves keeps its place and no number repeats.
func TestCI17_OldServiceBetweenTwoNewSaves(t *testing.T) {
	e := migrated(t)
	p := newProducer(t, e)
	run := p.start()
	want := []uuid.UUID{run, p.signal(), p.oldSignal(run), p.signal()}
	if n := count(t, e.super, "SELECT count(DISTINCT target_seq) FROM outbox WHERE tenant_id = $1", p.tenant); n != len(want) {
		t.Errorf("%d distinct numbers over %d rows: %s", n, len(want), fmt.Sprint(want))
	}
	wantDelivered(t, e, want...)
}
