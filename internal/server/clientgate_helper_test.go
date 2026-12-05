package server_test

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/telemetry"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// testFirstParty is the first-party client every test token carries. The
// client gate refuses an empty ClientID (ADR-007 I2), so a fake resolver must
// name a client. Tests of the gate itself build their handler with
// server.NewHandler directly.
const testFirstParty = "nava-web"

// withClient wraps a resolver and makes its principals first-party.
type withClient struct{ identity.IdentityResolver }

func (w withClient) Resolve(ctx context.Context, raw string) (identity.Principal, error) {
	p, err := w.IdentityResolver.Resolve(ctx, raw)
	if err == nil {
		p.ClientID = testFirstParty
	}
	return p, err
}

// newTestHandler is server.NewHandler with testFirstParty as the first-party
// client and the resolver wrapped to carry it.
func newTestHandler(log *slog.Logger, tel *telemetry.Telemetry, res identity.IdentityResolver, paths identity.GroupPathReader, opts ...server.Option) (http.Handler, error) {
	if res != nil {
		res = withClient{res}
	}
	return server.NewHandler(log, tel, res, paths, append(opts[:len(opts):len(opts)], server.WithFirstPartyClients([]string{testFirstParty}))...)
}
