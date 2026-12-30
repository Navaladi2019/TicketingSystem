//go:build integration

package dbtest

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/onboard"
)

// TICK-1524 (S75 P18-03; ADR-018 D5, D6): the setup's checks against the
// real database as nava_onboard. Keycloak is the fake e2eDir; the real one
// is in internal/identitystack. CI-n names are RFC-040 section 8's.

// cancelTenant is step 1 of the cancel as nava_onboard on conn, in one
// transaction: mark the tenant abandoned and delete its binding, each with
// its entry. hold, when set, runs inside the transaction after the UPDATE
// and before the commit.
func cancelTenant(conn *pgx.Conn, tenant uuid.UUID, hold func()) error {
	ctx := context.Background()
	return inTenantTx(conn, tenant.String(), func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, "UPDATE tenants SET state = 'abandoned' WHERE id = $1 AND state = 'provisioning'", tenant)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return fmt.Errorf("cancel: %d tenants updated", tag.RowsAffected())
		}
		if err := platformtest.Tenant(ctx, tx, platformtest.StateChange, tenant); err != nil {
			return err
		}
		if hold != nil {
			hold()
		}
		// platform-entry: entry above (the state_change entry of this transaction)
		tag, err = tx.Exec(ctx, "DELETE FROM tenant_identity_binding WHERE tenant_id = $1", tenant)
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		return platformtest.Tenant(ctx, tx, platformtest.Update, tenant)
	})
}

// beginTenant records a provisioning tenant with one domain.
func beginTenant(t *testing.T, s *onboard.PGStore) (uuid.UUID, string) {
	t.Helper()
	id := uuid.New()
	domain := "ab-" + id.String()[:8] + ".test"
	if _, err := s.Begin(t.Context(), id, []byte("h"), []string{domain}, ""); err != nil {
		t.Fatalf("Begin: %v", err)
	}
	return id, domain
}

// waitLocked waits until a nava_onboard backend waits on a lock.
func waitLocked(t *testing.T, super *pgx.Conn, what string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		// platform-entry: none (reads pg_stat_activity, not a write)
		if queryString(t, super, "SELECT count(*)::text FROM pg_stat_activity WHERE usename = 'nava_onboard' AND wait_event_type = 'Lock'") != "0" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: no nava_onboard backend waits on a lock", what)
		}
	}
}

// waitRowLock waits until the cancel's UPDATE of tenants waits on another
// transaction's row lock.
func waitRowLock(t *testing.T, super *pgx.Conn, what string) {
	t.Helper()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		// platform-entry: none (reads pg_stat_activity, not a write)
		if queryString(t, super, `SELECT count(*)::text FROM pg_stat_activity WHERE usename = 'nava_onboard'
			AND wait_event_type = 'Lock' AND wait_event IN ('transactionid', 'tuple') AND query LIKE 'UPDATE tenants%'`) != "0" {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%s: the cancel's UPDATE does not wait on a row lock", what)
		}
	}
}

// CI-9 (store): Begin with the old key of an abandoned tenant is
// ErrAbandoned, with the same hash and a corrected one, and writes nothing.
func TestTick1524BeginRefusesTheOldKeyOfAnAbandonedTenant(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	id, domain := beginTenant(t, s)
	if err := cancelTenant(asRole(t, "nava_onboard"), id, nil); err != nil {
		t.Fatal(err)
	}
	before := tenantFootprint(t, id)
	for _, hash := range []string{"h", "corrected"} {
		if _, err := s.Begin(t.Context(), id, []byte(hash), []string{domain}, ""); !errors.Is(err, onboard.ErrAbandoned) {
			t.Fatalf("Begin with hash %q = %v, want ErrAbandoned", hash, err)
		}
	}
	if after := tenantFootprint(t, id); fmt.Sprint(after) != fmt.Sprint(before) {
		t.Errorf("footprint %v, want %v", after, before)
	}
}

