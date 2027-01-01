package authz

import (
	"context"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/identity"
)

// PermAIRunsRead lets its holder read what AI agents said and did (ADR-012-A3
// P11). It opens no record and lifts no mask.
const PermAIRunsRead = "ai.runs.read"

// RequireAIPermission returns nil when perm is ai.runs.read and p is a tenant
// admin. Auditors don't have it, and neither audit permission implies it. An
// unknown perm denies (ErrForbidden); any other error is a store failure, and the
// caller answers 500.
func RequireAIPermission(ctx context.Context, tx pgx.Tx, p identity.Principal, perm string) error {
	if perm != PermAIRunsRead {
		return ErrForbidden
	}
	return RequireTenantAdminTx(ctx, tx, p)
}
