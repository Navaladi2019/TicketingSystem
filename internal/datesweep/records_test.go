package datesweep_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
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
