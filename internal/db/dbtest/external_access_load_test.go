//go:build integration

package dbtest

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/externalaccess"
)

// TICK-1514 (P17-05, ADR-017 D9, D14): externalaccess.Load as nava_app reads
// only the tenant its transaction runs as (an explicit tenant filter, held by
// row-level security too). No row exposes nothing; "enabled": false exposes
// nothing but keeps its listed types; a transaction with no tenant is an
// error, never "no settings"; a change is seen on the next read (no cache).
func TestTICK1514LoadReadsOnlyItsTenant(t *testing.T) {
	migratedPlatform(t)
	super := superNava(t)
	seedTenants(t, super, []string{tenantA, tenantB, tenantC}, nil)
	app := asRole(t, "nava_app")
	if n, err := execIn(app, tenantA, settingsEntry+insertSettings, tenantA, settingsOn); err != nil || n != 1 {
		t.Fatalf("A's settings: %d rows, %v", n, err)
	}
	if n, err := execIn(app, tenantB, settingsEntry+insertSettings, tenantB, settingsOff); err != nil || n != 1 {
		t.Fatalf("B's settings: %d rows, %v", n, err)
	}
	load := func(tenant string) externalaccess.Settings {
		t.Helper()
		var s externalaccess.Settings
		if err := inTenantTx(app, tenant, func(tx pgx.Tx) (err error) {
			s, err = externalaccess.Load(context.Background(), tx)
			return err
		}); err != nil {
			t.Fatalf("load as %q: %v", tenant, err)
		}
		return s
	}
	if got := load(tenantA).ExposedTypes(); !slices.Equal(got, []string{"ticket"}) {
		t.Errorf("A = %v, want its own ticket type", got)
	}
	if got := load(tenantB); got.Enabled || len(got.Types) != 0 || len(got.ExposedTypes()) != 0 {
		t.Errorf("B (enabled false, no types) = %+v, want its own row and nothing exposed", got)
	}
	if got := load(tenantC); got.Enabled || len(got.Types) != 0 {
		t.Errorf("C (no row) = %+v, want the zero settings", got)
	}
	if err := inTenantTx(app, "", func(tx pgx.Tx) error {
		_, err := externalaccess.Load(context.Background(), tx)
		return err
	}); err == nil {
		t.Error("load with no tenant set succeeded, want an error")
	}
	if n, err := execIn(app, tenantA, settingsEntry+updateSettings, tenantA, settingsOff); err != nil || n != 1 {
		t.Fatalf("A switches off: %d rows, %v", n, err)
	}
	if got := load(tenantA); got.Enabled || len(got.ExposedTypes()) != 0 {
		t.Errorf("A after switching off = %+v, want nothing exposed on the next read", got)
	}
}
