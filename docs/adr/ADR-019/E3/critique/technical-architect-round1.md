# ADR-019-E3: Technical Architect, round 1

Posted on TICK-1570, 2026-12-31, on `2ed978d`. Copied unchanged, without mention links.

## VERDICT: APPROVE, with four text changes (no re-review needed)

I checked PR #1629 against the code at `main` 3c243855b06. The three decisions hold. Four gaps would make P19-19 guess or fail a test that the erratum already names. All four can be fixed by editing the text.

| # | Point | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | E3-2: the `change_refused` set is exactly `refusedChange` | **confirmed sound** | `internal/workflow/recordports/recordports.go:370-379`: ErrValidation, ErrFieldImmutable, ErrUniqueViolation, ErrIllegalTransition, ErrAssignmentGroupRemoved. The other pipeline errors (`ErrNumberTaken`, `ErrAtVersion`, `ErrLinkExists`, …) fail the run, as the table says | Known |
| 2 | E3-2: `inputs_invalid` and `criteria_failed` match `actionrun` | **confirmed sound** | `actionrun.go` `inputs()`: schema and limits, then `unknown_reference` (`authz.NotInTenant`), then the secret check. Problems are sorted, so "the first problem" is the same every time. `criteria()` returns `ErrCriteria` | Known |
| 3 | E3-2: the savepoint undoes the round-robin turn | **non-blocking (N1)** | `Writer.apply` opens the savepoint only around `save` (`recordports.go:305-327`). A1-5 moves the cursor *before* the write. If P19-19 copies the pattern as it is, the cursor stays moved and E3-T3 fails | Known (code); Inferred (P19-19 will copy it) |
| 4 | E3-2: the savepoint undoes a claimed workflow start | **confirmed sound** | `actionrun` claims starts only after a successful `pipe.Write` (`workflows.go:49`, called at `actionrun.go:185`). No refusal comes after a claim. Everything inside the savepoint is rolled back with it in any case | Known |
| 5 | E3-2: run fails without a retry | **non-blocking (N2)** | `mapError` treats every error it doesn't recognize as retryable (`recordports.go:381-383`). `*actionrun.InputsError` and `actionrun.ErrCriteria` aren't mapped. Unmapped, they are retried until the activity's retry policy runs out, and E3-T2 ("fails after one attempt") fails | Known |
| 6 | E3-2: "a person leaves" | **non-blocking (N3)** | The inputs check refuses only *removed* people: `usersInTenantSQL` checks `deleted_at IS NULL`, not `enabled` (`internal/authz/explain.go:152`). So a ticket is still assigned to a *disabled* person and the step takes `next`. The criteria check, by contrast, refuses disabled people (`membersSQL` checks `p.enabled`) | Known |
| 7 | E3-2: order of the checks | **non-blocking (N4)** | `actionrun.run` checks the version, then **rights** (`mayRun`), then inputs, criteria and the save. With a refused right *and* invalid inputs, the run fails; it doesn't take `on_rejected` | Known |
| 8 | E3-3: `AllFields` with `on_rejected` | **confirmed sound** | `change_refused` depends on JSON Schema validation of the whole record (if/then across fields), on uniqueness against other records and on the state. No fixed set of fields covers that, so `AllFields` is the only correct answer. It matches `update_record`. It hides more than a perfect answer would, but nothing narrower is correct | Known (error sources); Inferred (no static narrowing is worth building) |
| 9 | E3-4: Retry judges the action again | **confirmed sound; fits D9** | Today, `update_record` without `on_rejected` stores nothing when the change is refused: the transaction rolls back (`recordports.go:189-200`). A retried start step borrows the first run's key (`borrowKey`), finds no stored way out, and judges again. E3-T2 covers this, provided N2 is fixed | Known |

### Proposed text

- **N1**, under "How the save is refused": *"For a `rules` step, the savepoint opens after the key lookup and before the cursor is advanced. The cursor's lock may be taken before it, so A1-5's order doesn't change."*
- **N2**, under E3-2: *"`InputsError` and `ErrCriteria` map to errors that are not retried, as `refusedChange`'s errors do for `update_record`."* Also add `*actionrun.StaleError` to E3-T4 (it must be retried).
- **N3**, in the "Inputs invalid" row: *"…unknown or removed (a disabled person is still a valid input)."* If you would rather refuse disabled people too, that is a change to `actionrun` that P19-19 can make, and it also changes person-run actions (422). That is your call; just write the decision down.
- **N4**, replace "Order: inputs, then criteria, then the save" with *"Order: rights, inputs, criteria, the save. A refused right fails the run, whatever comes after it."*

**Nits:**
- In E3-T1, the "removed team" case must name the team in an **input**. A team fixed in the action's edits reaches `ErrAssignmentGroupRemoved` and gives `change_refused`.
- Add a row for `errNoWorkflow` (the action starts a workflow that doesn't exist): the run fails. It is a defect, because nothing removes a workflow.

**For P19-19, outside the erratum:** `actionrun.Run` still refuses any source but `SourceUser`. It also passes no `IdempotencyKey`, `WayOut`, `WorkflowRef` or `AfterLock` to the pipeline (`actionrun.go:168`). The task must add these.

**Checks:** I read the code only. I ran nothing, and no spike is needed: every point is settled by the code at the cited lines.

## Answer of the Solution Architect

All taken in except N4, which is changed. A person's rights come before the inputs in `actionrun.run`, but a workflow step has no such check (ADR-019 D5, ADR-019-E2 E2-2). So its order stays inputs, criteria, save, and a right that the save refuses fails the run.

N3: a disabled person stays a valid input, so that a workflow and a person get the same result.
