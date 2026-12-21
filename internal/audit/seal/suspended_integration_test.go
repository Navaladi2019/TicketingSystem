//go:build integration

package seal_test

import (
	"context"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/seal"
)

// CI-10, the sealing part (ADR-016 D6): audit sealing is exempt from the
// hold, so a suspended tenant's entries are sealed and its next run is
// booked.
func TestSealRunsForASuspendedTenant(t *testing.T) {
	e := migrated(t)
	tenant, o := lineage(t, e)
	writeEntries(t, e, tenant, 3)

	cfg := e.worker.Config()
	cfg.ConnConfig.User = "nava_onboard"
	cfg.ConnConfig.Password, _ = testPassword("nava_onboard")
	onboard, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer onboard.Close()
	if err := platformtest.SetTenantState(context.Background(), onboard, tenant, "suspended"); err != nil {
		t.Fatal(err)
	}

	if err := (&workflowRun{acts: &seal.Activities{Pool: e.worker}}).run(t, tenant, o); err != nil {
		t.Fatalf("audit.seal of a suspended tenant: %v", err)
	}
	if got := assertChain(t, e, tenant); got != 3 {
		t.Errorf("%d sealed, want 3", got)
	}
	nextOf(t, e, tenant, o)
}
