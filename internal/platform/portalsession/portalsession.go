// Package portalsession lets outside users into nava-core (ADR-017 D5 to D7).
// Front decides what a tenant's portal address serves; Middleware checks the
// session cookie on every request there. It takes the place of the bearer-token
// authentication, which never runs on a portal address, as this never runs on
// a staff address.
//
// Checks go from cheap to dear: the network-address ceiling, the shape of the
// request, the cookie's signature, the cookie's own ceiling, and only then the
// database. So a flood with forged cookies runs no query.
//
// This is the only code that gives a principal the client id
// identity.PortalClientID, an identity id or a sign-in method. The limits live
// in this process, so N replicas allow N times as much (RR8).
package portalsession

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"net/http"
	"net/netip"
	"path"
	"strconv"
	"strings"
	"time"

	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/trace"

	"github.com/Navaladi2019/TicketingSystem/internal/guestcode"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/ratelimit"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
)

// The limits of ADR-017 D18 (RFC-039 section 7).
const (
	networkPerSecond = 20
	networkBurst     = 20
	cookiePerSecond  = 10
	cookieBurst      = 20
)

// retryAfterError is the Retry-After, in seconds, of a 503: the check wrote
// nothing, so the request can be sent again at once.
const retryAfterError = "2"

// Config is the operator's settings. With no Rules.Domain there is no portal
// address, so outside access is off.
type Config struct {
	Rules   portalhost.Rules
	Key     portalcookie.Key // NAVA_PORTAL_SESSION_KEY
	CodeKey guestcode.Key    // NAVA_PORTAL_CODE_KEY
}

// Enabled reports whether this installation has portal addresses.
func (c Config) Enabled() bool { return c.Rules.Domain != "" }

// Checker holds the two handlers and their limits.
type Checker struct {
	cfg      Config
	store    Store
	reg      *problem.Registry
	log      *slog.Logger
	requests metric.Int64Counter
	networks *ratelimit.Keyed[netip.Prefix]
	cookies  *ratelimit.Keyed[portalcookie.Token]
}

// New returns a Checker. now is the limits' clock and may be nil (time.Now).
func New(cfg Config, store Store, reg *problem.Registry, log *slog.Logger, mp metric.MeterProvider, now func() time.Time) (*Checker, error) {
	if !cfg.Enabled() || cfg.Key.IsZero() || store == nil || reg == nil || log == nil || mp == nil {
		return nil, errors.New("portalsession: a portal domain, a session key, a store, a registry, a logger and a meter provider are required")
	}
	c, err := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/platform/portalsession").Int64Counter(
		"nava.portal.requests",
		metric.WithDescription("Requests on portal addresses by result: ok, redirect, a problem code, or error. No tenant label."),
		metric.WithUnit("{request}"))
	if err != nil {
		return nil, err
	}
	return &Checker{
		cfg: cfg, store: store, reg: reg, log: log, requests: c,
		networks: ratelimit.NewKeyed[netip.Prefix](networkPerSecond, networkBurst, now),
		cookies:  ratelimit.NewKeyed[portalcookie.Token](cookiePerSecond, cookieBurst, now),
	}, nil
}

type (
	hostKey    struct{}
	networkKey struct{}
)

// Network is the network a request to a portal address came from, as Front
// worked it out. ok is false when the request did not come through Front.
func Network(ctx context.Context) (network netip.Prefix, ok bool) {
	network, ok = ctx.Value(networkKey{}).(netip.Prefix)
	return network, ok
}

// Front sends requests on a portal address to api, which must be behind
// Middleware, and every other request to staff untouched. On a portal address
// it serves /api/v1/* but not the operator's routes, redirects GET / to the
// portal's pages, and answers 404 to the rest: our proxy sends /portal to
// nava-portal. A portal host named by a peer that is not our proxy is 404.
func (c *Checker) Front(api, staff http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, portal := c.cfg.Rules.Host(r)
		if !portal {
			staff.ServeHTTP(w, r)
			return
		}
		network, trusted := c.cfg.Rules.Client(r)
		if !trusted {
			c.log.WarnContext(r.Context(), "portal address named by a peer outside NAVA_TRUSTED_PROXIES")
			c.count(r.Context(), string(problem.NotFound))
			c.reg.Write(w, r, problem.NotFound)
			return
		}
		if d := c.networks.Allow(network); !d.Allowed {
			c.limited(w, r, d)
			return
		}
		// The router matches the path undecoded, so with an encoded ".." it can
		// pick another route than the cleaned path shows. No route needs a dot
		// segment.
		if hasDotSegment(r.URL.Path) {
			c.count(r.Context(), string(problem.NotFound))
			c.reg.Write(w, r, problem.NotFound)
			return
		}
		// Path is already decoded once; cleaning it too means that "//" or an
		// encoded slash cannot spell the operator's prefix another way.
		switch p := path.Clean("/" + r.URL.Path); {
		case p == "/" && (r.Method == http.MethodGet || r.Method == http.MethodHead):
			c.count(r.Context(), "redirect")
			w.Header().Set("Location", "/portal/")
			w.WriteHeader(http.StatusFound)
		case strings.HasPrefix(p, "/api/v1/") && p != "/api/v1/operator" && !strings.HasPrefix(p, "/api/v1/operator/"):
			// The access log, the span and the metrics read the route from r,
			// not from the copy (httpobs). Deferred, so a panic keeps it too.
			inner := r.WithContext(context.WithValue(context.WithValue(r.Context(), hostKey{}, host), networkKey{}, network))
			defer func() { r.Pattern = inner.Pattern }()
			api.ServeHTTP(w, inner)
		default:
			c.count(r.Context(), string(problem.NotFound))
			c.reg.Write(w, r, problem.NotFound)
		}
	})
}

