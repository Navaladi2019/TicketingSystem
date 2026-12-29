---
type: rfc
id: RFC-050
title: "Workflow builder and run view: draw a workflow, publish it, and see what every run did"
status: APPROVED (revision 1; CTO ruling of 2026-12-25, TICK-1563 comment 01a2ad29)
date: 2026-12-25
author: Solution Architect
issue: TICK-1563
renumbered_from: "RFC-044 (draft of 2026-12-14); that number is in use on main"
proposes: "ADR-023 (lowest free number today; confirm when the ADR is written) and erratum ADR-021-E1 (section 15)"
amends: "ADR-001-A5 A5-6 (a third claim, ClaimRetryStart, D9); ADR-004 (audit subject workflow_run, D9 and D11); ADR-012 (what S38 must do when a run is stopped, D11); ADR-021 (E1); ADR-012-A1 (a drafter for workflows, D10, later)"
depends_on: "TICK-1345 and TICK-1589 for phase 1; ADR-019-A3's stories S80 to S82 for phase 2"
checked_against: "main @ 63f81e314 (2026-12-25)"
---

# RFC-050: Workflow builder and run view

> **Archived.** The decision is [ADR-024](../../ADR-024-workflow-builder-and-run-view.md), and it wins where the two differ. This text says ADR-023, a number that ADR-023 (connectors and stored secrets) took first. The CTO's five rulings and the reviewers' last points came after this revision and are only in the ADR: the dead-run condition, the fence, the locks and rights for stop and retry, the two board indexes, and who sees runs. The rest of the text is as reviewed.

> **Amended by [ADR-012-A3](../../ADR-012-A3-one-exit-from-an-ai-step.md) (ACCEPTED 2026-12-28).** Two tables below: "Who sees what" gains the AI step, and the test for AI steps in Retry looks at the step where Retry starts.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead.

**What changes:** an administrator draws a workflow on a screen instead of sending a file to our API. Staff who can read a record can see where its workflow is and whether it stopped. An administrator can stop a running workflow, or retry a failed one.
**Why:** today there is no workflow screen at all. When a workflow run fails, we store nothing that says so: it looks as if it is still running. Nobody but our own operators can stop one.
**What you'll see when it's done:** you draw "new network incident, assign to the network team, wait two days, escalate", check it, and publish it. On a ticket you see whether its workflow is running, waiting, stopped or failed, or how it ended, such as "Approved". An administrator also sees the step, the reason, and buttons to stop or retry.

**Codes used below:**
- **Tenant** = one customer. **Definition** = a published workflow, format `nava.workflow/v1`. **Run** = one execution of it for one record. **Mask** = fields a reader may not see. **Interpreter** = our Temporal workflow (`internal/workflow/interp`) that executes definitions. `NextStep` and `ApplyStep` = its two activities. **Walk** = one `NextStep` call: it passes conditions and branches until it reaches a step that waits, writes or ends. **Attempt** = one try of an activity; Temporal starts another if the answer doesn't arrive. **Continue-as-new** = a long run starting again under the same id with a fresh history.
- **`workflow_ref`** = our table with one row per run. **Position** = the step a run is on, saved in that row (ADR-021, not built). **Outbox** = the table a change uses to queue follow-up work. **Relay** = the process that sends it. **Worker guard** = the check that lets only UUIDs into Temporal history.
- **Action** = a named change with inputs and conditions. **Rule set** = an ordered table that picks a team or person. **Action document** = one record type's actions and rule sets. **Pin** = the document version a workflow version was published against. **Way out** = the edge a step leaves by, such as `next` or `on_rejected`.
- **I1** tenants apart, **I4** one write pipeline, **I5** one access check, **I6** workflows are replay-safe and start only through the outbox, **I7** nothing happens twice, **I9** chains of automatic changes are bounded.
- **ADR-004** = audit log. **ADR-008** = Competitive Gate. **ADR-012** = AI in workflows, **ADR-012-A1** = AI may draft. **ADR-017** = outside users. **ADR-019** = actions, rules and date triggers; **A3** = its amendment 3. **ADR-021** = several copies of the platform, and saved positions. **ADR-022** = deleting a tenant.
- **S36**, **S38**, **S80 to S82**, **S39** = stories: positions; AI agent steps; actions and rules; the AI run view. **D-n** decisions, **Q-n** questions, **SP-n** spikes, **CI-n** tests, **R-n** risks. **F-n**, **B-n**, **N-n** = critique items, listed in section 14.

## 0. What changed in revision 1

Every blocking item is accepted; section 14 answers each one.

| Part | Change |
|---|---|
| **D2** | Closed: React Flow, with dagre for the layout. Option B is rejected by SP-1 |
| **D1, D3, D5** | Names and labels; an outline with a defined order; an error code for each problem |
| **D6** | One row per walk. A fence against late attempts, on the position and the log |
| **D7** | Error codes are fixed UUIDs. Failed-run histories are recorded before the code changes. A sweep finds dead runs |
| **D8** | Hidden steps are worked out from the definition, not from the run. Triggers, policies and rule tables count too |
| **D9** | A person only; its own claim; not after a loop stop; not while switched off |
| **New** | **D11** stop a run, **D12** business result, **D13** one package per step type, **D14** a way out for a refused `update_record`, **D15** four design rules |
| **SP-3** | The Postgres reviewer's cells and data, plus the count of failed runs |

## 1. Summary

- **Build our own screen on React Flow** (an MIT-licensed drawing library for React), behind one console component. Our definition stays the only source of truth, and our own engine runs it.
- **Record what runs do, in our database.** The position says where a run is now. A log with one row per walk says how it got there. Temporal history holds only ids and is not shown to tenants.
- **PostgreSQL decides whether a run may still write.** Stop and retry are both one transaction there, so neither depends on a message arriving in time.
- **Order:** run view first is my recommendation. The Technical Lead rules on the order in the plan.
- **Main trade-off:** we write the canvas glue ourselves. We avoid a second workflow format and a licence fee.
- **For the owner:** one CPU slot for SP-3 (section 9), requested once its script is ready. No new cost is proposed.