// Bind on an abandoned tenant is ErrAbandoned, on an active one
// ErrNotProvisioning; neither writes a binding.
func TestTick1524BindRefusesByState(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	super := superNava(t)

	abandoned, _ := beginTenant(t, s)
	if err := cancelTenant(asRole(t, "nava_onboard"), abandoned, nil); err != nil {
		t.Fatal(err)
	}
	if err := s.Bind(t.Context(), abandoned, "https://kc/realms/nava", "org-x", "idp-x"); !errors.Is(err, onboard.ErrAbandoned) {
		t.Errorf("Bind on an abandoned tenant = %v, want ErrAbandoned", err)
	}

	active, _ := beginTenant(t, s)
	execTenant(t, super, platformtest.StateChange, active, "UPDATE tenants SET state = 'active' WHERE id = $1", active)
	if err := s.Bind(t.Context(), active, "https://kc/realms/nava", "org-y", "idp-y"); !errors.Is(err, onboard.ErrNotProvisioning) || errors.Is(err, onboard.ErrAbandoned) {
		t.Errorf("Bind on an active tenant = %v, want ErrNotProvisioning", err)
	}
	for _, id := range []uuid.UUID{abandoned, active} {
		if n := countRows(t, "SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = $1", id); n != 0 {
			t.Errorf("tenant %s has %d bindings, want 0", id, n)
		}
	}
}

// CI-8, overlap: a cancel overlapping Bind's insert, both orders, 100 times
// each: once the cancel has committed, no binding is left.
func TestTick1524CancelOverlappingBindLeavesNoBinding(t *testing.T) {
	migratedPlatform(t)
	s := onboardStore(t, 4)
	super := superNava(t)
	cancelConn := asRole(t, "nava_onboard")
	const rounds = 100

	// The cancel takes the row first: Bind's insert transaction waits on it,
	// and once the cancel commits Bind is ErrAbandoned.
	t.Run("cancel first", func(t *testing.T) {
		for i := range rounds {
			id, _ := beginTenant(t, s)
			bound := make(chan error, 1)
			err := cancelTenant(cancelConn, id, func() {
				go func() {
					bound <- s.Bind(context.Background(), id, "https://kc/realms/nava", "org-"+id.String(), "idp-x")
				}()
				waitLocked(t, super, "Bind behind the cancel")
			})
			if err != nil {
				t.Fatalf("round %d: cancel: %v", i, err)
			}
			if err := <-bound; !errors.Is(err, onboard.ErrAbandoned) {
				t.Fatalf("round %d: Bind = %v, want ErrAbandoned", i, err)
			}
			if n := queryString(t, super, "SELECT count(*)::text FROM tenant_identity_binding WHERE tenant_id = $1", id); n != "0" {
				t.Fatalf("round %d: %s bindings left after the cancel", i, n)
			}
		}
	})

	// Bind takes the row first: its insert is held on a table lock, the
	// cancel's UPDATE waits behind Bind, and the cancel deletes the binding
	// Bind committed.
	t.Run("bind first", func(t *testing.T) {
		lockConn := superNava(t)
		for i := range rounds {
			id, _ := beginTenant(t, s)
			ctx := context.Background()
			tableTx, err := lockConn.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := tableTx.Exec(ctx, "LOCK TABLE tenant_identity_binding IN SHARE MODE"); err != nil {
				t.Fatal(err)
			}
			bound := make(chan error, 1)
			go func() { bound <- s.Bind(ctx, id, "https://kc/realms/nava", "org-"+id.String(), "idp-x") }()
			waitLocked(t, super, "Bind's insert behind the table lock")
			cancelled := make(chan error, 1)
			go func() { cancelled <- cancelTenant(cancelConn, id, nil) }()
			// The cancel's UPDATE waits on Bind's row lock (FOR SHARE);
			// without it the UPDATE would pass, and the cancel's DELETE could
			// run before Bind's insert commits.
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
			if n := queryString(t, super, "SELECT count(*)::text FROM tenant_identity_binding WHERE tenant_id = $1", id); n != "0" {
				t.Fatalf("round %d: %s bindings left after the cancel", i, n)
			}
		}
	})
}

