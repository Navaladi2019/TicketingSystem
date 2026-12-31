//go:build integration

package workerguard

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"go.temporal.io/sdk/temporal"
	"go.temporal.io/sdk/workflow"

	"github.com/Navaladi2019/TicketingSystem/internal/audit/platform/platformtest"
	"github.com/Navaladi2019/TicketingSystem/internal/outbox"
)

// What the close writes on the run's workflow_ref row (TICK-1676, ADR-024 D7),
// as nava_worker under RLS and behind the whole guard.

// rowEnd is how a workflow_ref row ended.
type rowEnd struct {
	closedAt *time.Time
	outcome  string // "" is NULL
	step     uuid.UUID
	code     string
}

func endingOf(t *testing.T, conn *pgx.Conn, tenant, outboxID uuid.UUID) rowEnd {
	t.Helper()
	var (
		e             rowEnd
		outcome, code *string
		step          *uuid.UUID
	)
	if err := conn.QueryRow(context.Background(), `SELECT closed_at, outcome, failed_step_id, failure_code
		FROM workflow_ref WHERE tenant_id = $1 AND outbox_id = $2`, tenant, outboxID).Scan(&e.closedAt, &outcome, &step, &code); err != nil {
		t.Fatal(err)
	}
	if outcome != nil {
		e.outcome = *outcome
	}
	if step != nil {
		e.step = *step
	}
	if code != nil {
		e.code = *code
	}
	return e
}

// closeRun runs the close activity once as the workflow workflowID schedules
// it, with in, or with no argument if in is nil: what the end step, every
// other workflow kind and an activity scheduled before TICK-1676 send.
func closeRun(t *testing.T, pool *pgxpool.Pool, workflowID string, in *CloseInput) error {
	t.Helper()
	h := newHarness(t, workflowID)
	(&Activities{Pool: pool}).Register(h.env)
	h.env.ExecuteWorkflow(func(ctx workflow.Context) error {
		ctx = workflow.WithActivityOptions(ctx, workflow.ActivityOptions{
			StartToCloseTimeout: time.Minute, RetryPolicy: &temporal.RetryPolicy{MaximumAttempts: 1},
		})
		var args []any
		if in != nil {
			args = append(args, *in)
		}
		return workflow.ExecuteActivity(ctx, CloseWorkflowRefActivity, args...).Get(ctx, nil)
	})
	return h.env.GetWorkflowError()
}

// codeOf is the UUID of a code as the contract states it.
func codeOf(word string) uuid.UUID {
	return uuid.NewSHA1(uuid.MustParse("8f1d3c2a-6b5e-4f70-9a81-0c2d3e4f5a6b"), []byte(word))
}

// seedVersion writes a published version of tenant whose start step is "first",
// with stepIDs as its step-id map. Its definition is not needed, so the foreign
// keys are off.
func seedVersion(t *testing.T, conn *pgx.Conn, tenant uuid.UUID, stepIDs string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	mustExec(t, conn, "SET session_replication_role = replica")
	mustExec(t, conn, `INSERT INTO workflow_definition_versions (tenant_id, id, definition_id, version, body, body_sha256, step_ids,
			trigger_on, trigger_entity_definition_id)
		SELECT $1, $2, gen_random_uuid(), 1, b::json, sha256(convert_to(b, 'UTF8')), $3::text::jsonb, 'record.created', gen_random_uuid()
		FROM (VALUES ('{"start": "first"}')) v(b)`, tenant, id, stepIDs)
	mustExec(t, conn, "RESET session_replication_role")
	return id
}

