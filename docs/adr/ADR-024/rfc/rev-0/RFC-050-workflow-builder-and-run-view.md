---
type: rfc
id: RFC-050
title: "Workflow builder and run view: draw a workflow, publish it, and see what every run did"
status: DRAFT (round 0, updated before the first critique)
date: 2026-12-25
author: Solution Architect
issue: TICK-1563
renumbered_from: "RFC-044 (draft of 2026-12-14); that number is in use on main"
proposes: ADR-023 (lowest free number today; confirm when the ADR is written)
amends: "ADR-001-A5 A5-6 (a retry may begin a new loop count, D9); ADR-012-A1 (a drafter for workflows, D10, later)"
depends_on: "ADR-021's saved positions (TICK-1345, TICK-1589) for phase 1; ADR-019-A3's stories S80 to S82 for phase 2"
checked_against: "main @ e70524348 (2026-12-25)"
---

# RFC-050: Workflow builder and run view

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead.

**What changes:** an administrator draws a workflow on a screen instead of sending a file to our API, and staff who can read a ticket can see where its workflow is and whether it stopped.
**Why:** today there is no workflow screen at all. When a workflow run fails, we store nothing that says so: it looks as if it is still running.
**What you'll see when it's done:** you draw "new network incident, assign to the network team, wait two days, escalate", check it, and publish it. On a ticket you see whether its workflow is running, waiting or failed. An administrator also sees the step, the reason and a retry button.

**Codes used below:**
- **Tenant** = one customer. **Definition** = a published workflow, format `nava.workflow/v1`. **Run** = one execution of it for one record. **Mask** = fields a reader may not see. **Interpreter** = our Temporal workflow (`internal/workflow/interp`) that executes definitions. `NextStep` and `ApplyStep` = its two activities. **Walk** = one `NextStep` call: it passes conditions and branches until it reaches a step that waits, writes or ends. **`workflow_ref`** = our table with one row per run. **Position** = the step a run is on, saved in that row (ADR-021, not built). **Outbox** = the table a change uses to queue follow-up work. **Worker guard** = the check that lets only ids and fixed codes into Temporal history.
- **Action** = a named change with inputs and conditions. **Rule set** = an ordered table that picks a team or person. **Action document** = one record type's actions and rule sets. **Pin** = the document version a workflow version was published against. **Way out** = the edge a step leaves by, such as `next` or `on_rejected`.
- **I1** tenants apart, **I4** one write pipeline, **I5** one access check, **I6** workflows are replay-safe and start only through the outbox, **I7** nothing happens twice, **I9** chains of automatic changes are bounded.
- **ADR-008** = Competitive Gate. **ADR-012** = AI in workflows, **ADR-012-A1** = AI may draft, two people approve wider access. **ADR-017** = outside users. **ADR-019** = actions, rules and date triggers; **A3** = its amendment 3. **ADR-021** = several copies of the platform, and saved positions. **ADR-022** = deleting a tenant.
- **S36**, **S80 to S82**, **S39** = stories: positions; actions and rules; the AI run view. **D-n** decisions, **Q-n** questions, **SP-n** spikes, **CI-n** tests, **R-n** risks.

## 0. What changed since the 2026-12-14 draft

| Part | Result of the check |
|---|---|
| **Numbers** | **Both were taken.** RFC-044 is archived under ADR-020 and ADR-021, and ADR-020 is the shard decision. RFC-045 to 049 are in use too. Now RFC-050 and ADR-023 |
| **D1 to D3** | No change |
| **D4** | **Changed by A3.** Actions and rule sets come from the action document of the workflow's own record type, not from a tenant-wide list. Only steps that publish accepts are offered |
| **D5** | **Changed by A3.** Publishing sets the pin. The check shows which actions would change, and refuses to publish if they changed again since. Publishing a draft is its own route, because the existing one stores the request body byte for byte |
| **D6, D7** | **Changed by ADR-021, accepted after the draft.** It already saves each run's position and closes failed runs (TICK-1589). We build on that instead of saving the position twice. D6 also gains a rule for repeated walks: the draft's key could record a branch the run didn't take |
| **D8** | **Two gaps closed.** The steps after a hidden branch give that branch away, so they are hidden too. Outside users (ADR-017) see nothing |
| **D9** | **Changed.** The draft skipped to "the following step", but A3's steps have several ways out. The loop limit would also have refused every retry |
| **D10** | **Changed.** ADR-012-A1 already lets AI draft a definition. Only the drafter itself still needs an amendment |
| **Phase 2 wait** | Date triggers and `when` are **live** (S77, S78). The wait is now S80, S81 and S82, released by the owner on 2026-12-25. Links (S83, S84) are postponed and not waited for |
| **SP-3** | Runs before any story that creates the step log. Its setup is in section 9 |

