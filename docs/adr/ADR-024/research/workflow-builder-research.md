# What to adapt from Workflow Builder, and how generic our workflows should be

Technical Lead, 2026-12-25, for TICK-1563 (RFC-050).

**How this was checked:** I read the source and design notes of `synergycodes/workflowbuilder` (`main`, 2026-12-25) and our workflow code on `main` @ `fc9395a10`. Nothing was run. The editor itself is compared in spike SP-1.

**Words used:** *run* = one execution of a workflow for one record. *Event history* = Temporal's permanent log of a run. *Interpreter* = our Go code that runs published workflows on Temporal (`internal/workflow/interp`).

## 1. How the two engines compare

Both have the same basic design: one general Temporal workflow that runs whatever the user drew.

| Topic | Workflow Builder | Ours today | Better |
|---|---|---|---|
| Language | TypeScript on Node | Go | Neither |
| Data in event history | The whole drawing, each step's settings, inputs and outputs. Its README warns to keep secrets out | Ids and fixed codes only, enforced by the worker guard | **Ours** |
| Long runs | Never starts a fresh history. By its README's own figures, a chain with 100 KiB outputs fails at step 22 | Continues in a fresh history when Temporal suggests it | **Ours** |
| Starting a run | The backend calls Temporal directly | Through the outbox, in the same transaction as the change | **Ours** |
| Tenant separation | Database rules are documented, not shipped | Forced in the database, and checked in every activity | **Ours** |
| Run pinned to its version | Yes | Yes | Same |
| Tests that replay recorded histories | Yes | Yes | Same |
| Errors that must not be retried | Yes | Yes | Same |
| Waiting for a person | Decision form, corrections, deadline, movable deadline, clear refusals | Waits for a signal, with a timeout | **Theirs** |
| Stopping a run | Yes | Nothing for a tenant admin, and not in RFC-050 | **Theirs** |
| Parallel branches | Yes, with joins | One path at a time | **Theirs** |
| A step's failure path | Per step: fail, continue, or take an error branch | A failed step ends the run. ADR-019 adds `on_rejected`, ADR-012 adds `on_error` for AI steps | **Theirs** |
| Timeout and retries | Per step type | One setting for all: 10 s, 10 attempts | **Theirs** |
| Live run view | Yes, on the canvas | Not built (RFC-050 phase 1) | **Theirs** |

## 2. What to adapt

### Now, in the RFC-050 revision

| # | Idea | How it works there | What we would do |
|---|---|---|---|
| 1 | **Stop a run** | `cancel` closes the run as `cancelled` and records it. A step already running still finishes | Add a tenant admin action. RFC-050 already has the outcome `stopped`, but no way for an admin to cause it. It needs the same checks as retry (a person, read access to the record, an audit entry) |
| 2 | **Business result kept apart from technical state** | A run is `completed`, and separately has a result such as "rejected", and who decided it | Let an `end` step carry a named result, shown on the ticket and countable on the board. "Finished" alone doesn't say whether a request was approved |
| 3 | **One package per step type** | Form schema, defaults, icon and handler are registered together. A type without a handler doesn't compile | Extend D4: a test fails if a step type lacks a schema, form, handler, or guard rule. This is also what makes the engine easier to reuse (section 4) |
| 4 | **Failure path on a step** | An error branch the user draws | Decide whether `update_record` gets one, as `action` and AI steps do. Otherwise a refused change always ends the run |

### With the builder (phase 2)

| # | Idea | What we would do |
|---|---|---|
| 5 | **Ready-made templates** (they ship six) | A few for our own cases, such as escalation, approval and a due-date reminder |
| 6 | **Editing basics:** undo and redo, copy and paste, errors marked on the step itself | Add to the Stitch design. The UX review already asks for undo |
| 7 | **The same canvas for building and watching** | Show an old run on its own version, read-only, with the path taken highlighted. The accessible list stays the main run page. The hidden-step rules (D8) apply |

### With approvals ([TICK-23](mention://issue/01a13b38-bbce-7288-adf1-49281e724763))

This is their strongest part, and worth copying closely.

| # | Idea | What we would do |
|---|---|---|
| 8 | **The approval form is part of the step** | The step lists its buttons, the fields the approver sees or may correct, and its deadline |
| 9 | **First decision wins, and a late one gets a clear answer** | Copy the refusal reasons: already decided, deadline passed, not waiting, run closed. They use a direct Temporal update for this. We'd answer from our database, as ADR-012 D3 already decided for AI steps |
| 10 | **Deadline rule:** reject, or take another path | Two choices when nobody answers |
| 11 | **Moving a deadline** | Send the new time as an exact moment, never "10 more minutes", so a repeated request can't extend it twice |

