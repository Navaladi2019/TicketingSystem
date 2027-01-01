//go:build integration

package runcheck_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/api/serviceerror"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/runcheck/runchecktest"
	"github.com/Navaladi2019/TicketingSystem/internal/tenancy"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard/agentruntest"
	"github.com/Navaladi2019/TicketingSystem/internal/workflowruns"
)

func (e itEnv) agent(t *testing.T, r agentruntest.Run) uuid.UUID {
	t.Helper()
	if r.Step == uuid.Nil {
		r.Step = uuid.New()
	}
	id, err := agentruntest.Insert(context.Background(), e.super, r)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func (e itEnv) agentState(t *testing.T, id uuid.UUID) string {
	t.Helper()
	s, err := agentruntest.State(context.Background(), e.super, id)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// agentAlerts gives c metrics and a log, and returns how many alerts for agents
// both have.
func agentAlerts(t *testing.T, c *runcheck.Checker) func() (counted, logged int) {
	t.Helper()
	reader := sdkmetric.NewManualReader()
	m, err := runcheck.NewMetrics(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	if err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	c.Metrics, c.Log = m, slog.New(slog.NewJSONHandler(&log, nil))
	return func() (counted, logged int) {
		t.Helper()
		var rm metricdata.ResourceMetrics
		if err := reader.Collect(context.Background(), &rm); err != nil {
			t.Fatal(err)
		}
		for _, sm := range rm.ScopeMetrics {
			for _, x := range sm.Metrics {
				if sum, ok := x.Data.(metricdata.Sum[int64]); ok && x.Name == runcheck.AgentFailedMetric {
					for _, p := range sum.DataPoints {
						if p.Attributes.Len() != 0 {
							t.Errorf("%s has labels", x.Name)
						}
						counted += int(p.Value)
					}
				}
			}
		}
		return counted, strings.Count(log.String(), `"level":"ERROR"`)
	}
}

// Every row of ADR-024-E1 "What the hourly check writes for a nava.agent row",
// as ADR-012-A3 changed it.
func TestWhatEachAnswerDoesToAnAgent(t *testing.T) {
	e := migrated(t)
	const waits = "open | waiting"
	var (
		notFound   = fails(serviceerror.NewNotFound("no such workflow"))
		failed     = says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED)
		terminated = says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED)
		finished   = says(enumspb.WORKFLOW_EXECUTION_STATUS_COMPLETED)
	)
	for _, c := range []struct {
		name   string
		parent string // open, gone, or the outcome it closed with
		reply  func() (*runchecktest.Response, error)
		run    agentruntest.Run
		noRun  bool // it has no agent_run row
		want   string
		alert  bool
	}{
		{name: "failed", parent: "open", reply: failed, want: "closed failed | failed on_error 0", alert: true},
		{name: "failed, counts only what was applied", parent: "open", reply: failed,
			run: agentruntest.Run{Actions: []string{"applied", "void", "staged", "applied"}}, want: "closed failed | failed on_error 2", alert: true},
		{name: "failed while it started", parent: "open", reply: failed, run: agentruntest.Run{Status: "starting"}, want: "closed failed | failed on_error 0", alert: true},
		{name: "timed out, parent closed", parent: "failed", reply: says(enumspb.WORKFLOW_EXECUTION_STATUS_TIMED_OUT), want: "closed failed | failed on_error 0", alert: true},
		{name: "terminated, parent stopped", parent: "stopped", reply: terminated, run: agentruntest.Run{Actions: []string{"applied"}}, want: "closed stopped | cancelled"},
		{name: "cancelled, parent completed", parent: "completed", reply: says(enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED), want: "closed stopped | cancelled"},
		{name: "terminated, parent gone", parent: "gone", reply: terminated, want: "closed stopped | cancelled"},
		{name: "terminated, parent open", parent: "open", reply: terminated, run: agentruntest.Run{Actions: []string{"applied"}}, want: "closed failed | failed on_error 1", alert: true},
		{name: "cancelled, parent open", parent: "open", reply: says(enumspb.WORKFLOW_EXECUTION_STATUS_CANCELED), want: "closed failed | failed on_error 0", alert: true},
		{name: "completed", parent: "open", reply: finished, want: "closed - | failed on_error 0", alert: true},
		{name: "completed, parent stopped", parent: "stopped", reply: finished, want: "closed - | failed on_error 0", alert: true},
		{name: "unknown, parent open", parent: "open", reply: notFound, want: waits},
		{name: "unknown, parent stopped", parent: "stopped", reply: notFound, want: "closed - | cancelled"},
		{name: "unknown, parent failed", parent: "failed", reply: notFound, want: "closed - | failed on_error 0", alert: true},
		{name: "unknown, parent closed without an outcome", parent: "", reply: notFound, want: "closed - | failed on_error 0", alert: true},
		{name: "unknown, parent gone", parent: "gone", reply: notFound, want: "closed - | failed on_error 0", alert: true},
		{name: "running", parent: "open", reply: onAttempt(0), want: waits},
		{name: "refused", parent: "stopped", reply: fails(serviceerror.NewPermissionDenied("a reason", "")), want: waits},
		{name: "Temporal is down", parent: "stopped", reply: fails(serviceerror.NewUnavailable("down")), want: waits},
		// Its two rows differ: only the open one changes.
		{name: "failed, agent_run ended", parent: "open", reply: failed, run: agentruntest.Run{Status: "succeeded", Applied: 3}, want: "closed failed | succeeded next 3", alert: true},
		{name: "terminated, agent_run ended", parent: "stopped", reply: terminated, run: agentruntest.Run{Status: "cancelled"}, want: "closed stopped | cancelled", alert: true},
		{name: "unknown, agent_run ended", parent: "open", reply: notFound, run: agentruntest.Run{Status: "failed", Applied: 1}, want: "closed - | failed on_error 1", alert: true},
		{name: "terminated, no agent_run", parent: "open", reply: terminated, noRun: true, want: "closed stopped | none", alert: true},
		{name: "unknown, no agent_run", parent: "open", reply: notFound, noRun: true, want: "closed - | none", alert: true},
	} {
		t.Run(c.name, func(t *testing.T) {
			tenant := e.newTenant(t)
			parent := uuid.New()
			if c.parent != "gone" {
				parent = e.newRun(t, tenant, outbox.InterpreterKind)
				if c.parent != "open" {
					e.set(t, parent, "closed_at = now(), outcome = nullif($2, '')", c.parent)
				}
			}
			c.run.Tenant, c.run.Parent = tenant, parent
			id := e.agent(t, c.run)
			e.set(t, id, "closed_at = NULL, outcome = NULL")
			if c.noRun {
				e.exec(t, "DELETE FROM agent_run WHERE id = $1", id)
			}
			ch, f := e.checker(t, answers{id: c.reply})
			alerts := agentAlerts(t, ch)
			res := check(t, ch, tenant)
			if got := e.agentState(t, id); got != c.want {
				t.Errorf("%s, want %s", got, c.want)
			}
			if asks := f.Asks(); len(asks) == 0 || asks[0].GetExecution().GetWorkflowId() != fmt.Sprintf("t:%s:nava.agent:%s", tenant, id) {
				t.Errorf("asked %v", asks)
			}
			if closed := strings.HasPrefix(c.want, "closed"); res.Asked != 1 || (res.Closed == 1) != closed {
				t.Errorf("result %+v", res)
			}
			want := map[bool]int{true: 1}[c.alert]
			if counted, logged := alerts(); counted != want || logged != want {
				t.Errorf("%d alerts counted and %d logged, want %d", counted, logged, want)
			}
			var entries int
			if err := e.super.QueryRow(context.Background(), "SELECT count(*) FROM audit_log WHERE tenant_id = $1 AND subject_type <> 'record' AND subject_type <> 'tenant'", tenant).Scan(&entries); err != nil {
				t.Fatal(err)
			}
			if entries != 0 {
				t.Errorf("%d audit entries, want none", entries)
			}
		})
	}
}

// An agent is asked about by the conditions of the interpreter's runs, and gets
// and loses the flag by the same rule. No answer changes nothing.
func TestAnAgentNeedsAttention(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	parent := e.newRun(t, tenant, outbox.InterpreterKind)
	id := e.agent(t, agentruntest.Run{Tenant: tenant, Parent: parent})
	young := e.agent(t, agentruntest.Run{Tenant: tenant, Parent: parent})
	e.set(t, young, "created_at = now() - interval '59 minutes'")
	reply := onAttempt(6)
	c, _ := e.checker(t, answers{id: func() (*runchecktest.Response, error) { return reply() }})
	for _, step := range []struct {
		reply func() (*runchecktest.Response, error)
		want  runcheck.Result
	}{
		{onAttempt(5), runcheck.Result{Asked: 1}},
		{onAttempt(6), runcheck.Result{Asked: 1, Flagged: 1, NeedAttention: 1}},
		{fails(serviceerror.NewPermissionDenied("a reason", "")), runcheck.Result{Asked: 1, NoAnswer: 1, NeedAttention: 1}},
		{onAttempt(0), runcheck.Result{Asked: 1, Cleared: 1}},
	} {
		reply = step.reply
		if res := check(t, c, tenant); res != step.want {
			t.Errorf("%+v, want %+v", res, step.want)
		}
		if got := e.state(t, id); got.attention != (step.want.NeedAttention == 1) || got.closed {
			t.Errorf("%+v after %+v", got, step.want)
		}
	}
}

func TestAnAgentsCheckStaysInItsTenant(t *testing.T) {
	e := migrated(t)
	a, b := e.newTenant(t), e.newTenant(t)
	agentA := e.agent(t, agentruntest.Run{Tenant: a, Parent: e.newRun(t, a, outbox.InterpreterKind)})
	parentB := e.newRun(t, b, outbox.InterpreterKind)
	agentB := e.agent(t, agentruntest.Run{Tenant: b, Parent: parentB})
	// A's agent that names B's open run as its parent has no parent.
	stray := e.agent(t, agentruntest.Run{Tenant: a, Parent: uuid.New()})
	e.exec(t, "UPDATE agent_run SET workflow_id = $2 WHERE id = $1", stray, agentruntest.WorkflowID(b, parentB))
	failed := says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED)
	c, f := e.checker(t, answers{agentA: failed, agentB: failed, stray: says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED)})
	if res := check(t, c, a); res != (runcheck.Result{Asked: 2, Closed: 2}) {
		t.Errorf("result %+v", res)
	}
	for id, want := range map[uuid.UUID]string{agentA: "closed failed | failed on_error 0", stray: "closed stopped | cancelled", agentB: "open | waiting"} {
		if got := e.agentState(t, id); got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
	for _, req := range f.Asks() {
		if id := req.GetExecution().GetWorkflowId(); strings.Contains(id, b.String()) {
			t.Errorf("asked about %s", id)
		}
	}
}

