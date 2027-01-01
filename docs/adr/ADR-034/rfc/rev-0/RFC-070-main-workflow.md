---
type: rfc
id: RFC-070
title: "One main workflow per kind of ticket: a drawing over the existing settings, with rules on its arrows"
status: DRAFT (rev 0)
date: 2027-01-01
issue: TICK-2007
builds_on: "ADR-032 (PROPOSED, PR #1675 at d301122d; its next revision isn't posted yet)"
would_amend: "ADR-010-A6 (A6-4, A6-5); ADR-019 D10; ADR-019-A3 (A3-2, A3-4); ADR-024 (D2, where the canvas is used); ADR-032 (D13, D14)"
---

# RFC-070: one main workflow per kind of ticket

> **Invariants source.** The project description is empty, so that check is **incomplete**. I checked against I1 to I9 in ADR-001 instead (section 9).
>
> **Number.** RFC-068 and RFC-069 are used on open branches. I assumed 070 is free.

**What changes:** an administrator sees and sets a ticket's states, the moves between them, who may make each move, and which moves need approval, in one drawing. Each ticket shows the same drawing with its current place marked.
**Why:** today this is spread over four settings, and nobody can see the whole.
**What you'll see when it's done:** you open "Purchase request" and see its boxes and arrows. You click the arrow from "Not approved" to "Being checked", choose "Only Purchasing", and publish. From then on, someone outside Purchasing who tries that move is refused, also when they edit the ticket directly.

**Codes used below**
- **Box** = a state. **Arrow** = an allowed move from one state to another. **Drawing** = the picture of both, one per record type. **Record type** = a kind of ticket.
- **Type version** = the published description of a record type: fields, states and arrows (`entity_definition_versions`). **Access rules** = who may read and write (`acl_versions`, ADR-010). **Actions document** = one JSON document per record type with its named actions, routing rules and, with ADR-032, approval rules (`entity_action_versions`, ADR-019-A3).
- **Pipeline** = `internal/records/pipeline`, the one piece of code that saves tickets. **Gate** = ADR-032's check in it that a guarded state needs an approval. **Trigger** = PostgreSQL code that runs on a change; where a workflow's start is meant, I write "start event".
- **Run** = one execution of a workflow. **Host application** = another company's page that shows our tickets with our script. **Old process** = an API or worker process from before this change, for example after a rollback.
- **ADR-010-A6** = rules on who may move a ticket. **ADR-024** = the workflow builder. **ADR-032** = approvals. **S81, S82** = the stories for the `action` and `rules` workflow steps. **SEC-B4** = "no change to approval rules through a host application".
- **D*n*** = a decision here, **CI-*n*** = a test, **R*n*** = a risk, **A*n*** = an assumption.

## 1. Summary

- **The drawing is a view, not a new document.** States and arrows stay in the type version. The rules on arrows are a new part, `moves`, of the actions document, next to the approval rules. So publishing rules is one document and one transaction.
- **"Only Purchasing" stops everyone else,** on every path: edits, moves, actions, workflows, AI and apps. An arrow without such a rule works as today, and the drawing says so: "Anyone who may edit this ticket".
- **Nothing changes for tenants already live** until an administrator sets a rule.
- **Two arrows into one state can have different approval rules, but not in the first version.** The state's rule holds for every arrow unless an arrow says otherwise. This needs no change to ADR-032's tables.
- **A state change gets no extra read,** because the arrow rule joins the read that ADR-032 already adds. Creates and other saves get nothing.
- **What has to be accepted:** the first version can't add boxes or arrows in the drawing, and it can close an arrow but not delete it.

## 2. What the code does today

Read at `main` `7147b40e`.

