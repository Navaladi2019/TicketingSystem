//go:build integration

package datesweep_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/Navaladi2019/TicketingSystem/internal/datesweep"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

// Adversarial (TICK-1577, Security & Multi-Tenancy review): tenant A's sweep
// is handed tenant B's index key, as a bug in the target read would. The page
// query must return none of B's due records, in both storages:
//
//   - as nava_worker in A's transaction (RLS and the tenant_id predicate);
//   - as nava_worker in A's transaction naming B in $1 (RLS alone);
//   - as the superuser, which bypasses RLS, naming A in $1 (the predicate
//     alone: "every query names tenant_id").
//
// The oracle is checked first: the superuser naming B does read B's record,
// so an empty result means isolation, not a query that reads nothing.
func TestSweepPageNeverReadsAnotherTenant(t *testing.T) {
	e := migrated(t)
	a, b := newTenant(t, e, "UTC"), newTenant(t, e, "UTC")
	publishDue(t, e, a, "P0D", "", nil)
	db := publishDue(t, e, b, "P0D", "", nil)
	rb := create(t, e, b, map[string]any{"end_date": "2027-03-31"})
	// Put B's date in the slot column too, so the slot query has a row to
	// leak whatever the field's storage is.
	mustExec(t, e.super, `UPDATE records SET px_ts_1 = timestamptz '2027-03-31 00:00:00+00' WHERE tenant_id = $1 AND id = $2`, b.id, rb)

	ctx := context.Background()
	ninf := pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}
	hi := at("2027-03-31")
	args := func(tenant, key uuid.UUID) []any {
		return []any{tenant, key, ninf, hi, ninf, uuid.Nil, db.id,
			pgtype.Date{InfinityModifier: pgtype.NegativeInfinity, Valid: true}, pgtype.Date{Time: hi, Valid: true}, 500}
	}
	ids := func(rows pgx.Rows, err error) ([]uuid.UUID, error) {
		if err != nil {
			return nil, err
		}
		return pgx.CollectRows(rows, func(r pgx.CollectableRow) (uuid.UUID, error) {
			var (
				d  pgtype.Timestamptz
				id uuid.UUID
			)
			err := r.Scan(&d, &id)
			return id, err
		})
	}
	for _, c := range []struct {
		storage string
		key     uuid.UUID
	}{{"side", b.field}, {"slot", b.entity}} {
		q := datesweep.PageSQL(c.storage)
		got, err := ids(e.super.Query(ctx, q, args(b.id, c.key)...))
		if err != nil {
			t.Fatalf("%s: oracle: %v", c.storage, err)
		}
		if len(got) != 1 || got[0] != rb {
			t.Fatalf("%s: oracle read %v, want B's record %s", c.storage, got, rb)
		}
		for name, tenant := range map[string]uuid.UUID{"A in $1": a.id, "B in $1": b.id} {
			err := tenancy.InTenantTx(ctx, e.worker, a.id, func(tx pgx.Tx) error {
				got, err := ids(tx.Query(ctx, q, args(tenant, c.key)...))
				if err != nil {
					return err
				}
				if len(got) != 0 {
					t.Errorf("%s: nava_worker as A, %s, B's key: read %v, want none", c.storage, name, got)
				}
				return nil
			}, tenancy.ReadOnlySnapshot())
			if err != nil {
				t.Fatalf("%s, %s: %v", c.storage, name, err)
			}
		}
		got, err = ids(e.super.Query(ctx, q, args(a.id, c.key)...))
		if err != nil {
			t.Fatal(err)
		}
		if len(got) != 0 {
			t.Errorf("%s: with RLS bypassed, A in $1 and B's key: read %v, want none", c.storage, got)
		}
	}
}