// An agent that ends itself while Temporal is asked keeps what it wrote.
func TestAnAgentThatEndsMeanwhileKeepsItsEnd(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	id := e.agent(t, agentruntest.Run{Tenant: tenant, Parent: e.newRun(t, tenant, outbox.InterpreterKind)})
	c, _ := e.checker(t, answers{id: func() (*runchecktest.Response, error) {
		if won, err := finishAgent(context.Background(), e, tenant, id); err != nil || !won {
			t.Errorf("finish: %v, %v", won, err)
		}
		return answer(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), nil
	}})
	alerts := agentAlerts(t, c)
	if res := check(t, c, tenant); res != (runcheck.Result{Asked: 1}) {
		t.Errorf("result %+v, want nothing closed", res)
	}
	if got := e.agentState(t, id); got != "closed completed | succeeded next 0" {
		t.Error(got)
	}
	if n, logged := alerts(); n != 0 || logged != 0 {
		t.Errorf("%d alerts, %d logged", n, logged)
	}
}

// finishAgent is an agent's own end (ADR-024-E1 E1-1), as its worker does it.
// won is false if another place ended the run first.
func finishAgent(ctx context.Context, e itEnv, tenant, id uuid.UUID) (won bool, err error) {
	_, err = agent.Runs{Pool: e.worker}.Finish(workerguard.ContextWithTenant(ctx, tenant), agent.RunRef{Tenant: tenant, ID: id}, false)
	if workerguard.IsRunClosed(err) {
		return false, nil
	}
	return err == nil, err
}

