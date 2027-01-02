# Technical Architect, critique round 1

> Copied from TICK-2007, comment `01a2cfea-34ae-790c-93df-25893f737d40`, 2027-01-01.

**Technical Architect, critique round 1 on RFC-070 (rev 0).** Nothing here is blocking. The guard holds across releases of different ages. Six claims in the text don't match the code, though, and the ADR would inherit them. Read at `main` `7147b40e`. I read the code but ran nothing, so I used no CPU slot.

## Q5: one trigger function while releases of different ages run together

**confirmed sound, with two conditions.** Known, from the code and the RFC's own spike. The rest follows from PostgreSQL's documented behaviour.

- **Migration before release 1:** `move_guard` is empty, so the function lets everything through. Release-0 processes are unaffected.
- **Release 2, or a rollback to release 0:** a release-0 `UPDATE` never names `move_checked_version`, so the column keeps its old value. Every writer bumps `version` in the same statement (`store/store.go:243`), so the old value can't equal `NEW.version`, and the move is refused (spike case 3). So it fails closed.
- **A rule published while a save is running:** the trigger reads `move_guard` with its own statement snapshot (READ COMMITTED). A rule that appears after the save code read "no rule" is seen by the trigger. The move has no proof, so it is refused. Also fail-closed.
- **Condition 1 (non-blocking).** A release-0 worker gets the trigger's exception as an unknown error. `mapError` returns anything it doesn't know as retryable (`workflow/recordports/recordports.go:381-384`). So during a rollback, each step on a limited arrow retries; it never leaves by `on_rejected`. This is bounded by the rollback window; write it down as a risk. In release 1, the exception must have its own SQLSTATE, and the API must map it to 403 `move_not_allowed`, not 500.
- **Condition 2 (non-blocking).** D7 must be in the same two-release plan; see finding 5.

## Section 5 path table against the code

Every caller of `pipeline.Write` on `main` is one of six: `server/records.go:124`, `server/records_patch.go:131`, `server/records_transitions.go:246`, `records/actionrun/actionrun.go:168`, `workflow/recordports/recordports.go:345` and `workflow/recordports/materialize.go:44` (plus `cmd/demo-outbox`). The only writers outside the pipeline are `fieldindex/backfill/slot_batch.go:62,81`. Their `UPDATE` doesn't set `state`, so `BEFORE UPDATE OF state` never fires for them. **The table covers every path that exists**, with these gaps:

