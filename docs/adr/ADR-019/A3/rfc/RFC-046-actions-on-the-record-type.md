# RFC: actions and routing rules on the record type, without `ontology_versions` (proposed ADR-019-A3)

**Status:** direction approved by vknavaladi (chat, 2026-12-17), with section 10 added. Not yet reviewed by the Technical Architect or Security. Checked against `main` at `7b9b96ac5`, plus the open PRs #1315 (A1) and #1324 (A2).

**What changes:** an administrator opens one record type, such as "incident", and edits its actions and routing rules there. There is no separate description of the whole business to learn, draft and publish.
**Why:** links between record types were the main reason for one shared description, and they are postponed. What is left belongs to a single record type.
**What you'll see when it's done:** you change a routing rule on "incident", and only "incident" is checked and changed. Running an action, the AI limits and "why did this happen?" work as already designed.

**Codes used below:** Dn = decisions of ADR-019. A1, A2 = its first two amendments. S79 to S84 = stories of PLAN-019; P19-nn = its tasks. I1 to I9 = the ground rules in ADR-001. *Pin* = a workflow version remembers which version of the actions it was published against. *Type* = record type (entity type).

## 1. Recommendation

**Do it, for simpler administration and a smaller blast radius, not for a large time saving.**

- **Replace** `ontology_versions` with one versioned document per type, holding that type's actions **and** its rule sets. It copies the pattern of access rules (`acl_versions`): `PUT` with `If-Match` publishes the next version.
- **The table count doesn't fall:** one table replaces one table. The draft step, the templates, the tenant-wide checks and one story go.
- **Saving:** about 4.5 to 6.5 of roughly 28 to 39 planned agent-days. Rewriting the design costs 1 to 2 of them.
- **A pin is still needed,** but it becomes one column with a foreign key. Without it, editing an action could break workflows that are already running.
- **You give up** three things: one action shared by several types, publishing several types at once, and a draft saved on the server.

## 2. Comparison

| | Current: ontology document | Proposed: actions on the type |
|---|---|---|
| Where configuration lives | One document for the whole tenant | One document per type |
| Tables for configuration | `ontology_versions` | `entity_action_versions` |
| Pin on a workflow version | `ontology_version` | `action_version` |
| Publishing | Edit draft, then publish | One `PUT`; `?dry_run=true` shows the impact first |
| Endpoints for configuration | 4 | 3 |
| What one bad edit can block | Every type's actions and rules | One type's |
| Two admins editing different types | The second gets 412 | No conflict |
| "Assign to team" on 5 types | Written once | Written 5 times |
| Asset, site, contract templates | Shipped as part of the document | Dropped; one worked example in the handbook |
| Stories, S79 to S82 | 4 stories, 14 tasks | 3 stories, 13 tasks |

### Removed, added, unchanged

| | Items |
|---|---|
| **Removed** | Table `ontology_versions`, format `nava.ontology/v1`. `GET` and `PUT /api/v1/ontology/draft`, `POST /api/v1/ontology/draft:publish`, `GET /api/v1/ontology/versions/{n}`. Error `ontology_reference`. The three templates. The title field (D2): nothing in S79 to S82 uses it |
| **Added** | Table `entity_action_versions`. `GET` and `PUT /api/v1/entity-types/{key}/actions`, `GET /api/v1/entity-types/{key}/actions/versions/{n}`. Format `nava.actions/v1` |
| **Unchanged** | `POST …/records/{entity}/{id}/actions/{key}`, `GET …/records/{entity}/{id}/decisions`, the `action_run` audit entry, `ApplyStep` and the `apply` directive, the round-robin cursor, A1's three assignment tables, the condition language, D10, D11 |

**`ontology_reference` isn't needed for fields and states.** Publishing a type already refuses to remove a property, state or transition (`internal/metadata/classify.go`, class `Breaking`), and the API has no route that deletes a type. The test stays and expects the existing error.

**Descriptions need nothing new.** Property titles and descriptions are already allowed in a type's JSON Schema, and changing them counts as compatible.

## 3. Proposed decisions