func stopRun(ctx context.Context, e itEnv, tenant, run uuid.UUID) error {
	return tenancy.InTenantTx(ctx, e.app, tenant, func(tx pgx.Tx) error { return workflowruns.Stop(ctx, tx, tenant, run) })
}

// waitForLocks returns when n transactions of the database wait for a lock.
func (e itEnv) waitForLocks(t *testing.T, n int) {
	t.Helper()
	conn, err := pgx.ConnectConfig(context.Background(), e.super.Config())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(context.Background()) }()
	for deadline := time.Now().Add(20 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		var got int
		if err := conn.QueryRow(context.Background(), "SELECT count(*) FROM pg_stat_activity WHERE datname = current_database() AND wait_event_type = 'Lock'").Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d transactions wait for a lock, never %d", got, n)
		}
	}
}

// The check waits for a write that the agent has begun, and counts it.
func TestTheCheckCountsAWriteInProgress(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	id := e.agent(t, agentruntest.Run{Tenant: tenant, Parent: e.newRun(t, tenant, outbox.InterpreterKind), Actions: []string{"applied"}})
	c, _ := e.checker(t, answers{id: says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED)})
	done := make(chan error, 1)
	ctx := context.Background()
	if err := tenancy.InTenantTx(ctx, e.worker, tenant, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT FROM agent_run WHERE id = $1 AND closed_at IS NULL FOR SHARE", id); err != nil {
			return err
		}
		go func() {
			_, err := c.Check(workerguard.ContextWithTenant(ctx, tenant))
			done <- err
		}()
		e.waitForLocks(t, 1)
		_, err := tx.Exec(ctx, `INSERT INTO agent_action (tenant_id, run_id, call_no, kind, policy, status, idempotency_key)
			VALUES ($1, $2, 7, 'record.update', 'auto', 'applied', gen_random_uuid()::text)`, tenant, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := e.agentState(t, id); got != "closed failed | failed on_error 2" {
		t.Errorf("%s, want both actions counted", got)
	}
}