func TestCloseWritesTheOutcome(t *testing.T) {
	conn, pool := migrated(t)
	start, step := uuid.New(), uuid.New()
	version := seedVersion(t, conn, tenantA, `{"first": "`+start.String()+`"}`)
	broken := seedVersion(t, conn, tenantA, `{"first": "not a uuid"}`)
	noStart := seedVersion(t, conn, tenantA, `{}`)
	ofB := seedVersion(t, conn, tenantB, `{"first": "`+start.String()+`"}`)
	for name, tc := range map[string]struct {
		in   *CloseInput
		want rowEnd
	}{
		"no input":                        {nil, rowEnd{outcome: "completed"}},
		"failed at a step":                {&CloseInput{Step: step, Code: codeOf("validation"), Version: version}, rowEnd{outcome: "failed", step: step, code: "validation"}},
		"failed at the start step":        {&CloseInput{Code: codeOf("not_found"), Version: version}, rowEnd{outcome: "failed", step: start, code: "not_found"}},
		"bad input: no version":           {&CloseInput{Code: codeOf("bad_input")}, rowEnd{outcome: "failed", code: "bad_input"}},
		"a version nobody has":            {&CloseInput{Code: codeOf("not_found"), Version: uuid.New()}, rowEnd{outcome: "failed", code: "not_found"}},
		"a version of tenant B":           {&CloseInput{Code: codeOf("not_found"), Version: ofB}, rowEnd{outcome: "failed", code: "not_found"}},
		"a start step without an id":      {&CloseInput{Code: codeOf("other"), Version: noStart}, rowEnd{outcome: "failed", code: "other"}},
		"a start step id that is no id":   {&CloseInput{Code: codeOf("other"), Version: broken}, rowEnd{outcome: "failed", code: "other"}},
		"timeout":                         {&CloseInput{Step: step, Code: codeOf("timeout"), Version: version}, rowEnd{outcome: "failed", step: step, code: "timeout"}},
		"a code of a newer worker":        {&CloseInput{Step: step, Code: uuid.New(), Version: version}, rowEnd{outcome: "failed", step: step, code: "other"}},
		"no code":                         {&CloseInput{Step: step, Version: version}, rowEnd{outcome: "failed", step: step, code: "other"}},
		"cancelled in Temporal":           {&CloseInput{Step: step, Code: codeOf("canceled"), Version: version}, rowEnd{outcome: "stopped"}},
		"cancelled before the first step": {&CloseInput{Code: codeOf("canceled"), Version: version}, rowEnd{outcome: "stopped"}},
	} {
		t.Run(name, func(t *testing.T) {
			id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
			if err := closeRun(t, pool, id, tc.in); err != nil {
				t.Fatalf("close: %v", err)
			}
			got := endingOf(t, conn, tenantA, ref)
			if got.closedAt == nil {
				t.Fatal("the row is open")
			}
			got.closedAt = nil
			if got != tc.want {
				t.Errorf("row %+v, want %+v", got, tc.want)
			}
		})
	}
	t.Run("another kind of workflow", func(t *testing.T) {
		id, ref := seedRef(t, conn, tenantA, "approval")
		if err := closeRun(t, pool, id, nil); err != nil {
			t.Fatal(err)
		}
		if got := endingOf(t, conn, tenantA, ref); got.closedAt == nil || got.outcome != "completed" {
			t.Errorf("row %+v, want completed", got)
		}
	})
}

// The first close wins for every column. A later one succeeds and changes
// nothing.
func TestFirstCloseWins(t *testing.T) {
	conn, pool := migrated(t)
	version := seedVersion(t, conn, tenantA, `{}`)
	failed := &CloseInput{Step: uuid.New(), Code: codeOf("validation"), Version: version}
	stopped := &CloseInput{Code: codeOf("canceled"), Version: version}
	for name, tc := range map[string]struct{ first, second *CloseInput }{
		"failed after stopped":    {stopped, failed},
		"stopped after failed":    {failed, stopped},
		"failed after completed":  {nil, failed},
		"completed after failed":  {failed, nil},
		"failed twice, elsewhere": {failed, &CloseInput{Step: uuid.New(), Code: codeOf("timeout"), Version: version}},
	} {
		t.Run(name, func(t *testing.T) {
			id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
			if err := closeRun(t, pool, id, tc.first); err != nil {
				t.Fatal(err)
			}
			before := endingOf(t, conn, tenantA, ref)
			if err := closeRun(t, pool, id, tc.second); err != nil {
				t.Fatalf("second close: %v, want success", err)
			}
			after := endingOf(t, conn, tenantA, ref)
			if !after.closedAt.Equal(*before.closedAt) {
				t.Errorf("closed_at %v became %v", before.closedAt, after.closedAt)
			}
			before.closedAt, after.closedAt = nil, nil
			if after != before {
				t.Errorf("row %+v became %+v", before, after)
			}
		})
	}
	t.Run("a row closed without an outcome", func(t *testing.T) {
		id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
		mustExec(t, conn, "UPDATE workflow_ref SET closed_at = now() WHERE outbox_id = $1", ref)
		if err := closeRun(t, pool, id, failed); err != nil {
			t.Fatal(err)
		}
		if got := endingOf(t, conn, tenantA, ref); got.outcome != "" || got.code != "" || got.step != uuid.Nil {
			t.Errorf("row %+v, want it left without an outcome", got)
		}
	})
}