## 1. Summary

- **Build our own screen on React Flow** (an MIT-licensed drawing library for React), behind one console component. Our definition stays the only source of truth.
- **Record what runs do, in our database.** The position says where a run is now. A step log says how it got there. Temporal history holds only ids and is not shown to tenants.
- **Order:** run view first is my recommendation. It fixes a real blind spot and doesn't wait for S80 to S82. The Technical Lead rules on the order in the plan.
- **Main trade-off:** we write the canvas glue ourselves instead of buying a finished builder. We avoid a second workflow format and a licence fee.
- **For the owner:** TICK-1589 is parked until a first customer has a date, and phase 1 needs it (Q7). SP-3 needs a CPU slot (section 9). No new cost is proposed.

## 2. What we have today

| Area | Today | Gap |
|---|---|---|
| API | Read the current version, and publish, with a trial run (`dry_run=true`). Tenant admin only | No list, old versions, saved draft or switch-off |
| Steps | `condition`, `branch`, `timer`, `wait_signal`, `update_record`, `end` | S82 publishes `action` and `rules`. ADR-012 adds four AI steps |
| Triggers | `record.created`, `record.updated`, `date.due`, each with an optional `when` | — |
| A finished run | The final activity sets `workflow_ref.closed_at` | — |
| **A failed run** | The interpreter returns the error. **Nothing sets `closed_at`** (`interp/workflow.go`; `CloseWorkflowRef` runs only at `end`) | It looks open for good, and is never purged. TICK-1589 closes the row but doesn't store that the run **failed** |
| Progress | Only in Temporal history, as ids | TICK-1589 saves the current step. No history of steps |
| Screen | Portal, agent workspace, admin area. No workflow page | All of it |

## 3. What we take from Palantir

A reference, not a requirement (owner, 2026-12-14). Read on 2026-12-14; not read again for this update.