// terminateLock ends the database session that holds tenant's setup lock
// (PGStore.Lock's key), as a lost connection would.
func terminateLock(t *testing.T, tenant uuid.UUID) {
	t.Helper()
	super := superNava(t)
	n := queryString(t, super, `SELECT count(pg_terminate_backend(l.pid))::text FROM pg_locks l
		WHERE l.locktype = 'advisory' AND l.granted AND l.objsubid = 1
		  AND l.classid::bigint = (hashtextextended($1, 0) >> 32) & 4294967295
		  AND l.objid::bigint = hashtextextended($1, 0) & 4294967295`, "nava-onboard:"+tenant.String())
	if n != "1" {
		t.Fatalf("terminated %s sessions holding the setup lock of %s, want 1", n, tenant)
	}
}

// beginHook is a Store that runs after, once, after Begin.
type beginHook struct {
	*onboard.PGStore
	after func(uuid.UUID)
	// beforeBind, when set, runs before Bind.
	beforeBind func(uuid.UUID)
}

func (b *beginHook) Begin(ctx context.Context, id uuid.UUID, h []byte, d []string, n string) (onboard.State, error) {
	st, err := b.PGStore.Begin(ctx, id, h, d, n)
	if err == nil && b.after != nil {
		f := b.after
		b.after = nil
		f(id)
	}
	return st, err
}

func (b *beginHook) Bind(ctx context.Context, id uuid.UUID, issuer, org, alias string) error {
	if b.beforeBind != nil {
		b.beforeBind(id)
	}
	return b.PGStore.Bind(ctx, id, issuer, org, alias)
}

// hookedService is onboardService over a beginHook store.
func hookedService(t *testing.T) (*onboard.Service, *e2eDir, *beginHook) {
	t.Helper()
	pool := rolePool(t, "nava_app", 4)
	st := &beginHook{PGStore: onboardStore(t, 4)}
	dir := &e2eDir{orgs: map[uuid.UUID]string{}}
	svc, err := onboard.New(onboard.Options{
		Store: st, Directory: dir, Finder: dir, Domains: onboard.NewRegistry(pool),
		ACL: onboard.ACLStore{Pool: pool}, Actions: onboard.NewOnboardingActions(pool, slog.New(slog.DiscardHandler)), Index: onboard.IndexStore{Pool: pool}, Specs: onboard.NewSpecs(),
		Resolver: e2eResolver{}, Issuer: "https://kc/realms/nava", Log: slog.New(slog.DiscardHandler),
	})
	if err != nil {
		t.Fatal(err)
	}
	return svc, dir, st
}

// CI-8, lost lock: the lock's session is ended before FindTenantOrg (no
// Keycloak call follows) and between it and CreateTenantOrg (no organization
// is created): the setup stops, and repeating finishes.
func TestTick1524LostLockStopsTheSetup(t *testing.T) {
	migratedPlatform(t)
	for _, c := range []struct {
		name      string
		wantFinds int
		arm       func(t *testing.T, dir *e2eDir, st *beginHook)
	}{
		{"before FindTenantOrg", 0, func(t *testing.T, _ *e2eDir, st *beginHook) {
			st.after = func(id uuid.UUID) { terminateLock(t, id) }
		}},
		{"between FindTenantOrg and CreateTenantOrg", 1, func(t *testing.T, dir *e2eDir, st *beginHook) {
			var id uuid.UUID
			st.after = func(got uuid.UUID) { id = got }
			dir.beforeFind = func() {
				dir.beforeFind = nil
				terminateLock(t, id)
			}
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			svc, dir, st := hookedService(t)
			op := identity.Operator{PrincipalID: "op-" + uuid.NewString()}
			key := uuid.NewString()
			tenant := onboard.TenantID(op.PrincipalID, key)
			req := onboardRequest("ll-" + tenant.String()[:8] + ".test")
			c.arm(t, dir, st)
			_, err := svc.Onboard(t.Context(), op, key, []byte("h"), req)
			if err == nil {
				t.Fatal("the setup went on without its lock")
			}
			if dir.finds != c.wantFinds || dir.creates != 0 {
				t.Fatalf("after the lost lock: %d finds, %d creates; want %d, 0", dir.finds, dir.creates, c.wantFinds)
			}
			if st := queryString(t, superNava(t), "SELECT state FROM tenants WHERE id = $1", tenant); st != "provisioning" {
				t.Fatalf("state %s, want provisioning", st)
			}
			if _, err := svc.Onboard(t.Context(), op, key, []byte("h"), req); err != nil {
				t.Fatalf("repeat: %v", err)
			}
			if st := queryString(t, superNava(t), "SELECT state FROM tenants WHERE id = $1", tenant); st != "active" || dir.creates != 1 {
				t.Fatalf("after the repeat: state %s, %d creates", st, dir.creates)
			}
		})
	}
}