| Fact | Where | Why it matters |
|---|---|---|
| A ticket can only move along an arrow of the current type version. This holds for every writer, workflows included | `pipeline.go:1126` | The picture of the arrows is already true |
| Everyone who may write the ticket and its state can take any arrow | `transition.go`, `DecideTransition`; A6-4, A6-5 | "Purchasing" on an arrow would be false today |
| Workflows skip the access rules | `pipeline.go:136`, `Source.system` | An access rule can't limit an arrow for a workflow |
| Removing a state or an arrow is refused as a breaking change | `metadata/classify.go:105` | Question 5 is smaller than it looks |
| "Record updated" starts a workflow on **every** save for which its condition holds | `eventsink.go:157` | "When the ticket arrives in this state" can't be expressed |
| A workflow starts at most once per record and chain of causes | `records/cascade`, I9 | An endless loop without a person is already stopped |
| The staff ticket screen builds its state menu from all arrows, not from the moves this person may make | `workspace/ticket/data.ts:29` | It would offer moves that are refused |

## 3. Question 1: where is the truth?

### Candidates

| | **A · view, plus rules on arrows (recommended)** | **B · new master document** | **C · everything in the type version** |
|---|---|---|---|
| Truth | Each setting stays where it is. New: `moves` in the actions document | One document. The other four are generated from it | `who` and approval on each arrow of the state model |
| Publish | One document, one transaction | Four documents in one transaction | One type version |
| Other ways to change the same thing | Unchanged | Must be closed: access rules, types, actions, workflows, onboarding, two repair commands. Otherwise they drift | Unchanged |
| Existing tenants | Have a drawing at once | Each must be converted, and some access rules have no equivalent in a drawing | Have a drawing at once |
| Added to a state change | Nothing beyond ADR-032's one read | The same | No read, because every save loads the type version already |
| Weakness | Adding a box later means two documents in one publish | Largest change; a converter that can be wrong about access | Every change of a team makes a new type version, the number each ticket stores. ADR-019-A2 and ADR-032 turned that down for their rules |

A fourth option, **one run for the ticket's whole life**, was already ruled out on this issue: workflows have no loops, and a failed run would leave the ticket stuck.

**C is cheaper per save than A.** I still choose A: with ADR-032's read in place, the difference is zero, and the approval rules already live in the actions document.

### The two cases you asked for

**Loop: Not approved → Being checked, "only Purchasing".** Lea can edit the ticket but isn't in Purchasing.

| | A | B | C |
|---|---|---|---|
| Drawing shows | "Only Purchasing" | Same | Same |
| Save code | Refuses Lea: 403 `move_not_allowed`. Lets Purchasing through, as often as they like | Same, from generated rules | Same |
| Database | Refuses any process that didn't check the arrow's rule. It doesn't know who Lea is | Same | Needs the same guard, filled at type publish |
| After the move | A new, short run starts if a workflow starts on arrival. No run has to go back | Same | Same |

**Two arrows into Approved:** "Waiting → Approved" needs Finance. "Being checked → Approved" needs nobody below 500.

| | A | B | C |
|---|---|---|---|
| First version | Both arrows show and need the state's rule | Same | Same |
| Later (section 4) | The second arrow gets its own rule | Same | Same |
| Save code | Checks the condition on the amount | Same | Same |
| Database | Knows which arrow may skip approval, and that the save code checked it. **It doesn't check the amount** | Same | Same |

So the candidates enforce the same. They differ in how many documents can disagree.

### What each layer enforces (candidate A)

| Rule on the drawing | Save code | Database | Only drawn |
|---|---|---|---|
| The arrow exists | Yes, as today | No, as today | |
| Arrow closed | Yes | **Yes, fully** | |
| Only these may take it | Yes | That the check ran | |
| Needs approval | Yes (ADR-032) | Yes (ADR-032) | |
| "On arrival: Purchase intake" | | | A link to a workflow. It can be switched off or fail; the drawing shows if it's off |
| Names and positions | | | Yes |

## 4. Question 2: two arrows, two approval rules

| Option | Result |
|---|---|
| One rule per state only | Safe, but "under 500 needs none" needs a second state, such as "Approved (small)" |
| **Rule per state; an arrow may have its own (recommended)** | A new arrow into a guarded state is guarded from the start |
| Rules only on arrows | A new arrow is open until someone remembers it. ADR-032 D2 was written against exactly this |

**First version: one rule per state.** The drawing shows it on every arrow into that state, and says so when it is edited: "This applies to all 2 arrows into Approved".

**Later, per arrow:** other approvers, or "no approval if …".

