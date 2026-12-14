<!-- TICK-1558 comment 01a27305-071e-7dbe-af2f-7fd11ff35f1c, 2026-12-14T05:27:19Z -->

## ADR-019 D11 re-check (Technical Architect)

**VERDICT: CHANGES, text only.** The mechanism is right: a sweep booked through the outbox works, and `ClaimRootStart` is safe **for the sweep**. Four points block the ADR text: C1, C2, T1 and T2. The text below closes all four, so no new round or spike is needed. I'll check the Solution Architect's edit against it.

Checked by reading PR #1303 @ `c81241262` (docs only, so the code is the branch's base). I ran nothing. SP-4 doesn't cover a partly failed sweep, the fence, or a save made by a workflow.

### Findings

| # | Verdict | Finding | Evidence |
|---|---|---|---|
| **C1** one chain | **blocking** | D11 has no fence and no end. A retried booking or a second publish can leave two chains. | **Known:** the sealer books only if `next_seal_outbox_id` is its own id, under `FOR UPDATE` (`internal/audit/seal/seal.go`, `Reschedule`). D11 has no such row. |
| **C2** stopped chain | **blocking** | Copying the sealer's dead-chain alert isn't enough. Booking runs first, so a chain can be **alive while every sweep fails**. The sealer has a second alert for that case. | **Known:** `AuditDeadLineage` and `AuditSealLag` are separate rules (`deploy/compose/prometheus/rules/audit.yml`). A start row that keeps failing goes dead after 24 h (`internal/relay/relay.go:39`). |
| **T1** `ClaimRootStart` on save | **blocking** | "Each start is a new origin at depth 0" also covers "already due when saved". If a **workflow** saves the date, its chain restarts at depth 0, so neither the depth limit nor the start key can stop a loop. This breaks I9 and contradicts CI-12. | **Known:** ADR-001-A5 I9 says a workflow's write is one deeper than its cause, and the pipeline refuses a workflow write at depth 0 (A5-7). **Inferred:** today `update_record` sets only literals (`interp/activities.go:360`), so the once-only key keeps such a loop finite. It becomes endless once a step can compute a date. |
| **T2** `swept_through` | **blocking** | D11 never says when it advances. If it moves after a partly failed sweep, the two-day overlap hides the loss for two days. After that the record is never found again, with no error. | **Known:** the rule is missing from D11, and SP-4 passes `swept` in by hand. **Inferred:** the loss. |
| **T3** Authorizer | non-blocking | "The allow-list gains `date.sweep`" is incomplete. It must also be **start-only**, or a child run or continue-as-new could bypass the C1 fence. | **Known:** `platformWorkflowTypes` and `startOnlyWorkflowTypes` are separate sets (`temporal-server/authz/policy.go:288-295`), enforced at `commands.go:344`. |
| **T4** "today" in an activity | non-blocking | An activity can't **return** today's date, a count or a date cursor. The worker guard accepts only UUID references. | **Known:** `internal/workerguard/results.go` (`resultOK`), `outbox.ValidatePayload`. |
| **T5** "already due at publish: skipped" | non-blocking | The overlap contradicts it: the first sweep looks back two days and fires records the admin chose to skip. An unrelated edit to a skipped record could fire it too. | **Known:** the SP-4 window is `(swept - 2, today]`. **Inferred:** the edit case, because D11 doesn't limit the save path to a changed date. |
| **T6** stale find | non-blocking | A contract renewed between "find" and "fire" would start a renewal for the old date. | **Inferred:** D11 has no re-read under the record lock. |
| **T7** index state | non-blocking | "Waits until `ready`" also pauses sweeps while a field is being promoted or demoted. That is safe only if `swept_through` holds. | **Known:** states are `backfilling, ready, removing, promoting, demoting`, and `storage` says where to read (`20261202091000_field_index_slots.sql`). |
| **T8** `ClaimRootStart` in the sweep | **confirmed sound** | The new origin goes into `cascade_start`, so the started run's own writes can't start it again. `EnqueueStart` takes its cause from the claim, so it needs no change. | **Known:** `cascade.go` (`claimSQL`), `outbox.go:274-304`. |
| **T9** late save across midnight | **confirmed sound** | The index row is written by a trigger in the save's own transaction, so two days of overlap covers any save shorter than that. | **Known:** `20261127110200_field_index_sync_read_committed.sql`, SP-4. |

