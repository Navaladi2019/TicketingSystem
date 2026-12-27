//go:build integration

// tenant_adapter against a real, migrated PostgreSQL, as nava_app under
// row-level security. This package drops and recreates the manifest's roles
// and databases on the cluster of NAVA_TEST_PG_URL, once for all its tests;
// each test has tenants of its own.

package catalog

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/adapter"
	"github.com/Navaladi2019/TicketingSystem/internal/audit"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	dbcatalog "github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/identity"
	"github.com/Navaladi2019/TicketingSystem/internal/platform/embedding"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
)

type store struct {
	super *pgx.Conn
	// pool and second stand for two servers.
	pool, second *pgxpool.Pool
}

func password(role string) (string, bool) { return "test-pw-" + role, true }

func newStore(t *testing.T) store {
	t.Helper()
	ctx := context.Background()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := pgx.ParseConfig(url)
	must(err)
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	must(err)
	admin, err := pgx.ConnectConfig(ctx, cfg)
	must(err)
	for _, d := range m.DatabaseNames() {
		_, err := admin.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)")
		must(err)
	}
	for _, r := range m.RoleNames() {
		_, err := admin.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize())
		must(err)
	}
	must(admin.Close(ctx))
	log := slog.New(slog.DiscardHandler)
	_, err = roles.Run(ctx, cfg, m, password, log)
	must(err)
	g, err := dbcatalog.ParseGlobalTables(db.GlobalTables())
	must(err)
	owner := cfg.Copy()
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = password(m.Owner())
	_, err = migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1})
	must(err)

	platform := cfg.Copy()
	platform.Database = m.PlatformDatabase
	var s store
	s.super, err = pgx.ConnectConfig(ctx, platform)
	must(err)
	t.Cleanup(func() { _ = s.super.Close(ctx) })
	for _, p := range []**pgxpool.Pool{&s.pool, &s.second} {
		pc, err := pgxpool.ParseConfig(url)
		must(err)
		pc.ConnConfig.User, pc.ConnConfig.Database = "nava_app", m.PlatformDatabase
		pc.ConnConfig.Password, _ = password("nava_app")
		pc.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec // as behind PgBouncer
		*p, err = pgxpool.NewWithConfig(ctx, pc)
		must(err)
		t.Cleanup((*p).Close)
	}
	return s
}

// tenant creates a tenant with one principal, whose id is the tenant's too.
func (s store) tenant(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := platformtest.ExecTenant(t.Context(), s.super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id); err != nil {
		t.Fatal(err)
	}
	if _, err := s.super.Exec(t.Context(), `INSERT INTO principals (tenant_id, id, keycloak_user_id, email, enabled, federated_links, synced_at)
		VALUES ($1, $1, 'admin', 'admin@example.test', true, '[]', now())`, id); err != nil {
		t.Fatal(err)
	}
	return id
}