| Needed | Change |
|---|---|
| Other approvers on one arrow | None in the tables. `approval_request` already stores `from_state`, `to_state` and a copy of the rule |
| No approval on one arrow | A column `approval` on `move_guard` (D3), and a new version of the trigger's function. I ran this case: section 8 |
| A condition | The save code checks it on the stored ticket, and refuses a save that changes other fields together with the state |

**One hole must be closed before conditions ship.** Someone sets the amount to 400, moves the ticket to Approved, then sets it to 10,000. Nothing stops the last step. **ADR-032 has the same gap after a real approval:** its request is closed by then, and I found no text about later edits. Today an administrator can prevent it with access rules, by leaving `amount` out of what may be written in the state Approved (ADR-010-A7). The publish check should warn when they haven't.

## 5. Question 3: who may take an arrow

**Yes, it stops everyone else.** "Only these" is a limit on top of today's rights. It never gives a right.

### Why not an access rule

| Option | Why not |
|---|---|
| Show A6's "may move" rules on the arrow | They only add. The drawing would say "Purchasing" while everyone with edit rights can move it |
| Let A6's rules limit | That is a deny rule in the access rules, which ADR-010 excludes. And workflows skip access rules |
| Take the state field out of every write rule (possible today) | All arrows or none. Each rule must then list every other field, and a new field is forgotten |
| Let the arrow also give the right | A second document that grants access, without the checks and the second administrator that access rules have |

**Consequence:** if Purchasing can't edit the ticket, "Only Purchasing" means nobody. The check warns when no access rule could let a listed team make the move. It can't prove the opposite, because access also depends on the ticket.

### How it holds on every path

| Path | What decides |
|---|---|
| Move button, `POST …/transitions`, and its list | `DecideTransition`, extended. One function for both, so the list never offers a refused move |
| Ordinary edit that changes the state | The same check in `Pipeline.update`, after the check on write rights. So only someone who may edit learns about the rule |
| Named action | Saves through the pipeline |
| Workflow step | Refused unless the arrow names that workflow. The step leaves by `on_rejected`; without that way out the run fails with a fixed code |
| AI step acting alone | Counts as its workflow |
| AI suggestion that a person accepted | That person must be on the list |
| Installed app | In no team (ADR-025 D1), so refused on a limited arrow |
| Last approval (ADR-032 D3) | The person who asked must still be on the list. For a request by a workflow, that workflow must be |
| Customer, requester | Refused unless "the requester" is on the list |
| Tenant administrator | **No exception.** They can change the rule, and that is logged |
| Filling in new default values (ADR-009) | Never changes the state |
| Create | Starts in the first state, so it takes no arrow |
| Old process | Refused by the database |

**A move saved just before a new rule is committed counts as made before it,** as for actions (ADR-019-A3).

### Tenants already live

- **On release nothing changes.** No record type has `moves`, so every arrow reads "Anyone who may edit this ticket".
- **When an administrator limits an arrow,** it holds at once for all tickets of that type. Before publishing, the check lists what would be refused: workflows and actions that set the target state, and access rules that let the requester reopen or cancel. It can't list each person.
- **Open approval requests** on that arrow stay. They are checked at the last approval.

