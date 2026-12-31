//go:build integration

// The rows of an agent's run against a real PostgreSQL, migrated with the real
// migrations and reached as nava_worker and nava_app under RLS. As in
// internal/workerguard, the package recreates the cluster's databases and roles.

package agent

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Navaladi2019/TicketingSystem/db"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/db/audited"
	"github.com/Navaladi2019/TicketingSystem/internal/db/catalog"
	"github.com/Navaladi2019/TicketingSystem/internal/db/migrate"
	"github.com/Navaladi2019/TicketingSystem/internal/db/roles"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

//nolint:gochecknoglobals // constants
var (
	tenantA = uuid.MustParse("0192f3a0-0000-7000-8000-00000000000a")
	tenantB = uuid.MustParse("0192f3a0-0000-7000-8000-00000000000b")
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

// world is a database in which each tenant has a record, an agent version and a
// model, all with the tenant's id, and a person of the same id.
type world struct {
	*database
	app  *pgxpool.Pool
	runs Runs
}

func newWorld(t *testing.T) *world {
	t.Helper()
	w := &world{database: migrated(t)}
	w.app, w.runs = w.pool("nava_app"), Runs{Pool: w.worker}
	w.exec("SET session_replication_role = replica") // rows without their own history
	for _, id := range []uuid.UUID{tenantA, tenantB} {
		w.exec("INSERT INTO records (tenant_id, id) VALUES ($1, $1)", id)
		w.exec(`INSERT INTO principals (tenant_id, id, keycloak_user_id, enabled, federated_links, synced_at)
			VALUES ($1, $1, $1::uuid::text, true, '[]', now())`, id)
		w.exec("INSERT INTO agent_version (tenant_id, agent_key, version, source, spec) VALUES ($1, 'triage', 1, 'platform', '{}')", id)
		w.exec(`INSERT INTO ai_model_config (tenant_id, id, version, role, adapter, base_url, model, created_by)
			VALUES ($1, $1, 1, 'triage', 'ai.openai_compatible', 'https://models.example.test/v1', 'm', $1)`, id)
	}
	w.exec("RESET session_replication_role")
	return w
}

func as(tenant uuid.UUID) context.Context {
	return workerguard.ContextWithTenant(context.Background(), tenant)
}

// parent is an open interpreter run of tenant that another workflow started.
func (w *world) parent(tenant uuid.UUID) (workflowID string, ref uuid.UUID) {
	w.t.Helper()
	ref = uuid.New()
	w.exec(`INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id, starter_version_ids, starter_step_ids)
		VALUES ($1, $2, $1, $3, gen_random_uuid(), ARRAY[gen_random_uuid()], ARRAY[gen_random_uuid()])`, tenant, ref, outbox.InterpreterKind)
	return workerguard.WorkflowID(tenant, outbox.InterpreterKind, ref), ref
}

func newRun(tenant uuid.UUID, parent string) NewRun {
	return NewRun{ParentID: parent, Step: uuid.New(), Agent: def.AgentRef{Key: "triage", Version: 1},
		Autonomy: def.AutonomySuggest, Model: settings.Version{ID: tenant, Number: 1}}
}

// start is an open run of tenant and what it was created with.
func (w *world) start(tenant uuid.UUID) (RunRef, NewRun) {
	w.t.Helper()
	id, _ := w.parent(tenant)
	n := newRun(tenant, id)
	run, err := w.runs.Create(as(tenant), n)
	if err != nil {
		w.t.Fatal(err)
	}
	return run, n
}

func (w *world) stage(run RunRef, n NewRun, callNo int, wait int32) Suggestion {
	w.t.Helper()
	s, err := w.runs.Stage(as(run.Tenant), run, n.Step, Staged{CallNo: callNo, Action: "triage", Target: []byte(`{}`), Payload: []byte(`{}`), Wait: wait})
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// decide is a person's decision, as the API will make it.
func (w *world) decide(run RunRef, suggestion uuid.UUID, accept bool) error {
	return tenancy.InTenantTx(context.Background(), w.app, run.Tenant, func(tx pgx.Tx) error {
		return Decide(context.Background(), tx, run, suggestion, accept, run.Tenant)
	})
}

func (w *world) ran(run RunRef, callNo int) {
	w.t.Helper()
	w.exec("UPDATE agent_action SET status = 'applied' WHERE run_id = $1 AND call_no = $2", run.ID, callNo)
}

// stop is ADR-024-E1 E1-3 for one agent, as the API does it.
func (w *world) stop(run RunRef) error {
	return tenancy.InTenantTx(context.Background(), w.app, run.Tenant, func(tx pgx.Tx) error {
		for _, sql := range []string{
			"SELECT 1 FROM workflow_ref WHERE outbox_id = $1 AND closed_at IS NULL FOR UPDATE",
			"SELECT 1 FROM agent_run WHERE id = $1 AND closed_at IS NULL FOR UPDATE",
			"UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1 AND closed_at IS NULL",
			"UPDATE agent_run SET closed_at = now(), status = 'cancelled' WHERE id = $1 AND closed_at IS NULL",
		} {
			if _, err := tx.Exec(context.Background(), sql, run.ID); err != nil {
				return err
			}
		}
		return nil
	})
}

func wantClosed(t *testing.T, what string, err error) {
	t.Helper()
	if !workerguard.IsRunClosed(err) {
		t.Errorf("%s: %v, want nava.RunClosed", what, err)
	}
}

func TestRuns(t *testing.T) {
	w := newWorld(t)
	for name, test := range map[string]func(*testing.T, *world){
		"create twice":           createTwice,
		"create refuses":         createRefuses,
		"create waits for stop":  createWaitsForStop,
		"offer once":             offerOnce,
		"which path":             whichPath,
		"finish refuses":         finishRefuses,
		"a stopped run":          stoppedRun,
		"expires_at":             expiresAt,
		"accept against expiry":  acceptAgainstExpiry,
		"a decision too late":    lateDecision,
		"another tenant":         otherTenant,
		"stop waits for a write": stopWaitsForAWrite,
		"stop and finish":        stopAndFinish,
	} {
		t.Run(name, func(t *testing.T) { w.t = t; test(t, w) })
	}
}

// ADR-012-E4: the creating activity is repeated: one of each row, with the
// parent's version and starters (D-13-20). Also twice at the same moment.
func createTwice(t *testing.T, w *world) {
	parent, ref := w.parent(tenantA)
	n := newRun(tenantA, parent)
	got := make([]RunRef, 8)
	var wg sync.WaitGroup
	for i := range got {
		wg.Go(func() {
			var err error
			if got[i], err = w.runs.Create(as(tenantA), n); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	run := got[0]
	if slices.ContainsFunc(got, func(r RunRef) bool { return r != run }) || run.ID == uuid.Nil {
		t.Fatalf("runs %v, want one", got)
	}
	for what, sql := range map[string]string{
		"agent_run": `SELECT count(*) FROM agent_run a JOIN workflow_ref p ON p.outbox_id = $2 AND a.run_key = 'wf:' || $3::text || ':' || a.step_id
			AND a.workflow_id = $3 AND a.subject_record_id = p.record_id AND a.status = 'starting' AND a.definition_version_id = p.definition_version_id
			AND a.starter_version_ids = p.starter_version_ids AND a.starter_step_ids = p.starter_step_ids WHERE a.id = $1`,
		"agent_run_key": "SELECT count(*) FROM agent_run_key WHERE run_id = $1 AND $2::uuid IS NOT NULL AND $3::text <> ''",
		"workflow_ref":  "SELECT count(*) FROM workflow_ref WHERE outbox_id = $1 AND kind = 'nava.agent' AND record_id = tenant_id AND $2::uuid IS NOT NULL AND $3::text <> ''",
	} {
		if c := w.count(sql, run.ID, ref, parent); c != 1 {
			t.Errorf("%d rows of %s, want 1", c, what)
		}
	}
	if err := errors.Join(w.runs.Begin(as(tenantA), run), w.runs.Begin(as(tenantA), run)); err != nil {
		t.Error(err)
	}
	if w.count("SELECT count(*) FROM agent_run WHERE id = $1 AND status = 'running'", run.ID) != 1 {
		t.Error("the run is not running")
	}
}

func createRefuses(t *testing.T, w *world) {
	parent, ref := w.parent(tenantA)
	w.exec("UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1", ref)
	n := newRun(tenantA, parent)
	_, err := w.runs.Create(as(tenantA), n)
	wantClosed(t, "a closed parent", err)
	if c := w.count("SELECT count(*) FROM agent_run WHERE step_id = $1", n.Step); c != 0 {
		t.Errorf("%d agents under a closed parent", c)
	}
	// ADR-012-E6 test 12: an ended agent, whose key the purge has deleted.
	run, n := w.start(tenantA)
	if _, err := w.runs.Finish(as(tenantA), run, false); err != nil {
		t.Fatal(err)
	}
	w.exec("DELETE FROM agent_run_key WHERE run_id = $1", run.ID)
	_, err = w.runs.Create(as(tenantA), n)
	wantClosed(t, "an ended agent", err)
	if c := w.count("SELECT count(*) FROM agent_run_key WHERE run_id = $1", run.ID); c != 0 {
		t.Error("an ended run got a new key")
	}
	if exit, err := w.runs.Outcome(as(tenantA), n.ParentID, n.Step); err != nil || exit != workerguard.ExitNext {
		t.Errorf("outcome %q, %v; want the stored path", exit, err)
	}
	if _, err := w.runs.Create(as(tenantA), newRun(tenantA, workerguard.WorkflowID(tenantA, workerguard.AgentWorkflowType, uuid.New()))); !isNoRow(err) {
		t.Errorf("an agent as the parent: %v", err)
	}
}

// ADR-012-E4 E4-3: while the parent is being stopped, no agent is created under
// it. Without FOR SHARE on the parent's row, Create would not wait and would
// still see it open.
func createWaitsForStop(t *testing.T, w *world) {
	parent, ref := w.parent(tenantA)
	n := newRun(tenantA, parent)
	created := make(chan error, 1)
	err := tenancy.InTenantTx(context.Background(), w.app, tenantA, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), "UPDATE workflow_ref SET closed_at = now(), outcome = 'stopped' WHERE outbox_id = $1", ref); err != nil {
			return err
		}
		go func() { _, err := w.runs.Create(as(tenantA), n); created <- err }()
		select {
		case err := <-created:
			t.Errorf("Create did not wait: %v", err)
			created <- err
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	wantClosed(t, "a parent stopped meanwhile", <-created)
	if c := w.count("SELECT count(*) FROM agent_run WHERE step_id = $1", n.Step); c != 0 {
		t.Error("an agent was created under a stopped parent")
	}
}

// offered is an Executor that offers what it is told, once.
type offered struct {
	RefuseAll
	actions []string
	leftOut bool
	asked   int
}

func (o *offered) Offered(context.Context, RunRef) ([]string, bool, error) {
	o.asked++
	return o.actions, o.leftOut, nil
}

// A3-T14: a repeated activity gives the same list, although the actions have
// changed since.
func offerOnce(t *testing.T, w *world) {
	run, _ := w.start(tenantA)
	first := &offered{actions: []string{"triage"}, leftOut: true}
	for range 2 {
		o, err := w.runs.Offer(as(tenantA), run, first)
		if err != nil || !slices.Equal(o.Actions, []string{"triage"}) || !o.LeftOut {
			t.Errorf("offer %+v, %v", o, err)
		}
		first.actions, first.leftOut = nil, false
	}
	if first.asked != 1 {
		t.Errorf("asked %d times", first.asked)
	}
	none, _ := w.start(tenantA)
	for _, tools := range []Executor{RefuseAll{}, &offered{actions: []string{"late"}}} {
		if o, err := w.runs.Offer(as(tenantA), none, tools); err != nil || len(o.Actions) != 0 || !o.LeftOut {
			t.Errorf("an empty offer: %+v, %v", o, err)
		}
	}
}

// ADR-012-A3 CI-2 over the rows, and CI-5: a repeated end returns the same path.
func whichPath(t *testing.T, w *world) {
	for _, c := range []struct {
		name    string
		does    func(RunRef, NewRun)
		failed  bool
		want    workerguard.Exit
		applied int
	}{
		{"nothing proposed", func(RunRef, NewRun) {}, false, workerguard.ExitNext, 0},
		{"rejected", func(r RunRef, n NewRun) { w.answer(r, n, 0, false) }, false, workerguard.ExitOnRejected, 0},
		{"accepted and ran", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0) }, false, workerguard.ExitNext, 1},
		{"rejected, then ran", func(r RunRef, n NewRun) { w.answer(r, n, 0, false); w.answer(r, n, 1, true); w.ran(r, 1) }, false, workerguard.ExitNext, 1},
		{"ran, then rejected", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0); w.answer(r, n, 1, false) }, false, workerguard.ExitNext, 1},
		{"timed out", func(r RunRef, n NewRun) { w.stage(r, n, 0, 60); w.expireNow(r) }, false, workerguard.ExitOnTimeout, 0},
		{"ran, then timed out", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0); w.stage(r, n, 1, 60); w.expireNow(r) }, false, workerguard.ExitOnTimeout, 1},
		{"failed", func(RunRef, NewRun) {}, true, workerguard.ExitOnError, 0},
		{"ran, then failed", func(r RunRef, n NewRun) { w.answer(r, n, 0, true); w.ran(r, 0) }, true, workerguard.ExitOnError, 1},
		{"failed with an open suggestion", func(r RunRef, n NewRun) { w.stage(r, n, 0, 60) }, true, workerguard.ExitOnError, 0},
	} {
		run, n := w.start(tenantA)
		if _, err := w.runs.Outcome(as(tenantA), n.ParentID, n.Step); !errors.Is(err, ErrOpen) {
			t.Errorf("%s: outcome of an open run: %v", c.name, err)
		}
		c.does(run, n)
		// The answer of the first is lost; the repeat even claims otherwise.
		for _, failed := range []bool{c.failed, !c.failed} {
			if exit, err := w.runs.Finish(as(tenantA), run, failed); err != nil || exit != c.want {
				t.Errorf("%s: %q, %v; want %s", c.name, exit, err, c.want)
			}
		}
		if exit, err := w.runs.Outcome(as(tenantA), n.ParentID, n.Step); err != nil || exit != c.want {
			t.Errorf("%s: outcome %q, %v; want %s", c.name, exit, err, c.want)
		}
		if w.count(`SELECT count(*) FROM agent_run a JOIN workflow_ref r ON r.outbox_id = a.id
			WHERE a.id = $1 AND a.applied_count = $2 AND a.closed_at = r.closed_at AND r.outcome = $3`,
			run.ID, c.applied, map[bool]string{true: "failed", false: "completed"}[c.failed]) != 1 {
			t.Errorf("%s: the two rows don't agree", c.name)
		}
	}
}

