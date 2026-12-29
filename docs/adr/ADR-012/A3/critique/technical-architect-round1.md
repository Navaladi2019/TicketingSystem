# Critique of RFC-062 rev 0, round 1: Technical Architect

Posted on TICK-1876, 2026-12-28. Copied unchanged.

**Technical Architect, round 1 on RFC-062: Q1 and Q2 hold. The table has one false claim: a ticket can already be changed when a `triage` step leaves by `on_error`.** I checked S90 first. Nothing there needs me.

Versions: Temporal Go SDK v1.49.0 (`go.mod` on `main` at `ccf3705`); `googleadk` v1.0.0 with `adk/v2` v2.8.0 (`docs/adr/ADR-012/spikes/sp-0/go.mod.txt:11,13`, the E4-6 ceiling). The RFC cites these same versions.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | §6 reading 1: the AI step registers "all fields of the type" (D13) | **confirmed sound**, one condition | ADR-024 `:140` already counts "a step with several ways out" as a choice, and "can't tell → hidden". D13 `:63` registers the fields a decision reads | Known |
| 2 | §6 reading 2: Retry may start at an AI step if no `agent_run` exists there | **confirmed sound**, two conditions | E3-5 SQL; E4-3 (insert-or-get reads the parent `FOR SHARE` and refuses a closed parent); ADR-024 retry, point 2 ("a closed run doesn't change") | Known |
| 3 | Q2: end after a rejection with no further model call, replay-safe | **confirmed sound by construction**; CI-3 proves the rest | SP-0 `adkhost/adkhost.go:277-287` and `:104-160` | Known for the code path, Inferred for ADK's handling of the error result |
| 4 | §3 rows "ran, then `on_timeout` / `on_error`" | **non-blocking**, but the RFC text is wrong | See below | Known (reachable path), Inferred (impact on the admin) |
| 5 | P6 "only the first proposal counts" | **non-blocking** | RFC §7 row 2: ADK runs the tool calls of one turn concurrently by default | Inferred |

### 1. Reading 1: register a wildcard, not a list
If publish enumerates the type's fields, a field added to the type later is missing from the list. The agent still reads that field at run time, because it reads the whole ticket. D13 must register a sentinel meaning "every field, current schema", and the D8 function (TICK-1677) must read it as "any hidden field → hidden". **Proposed sentence for A3:** "The AI step registers `AllFields`. The D8 function treats it as depending on every field of the record type's current schema, not on a list frozen at publish."

### 2. Reading 2: which step is tested, and why the check can't race
- RFC-050 `:214` refuses Retry when the **failed** step is an AI step. After E3-5 the failed step can be the condition while Retry **starts** at the AI step. A3 must say that the refusal is tested against the E3-5 start step: refuse if an `agent_run` row exists for the failed run's `run_key` and that step, in **any** status (`starting` and `failed` included).
- The check is stable without a lock on `agent_run`. Once the failed parent is closed, E4-3's insert-or-get refuses (the parent isn't open), so no row can appear after Retry has read. Retry already holds the record lock.
- Inferred: Retry's role (`nava_app`) needs `SELECT` on `agent_run` under row security. CI for TICK-1844 should check it.

### 3. Q2: our code controls the rejection, not ADK
The gated tool is our wrapper (`bound.Run`, `adkhost.go:277-287`). When nobody has decided yet, it already sets `SkipSummarization`. When the person rejects, it returns `tool.ErrConfirmationRejected`, an **error**. The RFC says ADK's own test covers skipping only after a confirmed tool that returns a **result**. So:
- **Make the rejection take the verified shape.** When no proposals are left, return a normal result (`{"status":"rejected"}`, nil error) and set `ctx.Actions().SkipSummarization = true`. That is the exact case of `TestConfirmedToolWithSkipSummarizationEndsTheTurn`. Whether ADK honours the skip on an error result is then never needed. With proposals left, return the same result without the skip, so the next turn sees "rejected" (P4).
- **The outer loop is the backstop.** Model calls happen only inside `r.Run` (`:107`). After it returns with no open confirmation, the host breaks to `agent.Finish` (`:130-132`). So even if the skip were ignored, at most one extra call happens inside that `r.Run`, and the stored path doesn't change.
- **Replay and continue-as-new:** the proposal count must be **derived from the session events** (stored proposal calls), not kept in a workflow variable. SP-0's `Carry` holds only `Session` and `Waiting` (`:133-143`), so a variable would reset to 0 after continue-as-new, and the agent would get extra proposals.

