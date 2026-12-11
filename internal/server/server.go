// Package server assembles the nava-core public API handler and server. The
// admin listener (/metrics, /healthz, /readyz) lives in internal/platform/telemetry,
// shared by every binary. Later tasks add their routes here (the /api/v1
// surface from T20).
package server

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/consolebundle"
	"github.com/Navaladi2019/TicketingSystem/internal/embedbundle"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/config"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/httpobs"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
)

// NewHandler returns the public root handler, served on NAVA_HTTP_ADDR. It
// serves /api/v1/* only: /metrics, /healthz and /readyz live on the admin
// listener (telemetry.NewAdminHandler). Every contract operation authenticates
// through resolver (internal/platform/auth); GET /api/v1/me reads the caller's
// group paths through paths, which may be nil only with OperatorOnly.
func NewHandler(log *slog.Logger, tel *telemetry.Telemetry, resolver identity.IdentityResolver, paths identity.GroupPathReader, opts ...Option) (http.Handler, error) {
	var o options
	for _, f := range opts {
		f(&o)
	}
	if paths == nil && !o.operatorOnly {
		return nil, errors.New("server: paths is nil; only an OperatorOnly handler may omit it")
	}
	mux := http.NewServeMux()
	h, err := newAPI(log, tel, resolver, paths, mux, o)
	if err != nil {
		return nil, err
	}
	if o.embedBundle != nil && !o.operatorOnly {
		// The widget bundle is a public static file (ADR-007 D7): it never
		// enters /api/v1, authn, the client gate or the rate limiter.
		// Dispatch on the escaped path, not a ServeMux: a mux would clean and
		// redirect /api/v1//me before CORS and authn see it (contract C2).
		api, bundle := h, o.embedBundle
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if embedbundle.Owns(r.URL.EscapedPath()) {
				r.Pattern = embedbundle.Route(r.URL.EscapedPath()) // the access log's route (httpobs): one fixed label per major version
				bundle.ServeHTTP(w, r)
				return
			}
			api.ServeHTTP(w, r)
		})
	}
	if o.console != nil && !o.operatorOnly {
		// The console owns every path the API does not (ADR-013 D4). Reserved
		// prefixes stay with the API handler, so its 404 is never index.html.
		api, console := h, o.console
		h = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if consolebundle.IsReserved(r.URL.Path) || consolebundle.IsReserved(r.URL.EscapedPath()) {
				api.ServeHTTP(w, r)
				return
			}
			r.Pattern = "/" // the access log's route (httpobs)
			console.ServeHTTP(w, r)
		})
	}
	return httpobs.Middleware(log, tel, h), nil
}

// WithConsole serves the browser console (consolebundle.Handler) at every
// path the API, the widget bundle, health and metrics do not own. Without it
// those paths answer 404 like any unknown one.
func WithConsole(c http.Handler) Option { return func(o *options) { o.console = c } }

// WithEmbedBundle serves the widget bundle (embedbundle.Handler) under
// /embed/v1/. Without it the path answers 404 like any unknown one.
func WithEmbedBundle(b http.Handler) Option { return func(o *options) { o.embedBundle = b } }

// WithRateLimit sets the per-tenant limit. Without it the ratelimit defaults
// apply.
func WithRateLimit(c config.RateLimit) Option { return func(o *options) { o.rate = c } }

// WithLimiter replaces the in-memory limiter, for a shared store or a test.
func WithLimiter(l ratelimit.Limiter) Option { return func(o *options) { o.shared = l } }

func (o options) limiter() ratelimit.Limiter {
	if o.shared != nil {
		return o.shared
	}
	return ratelimit.NewMemory(ratelimit.Config{Rate: o.rate.Rate, Burst: o.rate.Burst, IdleTTL: o.rate.IdleTTL}, nil)
}

// New returns an *http.Server on addr with every timeout set from cfg.
func New(addr string, cfg config.HTTP, h http.Handler, log *slog.Logger) *http.Server {
	return &http.Server{
		Addr:              addr,
		Handler:           h,
		ReadHeaderTimeout: cfg.ReadHeaderTimeout,
		ReadTimeout:       cfg.ReadTimeout,
		WriteTimeout:      cfg.WriteTimeout,
		IdleTimeout:       cfg.IdleTimeout,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelWarn),
	}
}
