package server

import (
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/getkin/kin-openapi/openapi3"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
)

// externalMarker is the operation extension that opens an operation to
// outside users (ADR-017 D9). E1-6 lists the operations that carry it.
const externalMarker = "x-nava-external"

// externalPatterns returns the mux patterns ("GET /api/v1/me") of every
// operation of spec marked x-nava-external: true. Only the boolean true
// counts: any other value leaves the operation closed.
func externalPatterns(spec *openapi3.T) map[string]bool {
	out := map[string]bool{}
	for path, item := range spec.Paths.Map() {
		for method, op := range item.Operations() {
			if v, ok := op.Extensions[externalMarker].(bool); ok && v {
				out[strings.ToUpper(method)+" "+baseURL+path] = true
			}
		}
	}
	return out
}

// externalGate refuses an outside user (identity.PrincipalKindExternal) any
// route of the contract whose operation is not marked x-nava-external: 403
// external_not_allowed. It runs right after authentication, so the client
// gate, the limiter, idempotency, the validator and the handler never see a
// refused request, and nothing reads its body. A request with no route
// (Pattern empty) goes on to its 404 or 405. Staff (user) and integration
// principals pass. Every other kind (system, the empty kind, a kind this
// build does not know) is refused every route with 403 forbidden: only those
// three kinds come in over HTTP, so anything else is a resolver bug, and the
// gate fails closed rather than treat it as staff.
type externalGate struct {
	open    map[string]bool
	reg     *problem.Registry
	log     *slog.Logger
	refused metric.Int64Counter
}

func newExternalGate(spec *openapi3.T, reg *problem.Registry, log *slog.Logger, mp metric.MeterProvider) (*externalGate, error) {
	if spec == nil || reg == nil || log == nil || mp == nil {
		return nil, errors.New("server: the external gate needs a spec, a registry, a logger and a meter provider")
	}
	c, err := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/server").Int64Counter(
		"nava.external.refused",
		metric.WithDescription("Requests refused by the external gate (ADR-017 D9), by route: an outside user on an operation not open to them, or a principal of a kind that does not come in over HTTP. No tenant label."),
		metric.WithUnit("{request}"))
	if err != nil {
		return nil, err
	}
	return &externalGate{open: externalPatterns(spec), reg: reg, log: log, refused: c}, nil
}

func (g *externalGate) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p, ok := identity.FromContext(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		switch p.Kind {
		case identity.PrincipalKindUser, identity.PrincipalKindIntegration:
			next.ServeHTTP(w, r)
			return
		case identity.PrincipalKindExternal:
		default:
			g.refused.Add(r.Context(), 1, metric.WithAttributes(attribute.String("route", r.Pattern)))
			g.log.WarnContext(r.Context(), "principal of a kind that does not come in over HTTP refused",
				slog.String("route", r.Pattern), slog.String("kind", p.Kind), slog.String("tenant_id", p.TenantID.String()))
			g.reg.Write(w, r, problem.Forbidden)
			return
		}
		if r.Pattern == "" || g.open[r.Pattern] {
			next.ServeHTTP(w, r)
			return
		}
		g.refused.Add(r.Context(), 1, metric.WithAttributes(attribute.String("route", r.Pattern)))
		g.log.InfoContext(r.Context(), "outside user refused an operation not open to outside users",
			slog.String("route", r.Pattern), slog.String("tenant_id", p.TenantID.String()))
		g.reg.Write(w, r, problem.ExternalNotAllowed)
	})
}
