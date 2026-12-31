//go:build integration

package outbox_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// One run.check row per tenant and slot of time, whoever books it, as nava_app
// (a publish) and as nava_worker (a check booking the next one).
func TestEnqueueRunCheck(t *testing.T) {
	e := migrated(t)
	ctx := context.Background()
	for _, p := range producers(e) {
		t.Run(p.role, func(t *testing.T) {
			tenant, other := uuid.New(), uuid.New()
			for _, id := range []uuid.UUID{tenant, other} {
				seedHead(t, e.super, id, 1)
			}
			book := func(pool *pgxpool.Pool, tenant uuid.UUID, delay time.Duration) {
				t.Helper()
				if err := tenancy.InTenantTx(ctx, pool, tenant, func(tx pgx.Tx) error {
					return outbox.EnqueueRunCheck(ctx, tx, delay, time.Hour)
				}); err != nil {
					t.Fatal(err)
				}
			}
			// Bookings on both sides of an hour's end would be two slots.
			if left := time.Until(time.Now().Truncate(time.Hour).Add(time.Hour)); left < 10*time.Second {
				time.Sleep(left + time.Second)
			}
			book(p.pool, tenant, 0)
			book(p.pool, tenant, 0)         // a repeat
			book(p.pool, tenant, time.Hour) // the next one
			book(p.pool, tenant, time.Hour) // a second chain's
			book(p.pool, other, 0)          // another tenant has slots of its own

			rows, err := e.super.Query(ctx, `SELECT id, kind_version, dedupe_key, target_key, target_seq, causation_id, causation_depth,
				payload::text, available_at FROM outbox WHERE tenant_id = $1 AND kind = 'run.check' ORDER BY available_at`, tenant)
			if err != nil {
				t.Fatal(err)
			}
			n := 0
			for rows.Next() {
				var (
					id, cause          uuid.UUID
					version, depth     int16
					dedupe, target, pl string
					seq                int64
					at                 time.Time
				)
				if err := rows.Scan(&id, &version, &dedupe, &target, &seq, &cause, &depth, &pl, &at); err != nil {
					t.Fatal(err)
				}
				if want := fmt.Sprintf("run.check:%d", at.Truncate(time.Hour).Unix()); dedupe != want {
					t.Errorf("dedupe key %s, want %s", dedupe, want)
				}
				if id.Version() != 7 || version != 1 || target != "run.check:"+id.String() || seq != 0 || cause != id || depth != 0 || pl != "{}" {
					t.Errorf("row %s: v%d target %s seq %d cause %s depth %d payload %s", id, version, target, seq, cause, depth, pl)
				}
				if d := time.Until(at) - time.Duration(n)*time.Hour; d > time.Minute || d < -time.Minute {
					t.Errorf("check %d is due in %v", n, time.Until(at))
				}
				n++
			}
			if err := rows.Err(); err != nil || n != 2 {
				t.Errorf("%d checks (%v), want this hour's and the next hour's", n, err)
			}
			if got := count(t, e.super, "SELECT count(*) FROM outbox WHERE tenant_id = $1", other); got != 1 {
				t.Errorf("the other tenant has %d checks, want 1", got)
			}
			if got := count(t, e.super, "SELECT count(*) FROM workflow_ref WHERE tenant_id = $1", tenant); got != 0 {
				t.Errorf("%d workflow_ref rows, want 0", got)
			}
		})
	}
}