### Proposed D11 text

**Replace "The job" (C1, C2, T3, T4):**

> - **One chain per tenant.** `date_sweep_head (tenant_id PK, version, next_outbox_id, next_at)`, RLS forced, never deleted. A run's first activity locks the head. If `next_outbox_id` isn't the run's own outbox id, it books nothing. Otherwise it books the next run and repoints the head in the same transaction. A retry, an old run or a duplicate start therefore books nothing.
> - **Start and end.** Publishing a workflow with a date trigger locks the head in the publish transaction and books a run only if `next_outbox_id` is NULL. A run that holds the head and finds no current definition with a date trigger sets `next_outbox_id` and `next_at` to NULL and books nothing. Both take the same lock, so a publish racing the last run either keeps the chain or starts a new one.
> - **Booking never gives up.** The booking activity has no attempt limit, and its backoff is capped at one minute.
> - **Two alerts.** *Chain dead:* `next_at` is more than 10 minutes overdue. *Sweep stuck:* a definition has had no completed sweep for 3 hours, even if the chain is alive. Each also alerts when its own check stops reporting.
> - **Restart.** An admin route, audited, allowed only while the chain is dead (otherwise 409). It repoints the head under the lock, so a late old run books nothing.
> - **Authorizer:** `date.sweep` joins the allowed types **and** the start-only types, on `nava-tq`. It has its own enqueue function and an empty payload.
> - **One sweep activity** computes "today", finds, fires and advances. It returns nothing and puts no dates in heartbeats.

**Replace "Nothing missed" (T2, T6, T7):**

> - Each record fires in its own transaction: lock the record; re-read its date, the current workflow version and `when`; write `date_trigger_fired`; queue the start. If the date has changed, do nothing. If `when` is false, write the row as skipped.
> - One failing record is logged and doesn't stop the others.
> - **`swept_through` moves only when** the run has read every due record up to the "today" it fixed at its start, each one is fired, skipped or no longer due, and the field's index was readable in the same `storage` throughout. It never moves back. Otherwise it stays, and the next run covers the same days again.
> - The query leaves out records already in `date_trigger_fired`, so a run that hits its size limit continues instead of rereading the same page.

**Replace "Already due when saved", "Already due when the trigger is published" and "Cause" (T1, T5):**

> - **Already due when saved:** applies only to a create, or when this write changed the date. The save writes `date_trigger_fired` and claims with today's **`ClaimStart`**, because the record's cause is this very write. If the claim is refused as a cycle, it is audited and the fired row **stays**; otherwise the next sweep would start it at depth 0.
> - **Already due when published:** each definition stores a floor, the publish day. No sweep, overlap included, looks at due dates on or before it, unless the admin ticks "include". Republishing keeps the floor and `swept_through` unless the field or offset changed.
> - **Cause (I9):** only the sweep uses `ClaimRootStart`, and an architecture test enforces that. A workflow that keeps moving its own date forward can start at most once per day per record.

**Front matter:** `amends` also needs ADR-001-A5 (A5-6), which says only `ClaimStart` can build a claim.

### Acceptance tests to add

| CI | Proves |
|---|---|
| 13 (C1) | Booking retried after commit, two publishes at once, and a duplicate start each leave exactly one pending `date.sweep` row. Removing the last date trigger ends the chain. A publish racing that end leaves one chain. |
| 14 (C2) | A dead start row raises "chain dead", and restart resumes with nothing missed. With the sweep failing but booking working, "sweep stuck" fires. Restart on a live chain is 409. |
| 15 (T2) | 3 records due and one fails for 3 days: the other two fire once and `swept_through` stays. Once fixed, the third fires once. |
| 16 (T1) | A date-started workflow that sets its date to another already-due date: one start and one `cascade_cycle` row. The next sweep starts nothing. |
| 17 (T5) | With "include" off, a record due yesterday doesn't fire at the first sweep, or when its title is edited. |

**VERDICT: CHANGES.** D11 is sound once C1, C2, T1 and T2 are in the text. T3 to T7 are covered by the same edit.
