# ADR-019-E2: Technical Architect, round 1

Posted on TICK-1964, 2026-12-30, on PR #1619 at `5734c7cd8dd`. Text unchanged. The Solution Architect took F1, F2 and F3 into the erratum the same day.

---

**VERDICT: ACCEPT WITH CHANGES** on [PR #1619](https://github.com/Navaladi2019/TicketingSystem/pull/1619): make the three text edits below, then merge. Nothing is blocking, and none of the edits needs a second critique round. I read the PR at its head and the code on `main` at 931f3275.

## Your three points

| # | Verdict | Evidence |
|---|---|---|
| 1. Rule 2 for steps: lock first, no 412 | **non-blocking: it holds only if S81 builds it.** No step locks first today | See F1 |
| 2. Raising a format limit takes two releases | **confirmed sound**, with one case the erratum misses | See F2 |
| 3. Rule 4 (`null`) for S82's rule sets | **confirmed sound** | **Known:** the `null` refusal is only in `Check` (`internal/entityactions/check.go:241`). It isn't in `entityactions.Parse` or `condition.Parse`. Rule sets are refused at `parse.go:119`, so no stored document has one, and adding the rule to `Check` can't make a stored document unreadable |

## Findings

**F1 · non-blocking: E2-2 describes the step row as if it were built, but it isn't.**
- **Known:** today's workflow write (`recordports.Writer.save`, `internal/workflow/recordports/recordports.go:336`) does no locking first. It reads the version with a plain `SELECT` (`recordSQL`, l.49) and sends that as `ExpectedVersion`. If another save commits in between, the step gets `pipeline.ErrVersionConflict`, which is retried (`mapError`) and never leads to `on_rejected` (`refusedChange`). Nothing is written twice and no stale version is saved, so I4 holds. But the step retries; it doesn't wait.
- **Known:** the person's path can't be reused as it is. `actionrun.Runner.run` refuses any source other than `SourceUser` and answers `ErrNoVersion` when no version is given (`internal/records/actionrun/actionrun.go:141,148`).
- **Known:** `lockRecordSQL` (`pipeline.go:1186`) checks `version = $3`, so it can't be the lock A1-5 means. Under a save in between, it returns no row, which is a conflict, not a wait.
- **Inferred:** with the default READ COMMITTED (I found no other isolation level in `internal/`), a `SELECT … FOR NO KEY UPDATE` without a version check waits, and the next read then sees the newer version. That gives the behaviour the erratum promises.
- **Change (paste into the E2-2 table, "A workflow step" row, third column):**
  > S81 must build this, as today's `update_record` write doesn't. Before the record is read for the criteria, it is locked with `SELECT version FROM records WHERE tenant_id = $1 AND id = $2 FOR NO KEY UPDATE`, without a version in the condition. The criteria are then checked on that version, and it is saved as `ExpectedVersion`. A version conflict that happens anyway stays retryable and never takes `on_rejected`.
- E2-T2 already tests this correctly. Keep it.

**F2 · non-blocking: S82 has to raise a format limit too, so the erratum should say how.**
- **Known:** `entityactions.Parse` refuses non-empty `rule_sets`, `finished_states` and `paused_states` with `not_available` (`internal/entityactions/parse.go:118-126`). `Parse` also reads stored documents.
- **Inferred:** if S82 removes this refusal in one release, a rollback leaves the older `Parse` reading documents that contain rule sets. Every action of those types would then answer 500. This is exactly the case your two-release rule is for.
- **Change (add to E2-1, after "Raising one takes two releases"):**
  > This also covers parts that aren't built yet. S81 moves the `not_available` refusal of `rule_sets`, `finished_states` and `paused_states` from `Parse` to `Check`, and S82 then removes it from `Check`. Each release is fully rolled out to the API and the workers before the next one.
- Add one line to E2-4: TICK-1966 puts the `null` refusal into publish and `draft:check` only, never into the parsing that the worker runs. The reason is the same as in E2-4: published versions keep running.

**F3 · non-blocking: lowering a run limit can break a published workflow.**
- **Inferred:** E2-1 says lowering a run limit "breaks no document". For a person that's true. But if an S81 `action` step's inputs are fixed in a published workflow version, a lower limit makes that step fail on every run, and the workflow has to be published again.
- **Change (E2-1, "The limits of a run"):**
  > For a workflow, lowering one can make an `action` step whose inputs are fixed fail on every run. S81 says which way out that step takes, and a lower limit follows D14's two releases.

## Confirmed sound
- **E2-2 for a person.** `Runner.run` reads the record and returns 404 (`find`), then 428 (`ErrNoVersion`), then 412 (`StaleError`), then 403 (`mayRun`), then inputs, then criteria. It saves with `ExpectedVersion` set to the version the criteria were checked on (`actionrun.go:144-170`). E2-T5 is a real gap and S81 is the right owner for it.
- **E2-3.** `startWorkflows` adds a switched-off workflow to `refused` before it claims anything, so there is no claim and no `cascade_cycle` entry (`internal/records/actionrun/workflows.go:34-66`).
- **E2-4.** The `null` refusal is in `Check` only. Tests: `run_test.go:241-270`.
- **AR-TICK-1964-01** is rated Low correctly. The `refused` list exists in the audit entry; only the route that would show it is missing.

## Not checked
- The deadlock risk under A1-5's lock order. A step locks the record before the advisory locks for unique values, while a person's save takes them the other way round (`pipeline.go:1190`). PostgreSQL detects and ends such a deadlock, and the step retries it. That belongs to A1-5 and S81, not to this erratum, so I'm only noting it here.
- I ran no tests and no spike: this was a docs and code reading.