// The row is the workflow id's in the verified tenant, never the input's: a
// tenant A run whose id names tenant B's row closes nothing, and says so.
func TestCloseReachesOnlyItsOwnTenantsRow(t *testing.T) {
	conn, pool := migrated(t)
	_, _ = seedRef(t, conn, tenantA, outbox.InterpreterKind) // seeds tenant A
	_, refB := seedRef(t, conn, tenantB, outbox.InterpreterKind)
	for name, id := range map[string]string{
		"tenant B's row": "t:" + tenantA.String() + ":" + outbox.InterpreterKind + ":" + refB.String(),
		"no row":         "t:" + tenantA.String() + ":" + outbox.InterpreterKind + ":" + uuid.NewString(),
	} {
		var app *temporal.ApplicationError
		if err := closeRun(t, pool, id, &CloseInput{Code: codeOf("other")}); !errors.As(err, &app) || app.Type() != ErrTypeWorkflowRef || !app.NonRetryable() {
			t.Errorf("%s: %v, want a non-retryable %s", name, err, ErrTypeWorkflowRef)
		}
	}
	if got := endingOf(t, conn, tenantB, refB); got != (rowEnd{}) {
		t.Errorf("tenant B's row %+v, want it untouched", got)
	}
}

// CI-5: a suspended tenant's run still closes.
func TestSuspendedTenantsRunCloses(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	if err := platformtest.SetTenantState(context.Background(), onboardPool(t, conn), tenantA, "suspended"); err != nil {
		t.Fatal(err)
	}
	if err := closeRun(t, pool, id, &CloseInput{Code: codeOf("validation"), Step: uuid.New()}); err != nil {
		t.Fatal(err)
	}
	if got := endingOf(t, conn, tenantA, ref); got.outcome != "failed" || got.code != "validation" {
		t.Errorf("row %+v, want failed, validation", got)
	}
}

// A database error is retryable, and leaves the row open for the next attempt.
func TestCloseIsRetriedAfterADatabaseError(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.InterpreterKind)
	in := &CloseInput{Code: codeOf("validation"), Step: uuid.New()}
	mustExec(t, conn, "REVOKE UPDATE (outcome) ON workflow_ref FROM nava_worker")
	var app *temporal.ApplicationError
	if err := closeRun(t, pool, id, in); !errors.As(err, &app) || app.NonRetryable() {
		t.Fatalf("close without the right: %v, want a retryable failure", err)
	}
	if got := endingOf(t, conn, tenantA, ref); got != (rowEnd{}) {
		t.Fatalf("row %+v after the failed close, want it open", got)
	}
	mustExec(t, conn, "GRANT UPDATE (outcome) ON workflow_ref TO nava_worker")
	if err := closeRun(t, pool, id, in); err != nil {
		t.Fatal(err)
	}
	if got := endingOf(t, conn, tenantA, ref); got.outcome != "failed" {
		t.Errorf("row %+v, want failed", got)
	}
}

// ADR-024-E1 E1-1: an agent's row closes only together with its agent_run row.
func TestCloseRefusesAnAgentsRun(t *testing.T) {
	conn, pool := migrated(t)
	id, ref := seedRef(t, conn, tenantA, outbox.AgentKind)
	for name, in := range map[string]*CloseInput{"completed": nil, "failed": {Code: codeOf("other")}, "canceled": {Code: codeOf(codeCanceled)}} {
		var app *temporal.ApplicationError
		if err := closeRun(t, pool, id, in); !errors.As(err, &app) || app.Type() != ErrTypeWorkflowRef || !app.NonRetryable() {
			t.Errorf("%s: %v, want a non-retryable %s", name, err, ErrTypeWorkflowRef)
		}
		if got := endingOf(t, conn, tenantA, ref); got != (rowEnd{}) {
			t.Errorf("%s: the row %+v, want it untouched", name, got)
		}
	}
}