// The lock order (ADR-024-E1 E1-4): a stop that comes while an agent ends, after
// the agent has locked its first row and before it has its second, waits for it.
// With agent_run locked before workflow_ref the two deadlock.
func TestAStopWaitsForAnAgentThatEnds(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	parent := e.newRun(t, tenant, outbox.InterpreterKind)
	id := e.agent(t, agentruntest.Run{Tenant: tenant, Parent: parent})
	finished, stopped := make(chan error, 1), make(chan error, 1)
	// The test holds agent_run, so the agent's end stops between its two locks.
	if err := pgx.BeginFunc(context.Background(), e.super, func(tx pgx.Tx) error {
		if _, err := tx.Exec(context.Background(), "SELECT 1 FROM agent_run WHERE id = $1 FOR UPDATE", id); err != nil {
			return err
		}
		go func() {
			won, err := finishAgent(context.Background(), e, tenant, id)
			if err == nil && !won {
				err = errors.New("the stop was first")
			}
			finished <- err
		}()
		e.waitForLocks(t, 1)
		go func() { stopped <- stopRun(context.Background(), e, tenant, parent) }()
		e.waitForLocks(t, 2)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-finished; err != nil {
		t.Errorf("the agent's end: %v", err)
	}
	if err := <-stopped; err != nil {
		t.Errorf("the stop: %v", err)
	}
	if got := e.agentState(t, id); got != "closed completed | succeeded next 0" {
		t.Error(got)
	}
	if got := e.state(t, parent); got != (state{closed: true, outcome: "stopped"}) {
		t.Errorf("the parent %+v", got)
	}
}

// ADR-024-E1 test 5: a stop of the parent, the agents' own ends and the hourly
// check, which closes the parent and its agents in a transaction each, at the
// same moment. Nothing deadlocks and an agent's two rows always agree.
func TestStopFinishAndCheckOfAgentsAtOnce(t *testing.T) {
	e := migrated(t)
	tenant := e.newTenant(t)
	valid := map[string]bool{
		"closed stopped | cancelled": true, "closed completed | succeeded next 0": true, "closed failed | failed on_error 0": true,
	}
	seen := map[string]int{}
	for i := range 40 {
		parent := e.stale(t, tenant)
		agents := []uuid.UUID{e.agent(t, agentruntest.Run{Tenant: tenant, Parent: parent}), e.agent(t, agentruntest.Run{Tenant: tenant, Parent: parent})}
		var once sync.Once
		gate := make(chan struct{})
		says := func(s enumspb.WorkflowExecutionStatus) func() (*runchecktest.Response, error) {
			return func() (*runchecktest.Response, error) {
				once.Do(func() { close(gate) })
				return answer(s), nil
			}
		}
		c, _ := e.checker(t, answers{parent: says(enumspb.WORKFLOW_EXECUTION_STATUS_TERMINATED),
			agents[0]: says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED), agents[1]: says(enumspb.WORKFLOW_EXECUTION_STATUS_FAILED)})
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		var wg sync.WaitGroup
		run := func(name string, f func() error) {
			wg.Go(func() {
				if err := f(); err != nil {
					t.Errorf("%s: %v", name, err)
				}
			})
		}
		run("stop", func() error {
			<-gate
			if err := stopRun(ctx, e, tenant, parent); err != nil && !errors.Is(err, workflowruns.ErrClosed) {
				return err
			}
			return nil
		})
		for _, id := range agents {
			run("finish", func() error {
				<-gate
				time.Sleep(time.Duration(i%8) * time.Millisecond) // so that each of the three is first at times
				_, err := finishAgent(ctx, e, tenant, id)
				return err
			})
		}
		run("check", func() error {
			_, err := c.Check(workerguard.ContextWithTenant(ctx, tenant))
			return err
		})
		wg.Wait()
		cancel()
		if got := e.state(t, parent); !got.closed || got.outcome != "stopped" {
			t.Fatalf("the parent %+v", got)
		}
		for _, id := range agents {
			got := e.agentState(t, id)
			if !valid[got] {
				t.Fatalf("an agent is %s", got)
			}
			seen[got]++
		}
	}
	t.Logf("ends: %v", seen)
}
