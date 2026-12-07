package db

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	metricnoop "go.opentelemetry.io/otel/metric/noop"
	tracenoop "go.opentelemetry.io/otel/trace/noop"
)

// TICK-1306: a context carrying an AcquireWait sums every pool acquire's wait,
// errors included; a context without one is left alone.
func TestAcquireWaitSumsAcquires(t *testing.T) {
	var w AcquireWait
	ctx := WithAcquireWait(t.Context(), &w)
	var tr acquireTimer
	for _, err := range []error{nil, errors.New("pool closed")} {
		c := tr.TraceAcquireStart(ctx, nil, pgxpool.TraceAcquireStartData{})
		time.Sleep(2 * time.Millisecond)
		tr.TraceAcquireEnd(c, nil, pgxpool.TraceAcquireEndData{Err: err})
	}
	d, n := w.Total()
	if n != 2 {
		t.Errorf("%d acquires, want 2", n)
	}
	if d < 4*time.Millisecond {
		t.Errorf("wait %v, want at least 4ms", d)
	}
}

func TestAcquireWaitAbsent(t *testing.T) {
	var tr acquireTimer
	ctx := context.Background()
	c := tr.TraceAcquireStart(ctx, nil, pgxpool.TraceAcquireStartData{})
	if c != ctx {
		t.Error("TraceAcquireStart changed a context with no AcquireWait")
	}
	tr.TraceAcquireEnd(c, nil, pgxpool.TraceAcquireEndData{}) // must not panic
	var w AcquireWait
	if d, n := w.Total(); d != 0 || n != 0 {
		t.Errorf("zero AcquireWait = %v, %d", d, n)
	}
}

// The pool NewPool builds runs the acquire timer: pgxpool finds it only when
// the connection tracer itself implements pgxpool.AcquireTracer.
func TestNewPoolTracerTimesAcquires(t *testing.T) {
	tr := poolTracer(tracenoop.NewTracerProvider(), metricnoop.NewMeterProvider())
	at, ok := tr.(pgxpool.AcquireTracer)
	if !ok {
		t.Fatal("the pool tracer is not a pgxpool.AcquireTracer")
	}
	var w AcquireWait
	c := at.TraceAcquireStart(WithAcquireWait(t.Context(), &w), nil, pgxpool.TraceAcquireStartData{})
	at.TraceAcquireEnd(c, nil, pgxpool.TraceAcquireEndData{})
	if _, n := w.Total(); n != 1 {
		t.Errorf("%d acquires through the pool tracer, want 1", n)
	}
}
