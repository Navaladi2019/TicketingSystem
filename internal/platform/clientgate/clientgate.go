// Package clientgate is the client gate of ADR-007 D2 and D3, contract C2 of
// PLAN-008 (TICK-813). It runs after authentication and before the rate
// limiter, and it only ever refuses: it never sets or changes the tenant.
//
//   - A client in the first-party list passes with no lookup.
//   - The portal's reserved id (identity.PortalClientID) passes only for an
//     external principal, with no lookup and share PortalShare; an external
//     principal with any other id, or another kind with that id, is 403
//     client_not_enabled (ADR-017 D16).
//   - Any other client, and an empty ClientID, needs an enabled
//     embedding_client row of the principal's tenant whose registry entry is
//     not retired, else 403 client_not_enabled. The gate fails closed
//     (ADR-007 I2): a realm client that is neither first-party nor
//     registered and enabled is refused even with the API audience.
//   - With an Origin header, the origin must be on the client's
//     allowed_origins, else 403 origin_not_allowed. A request with no Origin
//     (a server-side integration, curl) is not checked.
//
// The lookup reads the row on every request (no cache), so a disable or a
// retirement takes effect on the next request. This package is the only
// caller of embedding.WithClient (TestOnlyTheGateSetsTheClient).
package clientgate

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// PortalShare is the part of a tenant's request rate the portal's client id
// carries (ADR-017 D16).
const PortalShare = 0.5

// Row is what the gate reads for one client of one tenant.
type Row struct {
	// State is embedding_client.state of the tenant's row.
	State string
	// RegistryState is embedding_client_registry.state of the client.
	RegistryState  string
	AllowedOrigins []string
	Share          float64
}

// Store looks one client up in one tenant. Found is false when the tenant has
// no row for the client, or the client is not in the registry.
type Store interface {
	Lookup(ctx context.Context, tenant uuid.UUID, clientID string) (row Row, found bool, err error)
}

// LookupQuery is the SQL PGStore.Lookup runs: client $1, tenant $2. It is
// exported so the plan test (TestTick810ClientGateLookupUsesTheKey) runs
// EXPLAIN on the shipped query, not on a copy (TICK-1276).
const LookupQuery = `SELECT c.state, r.state, c.allowed_origins, c.rate_limit_share
FROM embedding_client c
JOIN embedding_client_registry r ON r.client_id = c.client_id
WHERE c.client_id = $1 AND c.tenant_id = $2`

// PGStore is the PostgreSQL Store: one read in InTenantTx, so RLS scopes the
// row to the tenant. The explicit tenant_id predicate is defence in depth on
// top of RLS; the key is (tenant_id, client_id), so it is still one index probe.
type PGStore struct{ Pool *pgxpool.Pool }

// Lookup implements Store.
func (s PGStore) Lookup(ctx context.Context, tenant uuid.UUID, clientID string) (Row, bool, error) {
	var row Row
	found := false
	err := tenancy.InTenantTx(ctx, s.Pool, tenant, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, LookupQuery, clientID, tenant).Scan(&row.State, &row.RegistryState, &row.AllowedOrigins, &row.Share)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		found = err == nil
		return err
	})
	return row, found, err
}

// Gate is the middleware.
type Gate struct {
	store      Store
	firstParty []string
	reg        *problem.Registry
	log        *slog.Logger
	seconds    metric.Float64Histogram
}

// New returns the gate. firstParty is NAVA_FIRST_PARTY_CLIENTS. All other
// arguments are required; an empty firstParty is allowed (every client is then
// looked up).
func New(store Store, firstParty []string, reg *problem.Registry, log *slog.Logger, mp metric.MeterProvider) (*Gate, error) {
	if store == nil || reg == nil || log == nil || mp == nil {
		return nil, errors.New("clientgate: store, registry, logger and meter provider are required")
	}
	h, err := mp.Meter("github.com/Navaladi2019/TicketingSystem/internal/platform/clientgate").Float64Histogram(
		"embedding_client_gate_seconds",
		metric.WithDescription("Duration of the embedding client gate's lookup (ADR-007 D2), by outcome: pass, refused or error. No tenant label."),
		metric.WithUnit("s"))
	if err != nil {
		return nil, err
	}
	return &Gate{store: store, firstParty: slices.Clone(firstParty), reg: reg, log: log, seconds: h}, nil
}