### 4. The two challenged rows: yes, the next step needs to know
- `on_timeout` after an action ran: **unreachable for `triage`**. With `max_proposals` 1, nothing follows a proposal that ran (P5).
- `on_error` after an action ran: **reachable for `triage`**. The action is applied and committed, then the child dies before `agent.Finish`. The hourly check then closes the row as `failed` (E4-3, "otherwise `failed`"), and §4 has it write `exit = on_error`. A worker lost between those two activities is enough. So "With `triage` it can't have" (§3) is false, and R2's trigger ("first agent with `max_proposals` > 1") has already fired.
- Inferred impact: `on_error` is where the admin draws the fallback ("hand to a person", "send the standard reply"), and D9 refuses Retry at an AI step, so that path is the only way to recover. A `condition` can't tell whether an action ran if the action leaves no field behind (a notification, or a workflow started via A3-10). The fallback then repeats a non-idempotent action.
- **Proposal (no new path):** every writer of `exit` also stores `applied_count`, counted from `agent_action` rows in the same transaction. The step exposes it as a read-only output `applied` that a following `condition` can test, registered via D13. `NextStep` evaluates that condition inside an activity, so workflow code still gets ids only (I6). For D8 it adds nothing, since the AI step already depends on every field.
  ```sql
  applied_count smallint NOT NULL DEFAULT 0 CHECK (applied_count >= 0),
  CONSTRAINT agent_run_applied CHECK (status IN ('succeeded','failed') OR applied_count = 0)
  ```
  It belongs in TICK-1348 next to `exit`. CI-2 gains one case: applied, then the child dies, so `on_error` with `applied = 1`. The cheaper alternative is to keep the design and only correct §3 and R2, with a builder warning on `on_error`. If the Solution Architect takes that one, A3 must say the gap exists for `triage`.

### 5. P6 must name the fan-out
"First proposal" is only deterministic if the tool calls run in reply order. A3 should require the host option `WithSequentialToolFanout` (cited in §7 from `googleadk` v1.0.0 `context.go`). CI-4 must fail when the option is removed.

## ADK: tests in TICK-1354 are enough, no spike before acceptance
**Why:** by the Design spike rule, the question is whether a failure would change a schema, a storage shape or an API. It wouldn't. If ADK doesn't end the turn, the fallback is the host's own loop break from finding 3, or `loophost`, which is already the E4-6 way out. The paths, `exit` and the API stay the same. It changes how TICK-1354 is built, not the ADR.

**Conditions, to write into TICK-1354:**
- **CI-3 written first (red)** and asserted on the **Temporal history**: the number of `ActivityTaskScheduled` events for the model activity equals the expected turns. It covers `max_proposals` 1 (reject and accept: no call after) and 2 (reject: exactly one more call, whose request contains "rejected").
- **Replay:** CI-3 and CI-4 histories are replayed with `worker.NewWorkflowReplayer`, including one captured across a continue-as-new while a suggestion is open.
- **Pin gate:** CI-3 joins the pin-change checks. A `googleadk` release with temporalio/ai-integrations#745 lifts the ADK ceiling, and it must not change the behaviour silently.
- **Pass:** zero model calls after the last allowed proposal, replay identical. **Fail:** the host switches to its own break or to `loophost`. No RFC revision is needed for that.

## For the Solution Architect's revision
1. Correct §3 ("With `triage` it can't have") and R2. Choose between `applied_count` and a documented gap (finding 4).
2. A3 text for readings 1 and 2, with the wildcard and the E3-5 start step (findings 1 and 2).
3. P5: the rejection returns a result with the skip; the count is derived from the session (finding 3).
4. P6: `WithSequentialToolFanout` required (finding 5).

VERDICT: CHANGES