## 2. What we have today

| Area | Today | Gap |
|---|---|---|
| API | Read the current version, and publish, with a trial run (`dry_run=true`). Tenant admin only | No list, old versions, saved draft or switch-off |
| Steps | `condition`, `branch`, `timer`, `wait_signal`, `update_record`, `end` | S82 publishes `action` and `rules`. ADR-012 adds four AI steps |
| Triggers | `record.created`, `record.updated`, `date.due`, each with an optional `when` | — |
| Names | A workflow and a step have only a key | No readable name |
| A finished run | The final activity sets `workflow_ref.closed_at` | Nothing says how it ended |
| **A failed run** | **Nothing sets `closed_at`** (reproduced in SP-2) | It looks open for good. TICK-1589 closes the row but doesn't store that the run **failed** |
| Stopping a run | Our operators can terminate it in Temporal | Nothing for a tenant admin |
| Progress | Only in Temporal history, as ids | TICK-1589 saves the current step. No history of steps |
| Screen | Portal, agent workspace, admin area. No workflow page | All of it |

## 3. What we take from other products

Ideas, not requirements (owner, 2026-12-14).

| Product | Take | Leave |
|---|---|---|
| Palantir [Autopilot](https://www.palantir.com/docs/foundry/autopilot) | Board, failure per record, step timing, retry: **D6–D9** | Working out links from past runs |
| Palantir [Machinery](https://www.palantir.com/docs/foundry/machinery/overview/) | Automatic layout, actions as steps: **D2, D3** | Process mining |
| Palantir [Solution Designer](https://www.palantir.com/docs/foundry/solution-designer/overview/) | AI drafts, a person publishes: **D10**, later | Architecture diagrams |
| Palantir [Workflow Lineage](https://www.palantir.com/docs/foundry/workflow-lineage/overview/) | "Used by" before publishing: **D5** | Bulk refactoring |
| [Workflow Builder](https://github.com/synergycodes/workflowbuilder) | Stop a run, a business result, one package per step type, a failure way out: **D11–D14**. With the builder: templates, undo, copy and paste, an old run shown on the canvas | Its engine, format and backend (section 7) |
| [GoRules](https://github.com/gorules/zen) | A table that looks like a spreadsheet, and testing a rule on a sample record: input for S82's screen | Its engine (section 7) |

Its approval features go to TICK-23. Timeouts per step type come with the first AI step. Parallel branches wait until a real workflow needs them, because they change the position, the log and retry.

## 4. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · one format** | The canvas reads and writes `nava.workflow/v1`. Beside `body`, each version stores `layout`, `name` and `labels` (one per step). None of them changes what runs. The builder creates keys and never changes them. No label: show the key. A publish through the existing route keeps the previous version's name, and the labels of keys that still exist. | A second format that drifts. Agents reading `net_inc_esc_v2`. A renamed key, which would make a new step. |
| **D2 · canvas** | `@xyflow/react` **13.1.0** inside one console component, `WorkflowCanvas`; no other file imports it. Automatic layout with `@dagrejs/dagre` **3.1.5**. Both MIT. | SP-1: no violation of our security policy with 200 steps. |
| **D3 · outline view** | [Details](#outline-d3). A tree from the start step, with **Add step here**, **Goes to**, **Remove** and **Undo**. Everything the canvas does can be done there by keyboard. | A drag-only screen. A list whose order looks meaningful but isn't. |
| **D4 · forms from the server** | `GET /workflow-step-types` returns the form schema of each step **that publish accepts today**. Lists come from the workflow's **trigger record type**: its fields, and its action document (S80). Inputs marked `x-nava-ref` get a team or person picker. The form asks for every way out the step requires. | Step rules written twice. Typing ids by hand. Actions of another record type, which A3-4 refuses. |
| **D5 · drafts and checks** | [Details](#drafts-check-and-publish-d5). One saved draft per workflow. A check that writes nothing and gives a code for each problem. Publishing refuses if the workflow or its actions changed meanwhile. A definition can be switched off. | Publishing to find a mistake. Overwriting a colleague. |
| **D6 · position and log** | [Details](#position-log-and-fence-d6). **Where a run is now** = the position in `workflow_ref`; the board reads this. **How it got there** = `workflow_walk_log`, one row per walk; one run's page reads this. A fence refuses late attempts in both. Both hold ids, fixed codes and times, **never field values**. | Saving the position twice. Showing a branch the run never took. |
| **D7 · a run has an outcome** | [Details](#outcome-d7). `workflow_ref` gains `outcome` (`completed`, `failed`, `stopped`), the failed step and a fixed code. | The blind spot in section 2. |
| **D8 · who sees what** | [Details](#who-sees-what-d8). Staff see a run's name, state and result. Tenant admins also see steps, times and codes. A step after a choice the reader can't check is hidden. | Leaks through branches, triggers, later steps and counts (I5). |
| **D9 · safe retry** | [Details](#retry-d9). A person who is a tenant admin and can read the record retries a **failed** run, once per run. It starts at the failed step and uses the first run's write key. | Doing a change twice. A machine resetting the loop limit. |
| **D10 · AI drafting (later)** | AI fills the **draft**; a person publishes. It sees step types, actions and field names, not record data. ADR-012-A1 (A1-1) already allows this. The drafter still needs an amendment for its context, output checks and test set. | AI giving itself new powers. |
| **D11 · stop a run** (new) | [Details](#stop-d11). A person who is a tenant admin and can read the record. PostgreSQL marks the run stopped, and every later step write is refused. Nothing is undone. | A wrong workflow that acts for up to 30 more days. |
| **D12 · business result** (new) | An `end` step may carry `result`, a key such as `approved`, with a label in `labels`. The outcome stays `completed`; the result is read from the saved `end` step and the definition version, so it isn't stored twice. Shown on the ticket and the run page, under D8. **Not counted on the board yet:** the board's index leaves out completed runs. Add it when a tenant asks for numbers per result. | "Finished" doesn't say whether a request was approved. |
| **D13 · one package per step type** (new) | Each type registers in one place: JSON Schema, form, defaults, ways out, handler, guard rule, held or exempt during a suspension, and **the fields its decision reads** (D8 needs this). A test fails if a type lacks one. The console's icons and editors are keyed by type, with a test against `GET /workflow-step-types`. The part that workflow code imports holds no database or clock call. | A step that works but has no form, or a choice nobody marked as hidden. |
| **D14 · a refused `update_record` can go on** (new) | Yes: an optional `on_rejected`, for a failed validation or an illegal state change. Without it, the run fails as today. **Not** for a loop stop, a refused right or a technical fault: those always fail the run. It uses S81's `apply` Directive and stored way out, so it comes after S81 and needs no further change to workflow code. | `action` has this way out. Without it here, one refused value ends the whole workflow. |
| **D15 · four design rules** (new) | (1) No ticket words in the format, step types or API: say "record". (2) D13. (3) The interpreter reaches records only through `RecordReader`, `RecordWriter` and `DefinitionStore`; an import test enforces it. (4) Calls to other applications go through TICK-20's ports, never straight from a step. | They keep workflows usable for any process, and a separate engine possible later. |

```mermaid
flowchart LR
  E["Builder: canvas or outline"] --> D["Draft"]
  D --> C["Check: a code per problem"]
  C --> P["Publish version N+1, with its pin"]
  P --> I["Interpreter runs it"]
  I --> W["Position and outcome"]
  I --> L["Walk log"]
  W --> B["Overview board"]
  W --> T["Run view"]
  L --> T
  T --> R["Retry a failed run"]
  T --> S["Stop an open run"]
  R --> I
  S --> W
```

### Outline (D3)

- **Order:** depth first from the start step, one group per way out, labelled ("If yes", "On timeout").
- **Each step appears once,** at its first place. Any other path to it shows a link: "Continues at: Escalate".
- **Goes to** is a picker that leaves out steps that would make a loop. **Remove** asks where the paths that led to the step should go.
- **Undo** works in both views, because both edit the same draft. On a narrow screen the outline opens first.

### Drafts, check and publish (D5)

- **Draft:** `workflow_drafts`, key `(tenant_id, key)`, with `body json`, `layout`, `name`, `labels`, `base_version`, `version`, and a size limit; saved with `If-Match`. It may be invalid. `base_version = 0` means never published, so `workflow_definitions` doesn't change, and a discarded draft frees its key.
- **`draft:check`** runs publish's code and writes nothing. It returns each problem with its step key and one code: `loop`, `unreachable`, `missing_target`, `duration_out_of_range`, `duplicate_key`, `required`, or `invalid` for anything else. It runs every stage it can, so fixing one error doesn't reveal another that was already findable. The existing publish route returns the same codes.
- It also returns A3's warnings, the current `action_version`, each action that differs from the previous pin, the count of records already due (`date_trigger`), and open runs per version.
- **`draft:publish`** takes the draft's `If-Match`, the `action_version` that was shown, and `include_already_due`. 409 `version_changed` if someone published since `base_version`, or published first; 409 `actions_changed` if the action document moved. The draft is kept in both cases.
- **The existing route stays,** because it stores the request body byte for byte.
- **Switched off** means no new start from any trigger, the date sweep, `start_workflow` or a retry. Every query that joins on `current_version` tests it: `eventsink.go` (2), `datesweep/chain.go`, `datesweep/sweep.go` (2); check `entitytypes.go:1023`. Open runs continue; D11 stops one.

### Position, log and fence (D6)

```sql
-- workflow_ref also gains: definition_id (set at the start, never changed),
-- walk_scheduled_at, walk_attempt, and fillfactor = 80
workflow_walk_log (tenant_id, run_id, walk_step_id, at, from_step_id, from_exit, steps uuid[],
  PRIMARY KEY (tenant_id, run_id, walk_step_id),
  FOREIGN KEY (tenant_id, run_id) REFERENCES workflow_ref (tenant_id, outbox_id) ON DELETE CASCADE)
```

- **One row per walk:** the step it began at, the steps it passed and reached, and how the run got there. I found no key for the old two-rows-per-step table that survives a continue-as-new.
- **`from_step_id` and `from_exit`** arrive in `StepRef`. The guard accepts only UUIDs, so **`from_exit` is a UUID from a fixed table in our code**, one per way out (`next`, `on_timeout`, `on_rejected`, `on_no_match`, …). The database stores that UUID and the API returns the word.
- **When a row is written:**

| `NextStep` is called | Log |
|---|---|
| With `from_*` | Insert. On a repeat, update `steps` and keep the first `at` |
| Without, and the run has no row yet (first walk, also of a retry) | Insert. A start at "no step" stores the real start step's id |
| Without, and a row for this step exists (a repeat of the first walk) | Update `steps` |
| Without, otherwise (a continue-as-new) | Nothing |

- **The fence.** Every position update carries the activity's `ScheduledTime` and `Attempt`, with `AND closed_at IS NULL AND (walk_scheduled_at IS NULL OR (walk_scheduled_at, walk_attempt) <= ($s, $a))`. The position is updated first. If that changes no row, the log isn't written.
- **What "no row changed" means** is read in the same transaction: the run is closed → fixed error `run_closed`, not retried; the attempt is late → a retryable error, whose answer Temporal no longer wants; no such row → fails, as today.
- **If the Technical Architect finds that `ScheduledTime` can go backwards within a run (Q9),** the fallback compares steps: a new walk is accepted only if the saved step is the one it came from. Definitions have no loops, so an old walk can't match. Time then decides only between repeats of one walk.
- **`ApplyStep` writes nothing to the log,** so the record pipeline needs no hook for it. Its failed step and code are in `workflow_ref`.
- **Board index:** partial, `WHERE closed_at IS NULL OR outcome = 'failed'`. Either `(tenant_id, definition_id, outbox_id)` or the same with `step_id` before `outbox_id`; **SP-3 chooses**. Cards are ordered by `outbox_id`, oldest first. Step ids survive a new version, so one index serves all versions.
- **Life cycle:** forced row security, with the usual tenant test in the worker's insert and update policies. Purged with its run by the cascade, 30 days after closing. An entry in `db/tenant-tables.yaml` and `nava_offboard` policies (ADR-022).
- **Runs open at the upgrade:** the next `NextStep` fills `definition_id`. Until then they show "status unknown", and aren't on the board.
- **AI:** turns inside a step stay in ADR-012's `agent_turn`. An `agent` step's child run is shown inside its parent, with a link to the AI run view (S39).

### Outcome (D7)

- **One change to workflow code, in TICK-1589:** on failure the closing activity gets `{step, code}`, both UUIDs, behind `GetVersion("interp-close-on-failure")`. The code is a UUIDv5 of a fixed text, from one table in workflow code. An unknown code stores as `other`; it never stops the row from closing.
- **No input means `completed`,** because the `end` path calls it without any.
- **The failed step:** for `ApplyStep`, that step. For `NextStep`, only the start of the walk is known, so the page says "failed at or after". "No step" becomes the start step's id.
- **A write stopped by the loop limit gets its own code, `loop_limit`.** Today it isn't told apart in a run's failure. D9 needs it.
- **First close wins, for all its columns.** A closed row without an outcome means "result not recorded", never "completed".
- **Order of work:** first a commit that records `failed-apply.json` and `failed-next.json` with **today's** interpreter and adds them to `wantHistories`. Without them no committed history ends in failure, so the replay test can't see a mistake here. Then the change.
- **Upgrade and rollback:** stop all old workers first (TICK-1589 step 6), because an old one would close a failed run without an outcome. After a rollback, old workers can't replay runs that failed under the new code. Those runs are closed, so only a query or a reset would notice.
- **Dead runs (Q4): an hourly sweep per tenant,** booked through the outbox like the date sweep. It takes open rows with no saved position, or whose wait ended over an hour ago, and asks Temporal about each by id. Ended there: close the row as `failed` or `stopped`, without a step. Still running but its workflow task keeps failing: mark it "needs attention" and raise an alert. This also covers runs that failed before the upgrade. `nava-worker` needs `DescribeWorkflowExecution`, limited to the tenant's own workflow ids: a Temporal policy PR with a Security review. It does **not** list Temporal's runs, because that call can't be limited to one tenant.

### Who sees what (D8)

**A choice** is a `condition`, a `branch`, the trigger, or a step with several ways out. **It is hidden from a reader** if any of these holds:

| Case | Hidden if |
|---|---|
| Names a field | The reader's mask hides that field. A pointer such as `/salary/amount` is decoded, and its first part, `salary`, is compared with the mask |
| Tests a named access policy | Unless the reader may read **every** field the policy can read |
| `action` step | Its pinned criteria name a hidden field |
| `rules` step | The version stored in that run's `action_run` reads a hidden field. On the board, which doesn't read that per run: any field of the type is hidden from the reader |
| `update_record` with `on_rejected` | Any field of the type is hidden from the reader, because validation reads the whole record |
| AI step, and a condition on `applied` *(ADR-012-A3)* | Any field of the type is hidden from the reader, because the agent reads the whole record |
| Anything that can't be resolved | Always |

1. **A step is hidden if any path from the definition's `start` to it passes a hidden choice.** One function, on the definition and the reader's mask, serves the run page, the board and results. A retried run starts later, but its steps are judged from the definition's start all the same.
2. **A hidden trigger hides the run.** If `when` or the trigger's date field reads a hidden field, the run is missing from the record's list, the board and its counts, without a placeholder. `GET /workflow-runs/{id}` answers 404.
3. **A run started by a hidden step is hidden too.** The run stores the definition version and step that started it (`start_workflow`, or an AI child run).
4. **Staff who can read the record:** name and state, and the result if its `end` step isn't hidden from them. The states are running, waiting, finished, failed, stopped and **unknown** (open, with no saved position).
5. **Tenant admins:** also steps, times and codes of steps that aren't hidden, then "further steps hidden". If the failed step is hidden, so is its code.
6. **If a definition has any choice hidden from the reader,** "waiting" shows as "running" for all its runs, and the end time and `wait_until` are left out.
7. **Auditors** read what a tenant admin reads, under the same rules, and only for records they can read. They can't stop, retry or edit.
8. **Record access comes first.** `GET /workflow-runs/{id}`, `:retry` and `:stop` check in the same transaction that the caller can read the record. If not, the answer is the 404 of an unknown run.
9. **The board** counts and lists only records the reader can read. Hidden steps share one entry, "hidden step". Every field on a card passes the reader's mask, the title included. A field hidden for some categories only counts as hidden.
10. **Outside users** (ADR-017) get 403: these routes aren't marked `x-nava-external`.
11. **An AI suggestion** is shown to those who may act on it by ADR-012's own list, with its step's label. The run list still says only "waiting".

### Retry (D9)

`POST /workflow-runs/{id}:retry`, with `Idempotency-Key`. Checks, in one transaction:

| Check | Otherwise |
|---|---|
| The caller is a tenant admin and a **person** (`principals.kind = 'user'`, read in the transaction) | 403 |
| The caller can read the record, and the run isn't hidden from them (D8) | 404 |
| `outcome = failed`, with a known step and `definition_id`, not an AI step *(ADR-012-A3: the step where Retry starts has no `agent_run` for the failed run)*, code not `loop_limit` | 409 `not_retryable` |
| Not retried before (`retry_of`, a partial unique index without a foreign key) | 409 `already_retried` |
| The workflow is switched on | 409 `workflow_off` |

- **Same definition version,** so the same pin; a `rules` step uses the current rules. `GET /workflow-runs/{id}` returns `retry: {allowed, reason}`, `retry_of`, `retried_by`, and a warning if a newer version exists.
- **`ClaimRetryStart`** is a third claim beside `ClaimStart` and `ClaimRootStart`. It takes the failed run and repeats the checks on that row under its lock. It begins a new loop count. A guard test allows it only in this route; `ClaimRootStart` stays the date sweep's.
- **Start step:** the start row carries the step's id, and the relay puts it in `RunInput.refs`, where the interpreter already looks (SP-2). The start payload that the interpreter decodes doesn't change.
- **Write key:** the new run stores `write_key_run_id`: whose key its first step uses. That is the failed run, or, if that run failed at its own first step, the run **it** pointed to. So the key always leads back to the first run that tried the step. The retry writes as the system, as runs do, because the unique index on `record_write_keys` is per account. If the first write was saved, `ApplyStep` returns the stored way out. If an old attempt commits late, the index lets one win.
- **Two releases:** first every relay and worker understands the new start row and the borrowed key, then the route opens.
- **Audit:** `retry` on the new subject type `workflow_run`: the person, both run ids, the record and the old loop origin.
- **If the failed step is hidden from the admin,** they may retry; the screen says "starts again at the step that failed".

### Stop (D11)

`POST /workflow-runs/{id}:stop`, with `Idempotency-Key`. **Who:** the same as retry: a tenant admin, a person, who can read the record and from whom the run isn't hidden. An account used by a program gets 403.

**What it does, in one transaction:** lock the run's `workflow_ref` row, set `closed_at` and `outcome = stopped`, do the same for its open AI child runs, and write the audit entry. If the run is already closed: 409 `run_closed`, and nothing changes.

**A write already in progress** either finishes first or doesn't happen. `ApplyStep` reads its run's row `FOR SHARE` inside the write transaction, after the record lock, and refuses if `closed_at` is set:

```mermaid
sequenceDiagram
  participant A as ApplyStep
  participant DB as PostgreSQL
  participant P as Administrator
  A->>DB: lock the record, then the run row FOR SHARE, still open
  P->>DB: stop, waits for the run row
  A->>DB: commit the write
  DB-->>P: stopped, the write stands
  Note over A,DB: the other order: stop commits first, ApplyStep finds the run closed and writes nothing
```

- **Nothing is undone.** Changes already saved stay, and so do workflows this run started. The confirmation says so.
- **No lock circle:** a step takes the record, then the run. A stop takes only run rows, by rising id.
- **`NextStep` refuses too,** through the fence's `closed_at IS NULL`. No producer sends signals to a closed run.
- **Temporal isn't called.** A stopped run that sleeps on a timer stays asleep there until its wait ends, at most 30 days. Then its next activity is refused and it ends. Until then it costs storage and does nothing. Its first close wins, so it stays `stopped`. This keeps one source of truth, and `nava-core` gets no new power in Temporal.
- **A start that hasn't been sent yet:** the run starts, finds itself closed, and ends.
- **Stopped is final.** It can't be retried or resumed. Stop also clears a dead run that shows "unknown".
- **AI steps:** a pending suggestion of a stopped run can't be accepted: 409, no write. A run token already dies with its run (ADR-012 D6). S38 must also cancel an external agent's task; that is its acceptance condition.
- **Audit:** `stop` on `workflow_run`: the person, the run and the record. **The entry names no workflow or step,** because the audit list isn't filtered by D8.
- **A run hidden from every admin** can't be stopped by them: they get 404. Our operators still can (R7).
- **Upgrade:** all workers must have the closed check before the route opens. It ships in TICK-1589's release or later.

## 5. API

All under `/api/v1`. Tenant admin unless stated.

| Operation | Purpose |
|---|---|
| `GET /workflow-definitions`, `GET …/{key}/versions`, `GET …/{key}/versions/{n}` | List, history, old version; auditors too |
| `GET`, `PUT`, `DELETE …/{key}/draft`; `POST …/{key}/draft:check`, `…/draft:publish` | Draft, check, publish |
| `POST …/{key}/versions` (exists) | Same body; its 422 now carries D5's codes |
| `PUT …/{key}/state` | Switch on or off |
| `GET /workflow-step-types` | Form schema per step |
| `GET /records/{entity}/{id}/runs` | Runs on a record; staff who can read it, trimmed by D8 |
| `GET /workflow-runs/{id}` | One run; auditors too |
| `GET /workflow-definitions/{key}/board` | Failed runs, and counts per step; cards a page at a time; version filter; auditors too |
| `POST /workflow-runs/{id}:retry`, `POST /workflow-runs/{id}:stop` | D9, D11 |

**API test scenarios:** every documented status; invalid input writes nothing; a replay writes once; another tenant's key or run is 404; a non-admin is 403 before the body is read; an outside user is 403; a stale `If-Match` is 412; each 409 above. For `:retry` and `:stop`: an account that isn't a person is 403; an unreadable record, a hidden run, an unknown id and another tenant's id get identical answers, and nothing is written.

## 6. Screens

**The UX Design Lead's Stitch design comes before any frontend task.** It covers the workflow list, the builder (canvas and outline), check and publish, the ticket, the run page, and the board. Each frontend task names the Stitch screen it builds. The UX critique's table of states is part of this design. Added or fixed here:

| Screen | Rule |
|---|---|
| **Ticket** | Name, state and result only; the newest run first, earlier attempts under it. Admins get **View run**. Empty: "No workflow runs in the last 30 days". A run hidden by D8 leaves no hint |
| **Run page** (admin area) | "Further steps hidden" appears only here and on the board. **Stop** asks for confirmation: "Changes already made stay". **Retry** names the step unless it is hidden, and says the record may have changed |
| **Board** | A list of steps with counts, not columns. **Failed** first. A capped count reads "20+". Version filter |
| **Check and publish** | `version_changed` and `actions_changed` are two messages |

## 7. Options considered

| Option | Why not |
|---|---|
| **A. React Flow directly (chosen)** | — |
| **B. Workflow Builder SDK** by Synergy Codes | **Rejected by SP-1:** 48 violations of our console's security policy (inline styles and fonts); it needs an older React Flow; 425 kB against 171 kB. It also adds its own format to translate |
| **B2. Workflow Builder's engine** | Node beside our Go. It writes each step's data into Temporal history, which breaks our ids-only rule |
| **C. Outline only, no canvas** | D3 delivers it anyway. Branches are hard to follow in a list |
| **D. BPMN editor** | Another format to translate, with many elements we can't run |
| **E. Temporal's own web screen** | Ids only, and no per-tenant access |
| **F. Read Temporal history for the run view** | A call per run, no readable names, gone after Temporal's retention, and can't be joined to our access rules |
| **G. Position only, no log** | It answers "where is it?", but not "how did it get here?". **The fallback if SP-3 fails on writes** |
| **H. Two log rows per step** (revision 0) | Fails after a continue-as-new, and 3.3 times larger |
| **I. GoRules for decisions** | Its Go version needs native code (cgo) and doesn't support Alpine Linux; our services use neither cgo nor another base. Round robin, fewest open records and team checks would still be ours. D8 must know which fields a decision reads, which a second rule language makes harder. **Look again** when a customer needs decisions our table can't express, such as scoring or linked tables (TICK-14) |
| **J. Stop by cancelling in Temporal** | The cancel and our database could disagree, and a write in progress could still commit after the admin saw "stopped" |
| **K. A separate engine that others install** | Decided on TICK-1563: not now. D15 keeps it possible |

## 8. Invariants and acceptance tests

| Inv. | How it holds |
|---|---|
| I1 | Forced row security and tenant-first keys, also on the log's foreign key. Run ids are looked up in the tenant transaction. The sweep asks Temporal only about its tenant's ids |
| I4 | Steps write records only through the pipeline. Stop and retry each write their audit entry in the same transaction |
| I5 | D8; record access before any answer about a run |
| I6 | Starts through the outbox; D7 behind `GetVersion`; history holds UUIDs only; stop doesn't touch Temporal |
| I7 | One log row per walk; the fence; the borrowed write key |
| I9 | **Amended by D9:** a person's retry begins a new count, once per failed run, never after a loop stop |

| CI | Proves |
|---|---|
| 1 | Open, save, reload and publish leave `body` unchanged, for every fixture in `internal/configsurface`; deleting `layout`, `name` and `labels` changes nothing that runs |
| 2 | A whole workflow can be built and published by keyboard only, in the outline. A step reached by two paths appears once, with a link. **Goes to** never offers a loop |
| 3 | `draft:check` and publish give the same step keys **and codes** for the same body, with one case per code; `draft:check` writes nothing |
| 4 | Two admins publish from the same version, or both publish first: the second gets 409 and keeps the draft. The same when an action changed after the check |
| 5 | A step that fails for good leaves the run `failed` with the right step and code, **and the closing activity ran without a refusal by the guard**. A code sent as text must be refused. A run that fails while its tenant is suspended still closes |
| 6 | Today's interpreter's two failed histories replay under the new code. **Without `GetVersion` this must fail** |
| 7 | **Retry.** After a saved write: no second write, and it follows the saved way out. After an unsaved one: one write. An old attempt commits during the retry: one write. **A retry of a retry that failed at the same step: still the first run's key.** Two at once start one run. An integration account in the admin group: 403, nothing starts. A loop stop, or a switched-off workflow: 409. `ClaimRetryStart` is used only in its route |
| 8 | **Hiding, admins included.** A masked field, as a pointer with two parts. A policy condition. A `rules` table edited after the run. A hidden `when` or date: two records that differ only in that field give the same `/runs` answer. A retry of a run that failed after a hidden choice shows no step, time or code. A run started by a hidden step. A result behind a hidden choice. Run page and board agree on every case |
| 9 | Another tenant's definition, draft, run and board are 404; an outside user gets 403; an unreadable record's run answers like an unknown one, on read, retry and stop |
| 10 | The console's security policy reports no violation with the canvas open; the offline check `npm run airgap` passes |
| 11 | **Late attempts** (replaces F3's spike). Attempt 1 of `NextStep` is held at its commit by a row lock. Attempt 2 and the next walk commit. Then attempt 1 is released: position and log show attempt 2's branch. The same after a suspension and a continue-as-new. **Without the fence, this must fail** |
| 12 | A long run that continues as new at a wait step keeps one row per walk and doesn't fail |
| 13 | **Stop.** Both orders of stop and a write in progress: the write stands and the run is stopped, or no write. **Without the closed check in `ApplyStep`, the second order must fail.** Stop and finish at once: one outcome. A stopped run whose timer ends later writes nothing and stays `stopped`. Stop before the start is sent. An integration account: 403. One audit entry, without a workflow or step |
| 14 | The dead-run sweep closes a terminated run and one that failed before the upgrade, leaves a sleeping run alone, and never asks about another tenant's id |
| 15 | A step type without a schema, form, handler, guard rule, hold rule or list of fields read fails the build. `GET /workflow-step-types` never offers a step that publish refuses. The interpreter doesn't import the records code |
| 16 | A refused `update_record` takes `on_rejected`, also after a repeated attempt; without it, the run fails; a loop stop always fails the run |

## 9. Spikes

| Spike | Result |
|---|---|
| **SP-1** (Technical Architect, 2026-12-25) | **React Flow passes,** Workflow Builder's SDK fails. Timings weren't good enough to set a limit |
| **SP-2** (Technical Architect, 2026-12-25) | **Passes** as D7 now says: UUID codes, `GetVersion`, failed histories recorded first. A run can start at a given step through `refs` |
| **SP-3**, `Design spike`, **needs a CPU slot** | Below. **Before any story that creates the walk log or the board's index;** those stories list it under "Depends on" |

### SP-3: is the storage right at 800,000 records?

**Question:** which board index do we take, and do the walk log and the counts stay within the limits?

| Item | Value |
|---|---|
| **Harness** | New, **not written yet**: `bench/tick1563-sp3/`, from `bench/adr019-sp2/`. It adds the new columns itself, so it doesn't wait for TICK-1589 |
| **Command** | `sh bench/tick1563-sp3/run.sh setup seed check explain cells purge` |
| **Database** | One PostgreSQL 16.10 container: `shared_buffers` 2 GB, `effective_cache_size` 6 GB, `fsync` on |
| **Records and runs** | 800,000 of each; the large tenant has 400,000, the small one 44,444. 240,000 runs open, 100,000 of them of one definition with 4 versions. 80% of open runs in one step, 1% in a rare step. **2% of runs failed** |
| **Log** | 4 walks a run: 3.2 million rows, about 0.9 GB (scaled up from 20,000 runs). Loaded in time order; run ids are UUIDv7 |
| **Readers** | An admin, and a reader who sees about 2%. The read rule comes from `authz.CompileRead`. Row security on: `nava_app` reads, `nava_worker` writes |
| **Slot** | 8 cores, 8 GB of memory, 25 GB of disk. **About 3 hours** (estimate, with one repeat after a fix). The Postgres reviewer corrects it after the 20,000-record run, because restoring the database before each repeat isn't timed yet |

| Cells, large and small tenant | Count | Passes if (proposed) |
|---|---|---|
| `NextStep` write: today; walk row and index without step; walk row and index with step | 3 | p95 ≤ 50 ms, **and** median ≤ 5 ms above "today" |
| Runs on a ticket; one run's page | 2 | p95 ≤ 50 ms |
| Counts per step, both readers: exact on the index without step; capped at 1,000 runs **read** per step on the index with step | 4 | p95 ≤ 350 ms |
| **Count of failed runs,** both readers, on the index chosen for the counts above | 2 | p95 ≤ 350 ms |
| Page of 50 cards from a rare step, both readers, both indexes | 4 | p95 ≤ 100 ms |
| Purge, with cascade | Reported | 27,000 runs a day |

- **15 cells** × 2 tenants × 3 repeats × 30 s = 45 min. A cell passes if the median of its three p95 values is within the limit, in both tenants. A noisy repeat is flagged, not thrown away.
- **`ApplyStep`'s new read of its run's row** isn't a timed cell. The 20,000-record run reports its plan and pages.
- **If counts miss:** capped counts. **If writes miss:** the index without step, then option G. A stored counter can't work, because each reader sees different records.
- **Owner:** Postgres & Data Modeling Specialist. Nobody runs it until the owner allots the slot.

## 10. Phases (the Technical Lead makes the plan and rules on the order)

| Phase | Content | Waits for |
|---|---|---|
| **1. Run view and stop** | D6, D7, D8, D11; run view on the ticket and run page; the dead-run sweep | TICK-1345, then TICK-1589; SP-3 before the walk log; Stitch |
| **2. Builder** | D1–D5, D12–D14 | S80, S81, S82; Stitch. D13 before the next new step type if that comes first |
| **3. Board and retry** | D9, overview board | Phase 1; S81 for retrying `action` and `rules` steps; SP-3; Stitch |
| **4. AI drafting** | D10 | Its own amendment; S37 and S40; phase 2 |

- **TICK-1589 changes** (released by the owner's answer of 2026-12-25, once this design is accepted and TICK-1345 is done): it also gets D7's outcome and codes, the failed histories first, the fence, `definition_id`, and `closed_at` checked in both activities.
- **Two releases** for `result` (D12) and `on_rejected` (D14), because an old service refuses a definition it can't read (ADR-019 D14). While no installation exists, PLAN-019's exception D-19-1 applies.

**Not in scope:** approval steps and forms (TICK-23), workspaces per user group (TICK-29), platform-wide dashboards (TICK-34, which can reuse D6), editing action documents (S80), parallel branches, stopping many runs at once.

## 11. Risks

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| R1 | The log and index add work to every walk | Postgres & Data Modeling Specialist | SP-3 |
| R2 | React Flow's authors ask that its small attribution link stays unless you subscribe (from $169 a month). We keep the link | Solution Architect | The owner wants it removed |
| R3 | The canvas invites workflows too big to understand | Technical Lead | Tenants approach 200 steps |
| R4 | A retried workflow acts on a record that changed since the failure. Conditions before the failed step aren't checked again | Solution Architect | A retry causes a wrong change |
| R5 | A state such as "failed" can hint at a hidden branch. **Low, accepted by Security** with D8 rule 6 | Security & Multi-Tenancy Reviewer | A tenant treats that hint as confidential |
| R6 | A stopped run may sleep in Temporal for up to 30 days, doing nothing | Technical Lead | Stopped runs are over 5% of open ones in Temporal |
| R7 | An admin can't stop or see a run hidden from them. If that is every admin, only our operators can stop it | Security & Multi-Tenancy Reviewer | It happens once |
| R8 | A run terminated by our operators shows as waiting until its wait ends, up to 30 days | Technical Lead | Operators do this regularly |

**For `docs/security/accepted-risks.md`, in the ADR's PR:** a row for R5. A row for today's gap that a workflow author can copy a hidden value into a visible field. A row for `draft:check` counting open runs on records the admin can't read, as in `AR-TICK-1580-01`. An update to `AR-TICK-1595-01`: a retry can use an old pin for longer, and "no API route stops a run" is no longer true once D11 ships.

## 12. Open questions

Settled: Q1 to Q8 (Q3 by SP-2; Q4 in D7; Q5 in D8, D9 and R5; Q6 in D6; Q7 by the owner; Q8 by the fence).

| Q | Question | Who |
|---|---|---|
| **Q9** | Can a later activity of the same run ever have an earlier `ScheduledTime`? If yes, D6's fallback applies | Technical Architect |
| **Q10** | Is D11 safe as written: the lock order, a run that sleeps after a stop, and not calling Temporal? | Technical Architect, Postgres |
| **Q11** | D11's rights and audit entry, D8's table for `rules` and `update_record`, the audience in rule 7, and the sweep's new Temporal permission | Security & Multi-Tenancy Reviewer |

## 13. Competitive Gate (ADR-008), draft

- **Axis moved:** X2, changing a workflow: from an API call with a hand-written file to a publish on screen. Not measured.
- **Pain points:** avoids CP-FW-02 (shallow workflow tools). Risks repeating CP-SN-05 (learning curve): the outline and a code per problem are the answer.
- **Result:** to be set in the ADR.

## 14. Response — round 1

### Blocking

| Item | Answer | Change |
|---|---|---|
| **TA F1** · code as text is refused by the guard | **Accepted** | D7: UUID codes; CI-5 proves the close ran |
| **TA F2** · replay test can't see failures | **Accepted** | D7: two failed histories recorded first; CI-6 |
| **TA F3** · late attempt (CTO ruling 2) | **Accepted** | D6 fence on position and log; CI-11 replaces the spike; ADR-021-E1 |
| **Security B1** · retried run shows the hidden branch | **Accepted** | D8 rule 1, from the definition's start; CI-8 |
| **Security B2** · the trigger is a hidden choice | **Accepted** | D8 rule 2; CI-8 |
| **Security B3** · policies, pointers, `rules` steps | **Accepted.** On the board I hide more than asked for `rules`, to avoid an audit read per run | D8 table; CI-8 |
| **Security B4** · record access on run and retry | **Accepted**, for stop too | D8 rule 8; CI-9 |
| **Security B5** · a person starts each retry | **Accepted**, all four parts | D9 checks, `ClaimRetryStart`, code `loop_limit`, audit; CI-7 |
| **Postgres B1** · key fails after continue-as-new | **Accepted**, with `from_exit` as a fixed UUID (CTO ruling 3). Added: a retry's first walk has no `from_*` but must be logged | D6; CI-12 |
| **Postgres B2** · late attempt | **Accepted** | As F3. A closed run and a late attempt give different errors |
| **Postgres B3** · board index | **Accepted** | D6: partial index with failed runs, `definition_id`, fill factor 80, card order |
| **Postgres B4** · SP-3 can't answer its question | **Accepted** | Section 9, plus two cells for failed runs |
| **UX-B1** · outline has no order | **Accepted** | D3; CI-2 |
| **UX-B2** · no readable names | **Accepted** | D1 `name`, `labels`; CI-1 |
| **UX-B3** · the check can't say what is wrong | **Accepted** | D5 codes; CI-3 |
| **UX-B4** · dead runs show as running | **Accepted** | D8 states "stopped" and "unknown"; D7 sweep; empty text; CI-14 |
| **UX-B5** · choices without a field | **Accepted**, in Security's wording (CTO ruling 4) | As Security B2 and B3 |

### Non-blocking

| Item | Answer |
|---|---|
| TA F4 to F6 | Accepted: "failed at or after"; no input means completed; rollback note (D7) |
| TA F7, F8 | Accepted: start step in `refs`; the key leads back to the first run (D9). The relay must learn to fill `refs`: it sends only the payload today |
| TA F9 (Q4) | Accepted in part: a sweep, but it asks about our own open rows by id. **Rejected:** listing Temporal's ended runs, because that call can't be limited to one tenant and no service has it today. Cost: R8 |
| TA F13 | Accepted: dagre, not elkjs |
| TA F14 | No longer needed: `ApplyStep` writes no log row. It does need the closed check in the pipeline's transaction (D11), so the ADR names that port |
| Security N1, N2, N4 to N6 | Accepted: D8 rules 6 and 9, D9, section 11 |
| Security N3 | Accepted: D8 rule 3. A run that another workflow set off by **changing the record** isn't covered; whoever can read the record can see that change |
| Postgres 1 to 6 | Accepted: draft key, cascade, first close wins, switch-off queries, system account, `definition_id` filled at the next walk |
| UX N1 | Accepted: the note only in the admin area |
| UX N2 | Accepted, first option: D8 rule 11 |
| UX N3 to N5, N7, N8, N10 | Accepted: D9, section 6, D5 |
| UX N6 | Accepted: a list of steps, and a version filter |
| UX N9 | Accepted: auditors read only (D8 rule 7) |
| UX states for section 6 | Accepted: input for the Stitch design |

### The six points from the issue

| Point | Where |
|---|---|
| 1. Stop a run | D11 |
| 2. Business result | D12. Shown on the ticket and run page; counting on the board is deferred until a tenant asks |
| 3. One package per step type | D13 |
| 4. Failure path for `update_record` | D14: yes, optional |
| 5. Four design rules | D15 |
| 6. GoRules | Section 7, option I |

## 15. Erratum ADR-021-E1 (proposed text)

ADR-021 says that `NextStep` writes the position each time it returns a step. It doesn't say what happens when an older attempt commits late, so a position could go backwards, and a moved run would restart at the wrong step. **It needs an erratum,** in the same PR as ADR-023:

> **Position, added:** every position write carries the activity's scheduled time and attempt, stored as `walk_scheduled_at` and `walk_attempt`. A write older than the stored pair, or for a closed run, changes nothing, `signal_taken_seq` included. The attempt then fails; it never reports success. A move copies both columns. The restarted run's first write in the new pod is accepted whatever they hold, because the restart row clears them.
>
> **R10, changed:** a failed run closes its row with an outcome. Runs that ended outside the interpreter are closed by an hourly check.

## Not verified

- That `ScheduledTime` never goes backwards within a run (Q9).
- D11 is new: its lock order and both race orders are reasoned from the code, not run. CI-13 proves them.
- The late database commit in F3 is inferred; CI-11 reproduces it.
- The sweep's load on Temporal isn't measured.
- Every SP-3 time and limit is an estimate or a proposal. The sizes are scaled up from 20,000 runs.
- React Flow's attribution terms were read on its site on 2026-12-14, not again for version 13.
- S80 to S82, S36 and the AI steps aren't built. This text relies on their accepted designs.
