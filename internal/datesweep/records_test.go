package datesweep_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/recordports"
)

// The worker's adapter is the sweep's port (D-3-6 keeps the pipeline out of
// datesweep).
var _ datesweep.Records = recordports.DateSweepRecords{}

// A sweep with no Records port refuses before it opens a transaction: a
// nil Pool would panic otherwise.
func TestSweepNeedsARecordsPort(t *testing.T) {
	ctx := workerguard.ContextWithTenant(context.Background(), uuid.New())
	if _, err := (&datesweep.Sweeper{}).Sweep(ctx); !errors.Is(err, datesweep.ErrNoRecords) {
		t.Fatalf("Sweep with no Records = %v, want ErrNoRecords", err)
	}
}

// The pool-side entry points refuse a context with no guard tenant, and Book
// a non-positive interval, before they touch the pool (nil here).
func TestRefusedBeforeAnyTransaction(t *testing.T) {
	ctx := context.Background()
	if _, err := (&datesweep.Sweeper{Records: recordports.DateSweepRecords{}}).Sweep(ctx); !errors.Is(err, tenancy.ErrNoTenant) {
		t.Errorf("Sweep with no tenant = %v, want ErrNoTenant", err)
	}
	if err := datesweep.Book(ctx, nil, uuid.New()); !errors.Is(err, tenancy.ErrNoTenant) {
		t.Errorf("Book with no tenant = %v, want ErrNoTenant", err)
	}
	if _, _, err := datesweep.OldestCompleted(ctx, nil); !errors.Is(err, tenancy.ErrNoTenant) {
		t.Errorf("OldestCompleted with no tenant = %v, want ErrNoTenant", err)
	}
	tenantCtx := workerguard.ContextWithTenant(ctx, uuid.New())
	for _, d := range []time.Duration{0, -time.Minute} {
		if err := datesweep.Book(tenantCtx, nil, uuid.New(), datesweep.Every(d)); err == nil {
			t.Errorf("Book every %v = nil, want an error", d)
		}
	}
}
