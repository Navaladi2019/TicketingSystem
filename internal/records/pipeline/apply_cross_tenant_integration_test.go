//go:build integration

package pipeline_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Navaladi2019/TicketingSystem/internal/records/store"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/interp"
)

// A run of tenant A aims Apply at tenant B's record, key, cause and tenant id.
func TestApplyCannotCrossTenants(t *testing.T) {
	e := migrated(t)
	a, b := seedTenantWith(t, e, pausedDefinition()), seedTenantWith(t, e, pausedDefinition())
	w := newWorker(t, e)
	ctx := context.Background()
	refusedB, savedB, freshB := newClosingRun(t, e, b), newClosingRun(t, e, b), newClosingRun(t, e, b)
	refusedB.wantExit(t, w, closes(), workerguard.ExitOnRejected)
	savedB.wantExit(t, w, map[string]any{"summary": "b"}, workerguard.ExitNext)
	rows := func() int64 {
		return int64(count(t, e.super, `SELECT count(*) FROM record_write_keys WHERE tenant_id = $1`, a.id))
	}
	for name, victim := range map[string]closingRun{"refused": refusedB, "saved": savedB, "never stepped": freshB} {
		for setName, set := range map[string]map[string]any{"refusable": closes(), "valid": {"summary": "stolen"}} {
			t.Run(name+"/"+setName, func(t *testing.T) {
				attacker := newClosingRun(t, e, a)
				before, keys := footprintOf(t, e, b.id, victim.record), rows()
				call := func(tenant, record, cause uuid.UUID) (exit workerguard.Exit, err error) {
					err = asRun(t, a.id, attacker.run, func(ctx context.Context) (err error) {
						exit, err = w.writer.Apply(ctx, tenant, record, uuid.New(), cause, victim.key.String(), set)
						return err
					})
					return exit, err
				}
				if got, err := call(a.id, victim.record, attacker.cause); got != "" || !errors.Is(err, interp.ErrNotFound) {
					t.Errorf("B's record = %q, %v; want ErrNotFound", got, err)
				}
				if got, err := call(b.id, victim.record, victim.cause); got != "" || !errors.Is(err, interp.ErrForbidden) {
					t.Errorf("B's tenant id = %q, %v; want ErrForbidden", got, err)
				}
				if got, err := call(a.id, attacker.record, victim.cause); got != "" || !errors.Is(err, interp.ErrForbidden) {
					t.Errorf("B's cause = %q, %v; want ErrForbidden", got, err)
				}
				if got := footprintOf(t, e, b.id, victim.record); got != before {
					t.Errorf("B's record changed: %+v, was %+v", got, before)
				}
				if got := rows(); got != keys {
					t.Errorf("A has %d key rows, had %d", got, keys)
				}
			})
		}
	}
	// A's own tenant id on a row that points at B's record.
	own := newClosingRun(t, e, a)
	var def uuid.UUID
	if err := e.super.QueryRow(ctx, `SELECT entity_definition_id FROM records WHERE id = $1`, own.record).Scan(&def); err != nil {
		t.Fatal(err)
	}
	err := tenancy.InTenantTx(ctx, w.pool, a.id, func(tx pgx.Tx) error {
		return store.InsertWriteKey(ctx, tx, &store.WriteKey{TenantID: a.id, IdempotencyKey: "mixed", DefinitionID: def,
			Action: "no_write", RecordID: refusedB.record, Version: 1, SchemaVersion: 1, WayOut: "on_rejected"})
	})
	if pe := (*pgconn.PgError)(nil); !errors.As(err, &pe) || pe.Code != "23503" {
		t.Errorf("A's row on B's record = %v, want the foreign key's 23503", err)
	}
	// Stored rows cannot be rewritten or removed, by B's own worker either.
	for _, q := range []string{`UPDATE record_write_keys SET way_out = 'next'`, `DELETE FROM record_write_keys`} {
		err := tenancy.InTenantTx(ctx, w.pool, b.id, func(tx pgx.Tx) error { _, err := tx.Exec(ctx, q); return err })
		if pe := (*pgconn.PgError)(nil); !errors.As(err, &pe) || pe.Code != "42501" {
			t.Errorf("%s = %v, want 42501", q, err)
		}
	}
}
