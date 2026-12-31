//go:build integration

package isolation

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/records/cascade"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// failedRunB1 is tenant B's seeded run that failed and can be retried.
const failedRunB1 = "0b000000-0000-4000-8000-0000000019b1"

// RetryClaimOwnTenantOnly claims the retry of tenant B's failed run (ADR-024 D9)
// by its id from tenant A, which must find no such run. The control: tenant B
// claims it. Both transactions roll back.
func (cl cluster) RetryClaimOwnTenantOnly(ctx context.Context) error {
	pool, err := cl.Pool("nava_app")
	if err != nil {
		return err
	}
	defer pool.Close()
	claim := func(tenant string) (c cascade.RetryClaim, err error) {
		err = tenancy.InTenantTx(ctx, pool, uuid.MustParse(tenant), func(tx pgx.Tx) error {
			var err error
			if c, err = cascade.ClaimRetryStart(ctx, tx, uuid.MustParse(failedRunB1)); err != nil {
				return err
			}
			return errRollback
		})
		if errors.Is(err, errRollback) {
			err = nil
		}
		return c, err
	}
	if c, err := claim(TenantA); !errors.Is(err, cascade.ErrRecordNotFound) || c.Claimed() {
		return fmt.Errorf("tenant A's claim of tenant B's run: claimed %v, %v; want %w", c.Claimed(), err, cascade.ErrRecordNotFound)
	}
	c, err := claim(TenantB)
	if err != nil {
		return fmt.Errorf("control, tenant B's claim: %w", err)
	}
	if !c.Claimed() || c.TenantID().String() != TenantB {
		return fmt.Errorf("control: tenant B's claim was claimed %v, tenant %s", c.Claimed(), c.TenantID())
	}
	return nil
}