| # | Verdict | Finding | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | **non-blocking** | **Missing row: sources `rule`, `function` and `system` with no workflow.** All three are in `Source.system()` and skip the authorizer (`pipeline.go:136-141`). Today none of them changes a state: `rule` and `function` have no caller, and `system` is used only by materialize and the demo. But the enum allows it, and S82 adds a `rules` step. Add a row: *"any system source that doesn't name a workflow the arrow lists is refused on a limited arrow"*, and add it to CI-1 | `pipeline.go:121-141`; grep of `pipeline.Source*` | Known |
| 2 | **non-blocking** | **"The workflow's key, joined into that read" doesn't exist.** A workflow's write carries `WorkflowRef`, which is the **outbox id** of its run (`pipeline.go:216-220`, `recordports.go:355`), not a definition key. Joining `outbox` would be wrong: dispatched rows are purged (`purge/purge.go:146`), so a run that waits 14 days would be refused after the purge. **Proposal:** at publish, resolve `only.workflows` to definition ids and store them in `move_guard` as `workflow_ids uuid[]`. The save then checks `EXISTS (SELECT 1 FROM cascade_start WHERE tenant_id=$1 AND causation_origin_id=$origin AND record_id=$rec AND definition_id = ANY(g.workflow_ids) AND outbox_id = $ref)`. That is a primary-key-prefix probe on (tenant, origin, record, definition) and needs no new index. It is never purged (`purge.go` has no `cascade_start`). A run that writes a *different* record finds no row and is refused, which fails closed | `cascade_start` primary key: `db/migrations/20261102100000_cascade_start.sql:36-46` | Known: the columns and the purge. Inferred: that the write's causation origin equals its start's origin (`workerguard.ResolveCause`). Cover it with an integration test, not a spike |
| 3 | **non-blocking** | **`on_rejected` doesn't happen by itself.** `refusedChange` names each refusal it accepts, and everything else is retried (`recordports.go:364-379`: *"an error added to the pipeline later fails or retries as it does without on_rejected"*). The new `ErrMoveNotAllowed` must be added to `refusedChange` **and** `mapError`, otherwise a refused step retries until its retry policy gives up. Put it in the ADR's list of changes, and in CI-1 as "a workflow step on a closed arrow takes `on_rejected` on the first attempt" | `recordports.go:370-379` | Known |
| 4 | **non-blocking** | **"A move saved just before a new rule is committed counts as made before it" is false for the stricter-rule case.** The save code reads `only: Purchasing`, writes its proof, and the admin commits `only: Finance`. The trigger sees a row and a proof, so the Purchasing move **commits after** the Finance rule. The proof says a check ran, not which rule it ran against. The window is one save, in milliseconds. **Choose one:** (a) rewrite it as *"a save that read the rule before the publish committed may finish under the old rule"* and accept it, or (b) close it: add `rev bigint` to `move_guard`, bumped at each publish, and have the save write the rule's `rev` next to its proof, for example `move_checked_rev`, so that the trigger compares `g.rev`. I recommend (a) for the first version and (b) before conditions ship | READ COMMITTED snapshot per statement; spike function in `rfc-070-arrow-guard.sql` | Inferred from documented PostgreSQL behaviour; no run needed |
| 5 | **non-blocking** | **Proof hardening, one line.** The proof is only `NEW.move_checked_version = NEW.version`. An `UPDATE` that changes `state` without bumping `version`, right after a checked move, passes. Nothing in the schema enforces the bump: `store.update` does it, raw SQL doesn't. Change it to `IF NEW.version <> OLD.version + 1 OR NEW.move_checked_version IS DISTINCT FROM NEW.version THEN RAISE ...` | `store.go:243-247`; spike line `IF NEW.move_checked_version IS DISTINCT FROM NEW.version` | Known |
| 6 | **non-blocking** | **Where the check goes.** For `POST …/transitions`, `Pipeline.update` skips both write checks and calls `DecideTransition` instead (`pipeline.go:1071`, `1095`, `1130`). "After the check on write rights" must therefore be placed **outside** both `!w.cmd.Transition` branches. It must run after `changeCategory` (`UpdateCategory` also writes `state`). And the code that decides must be the only code that sets `move_checked_version`: pass it to `store.Update` / `UpdateCategory` as a parameter, never as a field on `Record` that a caller fills in | `pipeline.go:1071-1135`, `store.go:188-211` | Known |

Materialize (`OpMaterialize`): **confirmed sound.** `validate` forces an empty patch and source `system` (`pipeline.go:738-751`). The trigger catches a state change anyway.

## D7: does "start on arrival" fire exactly once per arrival?

**At most once per committed arrival. Exactly once only within these limits.**

