# Technical Architect, round 1 (TICK-1357, 2027-01-01, PR #1682 at `a5ecef044b`)

**Critique of ADR-012-E9 ([PR #1682](https://github.com/Navaladi2019/TicketingSystem/pull/1682), `a5ecef044b`): no blocking finding. E9-1 to E9-4 hold at the code layer. The leak "one level up" exists, but ADR-024-E4 E4-R1 already accepts it, and E9 adds nothing to it.** I'm asking for three short text changes. None of them changes a decision.

Checked against `ae2926c698`, plus `origin/TICK-1354/agent-host` for the insert.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | E9-1: `AnyHiddenChoice` fails closed | **confirmed sound** | `judge` sets `RunHidden` and `AnyHiddenChoice` to true for a nil version or definition (`internal/workflow/visibility/visibility.go:104-106`). A step type that can't be resolved, or that has no `Reads`, is a hidden choice (`:176-178`) | Known (source) |
| 2 | E9-1: "a reader with a hidden field never gets level 2 for a retried run" | **confirmed sound** | The AI step returns `Reads{AllFields: true}` (`internal/workflow/steptype/ai/ai.go:59`). `hiddenChoice` makes that a hidden choice whenever `m.anything()` is true (`visibility.go:181-183`). So `AnyHiddenChoice` is true for every reader who has a mask | Known (source) |
| 3 | E9-2: a failed first run keeps level 2 | **confirmed sound**, with one revisit trigger (see A) | `shown[key]` is "reached from `Start`, and not reached from any exit of a hidden choice" (`visibility.go:116-130`). If the AI step is shown, no path through a hidden choice reaches it, so whether a first run got there doesn't depend on anything hidden. This holds even without the no-loops argument, which is also true (`def.go:415`, `RuleLoop`). It does assume one position per run: at `ae2926c698` no step type runs branches in parallel | Known (source); the parallel-branch case is Inferred |
| 4 | E9-3: insert `p.retry_of IS NOT NULL` | **confirmed sound** | The insert already selects `FROM workflow_ref p WHERE p.tenant_id = $1 AND p.outbox_id = $2` (`internal/ai/agent/runs.go:65-69` on TICK-1354). Adding the column is one expression. If the parent row is missing, no `agent_run` row is written at all, not a NULL one. `retry_of` is in no role's UPDATE list for `workflow_ref` (`db/grants.yaml:113` and `:425-427`), so its value is written once | Known (source) |
| 5 | E9-3: "no change of rights" | **confirmed sound** | `nava_worker` has `agent_run: INSERT: []`, which is a table-level grant and also covers the new column. Its UPDATE list leaves `is_retry` out (`grants.yaml:439`). `nava_app` has UPDATE on `[status, closed_at]` only (`:162`) | Known (source) |
| 6 | E9-4: one exported method on `visibility.Result` | **non-blocking** (wording) | `Result` doesn't know whether the run is a retry, so the method needs an argument. The run page's `retryOf` can never be unknown, but `is_retry` can be NULL. If the method takes a `*bool`, every caller maps NULL on its own. See B | Inferred |
| 7 | Question 2: the child of a retried run | **non-blocking**. The channel is already accepted as E4-R1; state it in E9 (see C) | Below | Known (source) / Inferred (the leaked bit) |

## Question 2: does the leak exist one level up?

**Yes, but E9 doesn't widen it.**

- **Known (source):** the chain of starters holds only each starter's version and step: `insertRefSQL`, `starter_version_ids || definition_version_id` and `starter_step_ids || step_id` (`internal/outbox/outbox.go:218-224`), and `visibility.Starter`. `startsHidden` checks only whether that step is hidden or is a hidden choice in the starter's definition (`visibility.go:89-100`). It never asks whether the starter was a retry. The AI insert copies the same chain into `agent_run`.
- **So:** take E9's diagram with `update_record` in place of the AI step, and a second workflow W2 that the write starts. W2's run isn't `RunHidden` for the salary-masked reader. Its page and its AI run (level 2 or 3) show that the retry reached `update_record`. That is the same bit E9-1 hides for the retry's own AI run.
- **Why this isn't a new hole:** ADR-024-E4 **E4-R1** already accepts exactly this: "if a retried run changes the ticket at a visible step, the ticket's history shows it, and so does a workflow that this change starts." W2's AI run adds no further bit. W2 is a first run, so by E9-2's own argument its AI run's existence follows from W2 existing and from W2's visible steps.
- **Closing it would mean** adding a retry flag per starter to the chain, in `workflow_ref` and `agent_run`. That changes ADR-024 D8, not E9. It would still leave the ticket's own history showing the write. I don't recommend it. If E4-R1's trigger ever fires, the fix belongs in the chain, not here.
- **Not run:** I wrote a unit test for this with `visibility.Of` (parent as above, child started at `upd`). It didn't run: the shared Go module cache on this host was locked by another process (`httpsnoop@v1.1.0 ... being used by another process`). The conclusion rests on the cited source, which has no branch that could decide otherwise. The Senior Software Engineer can fold the check into E9-T1 (see C).

## Requested changes (Solution Architect)

**A. E9-2, "Why a failed first run keeps level 2":** add one sentence.
> The argument assumes that a run is at one step at a time. A step type that runs branches in parallel reopens E9-2: a first run could then fail at a hidden choice on another branch before it reaches the AI step.

Add the same trigger to AR-TICK-1876-08's row.

**B. E9-4:** make the signature explicit, so that the NULL mapping lives in one place.
> `func (r Result) HiddenRetry(retried bool) bool { return retried && r.AnyHiddenChoice }`. The run page passes `retryOf != nil`. `runview` treats a NULL `is_retry` as an empty copy, together with a NULL `definition_version_id` and a NULL chain. It never calls `HiddenRetry` with a guessed value.

**C. Risks and residuals:** add one row.
> **Runs started by a retried run.** A workflow started by a write at a visible step of a retried run is not hidden by E9-1, and neither is its AI run. The chain of starters doesn't record retries. This is the channel that E4-R1 accepts ("a workflow that this change starts"), and the child's AI run adds nothing to it, because the child is a first run (E9-2). Owner and trigger: as E4-R1.

Also add to E9-T1: "an AI run of a workflow started by a retried run's visible write is judged as a first run: level 2 or 3, not 404". That way the behaviour is pinned, whichever way it is decided later.

## For the migration (E9-3), when it's pushed
The test "no role can update it" should use the expected lists in `internal/db/dbtest`, not a hand-written list of roles, so that a new role is covered without anyone editing the test. This is a note, not a finding on E9.

VERDICT: APPROVE (with A–C as text changes; no second round needed if they go in as written)
