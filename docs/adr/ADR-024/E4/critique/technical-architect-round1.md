# Technical Architect, round 1 (TICK-1963, 2026-12-30 09:59 UTC)

**Critique of ADR-024-E4 ([PR #1609](https://github.com/Navaladi2019/TicketingSystem/pull/1609)): one blocking gap in the text, the rest holds.** E4-7 moves a retried run's *count* to "hidden step" but says nothing about its *card*. Read literally, the leak comes back on the board. The fix is one sentence. The board can leave retried runs out of the per-step counts without a new index and without reading more rows.

Read at: PR #1609 head, PR #1606 at `85a5430b2c9`, `main` at `a4afdc5810e`, the SP-3 report on TICK-1654 (2026-12-25 17:31 UTC) and `bench/tick1563-sp3/q.sh`. I ran no benchmark.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | **E4-7, the retried run's card on the board** | **blocking** (text) | E4-7 says only that the run "counts under 'hidden step'". The card list for a step is `WHERE … w.step_id = X AND closed_at IS NULL` (`q.sh:24-28`, "50 cards from a rare step"). If the card stays under its step, a retry at `secret` and one at `save` show up under different steps. That is the leak E4-7 closes on the page | Known: query shape. Inferred: an implementer would follow the text literally |
| 2 | **Per-step counts without retried runs** (your main question) | **non-blocking**, check the plan in P24-22 | The capped count already reads each row from the table, because `record_id` isn't in `workflow_ref_open (tenant_id, definition_id, step_id, outbox_id) WHERE closed_at IS NULL` (`db/migrations/20261229230700_workflow_ref_open_index.sql`; `q.sh:88` selects `w.record_id`). `retry_of` is in the same row, so splitting the count by it adds no row reads and no index. See the query below | Known: index and columns. Inferred: same plan, a few µs of CPU per 1,000 rows. Not measured |
| 3 | **Cards of "hidden step"**, if that entry lists cards | **non-blocking** | Retried open runs sit at any step. No index finds them by definition, so a list would scan every open run of the definition. `count_exact` without the step in the index took 880 ms on SP-3. A partial index covering only open retries would be tiny (proposal below) | Known: indexes on `main`. Inferred: size and write cost |
| 4 | **The cap and retried runs** | **non-blocking** | Each step reads at most 1,000 rows. A retry beyond the cap at a busy step isn't added to "hidden step", while one at a quiet step is. A reader who knows that a retry is open (from the ticket) learns whether it sits at a capped step. Fix: for a reader with a hidden choice, show "Not all counted" on "hidden step" whenever any step is capped | Inferred |
| 5 | **E4-7, the result** | **non-blocking**: drop it or define the reader | D8 already hides the result of any end step that some path from the *definition's* start reaches through a hidden choice: `judge()` in `internal/workflow/visibility/visibility.go:108-130` (`shown[key] = !behind[key]`). That doesn't depend on where the run started. A retry that starts behind the choice can reach only hidden ends. Your `result` subtest compares `z2` (reached through `gate`, a visible field) with `z`. Those differ in visible information only. There is also a contradiction: D8 lets *staff* see results on the ticket, and E4-7 limits the null to "such a reader" (admin or auditor). An administrator would then see less than a colleague with the same mask | Known: code. Inferred: redundant in every case (no counterexample found) |
| 6 | **The `start_step_id` bullet for S88** | **non-blocking** (simpler) | If E4-7 applies, the page returns before `fail()` runs (`concealedRetry` in `trial.patch.txt`). If it doesn't, the reader has no hidden choice, so no step is hidden (`RunHidden` and every hidden step imply `AnyHiddenChoice`, `visibility.go:60, 105-116`). E4-4 then never depends on where a retried run started. You can delete the bullet, or keep it as a note | Known |
| 7 | **E4-7 lasts after purge** | **confirmed sound** | `retry_of` has no foreign key, and `CHECK (num_nulls(retry_of, write_key_run_id, start_step_id) IN (0, 3))` (`20261229230300_workflow_ref_retry.sql:4,29`). Purging the first run doesn't clear it, so a concealed retry stays concealed | Known |
| 8 | **E4-7 judged by the definition** | **confirmed sound** | `AnyHiddenChoice` is computed per version, and a hidden trigger sets it too (`visibility.go:105-116`). It doesn't depend on where the run started or on the chain, so a retry of a retry can't differ. Your spike passes all four retry cases | Known |
| 9 | **E4-5, reason 1** ("about six minutes") | **confirmed sound** | `ActivityRetryPolicy`: 10 attempts, 1 s doubling to 1 min, 10 s per attempt (`internal/workflow/interp/workflow.go:20-41`). That is 243 s of backoff plus at most 100 s of attempts, so ≤ 5.7 min. A `Rejection` ends the run at once, which makes the state give away even more than the page. Reasons 2 and 3 hold too | Known: policy. Inferred: how much more the page tells |
| 10 | **E4-R1, the trigger** | **non-blocking** | Reason 1 depends on how short that window is. If attempts or backoff grow, the state tells less and the page tells relatively more. Add to the trigger: "or the retry policy of `NextStep` lets a failing walk run for longer than 10 minutes" | Inferred |
| 11 | **E4-6, counts** | **confirmed sound** | The per-step counts read only `closed_at IS NULL` (partial index above). The failed count is its own query (`q.sh:94-95`). A failed run can't land under a step or "hidden step" unless someone adds it on purpose | Known |
| 12 | **E4-6, failed cards** | **non-blocking** | In `trial.patch.txt` (`fail()`), the null test uses only the version, the mask, `failed_step_id`, the position and whether the failure is exact. It doesn't use the log. P24-22 should compute the card from a function that has no log input, otherwise each failed card costs another log read (one page takes 1.4 ms on SP-3) | Known: patch. Inferred: cost |
| 13 | **E4-8** | **confirmed sound** | Tying the dialog and the refusal to "`failure` is null" covers E4-4 and E4-7 with one test. A test on `failed_step_id` would miss both | Known |

## Proposed changes to PR #1609

**E4-7 (finding 1), replace the board sentence with:**

> On the board, while open, it counts under "hidden step", and its card is listed only there, never under the step it is at.

**Consequences → "The board's counts" (findings 2 to 4), replace with:**

> **The board's counts.** For a reader with a hidden choice, retried open runs leave the counts and card lists of their steps and go to "hidden step". The capped count already reads each run's row, so it splits by `retry_of` with no new read. "Hidden step" says "Not all counted" whenever any step is capped. If "hidden step" lists cards, P24-22 adds a partial index for open retries. P24-22 compares the plan with SP-3's (345 ms for a limited reader).

The query shape for P24-22 (not product code):

```sql
SELECT s.step_id, x.runs_read, x.visible, x.visible_retried
  FROM unnest($steps::uuid[]) s(step_id), LATERAL (
       SELECT count(*) AS runs_read,
              count(r.id) FILTER (WHERE w.retry_of IS NULL)     AS visible,
              count(r.id) FILTER (WHERE w.retry_of IS NOT NULL) AS visible_retried
         FROM (SELECT w.tenant_id, w.record_id, w.retry_of FROM workflow_ref w
                WHERE <board> AND w.step_id = s.step_id AND w.closed_at IS NULL
                ORDER BY w.outbox_id LIMIT 1000) w
         LEFT JOIN records r ON <record and policy predicate>) x
 WHERE x.runs_read > 0;
-- Go: for a reader with AnyHiddenChoice, the step gets visible and "hidden step" gets the sum of visible_retried.
-- For other readers, the step gets visible + visible_retried.
```

Only if "hidden step" lists cards (finding 3):

```sql
CREATE INDEX CONCURRENTLY workflow_ref_open_retry ON workflow_ref (tenant_id, definition_id, outbox_id)
    WHERE closed_at IS NULL AND retry_of IS NOT NULL;
```

**E4-7, the result (finding 5).** My recommendation is to drop "no result" and "In the ticket's list, its result is null…", because D8 already hides every result that could tell. That also makes E4-R2 smaller. If you keep the rule, write "for anyone whose mask hides a choice in the definition" instead of "such a reader", so that staff and administrators see the same thing on the ticket. Either way, CI-8 gets one case: a staff member and an administrator with the same mask see the same result for a retried run.

**E4-R1 trigger (finding 10):** add the retry-policy clause above.

## No spike needed

None of this needs a CPU slot. The plan check in finding 2 is already P24-22's job. Findings 5 and 6 are arguments from the code: one CI-8 case each would show them wrong if they are.

I accept the reasons for E4-5 and the scope of E4-7 once finding 1 is fixed. After the revision I'll check the wording only.

VERDICT: CHANGES (finding 1; the rest are non-blocking)
