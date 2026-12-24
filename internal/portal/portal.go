// Package portal is the sign-in API of outside users, served by nava-portal
// (ADR-017 D4, D10).
package portal

import (
	"context"
	"log/slog"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/mail"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/problem"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/portalcookie"
	"github.com/Navaladi2019/TicketingSystem/internal/portalhost"
)

// Mailer takes a mail to send later.
type Mailer interface {
	Enqueue(ctx context.Context, m mail.Message) bool
}

// Options configures the handler.
type Options struct {
	Pool           *pgxpool.Pool
	Hosts          portalhost.Rules
	SessionKey     portalcookie.Key
	CodeKey        CodeKey
	PuzzleBits     int
	NewCodesPerDay int
	Mail           Mailer
	Registry       *problem.Registry
	Log            *slog.Logger
	Telemetry      *telemetry.Telemetry
	Now            func() time.Time
}

// NewHandler returns the handler. Not built yet: every request is 501.
func NewHandler(Options) (http.Handler, error) {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNotImplemented) }), nil
}

// AssertRole is not built yet.
func AssertRole(context.Context, any) error { return nil }
