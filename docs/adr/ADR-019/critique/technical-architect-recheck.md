<!-- TICK-1558 comment 01a272d4-37e4-7205-adb0-e257e422d2fb, 2026-12-14T04:34:00Z -->

## RFC-043 rev 1, round 2 (Technical Architect): B1 re-check

**VERDICT: B1 RESOLVED. No blocking items from me.** D14 settles both parts of B1:
- Only a step UUID goes back to the workflow, so the guard accepts it.
- The strategy, cursor and edits run in one transaction, so there is no gap between choosing and writing.

Rev 1 can go to the ADR once the five text edits below are folded in. All five are non-blocking, and none needs a third round. I checked against `main` @ `d2a679918`, Temporal Go SDK v1.49.0.

### Findings

| # | Verdict | Mechanism | Evidence | Known / Inferred |
|---|---|---|---|---|
| R2-0 | **confirmed sound** | D14: `apply` Directive plus a single `ApplyStep` | The activity returns a step UUID, which passes the guard's references-only rule (`internal/workerguard/results.go:49-69`). The `apply` kind still needs its own row in `directiveRules` (`directive.go:86-91`) with `next` required and `on_rejected`/`on_no_match` optional. Pinning on the definition-version row needs no start-payload change. | **Known** |
| R2-1 | non-blocking | A retried `ApplyStep` after the commit landed but the result was lost (worker crash, timeout) | The pipeline checks for a replay **inside** `Pipeline.Write`, after prefetch (`internal/records/pipeline/pipeline.go:640-649`; `replay()` at `:788`). If the D14 transaction runs the strategy first (the rev 1 diagram shows "first-match rule, strategy with cursor FOR UPDATE" before the edits), a retry moves the round-robin cursor, then finds the key replayed and commits the moved cursor. Each lost completion skips one member, and CI-10 does not cover a retry. | Ordering: **Known**. Skipped member: **Inferred** |
| R2-2 | non-blocking | D12 `run_action` via "a system workflow that runs the action" | A start row carries only `{definition_version_id, record_id}`: `startPayload` uses `DisallowUnknownFields` (`interp/workflow.go:50-55,81-88`), and the relay applies the per-kind payload allow-list (`relay/dispatch.go:253-258`). A `Directive` is accepted only from the `nava.interpreter` workflow type (`directive.go:43-52`). So a new "system workflow" type cannot carry `apply`, and an outbox row cannot name an action key. | **Known** |
| R2-3 | non-blocking | D11 rule-author edits vs. D14 pinning | Rule sets live in the ontology document, and workflows pin `ontology_version`. A rule author's published routing change therefore reaches **no** workflow until someone re-pins every workflow that uses the rule set, which is a workflow publish (admin). That defeats D11's purpose. | **Inferred** (follows from the D11 + D14 text) |
| R2-4 | non-blocking | D8 `actions_only` and D9 `transitions_via_actions` vs. in-flight `update_record` steps | `ApplyStep` for `update_record` maps a business refusal to a non-retryable rejection (`interp/activities.go:290-320`). Flipping either flag fails, permanently, every in-flight run whose pinned definition has an `update_record` that sets a guarded field or state. D16's impact report lists records, not running workflows. | Rejection path: **Known**. Impact: **Inferred** |
| R2-5 | non-blocking | Lock order inside the D14 transaction | The cursor `FOR UPDATE` (D13) plus D3's lock on the "to" record for cardinality plus the target record's version write. Two applies that link A→B and B→A, or take the cursor and records in different orders, can deadlock. `mapError` treats a deadlock as retryable (`recordports.go:222-225`), so the cost is bounded, but it is avoidable. | **Inferred** |
| R2-6 | **confirmed sound** | D12 single-transaction property, given R2-2's fix | The `on`/`when` check and the outbox row commit with the triggering write. The relay starts with an id derived from the outbox row under `REJECT_DUPLICATE` (`relay/dispatch.go:236,362-371`), so at-least-once delivery gives one run. That run's `ApplyStep` key `wf:<id>:<step>` makes the action exactly-once. The action itself is one D14 transaction. | **Known** |

### Proposed text for the ADR

- **D14 (R2-1):** "Inside the apply transaction, the first step after reading the record is the idempotency lookup (`record_write_keys` for `wf:<id>:<step>`). If the write already exists, return `next` and do nothing else: no rule evaluation, no strategy, no cursor update. A path that writes nothing (`none` default, `leave_unassigned`, a criteria rejection) claims no key and may evaluate again on retry." Add **CI-10b**: kill the activity after the commit and before it completes; the retry returns `next`, and the cursor moved exactly once.
- **D12 (R2-2):** "Ontology publish compiles each `run_action` automation into a hidden, read-only workflow definition version `{apply → end}` of the `nava.interpreter` type, pinned to the same ontology version. The automation's outbox row is an ordinary start row `{definition_version_id, record_id}`. There is no new workflow type." Add: "`when` is judged against the row as committed. The action's criteria are checked again at apply time against the current row." Also: an automation `when` with a `linked` leaf runs on **every** matching write. Fold that write-path cost into SP-2, with a per-type cap on how many automations each write evaluates.
- **D11/D14 (R2-3), my recommendation:** a `rules` step reads its rule set **and** the action it picks from the **current** published ontology version, and records that version in the action log. An `action` step keeps the pin. Ontology publish validates that each rule set's chosen actions exist in the same version. Replay is unaffected, because evaluation runs in an activity (round 1, C1).

  The Solution Architect may instead keep the pin and let a rules-only publish re-pin automatically. Either way, the ADR must say how a rule author's change reaches running workflows.
- **D16 (R2-4):** the impact report also lists published definition versions with `update_record` steps that touch fields or states a flag would guard, and how many runs are in flight on them. Flipping the flag is refused while any such run is open, unless the admin confirms that those runs will fail.
- **D14 (R2-5):** fix the lock order: cursor row, then record rows in ascending `(tenant_id, id)` order.

### CTO's Q5 ruling, from the Temporal side

Temporal Schedules are fine as the revisit path. When time-based automations come back, a schedule action must start the interpreter through the same outbox, never directly. That keeps I6 ("nothing starts a workflow except the relay") and the `REJECT_DUPLICATE` id scheme. Nothing is needed in this ADR beyond the section 12 note.
