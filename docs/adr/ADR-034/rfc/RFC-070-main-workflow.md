---
type: rfc
id: RFC-070
title: "One main workflow per kind of ticket: a drawing over the existing settings, with rules on its arrows"
status: REVISED (rev 1, after critique round 1)
date: 2027-01-01
issue: TICK-2007
builds_on: "ADR-032 (PROPOSED, PR #1675 at d301122d; its next revision isn't posted yet)"
reviews: "TICK-2007, round 1: Technical Architect, Security & Multi-Tenancy, Postgres & Data Modeling, UX Design Lead. Answers in section 13"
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
- **`move_guard`** = the new table with the arrow rules in force. **Limited arrow** = one that only listed teams or workflows may take. **Proof** = a number the save stores to show the database that it checked the rule.
- **Run** = one execution of a workflow. **Host application** = another company's page that shows our tickets with our script. **Old process** = an API or worker process from before this change, for example after a rollback.
- **ADR-010-A6** = rules on who may move a ticket. **ADR-024** = the workflow builder. **ADR-032** = approvals. **S81, S82** = the stories for the `action` and `rules` workflow steps. **SEC-B4** = "no change to approval rules through a host application".
- **D*n*** = a decision here, **CI-*n*** = a test, **R*n*** = a risk, **A*n*** = an assumption. **B1 to B3, U1 to U8, TA-*n*, PG-*n*** = points from the reviews.

## 1. Summary

- **The drawing is a view, not a new document.** States and arrows stay in the type version. The rules on arrows are a new part, `moves`, of the actions document, next to the approval rules. So publishing rules is one document and one transaction.
- **"Only Purchasing" stops everyone else,** on every path: edits, moves, actions, workflows, AI and apps. An arrow without such a rule works as today.
- **An administrator can build the sample in our console:** add a state, add a move, set who may make it, set its approval. Everything also works in a list, without the drawing.
- **A new move can start closed,** because its rule is published before the move itself. So it is never open by accident.
- **Nothing changes for tenants already live** until an administrator sets a rule.
- **Two arrows into one state can have different approval rules, but not in the first version.**
- **A state change gets no extra read,** because the arrow rule joins the read that ADR-032 already adds. Creates and other saves get nothing. None of this is measured.
- **What has to be accepted:** a state or a move can't be deleted, only closed. And a workflow that an arrow names can make the move for someone who may not. The drawing says so (R6).

## 2. What the code does today

Read at `main` `7147b40e`.

| Fact | Where | Why it matters |
|---|---|---|
| A ticket can only move along an arrow of the current type version. This holds for every writer, workflows included | `pipeline.go:1126` | The picture of the arrows is already true |
| Everyone who may write the ticket and its state can take any arrow | `transition.go`, `DecideTransition`; A6-4, A6-5 | "Purchasing" on an arrow would be false today |
| Workflows skip the access rules | `pipeline.go:136`, `Source.system` | An access rule can't limit an arrow for a workflow |
| A type version with a state that no arrow reaches is refused, and so is one whose state field doesn't list exactly the states | `metadata/compile.go:731`, `:814` | A state can't be added without a move into it |
| No console screen can add a state or a move | `admin/model.ts:29`, `TypeView.tsx:88` | The sample can't be built without the API |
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
| Weakness | A new box and its rule are two publishes (D13 makes the order safe) | Largest change; a converter that can be wrong about access | Every change of a team makes a new type version, the number each ticket stores. ADR-019-A2 and ADR-032 turned that down for their rules |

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
| Only these may take it | Yes | That the check ran, not its result | |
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
| No approval on one arrow | A column `approval` on `move_guard`, and a new version of the trigger's function. Neither is in the first version. I ran this case: section 8 |
| A condition | The save code checks it on the stored ticket, and refuses a save that changes other fields together with the state |

