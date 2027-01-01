# Technical Architect, re-check of rev 1

> Copied from TICK-2007, comment `01a2d018-6365-72a7-a55c-ffe2f022d16e`, 2027-01-01.

**Technical Architect re-check of RFC-070 rev 1: items 1 to 7 are resolved.** Rule first, then the move, is safe. A leftover rule can only refuse. But D2's new exception now accepts mistyped rules through the API without a word. That doesn't block: it loosens no limit that was in force, so I propose text for the ADR. I read rev 1 against `main` `7147b40e` and ran nothing.

## Items 1 to 7

| # | Result | Where, and what I checked in the code |
|---|---|---|
| **1** system sources with no run | **Resolved** | Row in the path table, and in CI-1 |
| **2** which workflow | **Resolved** by the CTO's choice. It also removes my concern about purging | `workflow_ref` has `definition_id` (`20261227190000_workflow_ref_position.sql:48`). The purge only deletes rows with `closed_at` set (`purge/purge.go:168-171`), and section 5 requires the run to be open. For runs started before that column existed it is empty, and rev 1 refuses an empty one, so it fails closed. Better than my `cascade_start` lookup, which would have refused a run woken by an edit |
| **3** `refusedChange`, `mapError`, SQLSTATE | **Resolved** | Section 5, D5. CI-1: `on_rejected` on the first attempt |
| **4** rule changed during a save | **Resolved** | Sentence corrected, R9 |
| **5** version + 1 | **Resolved** | D4, CI-3 |
| **6** where the check goes | **Resolved** | Section 5: after `changeCategory`, outside both `Transition` branches. D4: the proof is a parameter of `store.Update`/`UpdateCategory`, never a field |
| **7** D7 and the tests | **Resolved** | D7 promises "at most once per arrival and chain", with the `arrival_loop` warning, `createTriggeredSQL`, the `trigger_on` constraint, two releases and the rollback note. CI-5 covers both new cases. R8 records the rollback of Q5 condition 1 |

## Rule first, then the move (D13)

**Is a leftover rule harmless? confirmed sound.**
- **Nothing reads it while the move doesn't exist.** The pipeline refuses a move that isn't in the type version with `ErrIllegalTransition` (`pipeline.go:1121-1124`) before any rule is read, and the trigger only runs on a real state change. Known.
- **It comes into force only when exactly that move is added,** and then it can only refuse. A state can't be removed or renamed (`metadata/classify.go:103-112`), so the key can't come to mean something else. Known.
- **One surprise, and only that:** someone adds a move later through the type route and means "anyone". The leftover `closed` rule makes it closed at once. That fails closed. Because the drawing reads `move_guard` (D1), it is visible. *Text for D13:* the **Add a move** form shows a leftover rule as the preselected answer: "A rule for this move was saved earlier: Nobody yet."

**Does the exception still catch typing errors? Only through the console.**
- The forms pick states from a list, so a typing error can't happen there.
- Through the API, D2 now accepts `{"from":"not_aproved","to":"being_checked","only":{…}}`. The real arrow stays open, and the administrator gets no error. This is no way round a limit: the limit was never in force, and the drawing shows "Not added yet" next to an arrow with no rule. But it is the silent failure that D2 was written against.
- **non-blocking, for the ADR:** allow an entry for a move that isn't in the type yet only as `"closed": true`. That is all step 1 of the form needs. `only` on a missing move then gets 422 `move_not_in_type`. `PUT …/actions` and its `dry_run` answer with a warning `move_not_in_type`, listing each such entry. Add to CI-13: `only` on a missing move gives 422, and `closed` on a missing move gives 200 with the warning.

**Is there a gap between the two publishes?** Only if a second administrator acts in between:
- Administrator B removes the "Not added yet" entry, with **Remove**, before A's type publish. A's move then arrives open.
- The `If-Match` on the type doesn't see it, because the rule is in another document. The window is one request, and it takes two administrators.
- **non-blocking:** step 2 sends the expected rule as a precondition, for example `expect_move_rule: closed`. Type publish reads `move_guard` after it locks the type's row (as D10 already does) and answers 412 if the row is gone. Otherwise, write it down as part of R2.

## Nit

- **D5 and the flowchart:** "not checked → S" reads as a retry inside the server. On `main`, `ErrRetryable` becomes the `retryable` code for the caller (`pipeline/code.go:46-47`). So the client or the Temporal activity repeats the request, not the pipeline. CI-6 already tests the repeat. Only the wording needs to change.

VERDICT: APPROVE
