//go:build integration

package dbtest

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/subjects"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// TICK-1525 (S75 P18-04; ADR-018 D4, D8, D9): the cancel's database steps as
// nava_onboard, under the real policies and commit checks.

const cancelIssuer = "https://kc/realms/nava"

func cancelBy(id uuid.UUID) onboard.AbandonRequest {
	return onboard.AbandonRequest{TenantID: id, Operator: identity.Operator{PrincipalID: "op-1"}, ReasonCode: "wrong_details", Reference: "TICK-1525/7"}
}

func tenantEntries(t *testing.T, id uuid.UUID) []platformtest.Entry {
	t.Helper()
	e, err := platformtest.Entries(t.Context(), superNava(t), subjects.PlatformTenant, id.String())
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func bindingsOf(t *testing.T, id uuid.UUID) int {
	t.Helper()
	return countRows(t, "SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = $1", id)
}

// TryLock takes a slot and setup's own lock without waiting for either.
func TestTick1525TryLockNeverWaits(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4) // two slots
	a, b := uuid.New(), uuid.New()
	// A lock left open would hang the pool's Close after a failure.
	releaseOnce := func(l onboard.TenantLock) func() {
		f := sync.OnceFunc(l.Release)
		t.Cleanup(f)
		return f
	}
	setup, err := s.Lock(t.Context(), a)
	if err != nil {
		t.Fatal(err)
	}
	endSetup := releaseOnce(setup)
	// Twice: a busy lock must give its slot back.
	for range 2 {
		if _, err := s.TryLock(t.Context(), a); !errors.Is(err, onboard.ErrLockBusy) {
			t.Fatalf("TryLock while a setup runs = %v, want ErrLockBusy", err)
		}
	}
	other, err := s.TryLock(t.Context(), b)
	if err != nil {
		t.Fatalf("TryLock of another tenant = %v", err)
	}
	endOther := releaseOnce(other)
	if err := other.Held(t.Context()); err != nil {
		t.Errorf("Held = %v", err)
	}
	if _, err := s.TryLock(t.Context(), uuid.New()); !errors.Is(err, onboard.ErrNoSlot) {
		t.Fatalf("TryLock with both slots taken = %v, want ErrNoSlot", err)
	}
	endSetup()
	again, err := s.TryLock(t.Context(), a)
	if err != nil {
		t.Fatalf("TryLock after the setup ended = %v", err)
	}
	again.Release()
	endOther()
}

