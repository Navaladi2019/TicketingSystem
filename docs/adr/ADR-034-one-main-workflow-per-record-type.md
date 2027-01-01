---
type: adr
id: ADR-034
title: "One main workflow per kind of ticket: a drawing over the existing settings, with rules on its arrows"
status: ACCEPTED
date: 2027-01-01
issue: TICK-2007
rfc: "RFC-070 rev 1 (docs/adr/ADR-034/rfc/RFC-070-main-workflow.md; first version in rfc/rev-0/)"
supersedes: none
amends: "ADR-010-A6 (A6-4, A6-5); ADR-019 D10; ADR-019-A3 (A3-2, A3-4: new part `moves`); ADR-024 D2; ADR-022 (one more table). ADR-032 D13 and D14, which its accepted text (PR #1675) has withdrawn: replaced by D12 here"
evidence: "docs/adr/ADR-034/spikes/ (PostgreSQL 16.10; layout code of the workflow builder); docs/adr/ADR-034/critique/"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer, UX Design Lead (round 1 CHANGES, re-check APPROVE); Technical Architect (re-check APPROVE); Postgres & Data Modeling Specialist (round 1 APPROVE); CTO (rulings after round 1 and after the re-check, and check of this text); verdict by the Solution Architect after the comprehension check"
---

# ADR-034: One main workflow per kind of ticket

**Status: ACCEPTED, 2027-01-01,** by the Solution Architect, after the comprehension check. All four reviewers approve RFC-070 rev 1, the CTO read this text, and there is no dissent. Nothing is built yet.

> **Invariants source.** The project description is empty, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9 instead ("Invariants", below).

**What changes:** an administrator sees and sets a ticket's states (the stages it goes through), the moves between them, who may make each move, and which moves need approval, in one drawing. Each ticket shows the same drawing with its current place marked.
**Why:** today this is spread over four settings: the states and moves, the access rules, the actions, and the workflows. Nobody can see the whole, and there are no approvals yet.
**What you'll see when it's done:** you open "Purchase request" and see its boxes and arrows. You click the arrow from "Not approved" to "Being checked", choose "Only Purchasing", and publish, which puts the rule into force. From then on, someone outside Purchasing who tries that move is refused, also when they edit the ticket directly.