## 6. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · a view** | The drawing is put together from the current type version, `moves`, `approvals` and the published workflows of that type. It isn't stored | A fifth place that disagrees |
| **D2 · `moves`** | New part of the actions document: one entry per arrow, with either `only` or `closed`. `only` lists teams, "the requester" and workflows of this type. Publish refuses an unknown arrow, team or workflow, and an empty `only` | Rules on arrows that don't exist |
| **D3 · `move_guard`** | New table, one row per arrow with a rule, written in the publish transaction. The save reads this small row, in the same statement as `approval_guard`, not the document, which can be 256 KiB | A slower save |
| **D4 · proof for the database** | New nullable column `records.move_checked_version`. The save writes the ticket's new version into it, in the same `UPDATE`, if it checked a rule. The trigger refuses a guarded arrow when it isn't equal to the new version, and a closed arrow always | An old process that lets a move through. A proof can't be reused, because the version never repeats |
| **D5 · one trigger function** | ADR-032's function also does this check. It keeps its tenant check first | Two triggers whose order matters |
| **D6 · close, don't delete** | Closing an arrow stops it for everyone. The arrow stays in the type version. A state is retired by closing every arrow into it. Tickets in it stay and can leave | Tickets in a state that no longer exists |
| **D7 · start on arrival** | New start event `record.entered_state` with a `state`. It starts when a save changes the state to that one, or a create begins in it | A second run each time someone edits a waiting ticket |
| **D8 · automatic steps** | Shown on a box: workflows that start on arrival there. Shown on an arrow as "can also move by itself": workflows that set its target state, and may take it. Everything else is in a list under the drawing: "Other workflows for this ticket: 4" | An unreadable drawing. Workflows that nobody sees |
| **D9 · edited in place, published at once** | A click on an arrow edits `moves` and `approvals`. Check is `PUT …/actions?dry_run=true`, publish is the same route with `If-Match`. No stored draft in the first version | Half a publish. Another table |
| **D10 · host applications** | Any change to `moves` through a host application: 403, nothing written, also for `dry_run` | SEC-B4 on a new part |
| **D11 · on the ticket** | `GET /records/{entity}/{id}/flow`, for staff who can read the ticket, in our console only | Section 7 |
| **D12 · the builder's approval step only shows the rule** | It links to the arrow. This replaces ADR-032's D13 and D14: the rule is edited in one place, so no rule waits in a workflow's draft, and `workflow_drafts.approvals` isn't needed | One rule with two editors |

```json
"moves": [
  { "from": "not_approved", "to": "being_checked", "only": { "groups": ["<Purchasing>"] } },
  { "from": "new", "to": "being_checked", "only": { "workflows": ["purchase_intake"] } },
  { "from": "new", "to": "closed", "closed": true }
]
```

```mermaid
flowchart TB
  P["Person, action, workflow, AI or app"] --> S["Pipeline: may they write? does the arrow exist?"]
  S --> R["One read: rule for this arrow, rule for this state"]
  R -->|"closed, or not on the list"| X["403 move_not_allowed"]
  R -->|"needs approval"| Y["409 approval_required"]
  R -->|"allowed"| U["Save, with the proof"]
  U --> T["Trigger: closed? checked? approved?"]
  T -->|"no"| Z["Refused, nothing saved"]
  T -->|"yes"| OK["Ticket moved"]
```

### The sample, piece by piece

| In the sample | How it works |
|---|---|
| New → Being checked by itself, and assign Purchasing | A workflow that starts on arrival in New. It sets team and state |
| Being checked → Waiting, by Purchasing | `only`: Purchasing |
| Arriving in Waiting asks for approval | A short workflow, started on arrival, with ADR-032's `request_approval` step |
| Waiting → Approved | The last approval moves it (ADR-032 D3) |
| Refused, or 7 days passed → Not approved | The same workflow's ways out `on_rejected` and `on_timeout` set the state |
| Not approved → Being checked, again and again | `only`: Purchasing. Each new arrival in Waiting starts a new short run |
| 14 days in Ordered: raise the priority | A workflow started on arrival: wait, check that the state is still Ordered, set the priority (R3) |

The drawing offers "Ask for approval on arrival" on a box. It opens a prefilled workflow in the builder. After that it is an ordinary workflow and isn't generated again.

### Cost of a save

| Save | ADR-032 | This adds |
|---|---|---|
| Create | Nothing | Nothing |
| Save that keeps the state | Nothing | Nothing |
| State change | One read, and the trigger's lookup | One more table in the same read; one more lookup by primary key in the trigger; 8 bytes in the same `UPDATE` |
| State change by a workflow on a limited arrow | The same | The workflow's key, joined into that read |

Teams are already on the caller (`identity.Principal.Groups`). **None of this is measured,** and the nearest number is from a create: 1.4 to 1.7 ms for one small statement (`docs/quality/acl-perf-800k.md`). The choice between A, B and C doesn't depend on a number, so **no `Design spike` is needed**. ADR-032's gate task already measures a state change before and after. This one repeats that.

## 7. Questions 4 to 7

