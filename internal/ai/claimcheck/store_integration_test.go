//go:build integration

// The store against a real PostgreSQL, migrated with the real migrations and
// reached as the real nava_worker role, under RLS. make test-integration
// (scripts/ci/test-integration.sh) sets NAVA_TEST_PG_URL to the shared
// cluster's superuser; this package drops and recreates the manifest's
// databases and roles there, so it runs one at a time with the others (-p 1).

package claimcheck

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/purge"
	"github.com/Navaladi2019/TicketingSystem/internal/secret"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

func testPassword(role string) (string, bool) { return "test-pw-" + role, true }

func superConfig(t *testing.T) *pgx.ConnConfig {
	t.Helper()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	cfg, err := pgx.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	return cfg
}

// database is a migrated platform database with tenants A and B.
type database struct {
	t      *testing.T
	super  *pgx.Conn
	worker *pgxpool.Pool
	name   string
}

func (d *database) pool(role string) *pgxpool.Pool {
	d.t.Helper()
	cfg, err := pgxpool.ParseConfig(os.Getenv("NAVA_TEST_PG_URL"))
	if err != nil {
		d.t.Fatal(err)
	}
	cfg.ConnConfig.User, cfg.ConnConfig.Database = role, d.name
	cfg.ConnConfig.Password, _ = testPassword(role)
	cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec // as the worker's, behind PgBouncer
	pool, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		d.t.Fatal(err)
	}
	d.t.Cleanup(pool.Close)
	return pool
}

func (d *database) exec(sql string, args ...any) {
	d.t.Helper()
	if _, err := d.super.Exec(context.Background(), sql, args...); err != nil {
		d.t.Fatalf("%s: %v", sql, err)
	}
}

func (d *database) count(sql string, args ...any) (n int) {
	d.t.Helper()
	if err := d.super.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		d.t.Fatalf("%s: %v", sql, err)
	}
	return n
}

func migrated(t *testing.T) *database {
	t.Helper()
	ctx := context.Background()
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		t.Fatal(err)
	}
	d := &database{t: t, name: m.PlatformDatabase}
	if d.super, err = pgx.ConnectConfig(ctx, superConfig(t)); err != nil {
		t.Fatal(err)
	}
	for _, name := range m.DatabaseNames() {
		d.exec("DROP DATABASE IF EXISTS " + pgx.Identifier{name}.Sanitize() + " WITH (FORCE)")
	}
	for _, r := range m.RoleNames() {
		d.exec("DROP ROLE IF EXISTS " + pgx.Identifier{r}.Sanitize())
	}
	_ = d.super.Close(ctx)
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, superConfig(t), m, testPassword, log); err != nil {
		t.Fatalf("db-roles: %v", err)
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		t.Fatal(err)
	}
	owner := superConfig(t)
	owner.User, owner.Database = m.Owner(), m.PlatformDatabase
	owner.Password, _ = testPassword(m.Owner())
	if _, err := migrate.Run(ctx, owner, db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	super := superConfig(t)
	super.Database = m.PlatformDatabase
	if d.super, err = pgx.ConnectConfig(ctx, super); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.super.Close(context.Background()) })
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		if _, err := platformtest.ExecTenant(ctx, d.super, platformtest.Create, id, "INSERT INTO tenants (id, state) VALUES ($1, 'active')", id); err != nil {
			t.Fatal(err)
		}
	}
	d.worker = d.pool("nava_worker")
	return d
}

// newRun is an open run of tenant with a key. What the run points at (its
// record, agent and model) isn't there: this package doesn't read it.
func (d *database) newRun(tenant uuid.UUID) workerguard.AgentRun {
	d.t.Helper()
	run := workerguard.AgentRun{Tenant: tenant, ID: uuid.New()}
	d.exec("SET session_replication_role = replica")
	d.exec(`INSERT INTO agent_run (tenant_id, id, run_key, workflow_id, step_id, subject_record_id, agent_key, agent_version,
		model_config_id, model_config_version, autonomy)
		VALUES ($1, $2, 'wf:' || $2::uuid::text, 'nava.interpreter:1', gen_random_uuid(), $1, 'triage', 1, $1, 1, 'suggest')`, tenant, run.ID)
	d.exec("INSERT INTO agent_run_key (tenant_id, run_id, key) VALUES ($1, $2, sha256(gen_random_uuid()::text::bytea))", tenant, run.ID)
	d.exec("RESET session_replication_role")
	return run
}

