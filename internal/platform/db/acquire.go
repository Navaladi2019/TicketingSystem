package db

import (
	"context"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// AcquireWait sums the time the pool acquires of one context waited for a
// connection, and counts them (TICK-1306). A request puts one in its context
// with WithAcquireWait; every pool NewPool builds adds to it. The zero value
// is ready to use and safe for concurrent use.
type AcquireWait struct {
	n, ns atomic.Int64
}

// Total is the summed wait and the number of acquires.
func (w *AcquireWait) Total() (time.Duration, int) {
	return time.Duration(w.ns.Load()), int(w.n.Load())
}

// Add counts one acquire that waited d.
func (w *AcquireWait) Add(d time.Duration) {
	w.ns.Add(int64(d))
	w.n.Add(1)
}

type acquireWaitKey struct{}

type acquireStartKey struct{}

// WithAcquireWait returns ctx whose pool acquires add to w.
func WithAcquireWait(ctx context.Context, w *AcquireWait) context.Context {
	return context.WithValue(ctx, acquireWaitKey{}, w)
}

// AcquireWaitOf is the AcquireWait of ctx, or nil.
func AcquireWaitOf(ctx context.Context) *AcquireWait {
	w, _ := ctx.Value(acquireWaitKey{}).(*AcquireWait)
	return w
}

// acquireTimer is the pgxpool.AcquireTracer that feeds AcquireWait. It reads
// nothing but the clock: no SQL, no connection data.
type acquireTimer struct{}

var _ pgxpool.AcquireTracer = acquireTimer{}

func (acquireTimer) TraceAcquireStart(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireStartData) context.Context {
	if _, ok := ctx.Value(acquireWaitKey{}).(*AcquireWait); !ok {
		return ctx
	}
	return context.WithValue(ctx, acquireStartKey{}, time.Now())
}

func (acquireTimer) TraceAcquireEnd(ctx context.Context, _ *pgxpool.Pool, _ pgxpool.TraceAcquireEndData) {
	w, ok := ctx.Value(acquireWaitKey{}).(*AcquireWait)
	if !ok {
		return
	}
	start, ok := ctx.Value(acquireStartKey{}).(time.Time)
	if !ok {
		return
	}
	w.Add(time.Since(start))
}

// TraceQueryStart and TraceQueryEnd do nothing: multitracer.New takes only
// query tracers, and forwards the acquire calls to those that also time
// acquires.
func (acquireTimer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, _ pgx.TraceQueryStartData) context.Context {
	return ctx
}

func (acquireTimer) TraceQueryEnd(context.Context, *pgx.Conn, pgx.TraceQueryEndData) {}