### 4. Automatic steps
D7 and D8. A box shows at most three names, then "+2 more". A step inside a workflow is never drawn here; a click opens the workflow.

### 5. Existing setups

| Exists today | What happens |
|---|---|
| Record types | Have a drawing at once. Positions are computed, as in the workflow builder |
| Workflows and open runs | Unchanged, until an arrow they need is limited or closed. The check names those workflows |
| A run that reaches a closed arrow | Its step is refused: `on_rejected`, or the run fails |
| Open tickets | Stay where they are. New rules apply to the next move |
| State or arrow removed | Not possible today, and not here either: D6 |
| A document published by an old process | It can't contain `moves`. The rows in `move_guard` stay, so arrows remain limited until someone publishes again |

### 6. Who sees what

| Reader | Sees |
|---|---|
| Tenant administrator, auditor | The type's drawing with teams, approvers and workflow names |
| Staff who can read the ticket | Boxes, open arrows, the current place. On arrows from there: "You can make this move", "Someone else must make this move" or "Needs approval". No team names |
| Staff from whom the state is hidden | No drawing |
| Requester and customer | Nothing new. They keep the state and the moves offered to them |
| Widget, host application | Not in the first version |

- State names and arrows are no secret: any user of the tenant can already read the type (`getEntityType`).
- Approval progress on the ticket follows ADR-032's card, not the drawing.
- The staff screen must build its state menu from `GET …/transitions`. This ships with the first rule.

### 7. Order

| Part | What people get | Needs |
|---|---|---|
| **1 · see it** | Both drawings, read only. Approvals appear once ADR-032 is built | Nothing. No table, no engine change |
| **2 · set rules** | `only`, `closed`, approvals on arrows, start on arrival. Two releases: first every process understands it while publish refuses it, then publish accepts it | ADR-032's gate; S82, which changes the same document |
| **3 · draw and refine** | Add boxes and arrows; own approval rule per arrow; conditions | Part 2, and an answer to the hole in section 4 |

**First version = parts 1 and 2.** Part 1 can ship alone.

| Work | Must change |
|---|---|
| S81 | Nothing. Its steps save through the pipeline |
| S82 | Any screen that sends the whole actions document must keep parts it doesn't know |
| Builder (S87, built) | `WorkflowCanvas` must draw loops. dagre supports cycles by its documentation; **not tried** |
| ADR-032 | See A1 to A4 |

**Not in the first version:** adding or renaming states in the drawing, arrow conditions, approval rules per arrow, a stored draft, the drawing for customers or in the widget, the path a ticket took, one drawing for several record types. `docs/future-enhancements/README.md` exists only in PR #1679. Its one entry, RFC-068 (one workflow for several types), stays parked: this design is per type and none of its triggers is met.

## 8. Evidence and assumptions

**Tried** on PostgreSQL 16.10 with simplified tables and row security (`rfc-070-arrow-guard.sql`, `…-output.txt`). All 11 cases gave the expected result:

- An old process is refused on a limited arrow, also after an earlier checked move.
- A closed arrow is refused even with a proof.
- An arrow that may skip approval works, while the other arrow into the same state still needs it.
- Saves that keep the state, and arrows without a rule, aren't affected.

It shows the guard's logic. It doesn't test the real pipeline, two sessions at once, or speed.

| # | I rely on | If it's wrong |
|---|---|---|
| **A1** | ADR-032 keeps one rule per state, the gate and the trigger | D3 and D5 change |
| **A2** | A request is dead once the ticket leaves the state it was asked in | The list of dead requests in RFC-066 D7 doesn't include this case. A ticket sent back from Waiting by hand keeps its open request, so on its next visit the new run can't ask and leaves by `on_error`. **ADR-032 should add it** |
| **A3** | A run whose request was replaced by another run leaves by `on_error`, never by `on_timeout` | The first visit's run could move the second visit to "Not approved" |
| **A4** | ADR-032's revision drops D13 and D14. D15, approvals on the run page, comes with part 2 | Two editors for one rule |

## 9. Invariants