// end ends run, ago before now.
func (d *database) end(run workerguard.AgentRun, ago string) {
	d.t.Helper()
	d.exec("SET session_replication_role = replica")
	d.exec("UPDATE agent_run SET status = 'cancelled', closed_at = now() - $2::interval WHERE id = $1", run.ID, ago)
	d.exec("RESET session_replication_role")
}

func (d *database) purge() {
	d.t.Helper()
	p, err := purge.New(d.pool("nava_purge"), sdkmetric.NewMeterProvider(), slog.New(slog.DiscardHandler), purge.Options{})
	if err != nil {
		d.t.Fatal(err)
	}
	for _, r := range p.Once(d.t.Context()) {
		if r.Err != nil {
			d.t.Errorf("purge %+v", r)
		}
	}
}

func TestPostgresStore(t *testing.T) {
	d := migrated(t)
	s := pgStore{d.worker}
	ctx := t.Context()
	none := secret.Value{}
	texts := []text{{"json/plain", []byte(`"` + secretText + `"`)}, {"binary/plain", []byte{0, 1, 255}}, {"binary/plain", nil}}

	t.Run("store and load", func(t *testing.T) {
		run := d.newRun(tenantA)
		macs, key, state, err := s.save(ctx, run, none, texts)
		if err != nil || len(macs) != 3 || !hasKey(key) || state != RunOpen {
			t.Fatalf("save: %v %v %v", macs, state, err)
		}
		again, _, _, err := s.save(ctx, run, key, texts)
		if err != nil || len(again) != 3 || again[0] != macs[0] {
			t.Fatalf("again: %v %v", again, err)
		}
		if n := d.count("SELECT count(*) FROM agent_payload WHERE run_id = $1", run.ID); n != 3 {
			t.Errorf("%d rows, want 3", n)
		}
		for name, c := range map[string]struct {
			key  secret.Value
			macs []mac
			all  bool
			want int
		}{"one": {none, macs[:1], false, 1}, "with the key": {key, macs[:2], false, 2}, "all": {none, macs[:1], true, 3}, "all with the key": {key, macs[:1], true, 3}} {
			got, err := s.load(ctx, run, c.key, c.macs, c.all)
			if err != nil || len(got.texts) != c.want || !hasKey(got.key) {
				t.Errorf("%s: %d texts, %v; want %d and the run's key", name, len(got.texts), err, c.want)
			}
			for m, x := range got.texts {
				if sum, err := macOf(got.key, x); err != nil || sum != m {
					t.Errorf("%s: text %x came back changed", name, m)
				}
			}
		}
	})

	t.Run("the same text twice at once is one row", func(t *testing.T) {
		run := d.newRun(tenantA)
		var wg sync.WaitGroup
		start := make(chan struct{})
		for range 8 {
			wg.Go(func() {
				<-start
				if _, _, _, err := s.save(ctx, run, none, texts[:2]); err != nil {
					t.Error(err)
				}
			})
		}
		close(start)
		wg.Wait()
		if n := d.count("SELECT count(*) FROM agent_payload WHERE run_id = $1", run.ID); n != 2 {
			t.Errorf("%d rows, want 2", n)
		}
	})

	t.Run("another tenant sees and writes nothing", func(t *testing.T) {
		run := d.newRun(tenantA)
		macs, _, _, err := s.save(ctx, run, none, texts)
		if err != nil {
			t.Fatal(err)
		}
		asB := workerguard.AgentRun{Tenant: tenantB, ID: run.ID}
		if got, err := s.load(ctx, asB, none, macs, true); err != nil || hasKey(got.key) || len(got.texts) != 0 || got.state != RunMissing {
			t.Errorf("B loaded %d texts of A, state %v, %v", len(got.texts), got.state, err)
		}
		if got, _, state, err := s.save(ctx, asB, none, texts); err != nil || got != nil || state != RunMissing {
			t.Errorf("B stored %v in A's run, %v, %v", got, state, err)
		}
		// Inside B's transaction, A's ids find nothing either: RLS.
		if err := tenancy.InTenantTx(ctx, d.worker, tenantB, func(tx pgx.Tx) error {
			if _, err := ReadRunKey(ctx, tx, run); !errors.Is(err, ErrKeyMissing) {
				t.Errorf("A's key read as B: %v", err)
			}
			if st, err := ReadRunState(ctx, tx, run, false); err != nil || st != RunMissing {
				t.Errorf("A's run read as B: %v, %v", st, err)
			}
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM agent_payload").Scan(&n); err != nil || n != 0 {
				t.Errorf("B sees %d texts, %v", n, err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
		if n := d.count("SELECT count(*) FROM agent_payload WHERE run_id = $1", run.ID); n != 3 {
			t.Errorf("%d rows, want 3", n)
		}
	})

	t.Run("the state of a run", func(t *testing.T) {
		open, ended := d.newRun(tenantA), d.newRun(tenantA)
		d.end(ended, "1 second")
		for run, want := range map[workerguard.AgentRun]RunState{open: RunOpen, ended: RunHasEnded, {Tenant: tenantA, ID: uuid.New()}: RunMissing} {
			if st, err := s.state(ctx, run); err != nil || st != want {
				t.Errorf("state %v, %v; want %v", st, err, want)
			}
		}
		// FOR SHARE holds off the end of the run until the write commits.
		if err := tenancy.InTenantTx(ctx, d.worker, tenantA, func(tx pgx.Tx) error {
			if st, err := ReadRunState(ctx, tx, open, true); err != nil || st != RunOpen {
				t.Errorf("state %v, %v", st, err)
			}
			_, err := d.super.Exec(ctx, "SELECT 1 FROM agent_run WHERE id = $1 FOR UPDATE NOWAIT", open.ID)
			if err == nil || !strings.Contains(err.Error(), "55P03") {
				t.Errorf("the row isn't locked: %v", err)
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("the purge", func(t *testing.T) {
		due, recent, open := d.newRun(tenantA), d.newRun(tenantA), d.newRun(tenantA)
		macs := map[workerguard.AgentRun][]mac{}
		keys := map[workerguard.AgentRun]secret.Value{}
		for _, run := range []workerguard.AgentRun{due, recent, open} {
			var err error
			if macs[run], keys[run], _, err = s.save(ctx, run, none, texts); err != nil {
				t.Fatal(err)
			}
		}
		d.end(due, "31 days") // no settings row: 30 days
		d.end(recent, "1 hour")
		d.purge()
		for run, want := range map[workerguard.AgentRun]int{due: 0, recent: 3, open: 3} {
			if got, err := s.load(ctx, run, none, macs[run], false); err != nil || len(got.texts) != want || hasKey(got.key) != (want > 0) {
				t.Errorf("after the purge %d texts, key %t, %v; want %d", len(got.texts), hasKey(got.key), err, want)
			}
		}
		if got, err := s.load(ctx, due, none, macs[due], false); err != nil || got.state != RunHasEnded {
			t.Errorf("state %v, %v", got.state, err)
		}
		// A worker that still has the key can't bring a text back: 23503.
		for name, key := range map[string]secret.Value{"without the key": none, "with the key": keys[due]} {
			if got, _, state, err := s.save(ctx, due, key, texts); err != nil || got != nil || state != RunHasEnded {
				t.Errorf("stored %s after the purge: %v, %v, %v", name, got, state, err)
			}
		}
		if n := d.count("SELECT count(*) FROM agent_payload WHERE run_id = $1", due.ID); n != 0 {
			t.Errorf("%d rows after the purge", n)
		}
	})

	t.Run("an agent on this store", func(t *testing.T) {
		run := d.newRun(tenantA)
		e := newEnv(t, s)
		f := e.begin(run, twoTurns, turn)
		f.AwaitTimer()
		d.end(run, "31 days")
		d.purge()
		f.FireTimers()
		e.wantQuietEnd(f)
		e.wantNoText(f)
	})

	t.Run("a closed pool", func(t *testing.T) {
		pool := d.pool("nava_worker")
		pool.Close()
		run := d.newRun(tenantA)
		if _, err := (pgStore{pool}).load(ctx, run, none, []mac{{}}, false); err == nil {
			t.Error("load succeeded")
		}
		if _, _, _, err := (pgStore{pool}).save(ctx, run, none, texts); err == nil {
			t.Error("save succeeded")
		}
	})
}
