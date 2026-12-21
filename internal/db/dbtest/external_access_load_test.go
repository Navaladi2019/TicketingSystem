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
// only the tenant its transaction runs as. No row is everything off, "enabled":
// false is everything off, and a change is seen on the next read (no cache).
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
	load := func(tenant string) []string {
		t.Helper()
		var s externalaccess.Settings
		if err := inTenantTx(app, tenant, func(tx pgx.Tx) (err error) {
			s, err = externalaccess.Load(context.Background(), tx)
			return err
		}); err != nil {
			t.Fatalf("load as %q: %v", tenant, err)
		}
		return s.Types()
	}
	if got := load(tenantA); !slices.Equal(got, []string{"ticket"}) {
		t.Errorf("A = %v, want its own ticket type", got)
	}
	if got := load(tenantB); len(got) != 0 {
		t.Errorf("B (enabled false) = %v, want none", got)
	}
	if got := load(tenantC); len(got) != 0 {
		t.Errorf("C (no row) = %v, want none", got)
	}
	if got := load(""); len(got) != 0 {
		t.Errorf("no tenant = %v, want none", got)
	}
	if n, err := execIn(app, tenantA, settingsEntry+updateSettings, tenantA, settingsOff); err != nil || n != 1 {
		t.Fatalf("A switches off: %d rows, %v", n, err)
	}
	if got := load(tenantA); len(got) != 0 {
		t.Errorf("A after switching off = %v, want none on the next read", got)
	}
}
