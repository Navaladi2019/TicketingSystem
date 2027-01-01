//go:build integration

package adkhost

import (
	"context"
	"testing"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

func (r *rig) tenantIs(state string) {
	r.T.Helper()
	if err := platformtest.SetTenantState(context.Background(), r.Pool("nava_onboard"), r.run.Tenant, state); err != nil {
		r.T.Fatal(err)
	}
}

// held waits until the run has asked n times in all whether the tenant is
// active.
func (r *rig) held(n int) {
	r.T.Helper()
	r.f.Await("the wait for the tenant", func() bool {
		waits := 0
		for _, e := range r.f.Events {
			if e.GetActivityTaskScheduledEventAttributes().GetActivityType().GetName() == interp.AwaitTenantActiveActivity {
				waits++
			}
		}
		return waits >= n
	})
}

// ADR-016 D6: a suspended tenant's agent asks no model and applies nothing. It
// goes on where it was once the tenant is active, and can still be stopped.
func TestSuspendedTenantHoldsItsAgent(t *testing.T) {
	db := aitest.Migrated(t)
	seed(db)

	r := newRig(t, db, step{}, propose("a"))
	t.Cleanup(func() { r.tenantIs("active") })
	r.tenantIs("suspended")
	r.start().held(1)
	if n := r.Count("SELECT count(*) FROM agent_run WHERE id = $1 AND status = 'starting'", r.run.ID); n != 1 || r.wire.count() != 0 {
		t.Errorf("the run began, or asked the model %d times, for a suspended tenant", r.wire.count())
	}
	r.tenantIs("active")
	r.f.AwaitTimer()
	r.tenantIs("suspended")
	r.decide(true)
	r.held(2)
	if n := r.Count("SELECT count(*) FROM agent_action WHERE run_id = $1 AND status = 'applied'", r.run.ID); n != 0 {
		t.Error("an accepted action ran for a suspended tenant")
	}
	r.tenantIs("active")
	r.ended(workerguard.ExitNext, 1)
	if n := r.scheduled(ApplyActivity); n != 1 {
		t.Errorf("Apply was scheduled %d times, want 1", n)
	}

	r = newRig(t, db, step{})
	r.tenantIs("suspended")
	r.start().held(1)
	r.stop()
	r.f.AwaitClose()
	if n := r.f.FailedTasks(); n != 0 || r.wire.count() != 0 {
		t.Errorf("%d failed tasks and %d model calls after the stop, want none\n%s", n, r.wire.count(), r.logs)
	}
}
