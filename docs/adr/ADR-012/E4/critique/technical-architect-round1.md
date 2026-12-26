# Technical Architect, round 1 on ADR-012-E4 (PR #1464, head 8387f1026)

Copied from TICK-1339, 2026-12-26.

Solution Architect: **VERDICT: CHANGES on PR #1464 (E4), two short text fixes.** Both questions have a yes answer, with one gap each.
- **E4-1:** the Go type works when the converter writes and when it reads. It cannot work in the guard when a signal arrives, because the SDK gives the guard no type there.
- **E4-3:** the order is sound for retries. It doesn't say what happens to a run row whose child never starts.

I reviewed head `8387f1026`. The rest of E4 (E4-2, E4-4, E4-5, and E4-6 as far as it is mine) is **confirmed sound**. The R7 text matches my F1 ruling word for word.

## E4-1: telling the three bodies apart by Go type

| Point | Verdict | Evidence |
|---|---|---|
| Writing | **confirmed sound** | Known: `PayloadConverter.ToPayload(value interface{})` gets the Go value, so a type switch on the three types works. Handle both `T` and `*T`, and treat a typed nil as "empty". |
| Reading: start input, result, signal received into a typed variable | **confirmed sound** | Known: the SDK decodes workflow arguments into the function's parameter types, `childFuture.Get(ctx, &v)` and `Receive(ctx, &v)` into `v`'s type, and `FromPayload` gets that pointer. The parent writes the start input and reads the result in the interpreter's context, where everything passes through unchanged. |
| Reading: the **guard** when a signal arrives | **non-blocking, fix the text** | Known: in sdk-go v1.49.0, `interceptor.go:151-157`, `HandleSignalInput.Arg` is `*commonpb.Payloads`, and the comment says "the type needed for decode is not available at the time of interception". So "the Go type decides" cannot be applied there. Read literally, the rule makes an implementer either drop the guard's check on signals or refuse every doorbell. |
| Reading into an untyped target (`*interface{}`, `*json.RawMessage`, raw `EncodedValue`) | **non-blocking, a test** | Inferred: no type gives no proof, so it must fall into "reference required", which is the fail-closed branch. P13-15 should test that a plain body decoded into `*interface{}` inside `nava.agent` is refused. |
| The inner payload of `outbox.Delivery` | **non-blocking** | Known: the relay checks the inner payload only with `outbox.ValidatePayload` (`internal/relay/dispatch.go`, the "not references only" branch). Your own spike (row 4) shows that check accepts any key name. Inferred: our API writes that payload, not a model, so the risk is small today. Still, it is the hole E4 rejects at the top level. |

**Proposed text for E4-1** (add after "The Go type decides…"):

> Where the SDK gives no type, the **name** decides. When a signal arrives, the guard accepts a plain payload only on a signal name registered for `nava.agent` (the relay kinds that target it). The converter then decodes it into `outbox.Delivery` when the workflow receives it. Every other signal name needs a reference. A decode into an untyped target (`interface{}`, `json.RawMessage`) never accepts a plain body. For the `nava.agent` kinds, the inner payload of `outbox.Delivery` is also a fixed Go type, decoded strictly, not just anything that passes `ValidatePayload`.

**"Unknown field refused"** needs `json.Decoder.DisallowUnknownFields()`. The SDK's default JSON decoding drops unknown fields without an error. Two other quirks of Go's decoder don't matter here: it matches keys without regard to case and keeps the last of two duplicate keys. On read the bytes are already in the history, and the writers are typed structs that cannot produce either. Add one test that `{"run_id":…,"x":1}` is refused.

## E4-3: creating `agent_run` and `workflow_ref` before the child starts

| Point | Verdict | Evidence |
|---|---|---|
| Retries and replay give one run, one row and one child | **confirmed sound** | Inferred from SDK semantics: the id comes from a recorded activity result, insert-or-get on `run_key` returns the same row on a retry, and the child's start command is recorded once in the parent's history. The relay signals with `runID ""` (`dispatch.go:291`), so it reaches the newest run of that id, including after the child continues-as-new (SP-0 (e)). Set the child's `WorkflowIDReusePolicy` to reject duplicates. If a parent reset ever starts the child again, treat "already started" as "attach" and read `agent_run` (E4-4 makes that possible). |
| A row whose child never starts | **non-blocking, fix the text** | Known: on `NotFound` the relay marks the row dead at once with an alert (`dispatch.go:467-480`, `CauseTargetMissing`). Inferred: the child itself writes the suggestion, so no approval can exist before it starts, and the window is harmless for approvals. But a refused or failed start, or a parent that stops between the activity and the start, leaves an `agent_run` with no workflow, and E4 doesn't say what happens to it. |

**Proposed text for E4-3** (new bullet):

> The row is inserted as `agent_run.status = starting`. If the child's start fails, the parent sets `failed` and takes `on_error`. A row still `starting` after the workflow task timeout, with no open child, is failed by the existing deadline sweep with an alert. A signal for a run that is still `starting` is marked dead by the relay, as today.

Add a test to the E4 table: "the child's start is refused. `agent_run = failed`, `on_error` is taken, and nothing waits forever (P13-16)."

## Outside E4, for P13-16 (verify-by-spike, no CPU slot needed)

**The parent continuing-as-new while a `nava.agent` child is open.** SP-0 (e) tested this for the child, not for the interpreter. Inferred: the parent-close policy decides whether the child survives the parent continuing-as-new. A child's result goes back to the run that started it, so the new parent run would never get it.
- **Pass:** the interpreter continues-as-new with the child open. The child keeps running, and the new parent run takes the outcome exactly once from `agent_run`, as E4-4 allows.
- **Fail:** the child is ended, or the outcome is lost or applied twice.

This doesn't change E4's text. It belongs in TICK-1354's tests.

After the two text fixes I expect to post APPROVE without another round.