### Later, when something needs it

| # | Idea | When |
|---|---|---|
| 12 | **Timeouts and retries per step type** | With the first AI step: 10 seconds is too short for a model. Keep them in code, not in the tenant's workflow |
| 13 | **Parallel branches** | When a real workflow needs two things at once. It changes the saved position (one step per run today), the step log and retry. They first made branches wait for each other in waves, then had to rewrite it and keep both versions for old runs. If we build it, start with their second design |
| 14 | **Using one step's output in a later step** (`{{nodes.x}}`) | With AI steps. Our format allows fixed values only, on purpose, so record data can't reach Temporal |

## 3. What not to copy

- **Its engine or Temporal plugin.** It would mean a second runtime (Node) and a second workflow format, and it writes step data to event history. That breaks our rule that history holds ids only.
- **Step names as labels in Temporal's own screen.** Useful for debugging, but a step name is the customer's text. We could show the step *type* instead.
- **Writing each run event as its own Temporal activity.** Its README counts about 18 history events per step. RFC-050 writes the log in the same database transaction as the step, which is cheaper and can't disagree with it.
- **Its backend as a base.** It ships with sign-in checks switched off and no database-level tenant separation.

**Open for SP-1:** its own deployment allows inline styles, which our console blocks. I found no style injection in its own source, but two libraries it uses, `notistack` and `ace-builds`, may add styles while running. SP-1 should test this in a browser.

## 4. Should our workflows be generic?

"Generic" can mean three things.

| Level | Meaning | Where we are | Recommendation |
|---|---|---|---|
| **A. Any business process on our platform** | HR onboarding, purchasing, assets, contracts | **Mostly there.** A workflow runs on any record type a tenant defines, not only tickets. `interp/workflow.go` knows only ids, waits and steps | **Yes, now** |
| **B. Connected to other applications** | Another system starts a workflow, or a step calls one | Planned: ports ([TICK-20](mention://issue/01a13b38-b6c4-7e73-a5cb-a132329c18f3)), events and webhooks ([TICK-21](mention://issue/01a13b38-b8be-74c8-bee2-a36e2efc10b2)) | **Yes, next**, through those epics |
| **C. A separate engine that others install, like Temporal** | A product of its own, without our records | Not designed for this | **No, not now** |

**Why not C**
- Temporal already is that engine, and we run on it. What we add is the part Temporal doesn't have: tenants, access rules, audit, safe writes and a screen for non-developers. All of that depends on our records.
- Workflow Builder already offers the "draw it, Temporal runs it" product, free under Apache 2.0.
- It would need a public API, versioning promises, documentation and support, before our own builder exists.

**What ties us to records today**
- Every step carries a record id (`StepRef.RecordID`), and all three triggers are about records.
- The step list is closed in the format, the interpreter and the worker guard. That is deliberate, because the guard is what keeps customer data out of Temporal. A new step type therefore needs a change in each, shipped in two releases.
- Starts, access checks and audit go through our outbox and write pipeline.

**Four rules that keep C possible, at little cost**
1. No ticket-specific words in the format, step types or API. Say "record".
2. One package per step type (idea 3).
3. The interpreter reaches records only through its existing interfaces (`RecordReader`, `RecordWriter`, `DefinitionStore`). Add an automatic check that it never imports the records code. It doesn't today.
4. Calls to other applications go through the ports of TICK-20, never straight from a step.

**When to look at C again:** a second product of ours, or a paying customer, needs workflows without our records.

## Sources

[Repository](https://github.com/synergycodes/workflowbuilder) · [Temporal package](https://github.com/synergycodes/workflowbuilder/blob/main/packages/temporal/README.md) · [waiting for a person](https://github.com/synergycodes/workflowbuilder/blob/main/packages/temporal/src/workflow/durable-pause.decision-log.md) · [decision form](https://github.com/synergycodes/workflowbuilder/blob/main/apps/backend/decision-request.decision-log.md) · [parallel branches](https://github.com/synergycodes/workflowbuilder/blob/main/packages/execution-core/event-scheduling.decision-log.md) · [failure rules](https://github.com/synergycodes/workflowbuilder/blob/main/packages/execution-core/README.md) · [tenant guide](https://github.com/synergycodes/workflowbuilder/blob/main/apps/backend/multi-tenancy.md)
