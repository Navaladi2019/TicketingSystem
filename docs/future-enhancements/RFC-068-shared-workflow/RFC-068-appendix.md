# RFC-068 appendix: evidence for the shared-workflow proposal (TICK-1992)

**Status: future enhancement, decision not taken (2027-01-01).** The owner has not chosen an option. "Don't build it now" is our recommendation. The proposal is [RFC-068-shared-workflow.html](RFC-068-shared-workflow.html).

Revised after the critique round of 2027-01-01. Code read at `main` `347af55ba`; the board at `origin/TICK-1680/s88-board-and-retry` `b04344f95` (PR #1669, open).

> **Invariants source.** The project description is empty, so that check is **incomplete**. Checked against ADR-001 I1 to I9 instead.

## Q1. What each way changes

| Part | C · at publish | D · while running |
|---|---|---|
| Publish and check (`internal/workflowdefs`) | `check` and `write` (`workflowdefs.go:241`) run once per type. All of them have to share one transaction. The types are locked `FOR SHARE`, and only for `date.due` (`check.go:127`) and, once built, action and rules steps (ADR-019-A3 line 81). That can't deadlock with today's single-row lockers if the order is fixed. Inferred, not run: it needs a concurrency test if C is built. New refusal for a direct edit of a generated workflow, on `POST …/versions` and on the draft routes | One check per mapped type at publish, and again when a mapping changes |
| One type for life | Stays (`check.go:156`, `workflowdefs.go:273`) | Goes. `workflow_definitions.entity_definition_id` is one NOT NULL column (`20261113123300_workflow_definitions.sql:47`), `trigger_entity_definition_id` is one per version, and ADR-019-A3's action pin is a foreign key that contains it |
| Format (`nava.workflow/v1`) | Generated bodies unchanged. The shared body needs its own format with roles; it is never given to the engine | Roles in fields, values, `when`, the date field and policy tests |
| Engine (`internal/workflow/interp`) | None. A run is pinned to a version id (`workflow.go:52`), and step ids carry over by step key, per definition (`workflowdefs.go:293`) | `NextStep` (`activities.go:158`) and `ApplyStep` (`activities.go:301`) resolve roles. The mapping version must be pinned in the start payload or the version row, otherwise an edit changes an open run |
| Starts | None | The sink looks up versions by one type (`eventsink.go:60`); the date sweep reads one field and one type per definition (`datesweep/sweep.go:123`, `date_sweep_state`) |
| Step forms and builder | The builder reads the fields of `trigger.entity` (`BuilderPage.tsx:272`). It needs a role list instead, a mapping screen and problems per type | The same |
| Who sees what | Per generated workflow, as now. Grouped views are new | `hiddenResults` (`check.go:517`) and the run and board rules use one type's masks per definition |

**One step that takes one move on one type and three on another can't be mapped.** C then needs steps per type, which is B. D fails the same way.

**B** needs no new route: read a version or draft, change `trigger.entity` and the matched fields, then `PUT …/draft` under a new key with `If-None-Match: *`. `createDraft` (`console/src/admin/workflows/api.ts:225`) already finds a free key and repeats safely, but sends `steps: []`, so it has to accept a body. To design:
- The builder doesn't show a `when` condition and can't change the start after **Create draft**. The copy dialog therefore has to show and match both, or the copy carries a condition nobody sees.
- **Policy test (one warning for both cases).** The copy sets `policy.entity_type` to the new type, or publish refuses it (`check.go:315`). Nothing looks the policy up before the run. The warning says either that the new type has no policy of that name, so the answer is always "no" (`authz/policyref.go:109`), or that it has one, which may let in other people.
- **Secret in the source type (Security, rule 1).** The check knows only the new type's secret fields (`check.go:177`). The copy leaves out every value and condition on a field that is secret in the source type, and marks the step. Test: a secret source value never reaches the copy.
- **Hidden in the source, less hidden in the new type (rule 2).** Warn for values a step writes and for results that depend on such a field. Warn too if the new field is write-protected, because workflow writes skip access rules and masks (AR-TICK-1558-01). Test: a less hidden field gives the warning.
- **Showing everything at once.** `draft:check` gives warnings only without problems (`check.go:468`), and the check page shows only `result_hidden_for_some` (`CheckPage.tsx:311`). B has to change both.
- A workflow names its type only in `trigger` (`entity`, `when`, `field`), conditions, branch cases, `policy` and `set`. Timers, waits and ends need no change.

## Q2. What today's check finds, and what it doesn't

| Case | Found? | Where |
|---|---|---|
| `set` names a missing field | Yes, `unknown_field` | `check.go:229` |
| `when` names a missing field; the date field isn't a filterable date | Yes | `check.go:272` |
| Secret field | Yes | `check.go:177` |
| A condition or branch case names a missing field | **No** | Handbook `08-workflows.md`, "Three things it doesn't find"; probe below |
| `set` has a value the field refuses, such as an unknown state | **No** | Same |
| The state exists, but no allowed move leads there from the record's state | **No**; refused in the run as `illegal_transition` | `AllowsTransition`, `metadata/validate.go:252` |

**Probe** (throwaway Go test in package `workflowdefs`, removed afterwards). It calls `checkBody`, `checkSets`, `checkTrigger` and `checkSecretFields` against the three built-in templates. It doesn't use a database or a run. The body also has a condition on `/no_such_field`.

```text
incident  set state=in_progress  problems=[]  move new->in_progress   allowed=true
request   set state=in_progress  problems=[]  move new->in_progress   allowed=true
change    set state=in_progress  problems=[]  move draft->in_progress allowed=false
change    set state=implement    problems=[]  move draft->implement   allowed=false
```

**States in `internal/metadata/templates`, with the fewest moves from the first state**

| Type | States |
|---|---|
| incident | new 0, in_progress 1, cancelled 1, resolved 2, closed 3. Ends: closed, cancelled |
| request | new 0, in_progress 1, fulfilled 2, closed 3. End: closed |
| change | draft 0, assess 1, approved 2, implement 3, closed 4. End: closed |

- **Roles that exist already:** `fixed_columns` maps a type's own property names to `state`, `requester_id`, `assignee_id` and `assignment_group_id` (`metadata/validate.go:233`). Exactly one property is the state; the others are optional. All three templates use the same four names. In the issue's example, `buying_team` can simply be the property mapped to `assignment_group_id`.
- **A move check can't be exact.** The record's state when the step runs isn't known at publish. "The type doesn't have this state" can be certain. "This move may be refused" can only be a warning.
- **Refuse or warn (CTO ruling).** A state, choice or field the type doesn't have is refused at publish. This is in S82's task P19-31 (TICK-1571), whatever the owner chooses; its missing-field part is due before the first customer goes live, even if S82 is still on hold. "This move may be refused" stays a warning, and belongs to B.

## Q3. Later changes

- Removing a property, a state or a move is `Breaking` (`metadata/classify.go:62`), and publish always refuses it (`entitytypes.go:616`). A date field in use is also refused by name (`entitytypes.go:1021`).
- **On the Technical Architect's note** that a field used by a `set` or a condition isn't protected: no *workflow* check protects it, but removing it is refused all the same by the line above. What does get through is a compatible change that makes a step fail: adding `x-nava-immutable` (`classify.go`, "Adding or removing x-nava-immutable") to a field that a step changes. Same as today for any workflow.
- All or nothing for C: one transaction over N types. "Two now, the third later" needs a stored "behind" state per type and a screen for it. Taking a type out of the group avoids that.

## Options E and F: a parent type (the owner's suggestion)

**Reading:** E = a parent type that holds fields, states and workflow, and children that inherit them. F = E plus the mapper, for existing types with other field names. If "sub type" means kinds *within* one type, that is categories (ADR-015), which exist: S59 (TICK-1460) and S61 (TICK-1471) are done, behind `NAVA_CATEGORIES_ENABLED`, off by default.

**How I would build E, to price it:** compose the parent into each child's version when either is published, as ADR-015 D1 merges categories into the shared fields before compiling. Records, validation and the engine then still see one ordinary type. The workflow is produced per child, as in C but without a mapping. Resolving the parent at read time would touch every place that loads a definition.

| Question | Answer | Basis |
|---|---|---|
| Can a type with live records get a parent? | Only if the composed version is not `Breaking` | `metadata/classify.go:62` |
| Allowed for it | Adding optional fields, states and moves. A new default makes it `NeedsBackfill`, one job per child | Same |
| Refused for it | Renaming or removing a field, state or move; another field type; another **first state**; any change to `fixed_columns`, so a type without an assignee can't gain the parent's | Same |
| Data | Custom fields are in `records.data` under their property name, so an added field rewrites nothing and a rename would rewrite every record | ADR-015 D5; `fixed_columns` |
| Built-in types | `incident` and `request` both start at `new`, so either could gain the other's states. `change` starts at `draft`: refused. So E serves two of the three, like C | Templates |
| A parent change | One transaction over all children, locked in a fixed order (ADR-019-A3 line 83). One child's refusal refuses all. Each child gets a new version, a backfill job if needed and a cache entry. It locks N type rows `FOR NO KEY UPDATE`, the case A3 reproduced, so the fixed order is mandatory and needs a concurrency test | Design position, not built |
| A parent field whose name a child already has | Only with an identical definition (ADR-015 D2), otherwise refused for all children. If identical, the child's existing data counts as the parent's field | `classify.go:62` |
| Which parent version a child has | Stored in each child version. Without it, leaving the parent and the audit trail can't say what was inherited | Technical Architect |
| Override or opt out | May add fields, states and moves; may change a label; may hide more. May not remove a state or move, because the inherited workflow could use it. Leaving copies the inherited parts into the child | Design position |
| Open runs | Pinned to their workflow version. Their writes are checked against the child's **current** type version, which can only have gained things | `workflow.go:52`; `Classify` |
| Parents and levels | One and one. Two parents can define the same field differently, and every level adds to what one publish locks | ADR-015 D2 and D3 chose the same for categories |

**Against interfaces (RFC-043 D4):** an interface is a promise, and the type keeps its own field and maps it to a role. A parent owns the definition, and the child has the same field. So E needs no mapper for new types and also shares states, which interfaces never did. The reason for the cut (team and assignee are columns of every record) holds for E's common fields and not for its states.

**Access, for Security:**
- Access rules and masks are stored per type (`acl_versions`, key `tenant_id, entity_definition_id, version`). Nothing is inherited today.
- **Leak 1:** the parent gains a field and hides it. A child with no mask for that name shows it to everyone who can read the record. Proposed rule: a parent's masks apply to every child, and a child can only add to them.
- **Leak 2:** allow rules add up. If a child inherited the parent's, someone could read records the child's own rules refuse. Proposed rule: allow rules are never inherited.
- **Leak 3:** a list or count over the parent must apply each child's own rules (I5), as with C's totals. That includes masks, filters and sorting: filtering a parent list on a field that one child hides would reveal its value.
- **Leak 4, a gap before the mask:** a mask is refused until its field exists, so a field is published first and hidden afterwards. Fix: the parent's field and its mask in one transaction.
- **Leak 5, leaving the parent:** without the masks, hidden fields open up. Fix: copy them into the child in the same transaction.
- **Leak 6, more can be changed:** a child's write rule without a field list covers every field (ADR-010-A7), so its writers can change each new parent field at once and may use each new move. Fix: show this per child before the parent is published. A mask can close a field, not a move.
- **Leak 7, loosening the parent's mask** opens the field on every child. Fix: judge it per child, with two-person approval wherever a child requires it.
- **Two conditions on "masks are inherited, permissions never":** a parent's mask covers seeing and changing, and inherited masks are never saved into the child's own rules (ADR-015 D7).
- **Where they must apply:** everywhere masks are judged, including the audit log, the access explainer, the workflow check and named actions. `ACL.policy` returns early for a child without masks (`aclstore.go:236`), so they are added before that line. The composed fields are stored in the child's version, because the audit log finds secret fields there.
- Actions and routing rules belong to one type (ADR-019-A3). Inheriting them would reopen that decision.

**ServiceNow's Task table**

| | Evidence |
|---|---|
| Easy: shared fields | [Table extension and classes](https://www.servicenow.com/docs/r/platform-administration/table-administration-and-data-management/table-extension-and-classes.html): "create child tables that inherit fields and records from a parent table" |
| Easy: one flow for all children | [Flow triggers](https://www.servicenow.com/docs/r/zurich/build-workflows/workflow-studio/flow-triggers.html): "Flow that is triggered for the selected table and any extended tables" |
| Hard: existing types | Same table page: "Administrators and application developers can only extend tables during table creation" |
| Several levels | Same page: "A table can be both a parent and child class" |
| Hard, **not verified**: size | Community posts say all children of Task share one physical table and its column limit. I saw this in search results only; the pages refused to load. It wouldn't apply to us in that form, because custom fields are JSON, not columns |
| Inherited access rules | The page doesn't say |

## Q5. Invariants

| Invariant | B | C | D |
|---|---|---|---|
| I1 tenant wall | Not touched | New tables need forced RLS and `tenant_id` in every key | Same |
| I2, I3 | Not touched | New grants in `grants.yaml` | Same |
| I4 write pipeline | Not touched | Not touched | Same pipeline, with a role resolved before it |
| I5 access | Touched: rules 1 and 2 under Q1. Only admins can cause either, inside their own tenant | Grouped counts must apply each type's own read rule and masks | Every mask decision becomes per type |
| I6 durable path | Not touched | Not touched | Role lookup stays in activities; the mapping must be pinned |
| I7 once only | Not touched | Runs unchanged. An old workflow beside a generated one for the same type acts twice | Write key unchanged (`interp.go:193`); a retry must use the same mapping |
| I8 configuration | Fits | Fits | Fits |
| I9 cascades | Not touched: a copy is an ordinary workflow | The same | Claims are per definition; to be checked if D is chosen |

**E and F** touch what C does (F also its mapping), and more: I4, because what a record is checked against is composed from two types; I5, the seven leaks above; I1, because the parent reference needs a composite foreign key with `tenant_id`, and the compile cache must include the parent's content in its key (ADR-015 D10 had the same risk for categories).

**Security's answer:** nothing in A to F lets one tenant reach another's data if new tables and links follow I1, and a copy shows an administrator nothing they couldn't read before.

## Q6. Demand, history and sources

- **Search:** issue titles, descriptions and comments, closed ones included, for: copy workflow, several record types, field mapper, mapper, duplicate workflow, reuse workflow, reusable workflow, template workflow, interfaces, same approval, purchase request, customer request, parent type, inherit fields. Also `docs/`. Only TICK-1992 asks for this. Keyword search can miss other wording.
- **No installation:** `docs/delivery/decisions/2026-12-28-plan-007-a4-adr-007-a4.md` and `2026-12-30-s88-before-s81.md`.
- **Approvals:** handbook `08-workflows.md:270`, no API sends a signal to a run.
- **The cut:** `ADR-019-tenant-ontology.md:171`; reason in RFC-043 line 27 (`assignee_id` and `assignment_group_id` are columns of every record). ADR-019-A3, A3-3 removed `targets` and records that the owner accepted writing an action once per type.
- **Actions in workflows:** S81 (TICK-1570) and S82 (TICK-1571), both in `backlog`.

| Product | Page | What it says |
|---|---|---|
| ServiceNow | [Flow triggers](https://www.servicenow.com/docs/r/zurich/build-workflows/workflow-studio/flow-triggers.html) | "Flow that is triggered for the selected table and any extended tables" |
| ServiceNow | [Subflows](https://www.servicenow.com/docs/r/build-workflows/workflow-studio/subflows.html) | "design a subflow to accept different record types as an input run". It doesn't say how type-specific fields are handled |
| Jira Data Center | [Workflow schemes](https://confluence.atlassian.com/adminjiraserver101/configuring-workflow-schemes-1455428568.html) | A scheme maps workflows to issue types; "Select the desired issue types". That one workflow can have several is implied, not stated |
| Foundry | [Implement an interface](https://www.palantir.com/docs/foundry/interfaces/implement-interface/) | "an object type must declare a mapping of existing object properties onto the required interface properties" |
| Foundry | [Actions on interfaces](https://palantir.com/docs/foundry/action-types/actions-on-interfaces/) | "You can create generic actions that apply to all objects of a chosen interface" |

Not from these pages, but general knowledge: in ServiceNow, extended tables inherit their parent's fields; a Jira workflow defines its statuses and moves. I found no Atlassian page on copying automation rules, so the proposal says nothing about it.

**The two positions on when to look again** (proposed only; the rule in ADR-019 stays in force)
- **Product Manager:** C or E at three or more live customers with parallel multi-step workflows on three to five types and trouble keeping them the same. Basis: the ADR-019 trigger (three types) and AR-TICK-1595-05 (one action on five or more types). Judgement, not evidence.
- **Solution Architect:** the button at the first request or the first rebuilt workflow; C or E at one customer with the same steps on three types, where categories don't fit. Also judgement. One customer is enough for me because the cost of repeated edits falls on that customer alone.

## Q7. Effort (the Technical Lead's ranges)

| Comparable story | Tasks |
|---|---|
| S87, builder screens | 4 |
| S88, board and Retry | 5 |
| S90, drafts, check and publish by API | 6 |
| S59, categories by API | 6 |
| S89, run view and Stop | 7, one of them an erratum |

The counts include the test kit and the handbook, but not the Stitch designs (TICK-1655).

| Option | Range | Why |
|---|---|---|
| **B** | 1 story, 4–6 tasks | Design, checks and warnings, copy dialog, test kit, handbook: 5. It is 4 if the design is part of the dialog task, and 6 if Security's two rules need a server task |
| **C** | 3 stories, 12–16 | S90 plus S87 is 10 already, without the grouped list and board |
| **D** | 4–6 stories, 18–28 | Mapping screen, start lookup, date sweep, both activities with a pinned mapping, action pin, hiding rules, board and run page, in two releases (ADR-019 D14). Least certain |
| **E** | 4–5 stories, 20–28 | Composition, versioning and API; access as a story of its own (leaks 4 to 7); admin screens; then C without its mapping |
| **F** | 5–7 stories, 26–36 | E plus the mapper |

**Elapsed time:** S87, S90 and S59 each took 2.5 to 3 days from creating the first task to done. This says nothing about when B could start.

**Order, if B is chosen:** after S82, which is in `backlog` until the owner releases it, and after S38 and S81. S82 brings the missing-field check (P19-31) and shows start conditions and days in the builder (P19-32), which B would otherwise have to build. S40 also changes `internal/workflowdefs`: it goes first if it is ready when S82 ends. C holds those files for three stories. E and F also change `internal/metadata`, `internal/entitytypes` and `internal/authz`.

## Why the recommendation changed from B to A

| Reason for B in the first draft | After the reviews |
|---|---|
| Better checks for every workflow | Planned in S82 anyway |
| Small: 3–5 tasks | 4–6, plus two access warnings to get right |
| Saves rebuilding a workflow | Still true, but rare, and nobody has asked. How long a rebuild takes isn't measured |
| Reused by a mapper later | Still true, but no reason to build it early |

What A gives up: until someone asks, an administrator with a second record type re-enters the steps by hand.

**AI drafting (TICK-1991)** should make a second workflow quicker to write, and the button less needed. It could also suggest fixes for what a copy marks. Neither changes the order.
