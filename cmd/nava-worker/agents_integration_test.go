//go:build integration

// The worker's own client and worker options, with a real PostgreSQL. Only the
// Temporal server is a fake (aitest.Frontend).

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	enumspb "go.temporal.io/api/enums/v1"
	"go.temporal.io/sdk/activity"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/agent/adkhost"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/settings"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
	"github.com/Navaladi2019/TicketingSystem/internal/workflow/def"
)

// marker stands for a text of the customer or the model.
const marker = "customer Smith is bankrupt"

// Security's item from TICK-1353: with the worker's real setup, a text in an
// agent's activity result, side effect, activity error or workflow panic isn't in
// the history, nor in what the worker tells the server about a failed task.
func TestAgentTextsStayOutOfTheHistory(t *testing.T) {
	db := aitest.Migrated(t)
	db.Seed()
	db.Unchecked("INSERT INTO records (tenant_id, id) VALUES ($1, $1)", aitest.TenantA)
	parent := uuid.New()
	db.Exec("INSERT INTO workflow_ref (tenant_id, outbox_id, record_id, kind, definition_version_id) VALUES ($1, $2, $1, $3, gen_random_uuid())", aitest.TenantA, parent, outbox.InterpreterKind)
	runs := agent.Runs{Pool: db.Worker, Models: &settings.Installation{}, Pin: adkhost.Pin}
	run, err := runs.Create(workerguard.ContextWithTenant(t.Context(), aitest.TenantA), agent.NewRun{
		ParentID: workerguard.WorkflowID(aitest.TenantA, outbox.InterpreterKind, parent), Step: uuid.New(),
		Agent: def.AgentRef{Key: "triage", Version: 1}, Autonomy: def.AutonomySuggest,
	})
	if err != nil {
		t.Fatal(err)
	}

	var logs bytes.Buffer
	log := slog.New(slog.NewJSONHandler(&logs, nil))
	tel, tt := newTemporal(t)
	conv, err := claimcheck.New(db.Worker, log, tel.MeterProvider)
	if err != nil {
		t.Fatal(err)
	}
	guard, err := workerguard.New(log, tel.MeterProvider)
	if err != nil {
		t.Fatal(err)
	}
	f := aitest.NewFrontend(t)
	c, err := client.Dial(clientOptions(log, f.Address, nil, tt, conv))
	if err != nil {
		t.Fatal(err)
	}
	w := worker.New(c, adkhost.TaskQueue, agentWorkerOptions(guard, conv, db.Worker, make(chan error, 1)))
	w.RegisterActivityWithOptions(func(context.Context) (string, error) { return marker, nil }, activity.RegisterOptions{Name: "answers"})
	w.RegisterActivityWithOptions(func(context.Context) error { return errors.New(marker) }, activity.RegisterOptions{Name: "fails"})
	w.RegisterWorkflowWithOptions(func(ctx workflow.Context, _ workerguard.AgentInput) error {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{StartToCloseTimeout: time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1}})
		var got string
		if err := workflow.ExecuteActivity(ctx, "answers").Get(ctx, &got); err != nil || got != marker {
			return fmt.Errorf("the workflow reads %q: %w", got, err)
		}
		// ADK uses none today; its next version may.
		if err := workflow.SideEffect(ctx, func(workflow.Context) any { return marker }).Get(&got); err != nil || got != marker {
			return fmt.Errorf("the side effect reads %q: %w", got, err)
		}
		if workflow.ExecuteActivity(ctx, "fails").Get(ctx, nil) == nil {
			return errors.New("no error")
		}
		panic(got)
	}, workflow.RegisterOptions{Name: workerguard.AgentWorkflowType})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	stop := func() { w.Stop(); c.Close() }
	p, err := converter.GetDefaultDataConverter().ToPayload(workerguard.AgentInput{RunID: run.ID})
	if err != nil {
		t.Fatal(err)
	}
	f.Start(workerguard.WorkflowID(run.Tenant, workerguard.AgentWorkflowType, run.ID), workerguard.AgentWorkflowType, run.Tenant.String(), p)
	failure := f.AwaitTaskFailures(1)
	stop()

	seen := map[enumspb.EventType]bool{}
	for _, e := range f.History() {
		seen[e.GetEventType()] = true
	}
	if !seen[enumspb.EVENT_TYPE_ACTIVITY_TASK_COMPLETED] || !seen[enumspb.EVENT_TYPE_ACTIVITY_TASK_FAILED] || !seen[enumspb.EVENT_TYPE_MARKER_RECORDED] {
		t.Fatalf("the workflow did not get to its panic:\n%s", f.Dump())
	}
	for where, s := range map[string]string{"history": fmt.Sprint(f.History()), "failed task": fmt.Sprint(failure), "log": logs.String()} {
		if strings.Contains(s, "Smith") || strings.Contains(s, "U21pdGg") {
			t.Errorf("the %s holds the text:\n%s", where, s)
		}
	}
	if n := db.Count("SELECT count(*) FROM agent_payload WHERE run_id = $1", run.ID); n == 0 {
		t.Error("no text was stored: the converter was not in use")
	}
}