// CI-8, clean-up: cancelled before Bind, after this run created the
// organization: it is deleted and the answer is ErrAbandoned. One found, not
// created, is kept. An active tenant at Bind deletes nothing.
func TestTick1524AbandonedAtBind(t *testing.T) {
	migratedPlatform(t)
	cancel := func(t *testing.T) func(uuid.UUID) {
		conn := asRole(t, "nava_onboard")
		return func(id uuid.UUID) {
			if err := cancelTenant(conn, id, nil); err != nil {
				t.Fatalf("cancel: %v", err)
			}
		}
	}
	t.Run("created by this run", func(t *testing.T) {
		svc, dir, st := hookedService(t)
		st.beforeBind = cancel(t)
		op := identity.Operator{PrincipalID: "op-" + uuid.NewString()}
		key := uuid.NewString()
		tenant := onboard.TenantID(op.PrincipalID, key)
		if _, err := svc.Onboard(t.Context(), op, key, []byte("h"), onboardRequest("cr-"+tenant.String()[:8]+".test")); !errors.Is(err, onboard.ErrAbandoned) {
			t.Fatalf("Onboard = %v, want ErrAbandoned", err)
		}
		if len(dir.deleted) != 1 || dir.deleted[0] != "org-"+tenant.String() {
			t.Fatalf("deleted %v, want this run's organization", dir.deleted)
		}
		if n := countRows(t, "SELECT count(*) FROM tenant_identity_binding WHERE tenant_id = $1", tenant); n != 0 {
			t.Errorf("%d bindings, want 0", n)
		}
	})
	t.Run("found, not created", func(t *testing.T) {
		svc, dir, st := hookedService(t)
		st.beforeBind = cancel(t)
		op := identity.Operator{PrincipalID: "op-" + uuid.NewString()}
		key := uuid.NewString()
		tenant := onboard.TenantID(op.PrincipalID, key)
		domain := "fd-" + tenant.String()[:8] + ".test"
		dir.orgs[tenant] = "org-" + tenant.String()
		dir.domains = map[string][]string{"org-" + tenant.String(): {domain}}
		if _, err := svc.Onboard(t.Context(), op, key, []byte("h"), onboardRequest(domain)); !errors.Is(err, onboard.ErrAbandoned) {
			t.Fatalf("Onboard = %v, want ErrAbandoned", err)
		}
		if len(dir.deleted) != 0 {
			t.Fatalf("deleted %v: a found organization is not this run's", dir.deleted)
		}
	})
	t.Run("active", func(t *testing.T) {
		svc, dir, st := hookedService(t)
		super := superNava(t)
		st.beforeBind = func(id uuid.UUID) {
			execTenant(t, super, platformtest.StateChange, id, "UPDATE tenants SET state = 'active' WHERE id = $1", id)
		}
		op := identity.Operator{PrincipalID: "op-" + uuid.NewString()}
		key := uuid.NewString()
		tenant := onboard.TenantID(op.PrincipalID, key)
		if _, err := svc.Onboard(t.Context(), op, key, []byte("h"), onboardRequest("ac-"+tenant.String()[:8]+".test")); !errors.Is(err, onboard.ErrNotProvisioning) {
			t.Fatalf("Onboard = %v, want ErrNotProvisioning", err)
		}
		if len(dir.deleted) != 0 {
			t.Fatalf("deleted %v: another run uses an active tenant's organization", dir.deleted)
		}
	})
}