func TestTick1525AbandonTarget(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	id, other := uuid.New(), uuid.New()
	for k, d := range map[uuid.UUID][]string{id: {"tb-" + id.String()[:8] + ".test", "ta-" + id.String()[:8] + ".test"}, other: {"to-" + other.String()[:8] + ".test"}} {
		if _, err := s.Begin(t.Context(), k, []byte("h"), d, ""); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.AbandonTarget(t.Context(), id)
	if err != nil || got.State != "provisioning" || got.CreatedAt.IsZero() ||
		!slices.Equal(got.Domains, []string{"ta-" + id.String()[:8] + ".test", "tb-" + id.String()[:8] + ".test"}) {
		t.Errorf("AbandonTarget = %+v, %v", got, err)
	}
	for _, unknown := range []uuid.UUID{uuid.New(), uuid.Nil} {
		if _, err := s.AbandonTarget(t.Context(), unknown); !errors.Is(err, onboard.ErrUnknownTenant) {
			t.Errorf("AbandonTarget(%s) = %v, want ErrUnknownTenant", unknown, err)
		}
	}
}

// CI-10 (store): step 1 marks the tenant and deletes its binding with one
// state_change entry by the operator; a repeat writes nothing; a repeat that
// finds a late binding deletes it with one update entry. Another tenant's
// binding stays.
func TestTick1525MarkAbandonedWritesOneEntryPerChange(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	super := superNava(t)
	id, _ := beginTenant(t, s)
	neighbour, _ := beginTenant(t, s)
	for _, k := range []uuid.UUID{id, neighbour} {
		if err := s.Bind(t.Context(), k, cancelIssuer, "org-"+k.String(), "idp-"+k.String()); err != nil {
			t.Fatal(err)
		}
	}
	n, nb := len(tenantEntries(t, id)), len(tenantEntries(t, neighbour))

	v, err := s.MarkAbandoned(t.Context(), cancelBy(id))
	if err != nil || v != 2 {
		t.Fatalf("MarkAbandoned = %d, %v, want 2, nil", v, err)
	}
	got := tenantEntries(t, id)[n:]
	if len(got) != 1 || got[0].Action != "state_change" || got[0].ActorSystem != "operator:op-1" || got[0].Source != "system" {
		t.Fatalf("entries = %+v, want one state_change by the operator", got)
	}
	for _, want := range []string{"abandoned", "wrong_details", "TICK-1525/7"} {
		if !strings.Contains(got[0].Detail, want) {
			t.Errorf("the entry lacks %s: %s", want, got[0].Detail)
		}
	}
	if st := queryString(t, super, "SELECT state FROM tenants WHERE id = $1", id); st != "abandoned" || bindingsOf(t, id) != 0 {
		t.Errorf("state %s, %d bindings; want abandoned, 0", st, bindingsOf(t, id))
	}

	if v, err := s.MarkAbandoned(t.Context(), cancelBy(id)); err != nil || v != 2 {
		t.Fatalf("repeat = %d, %v, want 2, nil", v, err)
	}
	if got := tenantEntries(t, id)[n:]; len(got) != 1 {
		t.Fatalf("a repeat with nothing to do wrote %+v", got[1:])
	}

	execTenant(t, super, platformtest.Update, id,
		"INSERT INTO tenant_identity_binding (tenant_id, issuer, org_id, idp_aliases) VALUES ($1, $2, $3, $4)", id, cancelIssuer, "late", []string{"idp-late"})
	n = len(tenantEntries(t, id))
	if v, err := s.MarkAbandoned(t.Context(), cancelBy(id)); err != nil || v != 2 {
		t.Fatalf("repeat with a late binding = %d, %v, want 2, nil", v, err)
	}
	got = tenantEntries(t, id)[n:]
	if len(got) != 1 || got[0].Action != "update" || got[0].ActorSystem != "operator:op-1" || got[0].Source != "system" || bindingsOf(t, id) != 0 {
		t.Errorf("late binding: entries %+v, %d bindings; want one update by the operator, 0", got, bindingsOf(t, id))
	}
	if bindingsOf(t, neighbour) != 1 || len(tenantEntries(t, neighbour)) != nb {
		t.Error("the cancel touched another tenant")
	}
}

// Step 1 on a live tenant, or on none, changes nothing.
func TestTick1525MarkAbandonedRefusesALiveTenant(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	super := superNava(t)
	id, _ := beginTenant(t, s)
	if err := s.Bind(t.Context(), id, cancelIssuer, "org-"+id.String(), "idp-live"); err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"active", "suspended"} {
		execTenant(t, super, platformtest.StateChange, id, setState, id, state)
		n := len(tenantEntries(t, id))
		if _, err := s.MarkAbandoned(t.Context(), cancelBy(id)); !errors.Is(err, onboard.ErrNotAbandonable) {
			t.Errorf("MarkAbandoned of a tenant that is %s = %v, want ErrNotAbandonable", state, err)
		}
		if got := queryString(t, super, "SELECT state FROM tenants WHERE id = $1", id); got != state || bindingsOf(t, id) != 1 || len(tenantEntries(t, id)) != n {
			t.Errorf("a refused cancel changed a tenant that was %s: %s, %d bindings", state, got, bindingsOf(t, id))
		}
	}
	for _, unknown := range []uuid.UUID{uuid.New(), uuid.Nil} {
		if _, err := s.MarkAbandoned(t.Context(), cancelBy(unknown)); !errors.Is(err, onboard.ErrUnknownTenant) {
			t.Errorf("MarkAbandoned(%s) = %v, want ErrUnknownTenant", unknown, err)
		}
	}
}