**Codes used below**
- **Box** = a state. **Arrow** = an allowed move from one state to another. **Record type** = a kind of ticket. **Drawing** = the picture of its boxes and arrows.
- **Type version** = the published description of a record type: fields, states and arrows. **Access rules** = who may read and write a ticket ([ADR-010](ADR-010-composable-access-rules.md)). **Actions document** = one JSON document per record type with its named actions (buttons that change a ticket in a set way), its routing rules (which team gets a ticket) and, with ADR-032, its approval rules ([ADR-019-A3](ADR-019-A3-actions-on-the-record-type.md)).
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Gate** = [ADR-032's](https://github.com/Navaladi2019/TicketingSystem/pull/1675) check in it that a move into a state has the approval it needs; accepted, not built yet. **Trigger** = PostgreSQL code that runs on a change. **Start event** = what starts a workflow. **Arrival** = a ticket enters a state. **Builder** = our screen for making workflows ([ADR-024](ADR-024-workflow-builder-and-run-view.md)).
- **`move_guard`** = the new table with the arrow rules in force. **Limited arrow** = one that only listed teams or workflows may take. **Proof** = a number the save stores to show the database that it checked the rule.
- **Run** = one execution of a workflow. **Chain** = a change and everything that workflows do because of it. **Host application** = another company's page that shows our tickets with our script. **Old process** = an API or worker process from before this change, for example after a rollback. **Installed app** = a program of another company that a tenant connects to us. **AI acting alone** = an AI step whose change no person accepted.
- **Part 1, 2, 3** = what ships in which order ("Order", below). **The check** = the preview before publishing (`dry_run`), which lists changes and warnings.
- **S82** = the story for the workflow step that applies routing rules. **D*n*** = a decision here, **CI-*n*** = a test in the RFC, **R*n*** = a risk.

**What is normative.** This file holds the decisions. For what it leaves out (the table, the path table, migrations, texts, who sees what, tests), [RFC-070 rev 1](ADR-034/rfc/RFC-070-main-workflow.md) is binding. **If the two differ, this file wins.** They differ in D2, D5, D10, D13, R2 and R6, where the reviewers' last points went in, each marked **New**.

## Decision

| # | Decision |
|---|---|
| **D1 · a view** | The drawing is put together from the type version, `move_guard`, the approval rules and the published workflows. It isn't stored. Each setting stays where it is. |
| **D2 · rules on arrows** | New part `moves` of the actions document: per arrow either `only` (teams and workflows of this type) or `closed`. An arrow without a rule works as today: anyone who may edit the ticket can take it. `only` is a limit on top of today's rights and never gives a right. An unknown team or workflow, an empty `only`, and an arrow from a state to itself get 422. **New: a rule for a move that isn't in the type yet may only be `closed`.** `only` on such a move gets 422 `move_not_in_type`. Publish and `dry_run` answer with a warning `move_not_in_type` for each `closed` rule whose move is missing. |
| **D3 · `move_guard`** | New table, one row per arrow with a rule, written in the publish transaction. A state change reads it in the same statement as ADR-032's rule. Creates and other saves read nothing. |
| **D4 · proof for the database** | New column `records.move_checked_version`, written only if the save read a rule. The trigger refuses a limited arrow without a fresh proof, and a closed arrow always. Fresh means equal to the new version number of this save, so a proof works once. |
| **D5 · one trigger function** | ADR-032's function does this check too. **Closed** becomes 403 `move_not_allowed`. **Not checked** becomes `ErrRetryable`. **New, corrected:** the server doesn't repeat the save itself. The caller gets the code `retryable`, and **the client or the Temporal activity repeats the request**. ADR-032 settles that this answer is a 5xx, so that the same idempotency key can be used again, and the order of the checks. The repeat reads the new rule. |
| **D6 · close, don't delete** | A state or an arrow can't be deleted. Closing an arrow stops it for everyone. |
| **D7 · start on arrival** | New start event `record.entered_state`. It starts a workflow at most once per arrival and chain. It ships in two releases. |
| **D8 · automatic steps** | A box shows the workflows that start on arrival there. An arrow shows "Can move by itself" if a workflow may take it. Other workflows are in a list under the drawing. |
| **D9 · drawing or list** | Everything in the drawing can also be read and done in a list of moves, by keyboard and screen reader. `PUT …/actions?dry_run=true` checks and shows each change as a sentence. Publishing uses `If-Match`. There is no stored draft. |
| **D10 · host applications** | They can't change a limit or get around one: 403, nothing written. [The list](#what-a-host-application-may-not-do-d10). |
| **D11 · who may read it** | `GET /entity-types/{key}/flow` for administrators and auditors. `GET /records/{entity}/{id}/flow` for staff who can read the ticket. Both 403 through a host application. Staff see no team names. |
| **D12 · the builder's approval step only shows the rule** | It links to the arrow, where the rule is changed. This replaces ADR-032's D13 (edit the rule in the step) and D14 (publish it with the workflow). ADR-032 has withdrawn both. |
| **D13 · add a state, add a move** | Two forms in our console. [Order and texts](#adding-a-state-or-a-move-d13). |
| **D14 · missing isn't empty** | If the type has rules and the document has no `moves`: 422 `moves_missing`. Removing every rule takes `"moves": []`. |

**Two arrows into one state** share the state's approval rule in the first version. The drawing shows that one rule on each of them. Later an arrow may have its own.

**On which paths a limit holds:** the move button, ordinary edits, named actions, workflows, AI, installed apps, and the last approval, which checks the person who asked. Tenant administrators have no exception. AI acting alone and apps are always refused on a limited arrow. The path table in the RFC, section 5, is binding.

```mermaid
flowchart TB
  P["Person, action, workflow, AI or app"] --> S["Pipeline: may they write? does the arrow exist?"]
  S --> R["One read: rule for this arrow, rule for this state"]
  R -->|"closed, or not on the list"| X["403 move_not_allowed"]
  R -->|"needs approval"| Y["409 approval_required"]
  R -->|"allowed"| U["Save, with the proof"]
  U --> T["Trigger: closed? checked? approved?"]
  T -->|"closed or not approved"| Z["Refused, nothing saved"]
  T -->|"not checked"| Q["Nothing saved, code retryable. The client or the Temporal activity repeats the request"]
  T -->|"yes"| OK["Ticket moved"]
```

### What a host application may not do (D10)

| Request | Refused if |
|---|---|
| `PUT …/actions`, also with `dry_run` | It changes `moves`, compared with the rows in `move_guard` |
| The same | **New:** it adds, **or changes in any way,** an action that starts a workflow that an arrow names. Otherwise someone could open such an action to more people |
| Publish a workflow, or switch it on | An arrow names it |
| Publish a type version | It adds a move, and the type has any rule |

### Adding a state or a move (D13)

**Add a state** asks for a name and at least one move into it, because the type refuses a state that nothing reaches. **Add a move** asks for the two states and an optional label.

**From part 2, both ask "Who can make this move?"** Its rule is published before it, so the move isn't open in between (one exception: R2). **To the administrator it is one button and one result,** however many publishes it takes:

| Answer | What the console publishes, in this order |
|---|---|
| **Nobody yet** (preselected) | The rule `closed`; then the type version with the move |
| Only these teams or workflows | The rule `closed`; then the type version with the move; **New:** then `only` with the list. If the last step fails, the move stays closed |
| Anyone who may edit the ticket | The type version with the move |

- **If the second publish fails,** a rule without a move is left. It does nothing. The list shows "Not added yet", with **Add** and **Remove**.
- **New: if such a rule exists,** the form preselects it and says: "A rule for this move was saved earlier: Nobody yet." "Anyone who may edit the ticket" then removes it first.

**New: the texts.** The warnings stand above the publish button, not in a tooltip.

| Where | Text |
|---|---|
| Part 1, Add a move | "As soon as you publish, anyone who may edit the ticket can make this move. You can't close or delete it yet." |
| Part 1, Add a state | The same for its first move, and: "You can't rename or delete this state later. Check the spelling." |
| From part 2, both forms | "You can't delete this later. You can close the move." For a state also: "You can't rename it." |
| Add a state, if no move leads out of it | "No move leads out of this state yet. Tickets that enter it stay there until you add one." It doesn't stop the publish, because a last state is fine |
| Under "Nobody yet" | "The move starts closed. You can open it later." |
| After publishing with "Nobody yet" | "Move added. It's closed until you choose who can make it." |

"You can close the move" must not appear in part 1, because it isn't true there.

## Order

| Part | What people get | Needs |
|---|---|---|
| **1 · see and build** | Both drawings and the list, read only. The two forms. No new table, and no change to how tickets are saved | Screens designed in Stitch |
| **2 · set rules** | Limits, closing, each state's approval rule shown and set from its arrows, approvals on the run page (ADR-032's former D15), start on arrival. Two releases: first every process knows the rules while publish refuses them, then publish accepts them | **ADR-032's gate built;** S82, which changes the same document |
| **3 · later** | Drawing by hand, own approval rule per arrow, conditions | Part 2. Before conditions ship, R9 and ADR-032's gap "the ticket is changed after its approval" must be closed |

**The first version is parts 1 and 2.** Part 1 can ship alone.

**Condition on ADR-032 (CTO).** Part 2 isn't planned or built until ADR-032 is accepted. That happened on 2027-01-01; its PR #1675 isn't merged yet. I compared its accepted text with this one: the gate and the one rule per state are as we assumed, so no amendment is needed. If either changes later, this ADR is amended first. The RFC's assumptions A1 to A4 say what we rely on.

## Consequences

- **Tenants already live notice nothing** until an administrator sets a rule. It then holds at once for every ticket of that type.
- **Limits don't show who is refused.** The check lists workflows and actions that would be refused, not each person.
- **Going back:** undoing the migration is refused while `move_guard` has rows, because every limit would disappear silently. Administrators must first publish `"moves": []` for each type. After a rollback of the program only, the database still refuses limited arrows, but workflows that start on arrival don't start, and nothing is logged. The rollback instructions must say so.
- **The staff screen** must take its moves from `GET …/transitions` instead of all arrows. This ships with the first rule.
- **Lines in the workflow builder:** lines that go back run through boxes today. Part 1 fixes `lines.ts`.
- **Not measured:** the time added to a state change. The build task times it, in a CPU slot from the owner. No `Design spike` is needed, because every option we compared reads the same row or less, so a slow result would be tuned and wouldn't change tables or routes.

## API test scenarios

For every route: another tenant's id is 404, and every refusal writes nothing. The tests CI-1 to CI-14 are in the RFC, section 10.

| Operation | Scenarios |
|---|---|
| `GET /entity-types/{key}/flow` | 200 for administrators and auditors; 403 for others and through a host application; 404 |
| `GET /records/{entity}/{id}/flow` | 200 without team names; 200 and empty if the state is hidden; 403 customer, or host application; 404 if the ticket is unreadable |
| `PUT /entity-types/{key}/actions`, also with `dry_run` | 200; 200 with the warning `move_not_in_type`; 403 through a host application (D10); 412; 422 with a pointer into `/moves`; 422 `moves_missing`; 422 `move_not_in_type` |
| Publish a workflow or switch it on; publish a type version | New: 403 through a host application (D10) |
| `PATCH` record, `POST …/transitions`, `POST …/actions/{key}` | New: 403 `move_not_allowed`. A rule that appears during the save: `retryable`, and the repeat gives the right answer |

**Added to the RFC's tests**

| Test | Case |
|---|---|
| **CI-6** | `purchase_intake` is named on an arrow. Through a host application, someone removes the criterion from an action that starts it: 403, nothing written |
| **CI-13** | `only` on a missing move: 422 `move_not_in_type`. `closed` on a missing move: 200 with the warning. "Only these", stopped after each publish: the move is missing or closed, never open. A leftover rule is the preselected answer |

## Invariants

All of ADR-001's hold. Details: RFC, section 9.

- **I1, I3** (tenant wall, least rights): the tenant is in the key and the foreign key of `move_guard`, and row security is forced. The API role can't update it, the worker role only reads it.
- **I4, I7** (one write path, safe to repeat): the check is in the pipeline, and a repeated save reads the rule again and moves the ticket once.
- **I5** (one authorization layer): a limit can only refuse. One function decides for the offered moves and for every save.
- **I6, I8, I9** (workflows, AI, chains): the new start event goes through the outbox like the others. AI can't publish rules. Loops without a person still stop, because a workflow starts at most once per ticket and chain.
- **I2** isn't touched.

## Risks and residuals

| # | Residual | Rating | Owner | Revisit trigger |
|---|---|---|---|---|
| **R1** | A wrong rule can stop a whole type, for example an arrow limited to an empty team. The check warns, and it can be undone at once | Low † | UX Design Lead | It happens once |
| **R2** | An administrator can set or lift a limit alone. It is logged. **New:** if a second administrator removes the "Not added yet" rule between the two publishes of D13, the new move arrives open. That window is one request, and the drawing then shows the move as open | Low † | Security & Multi-Tenancy Reviewer | A tenant needs separation from its own administrators |
| **R3** | A run from an earlier visit isn't stopped when the ticket leaves the state. After a return it can act too early | Low † | Solution Architect | A tenant reports it, or part 3 |
| **R4** | The database knows that the check ran, not that it was right | Low † | Technical Architect | A second writer appears beside the pipeline |
| **R5** | A type with very many states may be unreadable as a drawing. The list still works | Low † | UX Design Lead | A tenant passes 20 states |
| **R6** | A workflow named on an arrow makes the move for someone who may not, if they can start or wake it. The arrow and the preview before publishing say so. **New:** a host application can still publish a workflow that no arrow names, and that one can change a field that starts a named one. The named workflow still does only what was published for it | **Medium** | Security & Multi-Tenancy Reviewer | AI or an app can start such a workflow |
| **R7** | In part 1, a move added by mistake is open to everyone who may edit, and can't be closed until part 2 | Low † | Solution Architect | Part 2 is later than one release after part 1 |
| **R8** | After a rollback, old workers repeat refused steps until their retries run out | Low † | Technical Architect | A rollback lasts longer than that |
| **R9** | A save that read the old rule may finish after a stricter one is published. Closing holds at once | Low † | Postgres & Data Modeling Specialist | Before conditions ship |

† the author's rating; R6's is Security's. R6 is in the [accepted risks register](../security/accepted-risks.md) as AR-TICK-2007-01.

## Rejected options

| Option | Why |
|---|---|
| A new master document that generates the other settings | Every other way to change them must be closed, or they drift apart. Existing tenants must be converted |
| Everything in the type version | One read less per save, but every change of a team would make a new type version, the number each ticket stores |
| One run for a ticket's whole life | Workflows have no loops, and a failed run would leave the ticket stuck |
| Access rules that limit moves | That is a deny rule, which [ADR-010](ADR-010-composable-access-rules.md) excludes, and workflows skip access rules |
| Arrows that give a right | A second place that grants access, without the checks that access rules have |
| Approval rules only on arrows | A new arrow would be open until someone remembers it |
| "The requester" on an arrow | Whoever may edit the ticket could make themselves the requester first |
| The move first, then its rule | The move is open in between |
| One route that publishes type and rule together | It writes two documents and isn't safer than the order in D13 |
| A precondition on the type publish, against the second administrator in R2 | The CTO decided that the window is too small to justify it |
| Accept `only` for a missing move | A mistyped rule would be saved without a word while the real arrow stays open |

**Dissent:** none. **Revisit this ADR** if ADR-032 changes as described above, or if one of the risk triggers occurs.

## Competitive Gate (ADR-008)

[ADR-008](ADR-008-competitive-gate.md) asks of every decision whether it makes us measurably better than Salesforce, ServiceNow or Freshworks, and whether it repeats one of their known problems. "None" is a valid pass.

**Result:** PASS
1. **Axis moved:** none.
2. **Pain points:** avoids none in the register, and risks repeating none.
3. **Measured by:** not applicable, because no claim is made.
4. **Parity:** I1 to I9 unchanged.
