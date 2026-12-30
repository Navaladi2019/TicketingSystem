//go:build integration

// The hourly check against a real PostgreSQL, migrated with the real
// migrations, as nava_worker under RLS, and an in-process Temporal frontend.
// make test-integration sets NAVA_TEST_PG_URL to the shared cluster's
// superuser; the package drops and recreates the manifest's databases and
// roles there once per run, and each test works in tenants of its own.

package runcheck_test

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	enumspb "go.temporal.io/api/enums/v1"
	workflowpb "go.temporal.io/api/workflow/v1"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/runchecktest"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/temporalstatus"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

type itEnv struct {
	super   *pgx.Conn // the platform database as superuser: seeding and reading back
	worker  *pgxpool.Pool
	app     *pgxpool.Pool
	onboard *pgxpool.Pool // suspends a tenant
}

//nolint:gochecknoglobals // one migrated cluster per package run
var (
	envOnce sync.Once
	envErr  error
	shared  itEnv
)

func migrated(t *testing.T) itEnv {
	t.Helper()
	url := os.Getenv("NAVA_TEST_PG_URL")
	if url == "" {
		t.Fatal("NAVA_TEST_PG_URL is not set; run make test-integration")
	}
	envOnce.Do(func() { shared, envErr = setup(context.Background(), url) })
	if envErr != nil {
		t.Fatal(envErr)
	}
	return shared
}

func setup(ctx context.Context, url string) (itEnv, error) {
	password := func(role string) (string, bool) { return "test-pw-" + role, true }
	super, err := pgx.ParseConfig(url)
	if err != nil {
		return itEnv{}, err
	}
	m, am, err := audited.Load(db.Grants(), db.AuditedTables())
	if err != nil {
		return itEnv{}, err
	}
	g, err := catalog.ParseGlobalTables(db.GlobalTables())
	if err != nil {
		return itEnv{}, err
	}
	conn, err := pgx.ConnectConfig(ctx, super)
	if err != nil {
		return itEnv{}, err
	}
	for _, d := range m.DatabaseNames() {
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+pgx.Identifier{d}.Sanitize()+" WITH (FORCE)"); err != nil {
			return itEnv{}, err
		}
	}
	for _, r := range m.RoleNames() {
		if _, err := conn.Exec(ctx, "DROP ROLE IF EXISTS "+pgx.Identifier{r}.Sanitize()); err != nil {
			return itEnv{}, err
		}
	}
	_ = conn.Close(ctx)
	log := slog.New(slog.DiscardHandler)
	if _, err := roles.Run(ctx, super, m, password, log); err != nil {
		return itEnv{}, err
	}
	as := func(role string) *pgx.ConnConfig {
		c := super.Copy()
		c.User, c.Database = role, m.PlatformDatabase
		c.Password, _ = password(role)
		return c
	}
	if _, err := migrate.Run(ctx, as(m.Owner()), db.Migrations(), m, am, g, log, migrate.Options{LockRetrySeconds: 1}); err != nil {
		return itEnv{}, err
	}
	platformSuper := super.Copy()
	platformSuper.Database = m.PlatformDatabase
	var e itEnv
	if e.super, err = pgx.ConnectConfig(ctx, platformSuper); err != nil {
		return itEnv{}, err
	}
	for role, pool := range map[string]**pgxpool.Pool{"nava_worker": &e.worker, "nava_app": &e.app, "nava_onboard": &e.onboard} {
		cfg, err := pgxpool.ParseConfig("")
		if err != nil {
			return itEnv{}, err
		}
		cfg.ConnConfig = as(role)
		cfg.ConnConfig.DefaultQueryExecMode = pgx.QueryExecModeExec // as the worker's, behind PgBouncer
		if *pool, err = pgxpool.NewWithConfig(ctx, cfg); err != nil {
			return itEnv{}, err
		}
	}
	return e, nil
}

func (e itEnv) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := e.super.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func (e itEnv) newTenant(t *testing.T) uuid.UUID {
	t.Helper()
	id := uuid.New()
	if _, err := platformtest.ExecTenant(context.Background(), e.super, platformtest.Create, id,
		"INSERT INTO tenants (id, state) VALUES ($1, 'active')", id); err != nil {
		t.Fatal(err)
	}
	return id
}

// newRun seeds a record of tenant and an open run of kind on it.
func (e itEnv) newRun(t *testing.T, tenant uuid.UUID, kind string) uuid.UUID {
	t.Helper()
	run, record := uuid.New(), uuid.New()
	e.exec(t, `WITH r AS (INSERT INTO records (tenant_id, id) VALUES ($1, $2) RETURNING tenant_id, id, version)
		INSERT INTO audit_log (tenant_id, id, domain, action, subject_type, subject_id, version_after, actor_system, source)
		SELECT tenant_id, gen_random_uuid(), 'record', 'create', 'record', id, version, 'system', 'system' FROM r`, tenant, record)
	e.exec(t, "INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind) VALUES ($1, $2, $3, $4)", tenant, run, record, kind)
	return run
}

func answer(s enumspb.WorkflowExecutionStatus) *runchecktest.Response {
	return &runchecktest.Response{WorkflowExecutionInfo: &workflowpb.WorkflowExecutionInfo{Status: s}}
}

// The adapter asks about exactly t:<verified tenant>:<the row's kind>:<run>.
// Another tenant's run is not found, and Temporal is never asked about it: the
// server would answer, because the id has a tenant prefix.
func TestThePortAsksOnlyAboutTheVerifiedTenantsRuns(t *testing.T) {
	e := migrated(t)
	a, b := e.newTenant(t), e.newTenant(t)
	runA, runB, other := e.newRun(t, a, outbox.InterpreterKind), e.newRun(t, b, outbox.InterpreterKind), e.newRun(t, a, "approval")
	f := &runchecktest.Frontend{Answer: func(context.Context, string) (*runchecktest.Response, error) {
		return answer(enumspb.WORKFLOW_EXECUTION_STATUS_RUNNING), nil
	}}
	port := temporalstatus.Runs{Pool: e.worker, Client: runchecktest.Dial(t, f)}
	ctx := workerguard.ContextWithTenant(context.Background(), a)
	for _, run := range []uuid.UUID{runA, other} {
		if got, err := port.Status(ctx, run); err != nil || got.Status != runcheck.Running {
			t.Errorf("%s: %+v, %v; want running", run, got, err)
		}
	}
	for name, run := range map[string]uuid.UUID{"tenant B's run": runB, "no run": uuid.New()} {
		if got, err := port.Status(ctx, run); !errors.Is(err, runcheck.ErrRunNotFound) || got != (runcheck.Answer{}) {
			t.Errorf("%s: %+v, %v; want ErrRunNotFound", name, got, err)
		}
	}
	want := []string{fmt.Sprintf("t:%s:nava.interpreter:%s", a, runA), fmt.Sprintf("t:%s:approval:%s", a, other)}
	asks := f.Asks()
	if len(asks) != len(want) {
		t.Fatalf("%d describes, want %d", len(asks), len(want))
	}
	for i, req := range asks {
		if id := req.GetExecution().GetWorkflowId(); id != want[i] || req.GetExecution().GetRunId() != "" {
			t.Errorf("describe %d asks about %s (run %q), want %s and no run id", i, id, req.GetExecution().GetRunId(), want[i])
		}
	}
}
