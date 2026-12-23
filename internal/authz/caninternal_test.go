package authz

import (
	"context"
	"errors"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// ADR-017-E1 E1-6: an outside user never holds the work-note op, whatever a
// policy grants. The check refuses before it reads a policy, so no
// transaction is needed.
func TestCanInternalRefusesAnOutsideUser(t *testing.T) {
	p := identity.Principal{Kind: identity.PrincipalKindExternal}
	if err := (ACL{}).CanInternal(context.Background(), nil, p, "ticket", Row{}); !errors.Is(err, ErrForbidden) {
		t.Fatalf("CanInternal(external) = %v, want ErrForbidden", err)
	}
}