| Product | Take | Leave |
|---|---|---|
| [Autopilot](https://www.palantir.com/docs/foundry/autopilot) ([workbench](https://www.palantir.com/docs/foundry/autopilot/workbench/), [events](https://www.palantir.com/docs/foundry/autopilot/automation-events/)) | Board, failure per record, step timing, retry: **D6–D9** | Working out links from past runs: ours are declared. Editing a live automation in place |
| [Machinery](https://www.palantir.com/docs/foundry/machinery/overview/) ([drawing](https://www.palantir.com/docs/foundry/machinery/draw-a-graph/)) | Automatic layout, actions as steps: **D2, D3** | Process mining; state as the main element |
| [Solution Designer](https://www.palantir.com/docs/foundry/solution-designer/overview/) ([AIP Architect](https://www.palantir.com/docs/foundry/solution-designer/aip-architect/)) | AI drafts, a person publishes: **D10**, later | Architecture diagrams |
| [Workflow Lineage](https://www.palantir.com/docs/foundry/workflow-lineage/overview/) | "Used by" before publishing: **D5** | Bulk refactoring |
| [Carbon](https://www.palantir.com/docs/foundry/carbon/overview/) | Nothing here. Noted on TICK-29 | — |

## 4. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · one format** | The canvas reads and writes `nava.workflow/v1`. Positions on the canvas are kept beside it, in a nullable `layout` column, never inside `body`. Publishing without a layout works. | A second format that drifts. Replacing the canvas must not touch stored workflows (TICK-15's criterion). |
| **D2 · canvas** | React Flow (`@xyflow/react`) inside one console component, `WorkflowCanvas`. No other file imports it. Steps are laid out automatically; moving one is optional. SP-1 picks the layout library. | Lock-in. Hand-tidying as a chore. |
| **D3 · outline view** | The same draft is also an ordered list with **Add**, **Move** and **Connect** buttons. Everything the canvas does can be done there by keyboard. | A drag-only screen that some people can't use. |
| **D4 · forms from the server** | `GET /api/v1/workflow-step-types` returns the form schema of each step **that publish accepts today**, taken from `internal/workflow/def`. A step the engine knows but publish still refuses is left out. The console renders the forms with `forms-core`. Lists come from the workflow's **trigger record type**: its fields, and the actions and rule sets of its action document (`GET /entity-types/{key}/actions`, S80). Inputs marked `x-nava-ref` get a team or person picker. The form asks for every way out the step requires, such as `on_no_match` on `rules`. | Step rules written twice. Typing ids by hand. Offering an action of another record type, which A3-4 refuses. |
| **D5 · drafts and checks** | [Details](#drafts-check-and-publish-d5). One saved draft per workflow. A check that writes nothing. Publishing makes version N+1 and refuses if the workflow or its actions changed meanwhile. A definition can be switched off. | Publishing to find a mistake. Overwriting a colleague. Adopting an action change nobody saw. |
| **D6 · position and step log** | [Details](#position-and-step-log-d6). **Where a run is now** = ADR-021's position in `workflow_ref`; the board reads this. **How it got there** = a new table, `workflow_step_log`; one run's page reads this. Both hold ids and fixed codes, **never field values**. | Saving the position twice. A board that scans a growing log. |
| **D7 · a run has an outcome** | `workflow_ref` gains `outcome`: `completed`, `failed` or `stopped`, plus the failed step and a fixed error code. TICK-1589 already runs a closing activity when a run fails, behind `workflow.GetVersion`. **That one change also writes these three.** The activity takes the step id and code as input, still finds its row from the workflow id, and is declared `Exempt` from a suspension (`hold.go`). Runs ended from outside are found by a periodic check (Q4). | The blind spot in section 2. Two separate versions of the same workflow change. |
| **D8 · who sees what** | [Details](#who-sees-what-d8). Staff who can read the record see the workflow's name and whether it is running, waiting, finished or failed. Tenant admins also see steps, times and error codes, up to the first choice made on a field hidden from them. Outside users see nothing. | Leaks through branches, later steps and counts (I5). |
| **D9 · safe retry** | [Details](#retry-d9). A tenant admin retries a **failed** run, once per run. The new run starts at the failed step and uses **the failed run's write key** for it, so PostgreSQL refuses a second write. | Doing a change twice. |
| **D10 · AI drafting (later)** | An admin describes a workflow in words and AI fills the **draft**. A person publishes. It sees step types, actions and field names, not record data. ADR-012-A1 (A1-1) already allows AI to **draft** a definition and forbids it to change one. The drafter still needs an amendment for its context, output checks and test set, as A1-3 to A1-5 did for access rules. | AI giving itself new powers. |

```mermaid
flowchart LR
  E["Builder: canvas or outline"] --> D["Draft"]
  D --> C["Check: errors by step"]
  C --> P["Publish version N+1, with its pin"]
  P --> I["Interpreter runs it"]
  I --> W["Position and outcome"]
  I --> L["Step log"]
  W --> B["Overview board"]
  W --> T["Run view on the ticket"]
  L --> T
  T --> R["Retry a failed run"]
  R --> I
```

### Drafts, check and publish (D5)

- **Draft:** `workflow_drafts (tenant_id, definition_id, body, layout, base_version, version)`, saved with `If-Match`. A draft may be invalid. A brand-new workflow has a draft before it has a version, so its `workflow_definitions` row must allow "no current version yet" (Q6).
- **`draft:check`** runs the same Go code as publish and writes nothing. It returns errors by step key, the warnings of A3 (such as `ai_edit_may_start_workflow`), the current `action_version`, and each action whose content differs from the previous pin. It also counts open runs per version. **That count needs TICK-1589,** because `workflow_ref` doesn't store the version today.
- **`draft:publish`** publishes the stored draft. The console sends the draft's `If-Match` and the `action_version` it was shown. 409 `version_changed` if someone published since `base_version`; 409 `actions_changed` if the action document moved. The draft is kept in both cases. The pin, locks and audit entry are A3-5's, in one transaction.
- **The existing publish route doesn't change,** so scripts keep working.
- **No draft for action documents.** The builder links to the record type's own page for those. So A3's risk `AR-TICK-1595-06` ("the workflow builder needs one") isn't triggered.
- **Switched off** means no new starts from any trigger, date sweep and `start_workflow` included. Open runs continue on their version.

### Position and step log (D6)

| | Position (ADR-021) | Step log (new) |
|---|---|---|
| Where | `workflow_ref`: `step_id`, `wait_until`, `definition_version_id` | `workflow_step_log (tenant_id, run_id, step_id, event, walk_step_id, at, next_step_id, error_code)`, key `(tenant_id, run_id, step_id, event)` |
| Rows | One per run, overwritten | About two per step: `entered`, then `done`, `rejected` or `failed` |
| Written by | `NextStep` | `NextStep`, in the **same transaction** as the position. `ApplyStep`, in the same transaction as the record. The closing activity, for `failed` |
| Read by | Board, and "where is it" on the ticket | One run's page |

- **A repeated walk replaces its own rows.** `NextStep` can commit and lose its answer. The retry reads the record again and may take another branch. With the draft's rule, "a retry writes nothing new", the log would keep the branch that wasn't taken. So each row names the step its walk began at (`walk_step_id`). A repeat replaces that walk's rows, and keeps the first `at` of a step that stays. `nava_worker` needs `DELETE` or `UPDATE` on its own tenant's rows.
- **Definitions have no loops,** so one row per step and event is enough. An AI step that takes 50 turns is still one step here. Its turns are in ADR-012's `agent_turn`.
- **An AI `agent` step may run as a child run** with its own `workflow_ref` row (ADR-012 D1a). The ticket shows it inside its parent, not as a second workflow. Its page links to the AI run view (S39), which has its own reading rule. No AI text is copied here.
- **Life cycle:** forced row security; purged with its run, 30 days after closing; an entry in `db/tenant-tables.yaml` and the `nava_offboard` policies (ADR-022).
- **Runs older than this feature** show "no step history". They are never guessed.

### Who sees what (D8)

1. **Staff who can read the record:** name and overall state. Nothing about steps.
2. **Tenant admins:** steps, times and codes, **up to the first hidden choice**. A choice is a `condition`, a `branch`, or a step with several ways out (`action`, `rules`, AI). It is hidden if its test names a field that reader's mask hides, compared by name as in A3-8. After it, the page says "further steps hidden", with no step, time or code. Hiding only the branch isn't enough: the next step's name gives it away.
3. **The board** puts a run that is past a hidden choice into one column, "hidden step". This is worked out from the definition and the reader's mask, before any row is read. A field hidden for some categories only counts as hidden.
4. **Counts and cards** include only records the reader can read, in the same query.
5. **Outside users** (ADR-017): these routes aren't marked `x-nava-external`, so the answer is 403.

### Retry (D9)

- **`POST /workflow-runs/{id}:retry`**, with `Idempotency-Key`. Only a run with `outcome = failed` and a known failed step. The new run uses the **same definition version**, so the same pin; a `rules` step uses the current rules (A3-6).
- **No second write.** The normal key is `wf:<run>:<step>`, and a new run has a new id. So the new run stores whose key to use for its first step, and `ApplyStep` uses that key. If the first write was saved, `ApplyStep` returns the stored way out and changes nothing. If an old attempt commits late, the primary key of `record_write_keys` lets only one win. Those rows are never purged. This also holds for a retry of a retry.
- **Needs S81 for `action` and `rules` steps,** which stores the way out beside the key. `update_record` has only one.
- **AI steps:** a run that failed in an AI step can't be retried in this RFC: 409 `not_retryable`. One AI step can make several writes and may have a suggestion waiting.
- **Once per run:** `retry_of` in `workflow_ref`, with a unique index. Two clicks at once start one run.
- **Loop limit (I9).** `ClaimStart` allows a workflow once per record and chain of causes, so it would refuse every retry. `ClaimRootStart` begins a new count, but only the date sweep may use it (ADR-001-A5 A5-6, guarded by a test). **This RFC asks to add this one route.** A person starts each retry, and each run can be retried once, so automatic steps can't use it to reset the limit.
- **Start step.** It is stored on the new `workflow_ref` row and read by `NextStep`, so the start message and Temporal history don't change. An old worker would ignore it and begin at the first step, so this ships in two releases: first every worker reads it, then the route opens.

## 5. API

All under `/api/v1`. Tenant admin unless stated.

| Operation | Purpose |
|---|---|
| `GET /workflow-definitions`, `GET …/{key}/versions`, `GET …/{key}/versions/{n}` | List, history, old version |
| `GET`, `PUT`, `DELETE …/{key}/draft`; `POST …/{key}/draft:check` | Draft and check |
| `POST …/{key}/draft:publish` | Publish the stored draft |
| `POST …/{key}/versions` (exists) | Unchanged |
| `PUT …/{key}/state` | Switch on or off |
| `GET /workflow-step-types` | Form schema per step |
| `GET /records/{entity}/{id}/runs` | Runs on a record; staff who can read it, trimmed by D8 |
| `GET /workflow-runs/{id}` | Steps of one run |
| `GET /workflow-definitions/{key}/board` | Counts per step, and cards a page at a time |
| `POST /workflow-runs/{id}:retry` | D9 |

**API test scenarios:** every documented status; invalid input writes nothing; a replay writes once; another tenant's key or run is 404; a non-admin is 403 before the body is read; an outside user is 403; a stale `If-Match` is 412; 409 `version_changed`, `actions_changed` and `not_retryable`.

## 6. Screens

**The UX Design Lead's Stitch design comes before any frontend task.** It covers the builder (canvas and outline), the check and publish panel, the run view on the ticket, one run's page, and the board. Each frontend task names the Stitch screen it builds. API and engine tasks don't wait for it. SP-1 uses a throwaway page that decides no layout.

The design must include these states: no runs yet, no step history, further steps hidden, hidden step column, failed, retry refused, and publish refused because something changed.

## 7. Options considered

| Option | Why not |
|---|---|
| **A. React Flow directly (recommended)** | — |
| **B. Workflow Builder SDK** by Synergy Codes, named in TICK-15 | Its site says: Community Edition Apache 2.0, with embedding and on-premise use; Enterprise EUR 6,990 once. It is built on React Flow. It adds its own workflow JSON to translate, `zustand`, and saving to `localStorage` by default. Automatic layout is in the paid edition. Its Temporal runtime duplicates our interpreter. **SP-1 compares it with A before we close this.** |
| **C. Outline only, no canvas** | Cheapest, and D3 delivers it anyway. Branches are hard to follow in a list. The fallback if SP-1 fails. |
| **D. BPMN editor** | Another format to translate, with many elements we can't run. |
| **E. Show Temporal's own web screen** | It shows ids only, has no per-tenant access, and would expose the platform's engine. |
| **F. Read Temporal history for the run view** | A call per run, no readable names, gone after Temporal's retention, and can't be joined to our access rules. |
| **G. Position only, no step log** | Cheapest: TICK-1589 plus an outcome. It answers "where is it?" and "did it fail?", but not "how did it get here?" or "how long did each step take?". **The fallback if SP-3 fails on writes.** |
| **H. Step log only, board included** (the 2026-12-14 draft) | Stores the position twice, and the board must find each run's latest row. |

## 8. Invariants and acceptance tests

| Inv. | How it holds |
|---|---|
| I1 | New tables carry `tenant_id`, forced row security and tenant-composite keys. Run ids are looked up in the tenant transaction |
| I4 | Retry and steps write records only through the pipeline |
| I5 | D8; the board uses the record's read rule in the same query |
| I6 | Starts through the outbox; D7 behind `GetVersion`; history holds ids and fixed codes only |
| I7 | Log rows replaced per walk; D9 reuses the write key |
| I9 | **Amended by D9:** a person's retry begins a new count, once per failed run |

| CI | Proves |
|---|---|
| 1 | Open, save, reload and publish leave `body` unchanged, for every fixture in `internal/configsurface`; deleting `layout` changes nothing that runs |
| 2 | A whole workflow can be built and published by keyboard only, in the outline; accessibility checks pass on both views |
| 3 | `draft:check` and publish give the same errors for the same body; `draft:check` writes nothing |
| 4 | Two admins publish from the same version: the second gets 409 and keeps the draft. The same when an action changed after the check |
| 5 | A step that fails for good leaves the run `failed` with the right step and code; runs open before the upgrade replay without error; a run that fails while its tenant is suspended still closes |
| 6 | Killing the worker between the record write and the reply leaves one log row per step and event, and one write |
| 7 | Retry after a saved write doesn't write again, and follows the saved way out, `on_rejected` included. Retry after an unsaved one writes once. An old attempt that commits during the retry: one write. Two retries at once start one run. **With `ClaimStart`, the retry must be refused** |
| 8 | A choice on a masked field hides that choice **and every step, time and code after it**, on the run page and the board, admins included. Counts leave out records the reader can't read |
| 9 | Another tenant's definition, draft, run and board are 404; an outside user gets 403 |
| 10 | The console's security policy (`style-src 'self'`) reports no violation with the canvas open; the offline check `npm run airgap` passes |
| 11 | `NextStep` commits, its answer is lost, the record changes, and the retry takes the other branch: the log shows only the branch the run took. **With "write nothing new", this test must fail** |
| 12 | `GET /workflow-step-types` never offers a step that publish refuses |

## 9. Spikes

| Spike | Question | When |
|---|---|---|
| **SP-1** (2 days), Technical Architect | React Flow or the Workflow Builder SDK: our security policy, React 19, a 200-step workflow (our limit), bundle size, layout library, and how much translation the SDK's JSON needs | With the critique, before the ADR |
| **SP-2** (1 day), Technical Architect | Can the closing activity of TICK-1589 also take a step id and a fixed code, pass the worker guard, and replay every recorded history? Reproduce today's failed run that stays open. Can a new run begin at a stored step without a change to workflow code? | With the critique, before the ADR |
| **SP-3**, `Design spike`, **needs a CPU slot** | Below | **Before any story that creates the step log or the board's index.** Those stories list it under "Depends on". TICK-1345 and TICK-1589 don't wait for it |

### SP-3: is the storage right at 800,000 records?

**Question:** with 800,000 records and one run each, does the step log keep each activity's transaction within 50 ms, and can the board be counted within 350 ms?

**A bad result changes D6,** so it can't come after the table exists in a release.

| Item | Value |
|---|---|
| **Harness** | New, **not written yet**: `bench/tick1563-sp3/`, copied from `bench/adr019-sp2/` (its tenants, records and `run.sh`). It adds TICK-1589's columns itself, so it doesn't wait for that task |
| **Command** | `sh bench/tick1563-sp3/run.sh setup seed check explain cells purge` |
| **Database** | One PostgreSQL 16.10 container: `shared_buffers` 2 GB, `effective_cache_size` 6 GB, `fsync` on. No Temporal, no console |
| **Records** | 800,000 in the earlier spike's tenants; the large one has 400,000, the small one 44,444 |
| **Runs** | 800,000: 240,000 open, 560,000 closed in the last 30 days. In the large tenant, one definition has 100,000 open runs |
| **Step log** | 8 steps a run, 2 rows a step: **12.8 million rows**, about 3 to 4 GB with its index (estimate) |
| **Cores** | 8 of the host's 16 threads (8 `pgbench` clients) |
| **Memory, disk** | 8 GB and 25 GB free (estimates) |
| **Duration** | **2.5 hours in one slot** (estimate): 40 min to load, 5 min smoke run, 45 min scored cells, 15 min purge, 45 min to measure a fix again. The cells are 14 × 2 tenants × 3 repeats × 30 s = 42 min |

| Cells, in the large and the small tenant | Count | Passes if (proposed) |
|---|---|---|
| `NextStep` and `ApplyStep` writes, each with: no log; two rows a step (D6); one row per walk, with the steps in an array | 6 | p95 ≤ 50 ms, the limit ADR-019 set for `ApplyStep` |
| Runs on a ticket; steps of one run | 2 | p95 ≤ 50 ms |
| Board counts for the 100,000-run definition: an admin who reads everything, and a reader limited to their teams. Each exact, and capped at 10,000 a step | 4 | p95 ≤ 350 ms |
| A page of 50 cards, for the same two readers | 2 | p95 ≤ 100 ms |
| Purge of runs with their log rows | Reported | Keeps up with 27,000 runs a day |

- **Scoring:** 10 s of warm-up, 20 s measured. A cell passes if the median of its three p95 values is within the limit, in both tenants. A noisy repeat is flagged, not thrown away.
- **Before the slot, without heavy CPU:** write the harness, run it at 20,000 records, read every plan with `EXPLAIN (ANALYZE, BUFFERS)`, check tenant isolation, and fix anything that scans a whole table.
- **If writes miss:** one row per walk, then option G. **If the board misses:** capped counts, shown as "10,000+". A stored counter doesn't work, because each reader may see different records.
- **Owner:** Postgres & Data Modeling Specialist. **Nobody runs it until the owner allots the slot.**

## 10. Phases (the Technical Lead makes the plan and rules on the order)

| Phase | Content | Waits for |
|---|---|---|
| **1. Run view** | D6, D7, D8, run view on the ticket and run page | TICK-1345, then TICK-1589 (Q7); SP-2; **SP-3 before the step log**; the Stitch design before the screen |
| **2. Builder** | D1–D5 | S80, S81, S82; SP-1; the Stitch design |
| **3. Board and retry** | D9, overview board | Phase 1; S81 for retrying `action` and `rules` steps; the Stitch design |
| **4. AI drafting** | D10 | Its own amendment; ADR-012's model foundation (S37) and test runner (S40); phase 2 |

- **Why run view first (recommended):** it fixes failed runs that look open, and it waits for two tasks instead of three stories.
- **D7 goes into TICK-1589,** which is planned but not started. The Technical Lead updates that task after the ADR. If it has to start sooner, D7 follows as a second version of the same change.

**In scope by CTO decision:** the run view stays in this RFC. TICK-34 can reuse the step log.
**Not in scope:** approval and response-time steps (TICK-23); they appear through D4 once they exist. Workspaces per user group (TICK-29). Platform-wide dashboards (TICK-34). Editing action documents (S80).

## 11. Risks

| # | Risk | Owner | Revisit when |
|---|---|---|---|
| R1 | The step log adds writes to every step, and rows grow with runs | Postgres & Data Modeling Specialist | SP-3 |
| R2 | React Flow's authors ask that its small attribution link stays unless you subscribe (from $169 a month). Their site calls this a support request, not a licence term. We keep the link | Solution Architect | The owner wants it removed |
| R3 | The canvas invites workflows too big to understand | Technical Lead | Tenants approach 200 steps |
| R4 | A retried workflow acts on a record that changed since the failure. Conditions **after** the failed step are checked again; those before it are not | Solution Architect | A retry causes a wrong change |
| R5 | "Running", "waiting", "finished" or "failed" can itself hint at a hidden branch, for example if only one side waits | Security & Multi-Tenancy Reviewer | Q5 |

## 12. Open questions

Settled since the draft: **Q1** the work has started, and the Technical Lead rules on the order. **Q2** the run view stays here (CTO).

| Q | Question | Who |
|---|---|---|
| Q3 | Does D7 hold for runs open during the upgrade? | Technical Architect, by SP-2 |
| Q4 | Which process finds runs ended from outside? PLAN-021 accepts today that they stay open. Recommended: a sweep like the date sweep of ADR-019 D11 | Technical Architect |
| Q5 | Are D8's rules enough to prevent leaks to agents and admins? Is R5 acceptable? Is D9's change to the loop limit? | Security & Multi-Tenancy Reviewer |
| Q6 | Step-log key and replacement per walk, board index, purge, and a workflow that has only a draft | Postgres & Data Modeling Specialist |
| **Q7** | May TICK-1589 start for phase 1? The owner parked it until a first customer has a date. TICK-1345, which it needs, is already released for the AI work. Recommended: yes. It is planned work done earlier. Otherwise phase 1 must save positions its own way, and TICK-1589 would redo it | CTO, with the owner |
| Q8 | Can a timed-out `NextStep` that commits after its retry overwrite the newer position or log rows? | Technical Architect |

## 13. Competitive Gate (ADR-008), draft

- **Axis moved:** X2, changing a workflow: from an API call with a hand-written file to a publish on screen. Not measured.
- **Pain points:** avoids CP-FW-02 (shallow workflow tools). Risks repeating CP-SN-05 (learning curve): the outline and checks by step are the answer.
- **Result:** to be set in the ADR.

## Not verified

- Library facts come from the vendors' sites on 2026-12-14: [React Flow licence](https://github.com/xyflow/xyflow), [attribution](https://reactflow.dev/learn/troubleshooting/remove-attribution), [accessibility](https://reactflow.dev/learn/advanced-use/accessibility), [Workflow Builder](https://github.com/synergycodes/workflowbuilder), [its pricing](https://www.workflowbuilder.io/pricing). The licence files themselves were not read; SP-1 does that.
- Neither library's pages mention a Content Security Policy.
- That a failed run stays open, that a repeated walk can take another branch, and that `ClaimStart` refuses a retry are read from the code, not reproduced. SP-2 reproduces the first; CI-7 and CI-11 cover the others.
- Every size, time and limit in SP-3 is an estimate or a proposal. Nothing has been run.
- S80 to S82, S36 and the AI steps aren't built. This text relies on their accepted designs.