| # | Decision | What it prevents |
|---|---|---|
| **P1 · one document per type** (replaces D1) | `entity_action_versions (tenant_id, entity_definition_id, version, doc, doc_sha256, published_by, published_at)`, primary key on the first three. Rows never change. RLS is forced; foreign keys include `tenant_id`. `nava_app` may select and insert, `nava_worker` only select. Only tenant admins publish; AI never does. | Another tenant's row being read or named (I1) |
| **P2 · actions and rule sets together** | `doc` holds `actions`, `rule_sets`, and the state lists that A1 and A2 put in the ontology. | With two documents, removing an action could break a rule set published separately. In one row they are checked and switched together |
| **P3 · targets** (changes D4) | An action belongs to the type whose document it is in; `targets` goes. Action keys are unique per type. Params, criteria, closed edits and `start_workflow` stay as decided. | |
| **P4 · publish checks** | As in D1 and D6: every field, state, team, person and workflow named must be this tenant's, and no criterion compares an input with a stored field. A rule may use only actions in the same document. Publish is audited. `dry_run` writes nothing and lists the workflows affected. | Leaks through criteria (I5), dangling names |
| **P5 · pin** (replaces D9's pin) | `workflow_definition_versions` gains a nullable `action_version`, set when a workflow with an `action` step is published. Foreign key `(tenant_id, trigger_entity_definition_id, action_version)` to P1's key. | Pinning a version of another type or tenant: PostgreSQL refuses it |
| **P6 · removing a rule set in use** | Publish refuses it while the current version of any workflow names it: 422 `rule_set_in_use`. If an older running workflow still names a missing rule set, the step takes `on_no_match` and `decisions` records why. | A stuck run. ADR-019 doesn't cover this case today |
| **P7 · links, if they return** | `record_link_types`, already in the ADR's annex, becomes their home, with its own small publish route. | Bringing the ontology document back for S83 |

## 4. Workflows that are already running

```mermaid
flowchart LR
  R["Running workflow"] --> V["Its workflow version<br/>(fixed at start, as today)"]
  V -->|"action step: pinned version"| P["Actions, version 3"]
  V -->|"rules step: newest version"| N["Actions and rules, version 5"]
```

| Event | What happens |
|---|---|
| An action changes while a workflow runs | An `action` step keeps the version its workflow was published with. Republish the workflow to adopt the new one; runs already started keep the old one |
| A routing rule changes while a workflow runs | The next `rules` step uses it. Rules and actions come from the same row, and `action_run` records its version |
| A person runs an action | Newest version |
| An AI step proposes | Its tools are built from the workflow's pinned version. The suggestion stores that version. Accepting it runs as the accepting person, with their current rights, and is refused if the action has since been removed |

The start payload and Temporal history don't change: `ApplyStep` looks up the version inside its transaction and returns only the next step's id (I6).

**Security trade-off, the same as today's design:** tightening an action's criteria doesn't reach workflows already running with the old pin. Criteria are the only gate for a workflow, so `dry_run` must list the workflow versions still pinned to older action versions.

**One conflict to settle either way:** D9 pins actions, but the AI task TICK-1360 checks against the tenant's *current* version. The table above is my proposed answer.

## 5. What you asked to keep

| Must keep | Result |
|---|---|
| Phase 1 (S77, S78) | Untouched; it uses none of this |
| Named actions (D4 to D6) | Kept, except that one action no longer covers several types |
| Assignment rules (D8, D9, with A1) | Kept. A1's count fill now covers one type per publish, so fewer saves wait |
| Decisions and masking (D12) | Kept. The entry stores the action version instead of the ontology version |
| AI limits (D13) | Kept: up to 20 listed actions, the step's own record only, never `apply.fields` |
| One condition language (D7) | Kept; `linked` stays refused |
| I1 to I9 | None weakened on paper. I1: P1 and P5. I4 and I7: same pipeline and keys. I5: P4. I6: section 4. I8: still data, no tenant code or DDL. I3, I9: no change. Security and the Technical Architect have not reviewed this yet |

## 6. Savings

PLAN-019 has no estimate per story. This uses its phase 1 rate of 2 to 2.8 agent-days per task, so 14 tasks come to about 28 to 39. **All figures are guesses**, and A1's extra assignment work comes on top under both options.

| Task | Why it shrinks | Agent-days saved |
|---|---|---|
| P19-11 table | Copies `acl_versions`; no draft state | 0.5 |
| P19-13 publish routes | No draft, templates or tenant-wide checks | 2 to 3 |
| P19-14 handbook, S79 acceptance | S79 merges into S80 | 1 |
| P19-20 rule sets in the document | One type, one document | 0.5 to 1 |
| P19-22 impact report | One type | 0.5 to 1 |
| **Total** | | **4.5 to 6.5** |
| Cost: this amendment, one review, A2 and plan edits | | 1 to 2 |

**Plan-days overstate real time.** P19-01 was planned at 3 agent-days and used about 2 hours of agent run time, spread over two calendar days. If that one example holds, the gross saving is about 3 to 5 hours of run time, plus one story's acceptance and merge.

**Administration:** to change one routing rule, 2 calls instead of 3, and no new concept beyond "actions" and "rules". Not tested with an administrator.

## 7. Options rejected

| Option | Why it lost |
|---|---|
| Put actions inside the type's own versions (`entity_definition_versions`) | It saves the table. But each routing edit would create a new schema version, the number every record stores as `schema_version`, and people editing fields and people editing rules would get each other's 412 |
| Separate tables for actions and for rule sets | Two versions to keep consistent, and P2's guarantee is lost |
| No pin, always the newest action | An edit could make a running workflow's step fail because its inputs no longer fit |
| Keep the ontology document | Still the better choice if links or actions shared by many types are expected soon |

## 8. Risks

| Risk | Owner | Revisit when |
|---|---|---|
| Copies of the same action drift apart between types | Technical Lead | A tenant keeps the same action on 5 or more types |
| No saved draft for a future screen | Technical Lead | The workflow builder (TICK-1563) needs one |
| If links return, they need their own publish route and a check across types (not estimated) | Solution Architect | D-19-11's trigger fires |

## 9. If you approve

1. The Solution Architect writes ADR-019-A3 (`.md` and `.html`); the Technical Architect and Security review P1, P5 and section 4.
2. PR #1315 (A1) merges as it is. A3 then moves its `open_states`, or A2's two state lists, into the type's document.
3. I update PLAN-019: S79 merges into S80 (TICK-1568 into TICK-1569). S81 and S82 stay separate, because each new workflow step ships in two releases (D14). S83 and S84 stay parked.
4. TICK-1360's "current ontology version" wording is corrected, and TICK-1354 and TICK-1361 are checked for the same.

## 10. Added with the owner's approval (2026-12-17)

| # | Decision | Why |
|---|---|---|
| **P8 · a hidden field never lets a criterion pass** | If a criterion uses a field the caller can't see, the action is refused with the usual fixed message, 422 `action_criteria_failed`. This applies to people and AI. | A hidden field counts as missing, and "not equal" is true for a missing field (`internal/condition`, `Field.Holds`). "Legal hold is not true" would pass for someone who can't see the legal hold field |
| **P9 · "is in the chosen team"** | One new condition: a person given as an input is a member of a team given as an input. RFC-043 rev 1 called it `in_group_param`; the accepted ADR doesn't list it, and `member_of` takes only fixed ids. | Without it, an action can assign a person who isn't in the chosen team |
| **P10 · AI actions that start a workflow** | If an AI proposes an action with a `start_workflow` side effect, a person must always approve it, whatever the step's autonomy or confidence. | The started workflow's writes skip the access check (contract A1), so they can go beyond the AI's own rights |
| **P11 · copies are accepted** | The same action is written once per type. Revisit at more than about five types; `targets` can then be added back. | The owner expects few shared actions |

**Owner's answers:** no rules about linked records are expected in the next few months, so S83 and S84 stay parked (D-19-11). The owner also suggested giving the built-in types a ready-made "Assign to team" action; the Solution Architect decides whether that belongs in A3, and what existing tenants get.