func (w *world) answer(run RunRef, n NewRun, callNo int, accept bool) {
	w.t.Helper()
	if err := w.decide(run, w.stage(run, n, callNo, 60).ID, accept); err != nil {
		w.t.Fatal(err)
	}
}

func (w *world) expireNow(run RunRef) {
	w.t.Helper()
	w.exec("UPDATE ai_suggestion SET expires_at = now() WHERE run_id = $1 AND status = 'pending'", run.ID)
	if _, err := w.runs.Expire(as(run.Tenant), run); err != nil {
		w.t.Fatal(err)
	}
}

func finishRefuses(t *testing.T, w *world) {
	run, n := w.start(tenantA)
	s := w.stage(run, n, 0, 60)
	if _, err := w.runs.Finish(as(tenantA), run, false); !errors.Is(err, ErrUnfinished) {
		t.Errorf("with an open suggestion: %v", err)
	}
	if err := w.decide(run, s.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := w.runs.Finish(as(tenantA), run, false); !errors.Is(err, ErrUnfinished) {
		t.Errorf("with an accepted action that hasn't run: %v", err)
	}
	w.ran(run, 0)
	if exit, err := w.runs.Finish(as(tenantA), run, false); err != nil || exit != workerguard.ExitNext {
		t.Errorf("after it ran: %q, %v", exit, err)
	}
}

// ADR-024-E1 E1-6: a stopped run takes no path and writes nothing more.
func stoppedRun(t *testing.T, w *world) {
	run, n := w.start(tenantA)
	s := w.stage(run, n, 0, 60)
	if err := w.stop(run); err != nil {
		t.Fatal(err)
	}
	ctx := as(tenantA)
	for what, do := range map[string]func() error{
		"begin": func() error { return w.runs.Begin(ctx, run) },
		"offer": func() error { _, err := w.runs.Offer(ctx, run, RefuseAll{}); return err },
		"stage": func() error {
			_, err := w.runs.Stage(ctx, run, n.Step, Staged{CallNo: 1, Action: "triage", Wait: 60})
			return err
		},
		"expire":  func() error { _, err := w.runs.Expire(ctx, run); return err },
		"finish":  func() error { _, err := w.runs.Finish(ctx, run, false); return err },
		"fail":    func() error { _, err := w.runs.Finish(ctx, run, true); return err },
		"outcome": func() error { _, err := w.runs.Outcome(ctx, n.ParentID, n.Step); return err },
		"accept":  func() error { return w.decide(run, s.ID, true) },
	} {
		wantClosed(t, what, do())
	}
	if w.count(`SELECT count(*) FROM agent_run a JOIN ai_suggestion s ON s.run_id = a.id
		WHERE a.id = $1 AND a.status = 'cancelled' AND a.exit IS NULL AND s.status = 'pending'`, run.ID) != 1 {
		t.Error("something was written after the stop")
	}
}

// ADR-012-E5 E5-1, ADR-012-A3 CI-8: the moment is stored once, and never later
// than 30 days after the run was created.
func expiresAt(t *testing.T, w *world) {
	run, n := w.start(tenantA)
	first := w.stage(run, n, 0, 60)
	if again := w.stage(run, n, 0, 3600); again != first {
		t.Errorf("a repeated Stage gave %+v, want %+v", again, first)
	}
	if left := time.Until(first.ExpiresAt); left < 30*time.Second || left > 90*time.Second {
		t.Errorf("expires in %s, want a minute", left)
	}
	got, err := w.runs.Expire(as(tenantA), run)
	if err != nil || len(got) != 1 || got[0].Status != SuggestionPending {
		t.Errorf("a timer that fires early: %+v, %v", got, err)
	}

	old, n := w.start(tenantA)
	w.exec("UPDATE agent_run SET created_at = now() - interval '29 days' WHERE id = $1", old.ID)
	if left := time.Until(w.stage(old, n, 0, 5*24*3600).ExpiresAt); left < 23*time.Hour || left > 25*time.Hour {
		t.Errorf("29 days old: expires in %s, want a day", left)
	}
	// One open suggestion at a time (P6): a second one fails, not silently.
	if _, err := w.runs.Stage(as(tenantA), old, n.Step, Staged{CallNo: 1, Action: "triage", Target: []byte(`{}`), Payload: []byte(`{}`), Wait: 60}); err == nil {
		t.Error("a second open suggestion was accepted")
	}
}

// ADR-012-E5: exactly one of a person and the clock wins.
func acceptAgainstExpiry(t *testing.T, w *world) {
	for range 20 {
		run, n := w.start(tenantA)
		s := w.stage(run, n, 0, 60)
		w.exec("UPDATE ai_suggestion SET expires_at = now() + interval '20 milliseconds' WHERE id = $1", s.ID)
		var (
			wg       sync.WaitGroup
			accepted error
		)
		wg.Go(func() {
			time.Sleep(15 * time.Millisecond)
			accepted = w.decide(run, s.ID, true)
		})
		wg.Go(func() {
			for {
				got, err := w.runs.Expire(as(tenantA), run)
				if err != nil {
					t.Error(err)
					return
				}
				if got[0].Status != SuggestionPending {
					return
				}
			}
		})
		wg.Wait()
		want := SuggestionAccepted
		if accepted != nil {
			wantClosed(t, "the late one", accepted)
			want = SuggestionTimedOut
		}
		if got, err := w.runs.Decisions(as(tenantA), run); err != nil || got[0].Status != want {
			t.Errorf("status %+v, %v; want %s", got, err, want)
		}
	}
}

// ADR-012-A3 P10: after expires_at but before the timer has fired, a decision
// is refused and changes nothing. So is a second one.
func lateDecision(t *testing.T, w *world) {
	run, n := w.start(tenantA)
	s := w.stage(run, n, 0, 60)
	w.exec("UPDATE ai_suggestion SET expires_at = now() WHERE id = $1", s.ID)
	wantClosed(t, "after expires_at", w.decide(run, s.ID, true))
	if got, err := w.runs.Decisions(as(tenantA), run); err != nil || got[0].Status != SuggestionPending {
		t.Errorf("status %+v, %v", got, err)
	}
	run, n = w.start(tenantA)
	s = w.stage(run, n, 0, 60)
	if err := w.decide(run, s.ID, false); err != nil {
		t.Fatal(err)
	}
	wantClosed(t, "a second decision", w.decide(run, s.ID, true))
	wantClosed(t, "a missing suggestion", w.decide(run, uuid.New(), true))
}

func otherTenant(t *testing.T, w *world) {
	run, n := w.start(tenantB)
	s := w.stage(run, n, 0, 60)
	// A's person names B's run and suggestion: as a missing one.
	err := tenancy.InTenantTx(context.Background(), w.app, tenantA, func(tx pgx.Tx) error {
		return Decide(context.Background(), tx, RunRef{Tenant: tenantA, ID: run.ID}, s.ID, true, tenantA)
	})
	wantClosed(t, "A decides for B", err)
	err = tenancy.InTenantTx(context.Background(), w.app, tenantA, func(tx pgx.Tx) error {
		return Decide(context.Background(), tx, run, s.ID, true, tenantA)
	})
	wantClosed(t, "A decides under B's id", err)
	mine := RunRef{Tenant: tenantA, ID: run.ID}
	if _, err := w.runs.Finish(as(tenantA), mine, true); !isNoRow(err) {
		t.Errorf("A finishes B's run: %v", err)
	}
	if _, err := w.runs.Stage(as(tenantA), mine, n.Step, Staged{CallNo: 1, Action: "triage", Wait: 1}); !isNoRow(err) {
		t.Errorf("A stages for B's run: %v", err)
	}
	// The run's tenant isn't the verified one.
	for what, do := range map[string]func() error{
		"finish": func() error { _, err := w.runs.Finish(as(tenantA), run, true); return err },
		"create": func() error { _, err := w.runs.Create(as(tenantA), n); return err },
	} {
		if err := do(); !workerguard.IsTenantGuard(err) {
			t.Errorf("%s with another tenant's header: %v", what, err)
		}
	}
	if w.count("SELECT count(*) FROM agent_run a JOIN ai_suggestion s ON s.run_id = a.id WHERE a.id = $1 AND a.closed_at IS NULL AND s.status = 'pending'", run.ID) != 1 {
		t.Error("tenant A changed B's run")
	}
}

// ADR-024-E1 test 12: a write that holds the run commits before the stop does.
// Without FOR SHARE in Hold the stop would not wait.
func stopWaitsForAWrite(t *testing.T, w *world) {
	run, _ := w.start(tenantA)
	stopped := make(chan error, 1)
	err := w.runs.tx(as(tenantA), tenantA, func(tx pgx.Tx) error {
		if err := Hold(context.Background(), tx, run); err != nil {
			return err
		}
		go func() { stopped <- w.stop(run) }()
		select {
		case err := <-stopped:
			t.Errorf("the stop did not wait: %v", err)
			stopped <- err
		case <-time.After(500 * time.Millisecond):
		}
		return nil
	})
	if err := errors.Join(err, <-stopped); err != nil {
		t.Fatal(err)
	}
	wantClosed(t, "a write after the stop", w.runs.tx(as(tenantA), tenantA, func(tx pgx.Tx) error {
		return Hold(context.Background(), tx, run)
	}))
}

// Both rows end together, whoever is first, and nothing deadlocks.
func stopAndFinish(t *testing.T, w *world) {
	for range 20 {
		run, _ := w.start(tenantA)
		var wg sync.WaitGroup
		wg.Go(func() {
			if err := w.stop(run); err != nil {
				t.Error(err)
			}
		})
		wg.Go(func() {
			if _, err := w.runs.Finish(as(tenantA), run, false); err != nil && !workerguard.IsRunClosed(err) {
				t.Error(err)
			}
		})
		wg.Wait()
		if w.count(`SELECT count(*) FROM agent_run a JOIN workflow_ref r ON r.outbox_id = a.id WHERE a.id = $1
			AND (a.status, r.outcome) IN (('cancelled', 'stopped'), ('succeeded', 'completed'))`, run.ID) != 1 {
			t.Error("the two rows don't agree")
		}
	}
}
