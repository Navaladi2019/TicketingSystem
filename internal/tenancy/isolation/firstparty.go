package isolation

import (
	"context"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/server"
)

// suiteFirstParty is the first-party client of every suite token: the client
// gate (ADR-007 D2) refuses a request whose client is not first-party or an
// enabled embedding client, and the suite's tokens are the platform's own.
const suiteFirstParty = "nava-web"

type firstPartyResolver struct{ identity.IdentityResolver }

func (r firstPartyResolver) Resolve(ctx context.Context, raw string) (identity.Principal, error) {
	p, err := r.IdentityResolver.Resolve(ctx, raw)
	if err == nil {
		p.ClientID = suiteFirstParty
	}
	return p, err
}

// firstParty makes res's principals first-party and returns the option that
// names that client as first-party.
func firstParty(res identity.IdentityResolver) (identity.IdentityResolver, server.Option) {
	return firstPartyResolver{res}, server.WithFirstPartyClients([]string{suiteFirstParty})
}
