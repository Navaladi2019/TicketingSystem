<!-- TICK-1563 comment 01a2acf8-ff02-7ac3-be4b-bb42458091ad, 2026-12-25T11:32:09Z -->

### SP-2 report: closing a failed run, replay, and the start step

**Verdict: PASS, with F1, F2 and F4 to F7.**
- **Hypothesis:** TICK-1589's close-on-failure activity can carry {step, code}, pass the guard, and replay every recorded history. A failed run stays open today. A new run can begin at a stored step without a change to workflow code.
- **Setup:** Temporal Go SDK v1.49.0 and dev server (temporal CLI 1.11.0), with the full worker guard and Propagator as `cmd/nava-worker` uses them. Fixture `testdata/replay` with the file adapters. The variants are a switch in a throwaway copy of `workflow.go`.

| Run | Result |
|---|---|
| Today, `ApplyStep` rejected (validation) | `WorkflowExecutionFailed`, 28 events, **0 close activities** → reproduced |
| Today, `NextStep` rejected (not found) | `WorkflowExecutionFailed`, 11 events, **0 close activities** |
| D7 with `GetVersion`, code as UUID, live | `Version` marker, close scheduled with `{"step":"ba66…","code":"ba1e…"}`, guard passes, run still fails with the original error |
| D7 with `GetVersion`, code as text, live | **Guard denies** `activity_args: record_data`; row not closed (F1) |
| Replay: 9 committed + 2 failed under today's code | OK under today's code and under D7 with `GetVersion` |
| Replay: same set, D7 **without** `GetVersion` | **The 9 committed histories pass**; the 2 failed ones fail with `TMPRL1100` (F2) |
| Replay: D7 histories under D7 / under today's code | OK / `TMPRL1100` (F6) |
| Fresh run with `refs {"step": mark_approved}` | First `NextStep` at `mark_approved`, no timer, 1 write `wf:<new id>:<step>`, completed, no guard denies (F7) |

<details><summary>SP-2 code: variant switch (throwaway copy of the interpreter, never committed)</summary>

In `workflow.go` the only change is `func Workflow` → `func workflowBody(ctx, in, at *uuid.UUID)`, with `*at = ref.Step` before `NextStep` and `*at = d.Step` after it.

```go
// sp2_variant.go
var SP2Variant = "" // "", "gv-uuid", "gv-string", "nogv-uuid"
type SP2CloseUUID struct{ Step uuid.UUID `json:"step"`; Code uuid.UUID `json:"code"` }
type SP2CloseString struct{ Step uuid.UUID `json:"step"`; Code string `json:"code"` }
var sp2CodeNS = uuid.MustParse("8f1d3c2a-6b5e-4f70-9a81-0c2d3e4f5a6b")
func SP2Code(err error) string {
	var app *temporal.ApplicationError; var to *temporal.TimeoutError; var c *temporal.CanceledError
	switch {
	case errors.As(err, &app): return app.Type() + "|" + app.Error()
	case errors.As(err, &to): return "timeout"
	case errors.As(err, &c): return "canceled"
	}
	return "other"
}
func Workflow(ctx workflow.Context, in workerguard.RunInput) error {
	var at uuid.UUID
	err := workflowBody(ctx, in, &at)
	if err == nil || workflow.IsContinueAsNewError(err) || SP2Variant == "" { return err }
	if SP2Variant != "nogv-uuid" {
		if v := workflow.GetVersion(ctx, "interp-close-on-failure", workflow.DefaultVersion, 1); v != 1 { return err }
	}
	dctx, _ := workflow.NewDisconnectedContext(ctx)
	dctx = workflow.WithActivityOptions(dctx, workflow.ActivityOptions{StartToCloseTimeout: 10 * time.Second, RetryPolicy: ActivityRetryPolicy()})
	code := SP2Code(err)
	var arg any = SP2CloseUUID{Step: at, Code: uuid.NewSHA1(sp2CodeNS, []byte(code))}
	if SP2Variant == "gv-string" { arg = SP2CloseString{Step: at, Code: code} }
	if cerr := workflow.ExecuteActivity(dctx, workerguard.CloseWorkflowRefActivity, arg).Get(dctx, nil); cerr != nil {
		workflow.GetLogger(ctx).Warn("sp2: close failed", "close_error", cerr.Error())
	}
	return err
}
```
</details>

<details><summary>SP-2 code: recorder, replayer and start-step test</summary>

```go
//go:build recordhistories
// sp2_record_test.go, package interp_test; reuses startRecordServer, startDelivery,
// fetchHistory, loadHistories, readHistory, replay from the existing recorder and replay tests.
type sp2RejectWriter struct{}
func (sp2RejectWriter) Write(context.Context, uuid.UUID, uuid.UUID, uuid.UUID, uuid.UUID, string, map[string]any) error {
	return fmt.Errorf("sp2: %w", interp.ErrValidation)
}
type sp2MissingRecords struct{}
func (sp2MissingRecords) Read(context.Context, uuid.UUID, uuid.UUID) (map[string]any, int64, error) {
	return nil, 0, fmt.Errorf("sp2: %w", interp.ErrNotFound)
}
// TestSP2Record: for {apply-rejected, next-rejected}, register the interpreter behind
// workerguard.WorkerOptions, a close activity func(ctx, *json.RawMessage) error that
// records its input, start t:<tenantA>:interp:<id>, wait, fetch the history, log every
// ActivityTaskScheduled input and marker, and write the history to $SP2_OUT when it
// ends WorkflowExecutionFailed.
// TestSP2Replay: replay(t, h) for loadHistories(t) plus every $SP2_REPLAY/*.json, logging OK/FAIL.

// sp2_startat_test.go (no build tag)
func TestSP2FreshRunStartsAtStoredStep(t *testing.T) {
	h, f, version, record := v1(t, "high")
	at := f.id(t, "mark_approved")
	refs, _ := json.Marshal(map[string]any{"step": at})
	h.env.ExecuteWorkflow(interp.WorkflowType, workerguard.RunInput{Delivery: startInput(t, version, record), Refs: refs})
	h.wantCompleted(); h.wantNoDenies()
	if r := h.nextRefs(); len(r) == 0 || r[0].Step != at { t.Fatalf("first NextStep %+v, want %s", r, at) }
	if got := h.timerDurations(); len(got) != 0 { t.Errorf("timers %v, want none", got) }
}
```
**Rerun:** from `internal/workflow/interp`, `SP2_VARIANT=<v> SP2_OUT=<dir> go test -tags recordhistories -run TestSP2Record -v .`. Then `SP2_VARIANT=<v> SP2_REPLAY=<dir> go test -tags recordhistories -run TestSP2Replay -v .`. Then `go test -run TestSP2FreshRunStartsAtStoredStep -v .`. Each takes under a minute once the CLI has downloaded.
</details>