// CI-10 (store): step 3 frees the domains with one update entry by the
// operator that lists them.
func TestTick1525ReleaseDomainsListsThemInTheEntry(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	id := uuid.New()
	domains := []string{"ra-" + id.String()[:8] + ".test", "rb-" + id.String()[:8] + ".test"}
	if _, err := s.Begin(t.Context(), id, []byte("h"), domains, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := s.MarkAbandoned(t.Context(), cancelBy(id)); err != nil {
		t.Fatal(err)
	}
	n := len(tenantEntries(t, id))
	for range 2 { // the repeat frees nothing and writes nothing
		if _, err := s.ReleaseDomains(t.Context(), id, cancelBy(id).Operator); err != nil {
			t.Fatal(err)
		}
	}
	got := tenantEntries(t, id)[n:]
	if len(got) != 1 || got[0].Action != "update" || got[0].ActorSystem != "operator:op-1" || got[0].Source != "system" ||
		!strings.Contains(got[0].Detail, domains[0]) || !strings.Contains(got[0].Detail, domains[1]) {
		t.Errorf("entries = %+v, want one update by the operator with both domains", got)
	}
}

// The real step 1 against Bind's insert, Bind first: the UPDATE waits on
// Bind's row lock, and the DELETE after it must see the binding Bind
// committed meanwhile. That needs READ COMMITTED, where each statement has
// its own snapshot. The control runs the same overlap at REPEATABLE READ,
// whose snapshot is the UPDATE's: the binding stays, so this test fails if
// step 1 ever runs at that level.
func TestTick1525CancelDeletesABindingCommittedWhileItWaited(t *testing.T) {
	migratedPlatform(t)
	for _, c := range []struct {
		isolation string
		rounds    int
		left      int
	}{{"read committed", 25, 0}, {"repeatable read", 1, 1}} {
		t.Run(c.isolation, func(t *testing.T) {
			setup := onboardStore(t, 4)
			cfg, err := pgxpool.ParseConfig("")
			if err != nil {
				t.Fatal(err)
			}
			cfg.ConnConfig = roleConfig(t, "nava_onboard", "nava")
			if c.isolation != "read committed" { // the first case is the default
				cfg.ConnConfig.RuntimeParams["default_transaction_isolation"] = c.isolation
			}
			cfg.MaxConns = 2
			pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(pool.Close)
			cancelStore, err := onboard.NewPGStore(pool, onboard.NewRegistry(rolePool(t, "nava_app", 1)))
			if err != nil {
				t.Fatal(err)
			}
			super, lockConn := superNava(t), superNava(t)
			for i := range c.rounds {
				id, _ := beginTenant(t, setup)
				ctx := context.Background()
				tableTx, err := lockConn.Begin(ctx)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := tableTx.Exec(ctx, "LOCK TABLE tenant_identity_binding IN SHARE MODE"); err != nil {
					t.Fatal(err)
				}
				bound := make(chan error, 1)
				go func() { bound <- setup.Bind(ctx, id, cancelIssuer, "org-"+id.String(), "idp-x") }()
				waitLocked(t, super, "Bind's insert behind the table lock")
				cancelled := make(chan error, 1)
				go func() { _, err := cancelStore.MarkAbandoned(ctx, cancelBy(id)); cancelled <- err }()
				waitRowLock(t, super, fmt.Sprintf("round %d", i))
				if err := tableTx.Rollback(ctx); err != nil {
					t.Fatal(err)
				}
				if err := <-bound; err != nil {
					t.Fatalf("round %d: Bind = %v, want nil (it committed first)", i, err)
				}
				if err := <-cancelled; err != nil {
					t.Fatalf("round %d: cancel: %v", i, err)
				}
				if n := bindingsOf(t, id); n != c.left {
					t.Fatalf("round %d: %d bindings left after the cancel, want %d", i, n, c.left)
				}
			}
		})
	}
}