| | Result |
|---|---|
| **I1, I3** tenant wall, least rights | `move_guard` has the tenant in its key and forced row security. `nava_app`: read, insert, delete. `nava_worker`: read. It joins tenant removal (ADR-022) |
| **I4, I7** one write path, safe to repeat | The check is in the pipeline. No new write path |
| **I5** one authorization layer | **Needs Security's view.** The limit isn't an access rule, but it uses the caller's teams. I hold that I5 stands: one function decides for the list and for every write, and it can only refuse. Reading and lists don't change |
| **I6, I9** workflows, chains | The new start event goes through the outbox like the others. Loops without a person still stop |
| **I8** contracts, AI | AI can't publish the actions document (ADR-019-A3) |
| **I2** | Not touched |

## 10. Tests

| # | Test | It catches |
|---|---|---|
| **CI-1** | Each row of the path table in section 5, allowed and refused. A refusal writes no ticket, audit or outbox row | A path around the arrow |
| **CI-2** | `GET …/transitions` and `POST` agree for 1,000 random rules and callers | A move offered and refused |
| **CI-3** | An `UPDATE` as today's code sends it, on a limited and a closed arrow, as both database roles | A rolled-back process |
| **CI-4** | The sample from start to end, with the loop twice. The second visit asks again, and the first visit's run doesn't move the ticket | A2, A3 |
| **CI-5** | Three edits in Waiting start no second run | D7 |
| **CI-6** | Publish through a host application: 403. An error after the document is written leaves no row in `move_guard` | SEC-B4, half a publish |
| **CI-7** | `…/flow` for each reader in question 6, and another tenant (404). No team name, no hidden state | Leaks |
| **CI-8** | A type without `moves` gives the same answers as before, for all existing move tests | A change for live tenants |
| **CI-9** | The opener leaves the team before the last approval: refused, nothing written | A limit that approval gets around |
| **CI-10** | Tenant A's `move_guard` can't be read or changed from tenant B | Isolation |

**API:** `GET …/flow`: 200, 403 for a customer, 404. `PUT …/actions`: 200, 403, 412, 422 with a pointer into `/moves`. `PATCH`, `POST …/transitions`, `POST …/actions/{key}`: new 403 `move_not_allowed`. The full list goes into the ADR.

## 11. Risks

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| **R1** | A wrong rule can stop a whole type, for example an arrow limited to a team nobody is in. The check warns; an administrator can undo it at once | UX Design Lead | It happens once |
| **R2** | An administrator can limit an arrow, or lift the limit, alone. It is logged. Same as ADR-032 R1 | Security & Multi-Tenancy Reviewer | A tenant needs separation from its own administrators |
| **R3** | A run from an earlier visit isn't stopped when the ticket leaves the state. After a return it finds "still Ordered" and can act too early | Solution Architect | The first tenant reports it, or part 3 |
| **R4** | The database knows that the check ran, not that it was right. Wrong new code could let a move through; CI-1 covers that | Technical Architect | A second writer appears beside the pipeline |
| **R5** | Limits aren't measured: a type with 50 states may be unreadable | UX Design Lead | A tenant passes 20 states |

## 12. Questions for the reviewers

| # | For | Question | My proposal |
|---|---|---|---|
| **Q1** | Security | Is a limit outside the access rules acceptable under I5? | Yes, because it only refuses |
| **Q2** | Security | May staff see "Someone else must make this move"? It tells them a limit exists | Yes, without the team |
| **Q3** | Security | AI acting alone counts as its workflow. Enough, or must the arrow name AI? | Enough: an administrator named the workflow |
| **Q4** | Postgres | A column on `records`, or a proof in its own row as in ADR-032? | The column: no extra statement. Please check the cost of adding it to a large table |
| **Q5** | Technical Architect | Does one trigger function for both checks hold during the two releases, with API and worker processes of different age? | Yes, as long as publish refuses `moves` in the first |
| **Q6** | UX | Is it acceptable that unpublished changes are lost when the tab closes? | Yes for the first version, with a warning on leaving |
| **Q7** | UX | Do the two drawings need separate screens, and how do loops look with ten states? | One component, two modes |
| **Q8** | CTO | Section 4's hole exists in ADR-032 too. Record it there as a risk, or close it there? | Record it, and add the publish warning there |
