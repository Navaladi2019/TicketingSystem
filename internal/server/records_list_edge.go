package server

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/platform/db"
)

// The edge phases of the data-filter histogram (TICK-1306). The request phase
// starts when ListRecords is entered and ends after its transaction; these
// time what lies outside it, for the same lists:
//   - serve: the whole tenant handler chain, from nava-core's first handler
//     to the response written (authentication, rate limit, request
//     validation, the list, encoding and writing);
//   - auth: the part before authentication finished (token checks and the
//     tenant and principal lookups);
//   - write: the part after ListRecords returned (encoding and writing the
//     body);
//   - acquire: the summed wait of every pool acquire in the request, auth's
//     included; not observed when no acquire was timed.
//
// serve - auth - write - request is the rate limiter, the validator and the
// router. What the client sees beyond serve is the network, PgBouncer's
// accept and the client itself.
const (
	phaseServe   = "serve"
	phaseAuth    = "auth"
	phaseWrite   = "write"
	phaseAcquire = "acquire"
)

// listEdge is one tenant request's edge timing. The list handler marks it
// watched; only then does the edge record anything. It lives on one request
// goroutine; acquire is atomic for the pool's sake.
type listEdge struct {
	start, authed, done time.Time
	watched, rowACL     bool
	noFilter            bool
	acquire             db.AcquireWait
}

type listEdgeKey struct{}

// listEdgeOf is ctx's edge, or nil outside withListEdge.
func listEdgeOf(ctx context.Context) *listEdge {
	e, _ := ctx.Value(listEdgeKey{}).(*listEdge)
	return e
}

// handled marks the list watched, with its row_acl and whether it has no
// filter at all (TICK-1310), as ListRecords returns.
func (e *listEdge) handled(rowACL, noFilter bool) {
	e.watched, e.rowACL, e.noFilter, e.done = true, rowACL, noFilter, time.Now()
}

// markAuthed notes the end of authentication; it goes right inside the
// authentication middleware, so it runs only for an authenticated request.
func markAuthed(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if e := listEdgeOf(r.Context()); e != nil {
			e.authed = time.Now()
		}
		next.ServeHTTP(w, r)
	})
}

// withListEdge times the tenant handler chain next and, for a watched list,
// records the edge phases.
func (h *handlers) withListEdge(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := &listEdge{start: time.Now()}
		ctx := db.WithAcquireWait(context.WithValue(r.Context(), listEdgeKey{}, e), &e.acquire)
		next.ServeHTTP(w, r.WithContext(ctx))
		if e.watched {
			h.observeListEdge(r.Context(), e, time.Now())
		}
	})
}

// observeListEdge records e's phases, the request having ended at end.
func (h *handlers) observeListEdge(ctx context.Context, e *listEdge, end time.Time) {
	hist := h.listHistogram(e.noFilter)
	if hist == nil {
		return
	}
	rec := func(phase string, d time.Duration) {
		hist.Record(ctx, d.Seconds(), metric.WithAttributes(
			attribute.String("row_acl", strconv.FormatBool(e.rowACL)), attribute.String("phase", phase)))
	}
	rec(phaseServe, end.Sub(e.start))
	if !e.authed.IsZero() {
		rec(phaseAuth, e.authed.Sub(e.start))
	}
	rec(phaseWrite, end.Sub(e.done))
	if d, n := e.acquire.Total(); n > 0 {
		rec(phaseAcquire, d)
	}
}