**One hole must be closed before conditions ship.** Someone sets the amount to 400, moves the ticket to Approved, then sets it to 10,000. Nothing stops the last step. **ADR-032 has the same gap after a real approval:** its request is closed by then, and I found no text about later edits. Today an administrator can prevent it with access rules, by leaving `amount` out of what may be written in the state Approved (ADR-010-A7). The CTO decided that ADR-032 records the risk and that its publish check warns when they haven't. **Before conditions ship, two things must be closed:** this hole, and the race in section 5 (a rule that changes during a save).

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
| Ordinary edit that changes the state | The same check in `Pipeline.update` |
| Named action | Saves through the pipeline, as the person |
| Workflow step | Refused unless the arrow names that workflow. The step leaves by `on_rejected`; without that way out the run fails with a fixed code |
| Other system sources (`rule`, `function`, `system`) without a run | Refused. None of them changes a state today (TA-1) |
| AI step acting alone | **Refused.** Ticket text from a customer can steer an AI, and naming a workflow doesn't tell the administrator that. Later an arrow may name AI explicitly |
| AI suggestion that a person accepted | That person must be on the list |
| Installed app | In no team (ADR-025 D1), so refused |
| Last approval (ADR-032 D3) | **The person who asked** must still be on the list, never the last approver. For a request by a workflow, the workflow of its `workflow_ref_id` must be |
| Customer, requester | Refused, unless they are in a listed team. "The requester" can't be listed in the first version (B1): whoever may edit the ticket could make themselves the requester first |
| Tenant administrator | **No exception.** They can change the rule, and that is logged |
| Filling in new default values (ADR-009) | Never changes the state |
| Create | Starts in the first state, so it takes no arrow |
| Old process | Refused by the database |

**Where the check goes (TA-6).** In `Pipeline.update`, after `changeCategory` and outside both branches for `Transition`, as the last check on rights. `move_not_allowed` is the answer only if every other check said yes; otherwise it is the ordinary 403. So `DecideTransition` returns a reason, not only yes or no.

**How a workflow is recognised.** The save knows its run (`Command.WorkflowRef`). It reads `workflow_ref` by primary key `(tenant_id, outbox_id)` and requires the same ticket, no `closed_at`, and a `definition_id` that the arrow names. An empty `definition_id` is refused. This also works for a run that an edit woke, and for a retry. Only a workflow's save on a limited arrow needs it.

**What a refusal looks like in a workflow (TA-3).** The new `ErrMoveNotAllowed` is added to `refusedChange` and `mapError` in `recordports.go`. Otherwise the step would repeat until its retries run out.

**A rule that changes during a save.** A save that read the old rule may still finish under it, also if the new rule is stricter and was committed a moment earlier. Postgres reproduced this. We accept it for the first version, because the window is one save. Two cases are stricter: an arrow that was **closed** meanwhile is refused, and a save that found **no** rule is repeated when a first rule appears.

### What can still get around a limit, and where we say so

| Way | What the administrator sees |
|---|---|
| A named workflow makes the move, started or woken by someone who isn't on the list | On the arrow and in the check: "Only Purchasing, or the workflow *Purchase intake*, which starts when anyone edits the ticket" (R6) |
| Another open arrow leads into the same state | The check warns `limited_state_other_way`, and so does **Add a move** |
| A new version of a named workflow does more than before | Publishing that workflow shows: "This workflow may make the move …, which others may not" |

### Tenants already live

- **On release nothing changes.** No record type has `moves`, so every arrow reads "Anyone who may edit this ticket".
- **When an administrator limits an arrow,** it holds at once for all tickets of that type. Before publishing, the check lists what would be refused: workflows and actions that set the target state, and access rules that let the requester reopen or cancel. It can't list each person. Each change is shown as a sentence, with its warnings below (D9).
- **Open approval requests** on that arrow stay. They are checked at the last approval.