var errNoPrincipal = errors.New("clientgate: no resolved principal in the request context")

// Handler wraps next. It must run after the authentication middleware: a
// request with no principal is a wiring bug and gets 500.
func (g *Gate) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()
		p, ok := identity.FromContext(ctx)
		if !ok {
			g.reg.WriteError(w, r, g.log, problem.InternalError, errNoPrincipal, slog.String("route", r.Pattern))
			return
		}
		// ADR-017 D16: the portal's id passes only for an external caller, with
		// no lookup and half the tenant's rate; an external caller with any
		// other id, or any other caller with this one, is refused.
		if (p.Kind == identity.PrincipalKindExternal) != (p.ClientID == identity.PortalClientID) {
			g.refuse(ctx, r, problem.ClientNotEnabled, "client id does not fit the principal kind", p.ClientID)
			g.reg.Write(w, r, problem.ClientNotEnabled)
			return
		}
		if p.ClientID == identity.PortalClientID {
			next.ServeHTTP(w, r.WithContext(embedding.WithClient(ctx, embedding.Client{ClientID: p.ClientID, Share: PortalShare})))
			return
		}
		// An empty ClientID is never first-party: worker and system
		// principals have none, and they do not come through HTTP.
		if p.ClientID != "" && slices.Contains(g.firstParty, p.ClientID) {
			next.ServeHTTP(w, r)
			return
		}
		if p.ClientID == "" {
			g.refuse(ctx, r, problem.ClientNotEnabled, "no client id", "")
			g.reg.Write(w, r, problem.ClientNotEnabled)
			return
		}
		start := time.Now()
		row, found, err := g.store.Lookup(ctx, p.TenantID, p.ClientID)
		elapsed := time.Since(start).Seconds()
		record := func(outcome string) {
			g.seconds.Record(ctx, elapsed, metric.WithAttributes(attribute.String("outcome", outcome)))
		}
		if err != nil {
			record(OutcomeError)
			g.reg.WriteError(w, r, g.log, problem.InternalError, err, slog.String("route", r.Pattern))
			return
		}
		if !found || row.State != embedding.StateEnabled || row.RegistryState != embedding.RegistryStateActive {
			record(OutcomeRefused)
			g.refuse(ctx, r, problem.ClientNotEnabled, "client not enabled", p.ClientID)
			g.reg.Write(w, r, problem.ClientNotEnabled)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !slices.Contains(row.AllowedOrigins, origin) {
			record(OutcomeRefused)
			g.refuse(ctx, r, problem.OriginNotAllowed, "origin not allowed", p.ClientID)
			g.reg.Write(w, r, problem.OriginNotAllowed)
			return
		}
		record(OutcomePass)
		next.ServeHTTP(w, r.WithContext(embedding.WithClient(ctx, embedding.Client{ClientID: p.ClientID, Share: row.Share})))
	})
}

// Outcome values of the outcome label on embedding_client_gate_seconds.
const (
	OutcomePass    = "pass"
	OutcomeRefused = "refused"
	OutcomeError   = "error"
)

// maxClientIDLog bounds the logged client id: it is the token's azp claim,
// which is request input.
const maxClientIDLog = 255

// refuse logs a refusal; the caller writes the 403. The token's client id
// (azp, truncated to 255 characters) is logged so an operator can tell which
// client is refused; the Origin header stays out of the response and the log.
func (g *Gate) refuse(ctx context.Context, r *http.Request, code problem.Code, reason, clientID string) {
	attrs := []any{slog.String("code", string(code)), slog.String("reason", reason), slog.String("route", r.Pattern)}
	if clientID != "" {
		attrs = append(attrs, slog.String("client_id", truncateRunes(clientID, maxClientIDLog)))
	}
	g.log.InfoContext(ctx, "client gate refused", attrs...)
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
