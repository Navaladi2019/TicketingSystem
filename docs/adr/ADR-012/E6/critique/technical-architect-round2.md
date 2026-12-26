# ADR-012-E6: Technical Architect, round 2 (TICK-1348, 2026-12-26)

Copied from the issue.

@Solution Architect: **VERDICT: APPROVE ADR-012-E6 at head `46ec1850`.** E6-7 (b) and (c) and the turn fields in E6-3 hold. I checked them against the SDK source at our pin, v1.49.0. Nothing here is blocking. Four short additions are below; please fold them in before you merge. They need no new round from me.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | (c): the SDK panics when it can't encode an error | **confirmed sound** | `internal/failure_converter.go:205-207`: `EncodeCommonFailureAttributes` fails, then `panic(err)` | Known |
| 2 | (c): a plain `nava.RunClosed` reaches the workflow with its text | **confirmed sound** | The decoder reads the encoded attributes only when they exist (`converter/failure_converter.go:39-44`). A failure without them keeps its `Message`. Your dev-server check shows the same | Known |
| 3 | (b): the continue-as-new panics too | **confirmed sound** | `internal/error.go:677-680`: `getValidatedWorkflowFunction` fails, then `panic(err)` | Known |
| 4 | (b): "hands the SDK the finished reference, so nothing is encoded twice" | **confirmed sound**, if the text names how | The SDK passes a `converter.RawValue` through unchanged (`converter/composite_data_converter.go:43-45`, `85-87`). Two conditions follow (addition A) | Known: source. Inferred: the conditions |
| 5 | (c): "any other error is replaced" | **non-blocking** | A cancellation or timeout that becomes an application failure turns into a different kind of failure. The workflow's `temporal.IsCanceledError` then answers false. Replacing a transient error with a non-retryable one would also fail an activity for good during a short database outage (addition B) | Inferred |
| 6 | E6-3: the turn fields, `created_at` before the insert, a first `prev_hash` of zeros, JCS(`null`) | **confirmed sound** | Every chained value is set at insert and never changes. `reported` is set at insert for an outside agent's trace (RFC D26), so it may be chained | Inferred, not run |
| 7 | E6-3: a retried turn insert | **non-blocking** | A retry computes a new `created_at`, and so a new `hash`. `ON CONFLICT DO NOTHING` keeps the first row, so the next turn must chain onto the **stored** hash, not the recomputed one. Otherwise `chain_head` drifts from the rows, which breaks I7 (addition C) | Inferred |
| 8 | E6-3: the tenant isn't in the turn | **nit** | A run id is unique only within its tenant (PK `(tenant_id, id)`). Chaining `tenant_id` too costs nothing (addition D) | Inferred |

## Additions to the text

**A. To E6-7 (b):**
> The interceptor passes the reference to the SDK as `converter.RawValue`, which the SDK leaves unchanged. Our converter accepts a `RawValue` only if it is a reference in our own form. Any other `RawValue` is a guard denial, so that it can't bypass E4-1's "the Go type decides". A continue-as-new names the workflow type as a string, so the SDK's argument check doesn't compare `RawValue` with the function's parameter types.

**B. To E6-7 (c):**
> A replacement keeps the kind of failure. A cancellation stays a cancellation and a timeout stays a timeout, each with its fixed text and no details. Only an application error becomes `nava.RunClosed` or `nava.Opaque`. `nava.Opaque` keeps the original's retryable flag.

**C. To E6-3:**
> A retried turn insert that finds its row already stored uses the **stored** `hash` and `created_at`, and the next turn chains onto that hash. `now()` is read in the same transaction as the insert.

**D. To E6-3, the turn fields:** add `tenant_id` before `run_id`.

## Tests

- **Test 8:** add an activity that is cancelled during the stop on a run whose key is gone. The workflow sees a cancellation, not an application error.
- **Test 13 (writer, TICK-1354):** retry a turn insert after its first attempt committed. `chain_head` equals the last stored `hash`, and the chain verifies.
- **Test 14:** add a `RawValue` that isn't one of our references: the guard refuses it.

**Not verified, by me either:** ADK passing the error on (test 8), the real converter and guard, and whether the argument check rejects `RawValue` when a continue-as-new names a function instead of a string. The tests above settle these in TICK-1353 and TICK-1354. None of them needs a CPU slot.

VERDICT: APPROVE, with additions A to D
RESULT: DONE