## 6. Decisions

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · a view** | The drawing is put together from the current type version, `move_guard`, `approvals` and the published workflows of that type. It isn't stored. It shows `move_guard`, not the document, because that is what the save and the database enforce | A fifth place that disagrees. A drawing that hides a limit still in force |
| **D2 · `moves`** | New part of the actions document: one entry per arrow, with either `only` or `closed`. `only` lists teams and workflows of this type. Refused with 422: an unknown team or workflow (another tenant's gets the same answer), an empty `only`, an arrow from a state to itself. An entry for a move that doesn't exist **yet** is allowed and shown as "Not added yet" (D13) | Rules that do nothing |
| **D3 · `move_guard`** | New table, one row per arrow with a rule, written in the publish transaction. The table is below. The save reads this small row, in the same statement as `approval_guard`, not the document, which can be 256 KiB | A slower save |
| **D4 · proof for the database** | New nullable column `records.move_checked_version`. The save writes the ticket's new version into it, in the same `UPDATE`, **only if it read a rule**. The deciding code passes it to `store.Update` and `UpdateCategory` as a parameter; no caller can set it. On a guarded arrow the trigger requires `NEW.version = OLD.version + 1` and the proof equal to `NEW.version`. A closed arrow is always refused | An old process that lets a move through. A proof used twice |
| **D5 · one trigger function** | ADR-032's function also does this check, with the tenant check first. Its two errors have their own SQLSTATE: **closed** becomes 403 `move_not_allowed`; **not checked** becomes `ErrRetryable`, so the repeat reads the new rule | Refusing someone who is on the list, because a rule appeared during their save |
| **D6 · close, don't delete** | Closing an arrow stops it for everyone. The arrow stays in the type version. A state is retired by closing every arrow into it. Tickets in it stay and can leave | Tickets in a state that no longer exists |
| **D7 · start on arrival** | New start event `record.entered_state` with a `state`. The save compares the state before and after; a create counts as arriving in the first state. It starts **at most once per arrival and chain of causes** (I9). Details below | A second run each time someone edits a waiting ticket |
| **D8 · automatic steps** | Shown on a box: workflows that start on arrival there. Shown on an arrow: "Can move by itself", for workflows that set its target state and may take it. Everything else is in a list under the drawing: "Other workflows for this ticket: 4" | An unreadable drawing. Workflows that nobody sees |
| **D9 · edited in place, in the drawing or in a list** | **Everything in the drawing can also be read and done in a list of moves, grouped by state (U2).** The list works by keyboard and screen reader. It is the view below 1024 px and for types too large to draw. Check is `PUT …/actions?dry_run=true`, publish is the same route with `If-Match`. The check shows each change as a sentence: "Only Purchasing can move tickets from Not approved to Being checked". No stored draft | A rule that only a mouse can set. Half a publish |
| **D10 · host applications** | Through a host application: 403, nothing written. Compared with `move_guard`, not with the previous document. The list is below | A stolen host-page token that gets around a limit (B2) |
| **D11 · who may read it** | Two routes, both 403 through a host application: `GET /entity-types/{key}/flow` for administrators and auditors, and `GET /records/{entity}/{id}/flow` for staff who can read the ticket. Section 7 | Opening the whole actions document to auditors |
| **D12 · the builder's approval step only shows the rule** | It links to the arrow. This replaces ADR-032's D13 and D14, and `workflow_drafts.approvals` isn't needed | One rule with two editors |
| **D13 · add a state, add a move** | Two forms. Each publishes a new type version. Details below | A sample nobody can build (U1) |
| **D14 · missing isn't empty** | If the type has rows in `move_guard` and the document has no `moves`: 422 `moves_missing`, nothing written. Removing all limits takes `"moves": []` | A rollback or an outdated client that removes every limit (B3) |

### Adding a state or a move (D13)

**Add a state** asks for its name and for at least one move into it, because the type refuses a state that nothing reaches. It adds the state to the model and to the state field's list. The key is made from the name: "Waiting for approval" becomes `waiting_for_approval`. **Add a move** asks for the two states and, if wanted, a label such as "Reopen".

**Both ask "Who can make this move?"**

| Answer | What happens |
|---|---|
| **Nobody yet** (preselected) | The move starts closed |
| Only these teams or workflows | The move starts limited |
| Anyone who may edit the ticket | No rule. This is today's behaviour |

**The rule is published first, then the move.** So there is no moment when the move exists without its rule:

```mermaid
sequenceDiagram
  participant A as Administrator
  participant C as Console
  participant S as nava-core
  A->>C: Add a move, Nobody yet
  C->>S: publish the actions document with the rule
  Note over S: the move doesn't exist, so nothing changes yet
  C->>S: publish the type version with the move, If-Match
  Note over S: the move exists and is closed
  A->>C: later, set teams and approval, publish once
```

- **If the second publish fails** or the tab closes, a rule for a move that doesn't exist is left. It does nothing. The list shows "Not added yet", with **Add** and **Remove**.
- **Why "Nobody yet" comes first:** an approval rule can't name a state that doesn't exist yet (ADR-019-A3, A3-4). A new state "Approved" would otherwise be open until its approval rule is published. Opening the move and setting its approval is then one publish.
- **Why not one transaction for both:** it would need a route that writes two documents, and it isn't safer than this order.
- **Before publishing, the form says:** "You can't delete a state or a move later. You can only close moves." It warns if the move is a new way into a state with a limited arrow. It also says what doesn't know the new state yet: access rules that list states, and S82's lists of finished and paused states.
- **Someone who uses the API directly** can still publish a move without a rule. It is then open, as today.

**Can the forms ship with part 1? Yes.** They need only the publish route that exists. In part 1 there are no rules, so every move is open, as all moves are today. The form leaves the question out and says: "Anyone who may edit the ticket can make this move as soon as you publish. You can't delete it. Limits come later." **The catch:** a mistaken move can't be closed until part 2 ships (R7).

### The table (D3)

```sql
move_guard (
  tenant_id, entity_definition_id, from_state, to_state,   -- primary key, in this order
  closed        boolean NOT NULL,
  group_ids     uuid[]  NOT NULL DEFAULT '{}',
  workflow_ids  uuid[]  NOT NULL DEFAULT '{}',             -- workflow_definitions ids
  FOREIGN KEY (tenant_id, entity_definition_id) REFERENCES entity_definitions (tenant_id, id),
  CHECK (from_state <> to_state),
  CHECK (closed = (cardinality(group_ids) + cardinality(workflow_ids) = 0))
)
```

- **Rights:** forced row security, with `WITH CHECK` on writes. `nava_app`: read, insert, delete, **no update**. `nava_worker`: read.
- **Publishing** turns workflow keys into ids, then deletes and inserts only the rows that changed.
- **A deleted team** stays in the list as an unknown id. It matches nobody, so the arrow stays limited.
- **Migrations, in this order:** the table; then the column, together with the audit check (`db/grants.yaml`, `audited_columns`, and `records_audit_commit_check` recreated, as `20261211070200` did); then the function. Adding the column rewrites nothing. It locks `records` briefly, at most the 5 s `lock_timeout` while it waits.
- **Going back:** function first, then the column. **Refused while `move_guard` has rows,** because every limit would disappear silently.

### What a host application may not do (D10)

| Request | Refused if |
|---|---|
| `PUT …/actions`, also with `dry_run` | It changes `moves`, compared with the rows in `move_guard` |
| The same | It adds a `start_workflow` for a workflow that an arrow names. I added this to Security's list: it would let more people start that workflow |
| Publish a workflow, by either route, or switch it on | A row in `move_guard` names it |
| Publish a type version | It adds a move, and the type has any row in `move_guard` |

`move_guard` is read after the type's row is locked. Everything else stays as today, also switching a workflow off. Our API has no route that changes who is in a team, so there is nothing to close there.

### Start on arrival (D7)

- **Exactly once isn't promised.** If a ticket comes back to a state by automatic moves only, all in one chain, the second start is suppressed and logged as `cascade_cycle`. In the sample a person sends the ticket back, which begins a new chain. The check warns `arrival_loop` when a box with a workflow on arrival lies on a circle of arrows that can all move by themselves.
- **Where it changes:** the start query and `createTriggeredSQL` in `eventsink.go`, and the check constraint on `trigger_on`. No extra round trip.
- **Two releases:** the first teaches every process the event while publish refuses it; the second lets publish accept it. **After a rollback to before the first, arrivals start nothing, and nothing is logged.** This goes into the rollback instructions.
- **A late start:** a run can begin after the ticket has left the state. `request_approval` must then refuse; that is passed on to ADR-032. Other steps don't get a general check: a workflow that needs one starts with a condition on the state (R3).

### What the drawing says

| Case | Text |
|---|---|
| State | Its key as words: "Waiting for approval". Names in several languages come later |
| Arrow | Its `label`, if it has one |
| Arrow with rules, in this order | "Closed", "Needs approval", "Only …", "Can move by itself". The words carry the meaning; line style only supports them |
| Arrow without a rule | No text. The key says: "No label: anyone who may edit the ticket". The full sentence shows when it is selected |
| Refused, limited | "You can't make this move. Your administrator limits who can." |
| Refused, closed | "This move is closed for everyone." |

**Unpublished changes:** a warning when closing the tab and when moving to another page. After a 412, the person's changes stay on screen, beside what was published meanwhile. "Ask for approval on arrival" opens in a new tab.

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
  T -->|"closed or not approved"| Z["Refused, nothing saved"]
  T -->|"not checked"| S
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
| State change | One read, and the trigger's lookup | One more table in the same read; one more lookup by primary key in the trigger. On an arrow with a rule also 8 bytes in the same `UPDATE` |
| State change by a workflow on a limited arrow | The same | One more lookup by primary key, in `workflow_ref` |

Postgres saw the combined read use both primary keys, with 40,003 rows. Teams are already on the caller (`identity.Principal.Groups`). **None of this is measured,** and the nearest number is from a create: 1.4 to 1.7 ms for one small statement (`docs/quality/acl-perf-800k.md`). The choice between A, B and C doesn't depend on a number, so **no `Design spike` is needed**. The build task times a state change before and after; that run needs a CPU slot from the owner.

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
| A document published by an old process | It can't contain `moves`. The rows in `move_guard` stay, so arrows remain limited, and the drawing still shows it. The next publish must say what to do with them (D14) |
| A worker from before this change, after a rollback | Its step on a limited arrow is refused by the database and repeats until the new version is back or its retries run out. It doesn't leave by `on_rejected` (R8) |

### 6. Who sees what

| Reader | Sees |
|---|---|
| Tenant administrator, auditor | The type's drawing: states, moves, `moves` with team names, `approvals`, workflow names. Not the rest of the actions document |
| Staff who can read the ticket | Boxes, open arrows, the current place. For arrows from there: "You can make this move" or "You can't make this move", and "Needs approval". **"Someone else must make this move" only for people who could make it without the limit.** No team names |
| Staff from whom the state is hidden on this ticket, also by a hidden category | 200 with no states, no arrows and no current place |
| Requester and customer | Nothing new. They keep the state and the moves offered to them |
| Widget, host application | Not in the first version: 403 |

- State names and arrows are no secret: any user of the tenant can already read the type (`getEntityType`).
- Approval progress on the ticket follows ADR-032's card, not the drawing.
- **Place:** on the record type it replaces the read-only States tab and is called **States and moves**. On the ticket, a button **See all states** opens it, centred on the current state.
- **The state menu, Resolve and its Undo** must use `GET …/transitions` instead of all arrows. Undo is offered only if the way back is allowed. This ships with the first rule.

### 7. Order

| Part | What people get | Needs |
|---|---|---|
| **1 · see and build** | Both drawings and the list of moves, read only. **Add a state** and **Add a move.** Approvals appear once ADR-032 is built | Stitch screens. No table, no engine change |
| **2 · set rules** | `only`, `closed`, approvals on arrows, start on arrival, "Who can make this move?" in the forms. Two releases: first every process understands it while publish refuses it, then publish accepts it | ADR-032's gate, which creates the trigger function; S82, which changes the same document |
| **3 · draw and refine** | Draw boxes and arrows by hand; own approval rule per arrow; conditions | Part 2, and the two open points in section 4 |

**First version = parts 1 and 2.** Part 1 can ship alone.

| Work | Must change |
|---|---|
| S81 | Nothing. Its steps save through the pipeline |
| S82 | Any screen that sends the whole actions document must keep parts it doesn't know |
| Builder (S87, built) | `lines.ts`: lines that go back run straight through boxes today (section 8) |
| ADR-032 | See A1 to A4 |
| Design | One Stitch task for the UX Design Lead once the ADR is accepted: both views, the list, the rule panel, the two forms, the check, and the empty, error, conflict and no-access states |

**Not in the first version:** drawing by hand, renaming states or giving them names in several languages, "the requester" or AI on an arrow, conditions, approval rules per arrow, a stored draft, the drawing for customers or in the widget, the path a ticket took, one drawing for several record types. `docs/future-enhancements/README.md` exists only in PR #1679. Its one entry, RFC-068 (one workflow for several types), stays parked: none of its triggers is met.

## 8. Evidence and assumptions

**Tried** on PostgreSQL 16.10 with simplified tables and row security (`rfc-070-arrow-guard.sql`, `…-output.txt`). All 11 cases gave the expected result:

- An old process is refused on a limited arrow, also after an earlier checked move.
- A closed arrow is refused even with a proof.
- An arrow that may skip approval works, while the other arrow into the same state still needs it.
- Saves that keep the state, and arrows without a rule, aren't affected.

It shows the guard's logic. It doesn't test the real pipeline, two sessions at once, or speed.

**By the reviewers**

| Who | What | Result |
|---|---|---|
| Postgres | All 222 migrations, then the column, table and trigger; single saves and two sessions, 20,000 tickets | The column rewrites nothing. The proof could be used twice without a new version: fixed in D4. A closed arrow holds at once. The `approval` rule of ADR-032 wasn't in that trigger |
| UX | The real layout code (`lines.ts`, dagre 3.1.5) on the sample and on ten states | No crash, no overlapping boxes, the same positions twice. **All 6 backward lines ran through boxes,** because `routes()` plans only downward lines. With a rough fix 5 of 6 were clean. Acceptance: no line crosses a box and every label is on its line, for both examples |

**Not run:** the rule-first order in D13, and anything in the real pipeline or in Temporal. `rfc-070-arrow-guard.sql` still shows rev 0's table; the table above replaces it.

| # | I rely on | If it's wrong |
|---|---|---|
| **A1** | ADR-032 keeps one rule per state, the gate and the trigger | D3 and D5 change |
| **A2** | A request is dead once the ticket leaves the state it was asked in | The list of dead requests in RFC-066 D7 doesn't include this case. A ticket sent back from Waiting by hand keeps its open request, so on its next visit the new run can't ask and leaves by `on_error`. **ADR-032 should add it** |
| **A3** | A run whose request was replaced by another run leaves by `on_error`, never by `on_timeout` | The first visit's run could move the second visit to "Not approved" |
| **A4** | ADR-032's revision drops D13 and D14. D15, approvals on the run page, comes with part 2 | Two editors for one rule |

## 9. Invariants

| | Result |
|---|---|
| **I1, I3** tenant wall, least rights | `move_guard` has the tenant in its key and its foreign key, and forced row security. Rights: section 6. It joins tenant removal (ADR-022) |
| **I4, I7** one write path, safe to repeat | The check is in the pipeline. No new write path |
| **I5** one authorization layer | Security confirmed it: the limit can only refuse, one function decides for the list and for every write, and reading doesn't change. Condition: `move_not_allowed` only if every other check said yes |
| **I6, I9** workflows, chains | The new start event goes through the outbox like the others. Loops without a person still stop |
| **I8** contracts, AI | AI can't publish the actions document (ADR-019-A3) |
| **I2** | Not touched |

## 10. Tests

| # | Test | It catches |
|---|---|---|
| **CI-1** | Each row of the path table in section 5, allowed and refused, `rule`, `function` and `system` included. A refusal writes no ticket, audit or outbox row. **A workflow step on a closed arrow takes `on_rejected` on the first attempt.** A named workflow makes the move after an edit woke it, and after a retry | A path around the arrow. A step that repeats |
| **CI-2** | `GET …/transitions` and `POST` agree for 1,000 random rules and callers. Someone without write rights gets the ordinary 403 | A move offered and refused. A limit revealed |
| **CI-3** | An `UPDATE` as today's code sends it, on a limited and a closed arrow, as both database roles. A state change without a new version, right after a checked move | A rolled-back process. A proof used twice |
| **CI-4** | The sample from start to end, with the loop twice. The second visit asks again, and the first visit's run doesn't move the ticket | A2, A3 |
| **CI-5** | Three edits in Waiting start no second run. A create starts the workflow of the first state. A second arrival in one chain is logged as suppressed | D7 |
| **CI-6** | **Through a host application:** each row of the D10 table gives 403 and writes nothing (B2). An error after the document is written leaves no row in `move_guard`. A first rule published during a save: someone on the list gets through on the repeat, someone else gets 403 | SEC-B4, half a publish |
| **CI-7** | Both `…/flow` routes for each reader in question 6, through a host application (403), and for another tenant (404). No team name for staff, no hidden state | Leaks |
| **CI-8** | A type without `moves` gives the same answers as before, for all existing move tests | A change for live tenants |
| **CI-9** | The opener is off the list and the approver on it: refused, nothing written. The other way round: moved. The opener leaves the team before the last approval: refused | A limit that approval gets around |
| **CI-10** | Tenant A can't read or change tenant B's `move_guard`. A team or workflow of tenant B in tenant A's `only` gives the same 422 as an unknown one | Isolation |
| **CI-11** | An old process publishes a document without `moves`; a new one then publishes one without `moves`: 422, the rows are still there, also through a host application. With `"moves": []` they go | B3 |
| **CI-12** | `only` with "requester": 422. Changing the requester of a ticket opens no arrow | B1 |
| **CI-13** | Add a move with "Nobody yet": at no point between the two publishes, and after stopping in between, can anyone make it. Add a state without a move into it: the form doesn't allow it | U1, D13 |
| **CI-14** | The sample's states, moves and rules are built with the keyboard alone, in the list | U2 |
| **Migration** | Going back with rows in `move_guard` is refused | Limits lost silently |

**API:** `GET /entity-types/{key}/flow` and `GET /records/{entity}/{id}/flow`: 200, 403, 404. `PUT …/actions`: 200, 403, 412, 422 with a pointer into `/moves`, and 422 `moves_missing`. Workflow publish and switch, and type publish: new 403 through a host application. `PATCH`, `POST …/transitions`, `POST …/actions/{key}`: new 403 `move_not_allowed`. The full list goes into the ADR.

## 11. Risks

| # | Residual | Owner | Revisit when |
|---|---|---|---|
| **R1** | A wrong rule can stop a whole type, for example an arrow limited to a team nobody is in. The check warns; an administrator can undo it at once | UX Design Lead | It happens once |
| **R2** | An administrator can limit an arrow, or lift the limit, alone. It is logged. Same as ADR-032 R1 | Security & Multi-Tenancy Reviewer | A tenant needs separation from its own administrators |
| **R3** | A run from an earlier visit isn't stopped when the ticket leaves the state. After a return it finds "still Ordered" and can act too early | Solution Architect | The first tenant reports it, or part 3 |
| **R4** | The database knows that the check ran, not that it was right. Wrong new code could let a move through; CI-1 covers that | Technical Architect | A second writer appears beside the pipeline |
| **R5** | Limits aren't measured: a type with 50 states may be unreadable | UX Design Lead | A tenant passes 20 states |
| **R6** | A workflow named on an arrow makes the move for someone who may not, if they can start or wake it. The arrow and the check say so. **Medium** | Security & Multi-Tenancy Reviewer | AI or an app can start such a workflow |
| **R7** | In part 1, a move added by mistake can't be closed until part 2. It is then open to everyone who may edit | Solution Architect | Part 2 is later than one release after part 1 |
| **R8** | After a rollback, old workers repeat steps on limited arrows instead of leaving by `on_rejected`, and arrivals start nothing | Technical Architect | A rollback lasts longer than the steps' retries |
| **R9** | A save that read the old rule may finish after a stricter one is published | Postgres & Data Modeling Specialist | Before conditions ship |

## 12. Open questions

None for the owner. Q1 to Q8 of rev 0 are answered in section 13.

## 13. Response, round 1

**Blocking: all five accepted.**

| # | Resolved by |
|---|---|
| **B1** requester can be changed first | "The requester" is out of `only` (D2, path table, CI-12) |
| **B2** host application gets around a limit | D10's table, with one case more than Security asked for (CI-6) |
| **B3** a document without `moves` removes limits | D14, and the comparison with `move_guard` in D10. The drawing reads `move_guard` too (D1, CI-11) |
| **U1** states can't be added in the console | D13, in part 1. A state needs a move into it, which the review didn't mention: the type refuses it otherwise (CI-13) |
| **U2** rules only by clicking an arrow | The list in D9, from part 1 on (CI-14) |

**The CTO's two questions**
- **The time between two publishes:** there is none. The rule is published first, and "Nobody yet" is preselected.
- **Forms in part 1:** yes, with the warning in D13 and the risk R7.

**Not blocking**

| Point | Answer |
|---|---|
| TA-1, 3, 5, 6, 7, 8, 9 | Accepted: path table, section 5, D4, D7, CI-1, CI-3, CI-5 |
| TA-2 (which workflow) | Ids in `move_guard`: accepted. Lookup through `workflow_ref` instead of `cascade_start`, as the CTO decided |
| TA-4 (rule changed during a save) | Accepted for now: text corrected, R9 |
| TA Q5 (one 403) | Replaced by Postgres's split (D5) |
| TA-10 (late start) | For `request_approval`, passed to ADR-032. **Not done for other steps:** carrying the arrival into every run changes its start data, and a condition on the state does the same job |
| Security Q1 to Q3, opener rule, two warnings, `/flow` points, tenant points | Accepted: sections 5 to 7, CI-2, CI-7, CI-9, CI-10, R6 |
| PG-1 to PG-7 | Accepted: D2 to D5, the table, the migrations, CI-3, CI-6 |
| UX Q6, Q7, loops, U3 to U8 | Accepted: "What the drawing says", question 6, section 8 |
| Q8 | The CTO decided: a risk and a warning in ADR-032 |

**Left out:** nothing except the general part of TA-10.
