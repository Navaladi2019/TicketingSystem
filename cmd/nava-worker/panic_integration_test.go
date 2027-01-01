//go:build integration

package main

import (
	"bytes"
	"fmt"
	"log/slog"
	"strings"
	"testing"

	"github.com/google/uuid"
	"go.temporal.io/sdk/client"
	"go.temporal.io/sdk/converter"
	"go.temporal.io/sdk/worker"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/ai/aitest"
	"github.com/Navaladi2019/TicketingSystem/internal/ai/claimcheck"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
	"github.com/Navaladi2019/TicketingSystem/internal/workerguard"
)

// AR-042 is closed for every workflow type, not only for agents: with the
// worker's real client, the text of an interpreter's panic reaches neither the
// history nor the failed task that the worker reports.
func TestPanicTextOfTheInterpreterStaysOutOfTheHistory(t *testing.T) {
	db := aitest.Migrated(t)
	db.Seed()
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
	w := worker.New(c, "nava-tq", workerOptions(guard, true, make(chan error, 1)))
	w.RegisterWorkflowWithOptions(func(workflow.Context, workerguard.RunInput) error { panic(marker) },
		workflow.RegisterOptions{Name: outbox.InterpreterKind})
	if err := w.Start(); err != nil {
		t.Fatal(err)
	}
	p, err := converter.GetDefaultDataConverter().ToPayload(workerguard.RunInput{})
	if err != nil {
		t.Fatal(err)
	}
	f.Start(workerguard.WorkflowID(aitest.TenantA, outbox.InterpreterKind, uuid.New()), outbox.InterpreterKind, aitest.TenantA.String(), p)
	failure := f.AwaitTaskFailures(1)
	w.Stop()
	c.Close()

	// The SDK logs the panic of a workflow that is no agent, which shows that the
	// task failed because of it.
	if !strings.Contains(logs.String(), marker) {
		t.Fatalf("the workflow did not panic with the text: %v", failure)
	}
	for where, s := range map[string]string{"history": fmt.Sprint(f.History()), "failed task": fmt.Sprint(failure)} {
		if strings.Contains(s, "Smith") {
			t.Errorf("the %s holds the text:\n%s", where, s)
		}
	}
}