func hasDotSegment(p string) bool {
	for s := range strings.SplitSeq(p, "/") {
		if s == "." || s == ".." {
			return true
		}
	}
	return false
}

// Middleware checks the session cookie of a request that Front passed on and
// puts its outside user in the request context. A request that did not come
// through Front has no host, and is refused.
func (c *Checker) Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		host, _ := ctx.Value(hostKey{}).(string)
		cookies := r.CookiesNamed(portalcookie.Name)
		if len(cookies) > 0 && len(r.Header.Values("Authorization")) > 0 {
			c.unauthenticated(ctx, "cookie and Authorization header")
			c.count(r.Context(), string(problem.Forbidden))
			c.reg.Write(w, r, problem.Forbidden)
			return
		}
		if r.Method != http.MethodGet && r.Method != http.MethodHead && !c.cfg.Rules.SameOrigin(r, host) {
			c.unauthenticated(ctx, "Origin is not this address")
			c.count(r.Context(), string(problem.OriginNotAllowed))
			c.reg.Write(w, r, problem.OriginNotAllowed)
			return
		}
		if host == "" || len(cookies) != 1 {
			c.unauthenticated(ctx, "no single session cookie")
			c.count(r.Context(), string(problem.InvalidToken))
			c.reg.Write(w, r, problem.InvalidToken)
			return
		}
		tok, ok := c.cfg.Key.Parse(cookies[0].Value)
		if !ok {
			c.unauthenticated(ctx, "bad signature")
			c.count(r.Context(), string(problem.InvalidToken))
			c.reg.Write(w, r, problem.InvalidToken)
			return
		}
		if d := c.cookies.Allow(tok); !d.Allowed {
			c.limited(w, r, d)
			return
		}
		s, why, found, err := c.store.Check(ctx, tok, host)
		if err != nil {
			c.count(ctx, "error")
			w.Header().Set("Retry-After", retryAfterError)
			c.reg.WriteError(w, r, c.log, problem.RetryLater, err, slog.String("route", r.Pattern))
			return
		}
		if !found {
			why = "no such session"
		}
		if why != "" {
			// The signature held, so the tenant in the cookie is one we wrote.
			c.unauthenticated(ctx, why, slog.String("tenant_id", tok.TenantID.String()))
			c.count(r.Context(), string(problem.InvalidToken))
			c.reg.Write(w, r, problem.InvalidToken)
			return
		}
		c.count(ctx, "ok")
		trace.SpanFromContext(ctx).SetAttributes(telemetry.TenantIDKey.String(s.TenantID.String()))
		next.ServeHTTP(w, r.WithContext(identity.NewContext(ctx, identity.Principal{
			TenantID:           s.TenantID,
			PrincipalID:        s.PrincipalID,
			Kind:               identity.PrincipalKindExternal,
			ClientID:           identity.PortalClientID,
			ExternalIdentityID: s.IdentityID,
			ExternalMethod:     s.Method,
			GuestTicket:        s.GuestTicket,
		})))
	})
}

func (c *Checker) count(ctx context.Context, result string) {
	c.requests.Add(ctx, 1, metric.WithAttributes(attribute.String("result", result)))
}

func (c *Checker) limited(w http.ResponseWriter, r *http.Request, d ratelimit.Decision) {
	w.Header().Set("Retry-After", strconv.Itoa(max(1, int(math.Ceil(d.RetryAfter.Seconds())))))
	c.count(r.Context(), string(problem.RateLimited))
	c.reg.Write(w, r, problem.RateLimited)
}

// unauthenticated logs a refusal by a fixed reason, never the cookie or a header.
func (c *Checker) unauthenticated(ctx context.Context, reason string, attrs ...any) {
	c.log.InfoContext(ctx, "portal session refused", append(attrs, slog.String("reason", reason))...)
}