| Step | Verdict | Evidence |
|---|---|---|
| Emission | **confirmed sound.** The start is claimed and queued in the save's own transaction, so a rolled-back save starts nothing | `pipeline.go:1363` → `eventsink.go:163-176` |
| Retry of a workflow write | **confirmed sound.** An idempotency-key replay returns before the sink is called | `pipeline.go:680-684` |
| Retry by a person or the API | **confirmed sound.** Every update names an expected version (`pipeline.go:731`), so a retry gets 412. A retried move to the same state is "no transition" (`pipeline.go:1121`), **provided D7 compares before and after** and isn't a `when state = X` condition: `when` is level-triggered (`eventsink.go:154-156`) |
| Redelivery by the relay | **confirmed sound.** The workflow id is the outbox id, with `REJECT_DUPLICATE` | `relay/dispatch.go:402-409` |
| **7 · Second arrival in the same chain** | **non-blocking.** The claim key is (tenant, origin, record, definition) (`cascade.go:1-2`, `cascade_start_pkey`). If a ticket comes back to Waiting through automatic moves only, all in the same chain, the second start is **suppressed** and only audited as `cascade_cycle`. The ticket then sits in Waiting with no approval request. In the sample, the loop goes through Purchasing (a person starts a new chain), so it works there. **Proposal:** the RFC says "at most once per arrival per chain (I9)"; the publish check warns when a box with an arrival workflow lies on a cycle made only of "can move by itself" arrows; and a CI case: arrival → workflow sends it back automatically → the second arrival is audited as suppressed, not started | `cascade.go:147-157`, `eventsink.go:163-171` |
| **8 · Arrival on create** | **non-blocking.** The create path asks `createTriggeredSQL` whether anything could start, and that only lists `record.created` and `date.due` (`eventsink.go:68-70`). Without adding `record.entered_state` there, "or a create begins in it" never fires. `workflow_definition_versions_trigger_on_check` needs a migration as well (`20261218140000_date_sweep.sql:64-65`) | Known |
| **9 · Old processes** | **non-blocking.** A release-0 sink asks only for `IN ($3, 'date.due')` (`eventsink.go:63`). On a rollback, arrivals saved by old processes **start nothing, and nothing is logged**. Put D7 in the two-release plan: release 1 teaches every sink `record.entered_state` while publishing such a workflow is refused, and release 2 allows it. Note in the rollback runbook: after a rollback to release 0, arrivals are lost | Known |
| **10 · Late start** | **non-blocking.** If the outbox is slow, the run can start after the ticket has left the state. The start should carry the arrival version, and ADR-032's `request_approval` should refuse when the ticket isn't in the state the request was asked from. That is the same case as A2; pass it to TICK-1997 together with A2 | Inferred |

## Other points

- **confirmed sound: the section 2 facts.** `pipeline.go:1121-1124` (the arrow must exist), `pipeline.go:136` (workflows skip the access rules), `metadata/classify.go:103-112` (removing a state or arrow is a breaking change), `eventsink.go:154-156` (level-triggered), `console/src/workspace/ticket/data.ts:29-31` (`legalNext` uses every arrow).
- **confirmed sound: D5, combined with A1.** ADR-032's trigger isn't on `main` (no `approval_guard` in `db/migrations`), so D5 extends a function that doesn't exist yet. That's fine as long as ADR-032's gate task creates that function, and RFC-070 replaces it with `CREATE OR REPLACE` and the same trigger definition. Name it in the ADR so that PostgreSQL's alphabetical order doesn't matter. The only other `BEFORE UPDATE` trigger is `records_px_slots_sync` (`20261202093000`), which doesn't read `state`.
- **confirmed sound: save cost for D7.** The trigger lookup is already one query per save (`triggeredSQL`). Adding `'record.entered_state'` to its `IN` list adds no round trip.
- **verify-by-spike (for the builder, no CPU slot): loops in `WorkflowCanvas`.** The RFC says dagre "supports cycles by its documentation, not tried". Pass: the sample, with the loop Not approved → Being checked and 10 states, lays out with no overlapping boxes and stays the same on reload. Fail: an exception, or a position that changes between renders. Owned by UX and Frontend, not by me.

## For the revision

1. Path table: add the row for `rule`, `function` and `system` (finding 1), and write down where the check goes (finding 6).
2. D2 and D3: workflows by definition id, checked against `cascade_start` (finding 2).
3. Changes list: `refusedChange`, `mapError`, the SQLSTATE and its mapping to 403 (finding 3, Q5 condition 1).
4. Section 5: reword or close the race (finding 4).
5. D4: add the `version = OLD.version + 1` check (finding 5).
6. D7: "at most once per arrival per chain", the publish warning, `createTriggeredSQL` and the constraint, the two-release plan (findings 7 to 9). Pass finding 10 to TICK-1997.
7. Add to CI-1: a workflow step on a closed arrow takes `on_rejected` on the first attempt. Add a CI case for a suppressed second arrival.

VERDICT: CHANGES. There is nothing blocking. I'll approve a revision that includes items 1 to 7; none of them needs a spike.