func (s store) count(t *testing.T, sql string, args ...any) (n int) {
	t.Helper()
	if err := s.super.QueryRow(t.Context(), sql, args...).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// wantWrites compares the tenant's rows and audit entries ("action
// version", in order).
func (s store) wantWrites(t *testing.T, tenant uuid.UUID, rows int, entries string) {
	t.Helper()
	if n := s.count(t, "SELECT count(*) FROM tenant_adapter WHERE tenant_id = $1", tenant); n != rows {
		t.Errorf("rows = %d, want %d", n, rows)
	}
	var got string
	if err := s.super.QueryRow(t.Context(), `SELECT coalesce(string_agg(action || ' ' || version_after, ', ' ORDER BY version_after), '')
		FROM audit_log WHERE tenant_id = $1 AND subject_type = 'tenant_adapter'`, tenant).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if got != entries {
		t.Errorf("audit entries = %q, want %q", got, entries)
	}
}

func in(ctx context.Context, pool *pgxpool.Pool, tenant uuid.UUID, fn func(tx pgx.Tx) error) error {
	return tenancy.InTenantTx(ctx, pool, tenant, fn)
}

// storeRow stores a row as an admin's change would, without an audit entry.
func (s store) storeRow(t *testing.T, tenant uuid.UUID, key string, on bool, version int, config string) {
	t.Helper()
	tx, err := s.super.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(context.Background()) }()
	if _, err := tx.Exec(t.Context(), "SET LOCAL session_replication_role = replica"); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(t.Context(), "INSERT INTO tenant_adapter (tenant_id, adapter_key, enabled, adapter_version, config) VALUES ($1, $2, $3, $4, $5::text::jsonb)",
		tenant, key, on, version, config); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// as is a request of the tenant's principal.
func as(t *testing.T, tenant uuid.UUID) context.Context {
	return identity.NewContext(t.Context(), identity.Principal{TenantID: tenant, PrincipalID: tenant, Kind: identity.PrincipalKindUser})
}

func TestStore(t *testing.T) {
	s := newStore(t)
	onByDefault := []adapter.Descriptor{fake(1, true, false), fake(3, true, true), fake(2, true, false)}
	offByDefault := []adapter.Descriptor{fake(1, false, false)}

	readEnabled := func(t *testing.T, pool *pgxpool.Pool, tenant uuid.UUID, list []adapter.Descriptor, key string) (pin adapter.Pin, on bool, err error) {
		t.Helper()
		err = in(t.Context(), pool, tenant, func(tx pgx.Tx) (err error) {
			pin, on, err = enabled(t.Context(), tx, list, key)
			return err
		})
		return pin, on, err
	}
	pinned := func(ctx context.Context, tenant uuid.UUID, list []adapter.Descriptor) (pin adapter.Pin, err error) {
		err = in(ctx, s.pool, tenant, func(tx pgx.Tx) (err error) {
			pin, err = ensurePinned(ctx, tx, list, fakeKey)
			return err
		})
		return pin, err
	}
	change := func(t *testing.T, tenant uuid.UUID, on bool, version int, config string, match int64) (out Setting, err error) {
		t.Helper()
		err = in(t.Context(), s.pool, tenant, func(tx pgx.Tx) (err error) {
			out, err = put(t.Context(), tx, onByDefault, PutInput{
				Key: fakeKey, Enabled: on, Pin: adapter.Pin{Version: version, Config: json.RawMessage(config)},
				Match: func(v int64) bool { return v == match }, By: tenant,
			})
			return err
		})
		return out, err
	}

	t.Run("no row gives the default and writes nothing", func(t *testing.T) {
		tenant := s.tenant(t)
		pin, on, err := readEnabled(t, s.pool, tenant, onByDefault, fakeKey)
		if err != nil || !on || pin.Version != 2 || string(pin.Config) != "{}" {
			t.Errorf("= %+v %v %v, want version 2, on", pin, on, err)
		}
		if _, on, err := readEnabled(t, s.pool, tenant, offByDefault, fakeKey); err != nil || on {
			t.Errorf("off by default: %v %v", on, err)
		}
		s.wantWrites(t, tenant, 0, "")
	})

	t.Run("the exported functions use this release's catalogue", func(t *testing.T) {
		tenant := s.tenant(t)
		ctx := as(t, tenant)
		if err := in(ctx, s.pool, tenant, func(tx pgx.Tx) error {
			pin, on, err := Enabled(ctx, tx, "webhook.generic")
			if err != nil || on || pin.Version != 1 {
				t.Errorf("Enabled = %+v %v %v, want version 1, off", pin, on, err)
			}
			_, err = EnsurePinned(ctx, tx, "webhook.generic")
			if !errors.Is(err, ErrDisabled) {
				t.Errorf("EnsurePinned = %v, want ErrDisabled", err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		s.wantWrites(t, tenant, 0, "")
	})

	t.Run("errors are never off", func(t *testing.T) {
		tenant := s.tenant(t)
		if _, _, err := readEnabled(t, s.pool, tenant, onByDefault, "webhook.nope"); !errors.Is(err, ErrUnknown) {
			t.Errorf("unknown key: %v, want ErrUnknown", err)
		}
		ctx, cancel := context.WithCancel(t.Context())
		_ = in(t.Context(), s.pool, tenant, func(tx pgx.Tx) error {
			cancel()
			if _, _, err := enabled(ctx, tx, onByDefault, fakeKey); err == nil {
				t.Error("a failed query gave no error")
			}
			return errors.New("roll back")
		})
		_ = in(t.Context(), s.pool, tenant, func(tx pgx.Tx) error {
			_, _ = tx.Exec(t.Context(), "SELECT 1/0") // aborts the transaction
			if _, _, err := enabled(t.Context(), tx, onByDefault, fakeKey); err == nil {
				t.Error("an aborted transaction gave no error")
			}
			return errors.New("roll back")
		})
	})

	t.Run("a stored version that the release lacks", func(t *testing.T) {
		tenant := s.tenant(t)
		s.storeRow(t, tenant, fakeKey, true, 9, `{"region":"eu"}`)
		if _, _, err := readEnabled(t, s.pool, tenant, onByDefault, fakeKey); !errors.Is(err, ErrVersionUnsupported) {
			t.Errorf("Enabled = %v, want ErrVersionUnsupported", err)
		}
		ctx := as(t, tenant)
		if _, err := pinned(ctx, tenant, onByDefault); !errors.Is(err, ErrVersionUnsupported) {
			t.Errorf("EnsurePinned = %v, want ErrVersionUnsupported", err)
		}
		if err := in(ctx, s.pool, tenant, func(tx pgx.Tx) error {
			all, err := list(ctx, tx, onByDefault)
			if err == nil && (len(all) != 1 || all[0].Pin.Version != 9 || all[0].Version != 1 || all[0].Current().Version != 2) {
				t.Errorf("list = %+v, want the row as stored", all)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("list is sorted and matches each row to its connector", func(t *testing.T) {
		tenant := s.tenant(t)
		other := fake(1, false, false)
		other.Key = "webhook.aaa"
		third := fake(1, false, false)
		third.Key = "webhook.zzz"
		s.storeRow(t, tenant, fakeKey, false, 1, `{"region":"us"}`)
		s.storeRow(t, tenant, "webhook.zzz", true, 1, `{"region":"eu"}`)
		s.storeRow(t, tenant, "webhook.gone", true, 1, `{}`) // this release has no such connector
		if err := in(t.Context(), s.pool, tenant, func(tx pgx.Tx) error {
			all, err := list(t.Context(), tx, append([]adapter.Descriptor{third, other}, onByDefault...))
			if err != nil {
				return err
			}
			var got []string
			for _, x := range all {
				got = append(got, x.Current().Key+" "+string(x.Pin.Config))
			}
			if want := `webhook.aaa {}|webhook.fake {"region": "us"}|webhook.zzz {"region": "eu"}`; strings.Join(got, "|") != want {
				t.Errorf("list = %q, want %q", strings.Join(got, "|"), want)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	// CI-A2 and CI-A3 of ADR-023.
	t.Run("a change applies at once on another server and to no other tenant", func(t *testing.T) {
		a, b := s.tenant(t), s.tenant(t)
		if _, _, err := readEnabled(t, s.second, a, onByDefault, fakeKey); err != nil {
			t.Fatal(err) // both servers have read the old state
		}
		if _, err := change(t, a, false, 1, `{"region":"us"}`, 0); err != nil {
			t.Fatal(err)
		}
		if pin, on, err := readEnabled(t, s.second, a, onByDefault, fakeKey); err != nil || on || pin.Version != 1 {
			t.Errorf("A on the second server = %+v %v %v, want version 1, off", pin, on, err)
		}
		if pin, on, err := readEnabled(t, s.second, b, onByDefault, fakeKey); err != nil || !on || pin.Version != 2 {
			t.Errorf("B = %+v %v %v, want its default", pin, on, err)
		}
	})

	t.Run("EnsurePinned stores the default once", func(t *testing.T) {
		tenant := s.tenant(t)
		ctx := as(t, tenant)
		for range 2 {
			if pin, err := pinned(ctx, tenant, onByDefault); err != nil || pin.Version != 2 || string(pin.Config) != "{}" {
				t.Fatalf("= %+v, %v", pin, err)
			}
		}
		s.wantWrites(t, tenant, 1, "create 1")
		if n := s.count(t, "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND actor_principal_id = $1", tenant); n != 1 {
			t.Errorf("entries that name the caller = %d, want 1", n)
		}
		// A later release has a newer version; the tenant keeps its own.
		if pin, _, err := readEnabled(t, s.pool, tenant, append(onByDefault, fake(4, true, false)), fakeKey); err != nil || pin.Version != 2 {
			t.Errorf("after a release = %+v, %v; want version 2", pin, err)
		}
	})

	t.Run("two EnsurePinned at once", func(t *testing.T) {
		tenant := s.tenant(t)
		ctx := as(t, tenant)
		inserted, second := make(chan struct{}), make(chan error, 1)
		go func() {
			<-inserted
			// Blocks on the first caller's uncommitted row.
			pin, err := pinned(ctx, tenant, onByDefault)
			if err == nil && pin.Version != 2 {
				err = errors.New("the second caller got another version")
			}
			second <- err
		}()
		if err := in(ctx, s.pool, tenant, func(tx pgx.Tx) error {
			if _, err := ensurePinned(ctx, tx, onByDefault, fakeKey); err != nil {
				return err
			}
			close(inserted)
			s.waitForLock(t)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-second; err != nil {
			t.Errorf("second caller: %v", err)
		}
		s.wantWrites(t, tenant, 1, "create 1")
	})

	t.Run("EnsurePinned loses to an admin who switches off", func(t *testing.T) {
		tenant := s.tenant(t)
		ctx := as(t, tenant)
		put1, second := make(chan struct{}), make(chan error, 1)
		go func() {
			<-put1
			_, err := pinned(ctx, tenant, onByDefault)
			second <- err
		}()
		if err := in(ctx, s.pool, tenant, func(tx pgx.Tx) error {
			_, err := put(ctx, tx, onByDefault, PutInput{Key: fakeKey, Pin: adapter.Pin{Version: 1, Config: json.RawMessage(`{}`)},
				Match: func(v int64) bool { return v == 0 }, By: tenant})
			close(put1)
			if err == nil {
				s.waitForLock(t)
			}
			return err
		}); err != nil {
			t.Fatal(err)
		}
		if err := <-second; !errors.Is(err, ErrDisabled) {
			t.Errorf("EnsurePinned = %v, want ErrDisabled", err)
		}
		s.wantWrites(t, tenant, 1, "disable 1")
	})

	t.Run("EnsurePinned writes nothing when it is off or has no caller", func(t *testing.T) {
		tenant := s.tenant(t)
		ctx := as(t, tenant)
		if _, err := pinned(ctx, tenant, offByDefault); !errors.Is(err, ErrDisabled) {
			t.Errorf("off by default: %v, want ErrDisabled", err)
		}
		if _, err := pinned(t.Context(), tenant, onByDefault); !errors.Is(err, ErrNoActor) {
			t.Errorf("no caller: %v, want ErrNoActor", err)
		}
		s.wantWrites(t, tenant, 0, "")
		s.storeRow(t, tenant, fakeKey, false, 1, `{}`)
		if _, err := pinned(ctx, tenant, onByDefault); !errors.Is(err, ErrDisabled) {
			t.Errorf("switched off: %v, want ErrDisabled", err)
		}
		s.wantWrites(t, tenant, 1, "")
	})

	t.Run("put audits each action and raises the version", func(t *testing.T) {
		tenant := s.tenant(t)
		for i, c := range []struct {
			on      bool
			version int
		}{{true, 2}, {true, 2}, {false, 2}, {false, 3}, {true, 1}} { // on by default, so the first is no "enable"; 3 is deprecated
			out, err := change(t, tenant, c.on, c.version, `{"region":"eu"}`, int64(i))
			if err != nil || out.Version != int64(i+1) || out.Enabled != c.on || out.Pin.Version != c.version {
				t.Fatalf("change %d = %+v, %v", i, out, err)
			}
		}
		s.wantWrites(t, tenant, 1, "update 1, update 2, disable 3, update 4, enable 5")
	})

	t.Run("put refuses and writes nothing", func(t *testing.T) {
		tenant := s.tenant(t)
		var conflict *ConflictError
		if _, err := change(t, tenant, true, 1, `{}`, 1); !errors.As(err, &conflict) || conflict.Current != 0 {
			t.Errorf("stale: %v, want a conflict at 0", err)
		}
		if _, err := change(t, tenant, true, 7, `{}`, 0); !errors.Is(err, ErrVersionUnsupported) {
			t.Errorf("version 7: %v", err)
		}
		// The schema accepts these; the table cannot hold them.
		for _, note := range []string{strings.Repeat("x", 16384), `a\u0000b`} {
			var ce *ConfigError
			if _, err := change(t, tenant, true, 1, `{"note":"`+note+`"}`, 0); !errors.As(err, &ce) || ce.Fields[0].Rule != "storage" {
				t.Errorf("a note of %d bytes: %v, want a ConfigError", len(note), err)
			}
		}
		s.wantWrites(t, tenant, 0, "")
	})

	// The audit log refuses the value, so the change is not stored either. The
	// route turns the path into the pointer of a 422 (TestAdapterErrorNamesASecret).
	t.Run("put refuses a value that looks like a credential", func(t *testing.T) {
		tenant := s.tenant(t)
		var secret *audit.ErrSecretInDiff
		if _, err := change(t, tenant, true, 1, `{"note":"https://user:pass@example.test"}`, 0); !errors.As(err, &secret) || string(secret.Path) != "/config/note" {
			t.Errorf("first change: %v, want ErrSecretInDiff at /config/note", err)
		}
		s.wantWrites(t, tenant, 0, "")
		if _, err := change(t, tenant, true, 1, `{}`, 0); err != nil {
			t.Fatal(err)
		}
		secret = nil
		if _, err := change(t, tenant, true, 1, `{"note":"https://user:pass@example.test"}`, 1); !errors.As(err, &secret) || string(secret.Path) != "/config/note" {
			t.Errorf("later change: %v, want ErrSecretInDiff at /config/note", err)
		}
		s.wantWrites(t, tenant, 1, "update 1")
	})

	t.Run("Put is refused through a host app", func(t *testing.T) {
		tenant := s.tenant(t)
		ctx := embedding.WithClient(t.Context(), embedding.Client{ClientID: "some-host", Share: 1})
		for _, on := range []bool{true, false} {
			err := in(ctx, s.pool, tenant, func(tx pgx.Tx) error {
				_, err := Put(ctx, tx, PutInput{Key: "webhook.generic", Enabled: on, Pin: adapter.Pin{Version: 1, Config: json.RawMessage(`{}`)},
					Match: func(v int64) bool { return v == 0 }, By: tenant})
				return err
			})
			if !errors.Is(err, ErrHostApp) {
				t.Errorf("enabled %v: %v, want ErrHostApp", on, err)
			}
		}
		s.wantWrites(t, tenant, 0, "")
	})

	t.Run("two first changes at once", func(t *testing.T) {
		tenant := s.tenant(t)
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i := range errs {
			wg.Go(func() { _, errs[i] = change(t, tenant, true, 1, `{}`, 0) })
		}
		wg.Wait()
		var conflict *ConflictError
		if (errs[0] == nil) == (errs[1] == nil) || !errors.As(errors.Join(errs...), &conflict) || conflict.Current != 1 {
			t.Errorf("errors = %v, want one conflict at 1", errs)
		}
		s.wantWrites(t, tenant, 1, "update 1")
	})
}

// waitForLock returns when a session waits for another transaction to end.
func (s store) waitForLock(t *testing.T) {
	t.Helper()
	for range 3000 {
		if s.count(t, "SELECT count(*) FROM pg_stat_activity WHERE usename = 'nava_app' AND wait_event_type = 'Lock' AND wait_event = 'transactionid'") > 0 {
			return
		}
		if _, err := s.super.Exec(t.Context(), "SELECT pg_sleep(0.01)"); err != nil {
			t.Fatal(err)
		}
	}
	t.Error("no session waited for the row")
}
