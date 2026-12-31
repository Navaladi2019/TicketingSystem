# Actions of a record type: the document `nava.actions/v1` (ADR-019-A3, TICK-1643)

A record type has one document of named actions, such as "assign to person".
This page is the reference for that document: its format, what each condition
means, and every reason it can be refused.

Code: `internal/entityactions` (the document) and `internal/condition` (the
condition tree, shared with a workflow trigger's `when`). Both are pure Go:
they never query. Decisions:
[ADR-019-A3](../adr/ADR-019-A3-actions-on-the-record-type.md), and
[ADR-019-A2](../adr/ADR-019-A2-unfinished-links-and-load.md) for the two state
lists.

**Words used here.** "Input" = a value the person gives when running an action.
"Criteria" = conditions that must hold. "Caller" = who runs it.

```mermaid
flowchart TB
  subgraph publish [Publish]
    B[bytes] --> P["Parse"] --> R["References"] --> L1[(look up teams,<br/>people, workflows)] --> C["Check"]
  end
  subgraph run [Run]
    V["ValidateInputs"] --> L2[(look up InputReferences<br/>and Pairs)] --> E["Evaluate"] --> M["Patch"] --> W[write pipeline]
  end
  C -. "stored version" .-> P2["Parse"] --> V
  H["HiddenFields"] --- C
  H --- E
```

**Running an action calls `Parse`, never `Check`.** A stored document must keep
parsing for good, so a check added later goes into `Check`, never into `Parse`.

## Publishing (TICK-1645)

`GET` and `PUT /api/v1/entity-types/{key}/actions` read and publish the
document, and `GET …/actions/versions/{n}` reads an old version. Only a tenant
administrator may call them. Code: `internal/server/entityactions.go` and
`internal/entityactions/actionstore`.

- **The type's row is locked first, and the newest version is read after that,**
  in a statement of its own. Read before the lock, two publishes at once would
  both think they are the first. The lock is `FOR NO KEY UPDATE`, so records of
  the type can be saved meanwhile.
- **A trial run** (`?dry_run=true`) makes every check and gives the same answer,
  and writes nothing.
- **The warning `criterion_field_masked`** points to the `criteria` of an action
  that reads a field which the access rules hide from someone.
- **The report** lists the workflow versions with a step that uses an action
  which the publish changes in any way, its title included, or removes. No step
  can use an action until S82, so it is empty until then. `Store.Steps` is the
  function that S82 fills in.

## Format

```json
{
  "format": "nava.actions/v1",
  "finished_states": [],
  "paused_states": [],
  "rule_sets": {},
  "actions": {
    "assign_to_person": {
      "title": "Assign to a person",
      "description": "Give the record to one person in a team.",
      "params": {
        "type": "object",
        "additionalProperties": false,
        "required": ["team", "person"],
        "properties": {
          "team": { "type": "string", "format": "uuid", "x-nava-ref": "group" },
          "person": { "type": "string", "format": "uuid", "x-nava-ref": "principal" }
        }
      },
      "criteria": { "in_group_param": { "principal": "person", "group": "team" } },
      "edits": [
        { "set": { "field": "assignment_group", "param": "team" } },
        { "set": { "field": "assignee", "param": "person" } }
      ],
      "side_effects": []
    }
  }
}
```

| Part | Rule |
|---|---|
| Top level | `format` and `actions` are required; `actions` may be `{}`. Until S82, `rule_sets` may only be absent or `{}`, and `finished_states` and `paused_states` (ADR-019-A2) only absent or `[]`. `open_states` is not part of the format |
| Action key, input name | `^[a-z][a-z0-9_]{0,47}$` |
| Action | `params` and `edits` are required. `title` (1 to 120 characters), `description` (1 to 1,000), `criteria` and `side_effects` are optional. It needs at least one edit or side effect |
| `params` | `type: object`, `additionalProperties: false`, `properties`, and optionally `required`. Nothing else |
| Input schema | One `type`: string, integer, number, boolean, array or object. Also `title`, `description`, `enum` (1 to 25), `format` (`uuid`, `date`, `date-time`), `minLength`, `maxLength`, `minimum`, `maximum`, `items`, `minItems`, `maxItems`, `properties`, `required`, `additionalProperties`. A nested object must have `additionalProperties: false`. Lengths and counts are whole numbers from 0 to 2,147,483,647. As in JSON Schema, a keyword that doesn't concern the type has no effect |
| `default` | Refused at any depth. An input may be *named* `default` |
| `x-nava-ref` | `group` or `principal`, only on a top-level input with `type: string` and `format: uuid` |
| Edit | `{"set": {"field": F, "param": P}}` or `{"set": {"field": F, "value": literal}}`. `F` is a top-level field, never a path. A literal `null` clears the field. A field may be set once per action. An edit from an optional input that wasn't given is skipped |
| Side effect | `{"start_workflow": {"workflow": key}}`, each workflow once |

**Limits.** This page is the full list ([ADR-019-E2](../adr/ADR-019-E2-limits-version-check-switched-off-null.md), E2-1). Those
that `Parse` checks can be raised but not lowered, because it also reads stored
documents. 262,144 bytes as received and 50 actions; per action 20 inputs, 20
edits and 5 side effects. Also 64 levels of nesting and 128 bytes per member name.

**The paths in one action's `params` may be 65,536 bytes long together.** A path
is the JSON pointer to a value (RFC 6901), counted from `params` on, such as
`/properties/team/type`. Every value inside `params` has one. An ordinary action
has 4,000 to 6,000 bytes of them, and about 21,000 with 25 `enum` values on each
of its 20 inputs. Without this limit, many small properties under long nested
names took 105 seconds to parse and 188 MB. The compiled input schema keeps the
path of every schema inside it, so the limit is checked before compiling.

**A number in an `enum`, `minimum` or `maximum`** may have 32 characters, as
written, and an exponent from -32 to 32. A 64-bit float needs at most 24. For
every comparison with an `enum` value, the schema library reads both numbers
again as exact fractions, and long ones made one run take 57 seconds.

**An `enum` holds strings, numbers, booleans and `null`,** no lists or objects.
Otherwise each level of nesting would compare the same input values again. To
limit what a list may hold, put the `enum` on its `items`.

**An edit is a merge patch** (RFC 7396), as `PATCH` is: an object value is
merged into the stored object, and a list replaces the stored list.

## Criteria

`all` and `any` hold 1 to 16 conditions, `not` holds one. A tree has at most 64
leaves and 8 levels. A `path` has at most 512 bytes.

| Leaf | True when |
|---|---|
| `{"field": {"path", "op", "value"}}` | The record's value at `path` compares so with the literal. `eq`, `ne`, or `in` (1 to 100 values). Numbers compare by value, and nothing is converted. A missing field: `eq` and `in` are false, `ne` is true |
| `{"param": {"name", "op", "value"}}` | The same for the input `name`. An optional input that wasn't given is as a missing field |
| `{"member_of": {"groups", "users"}}` | The caller is one of `users`, or is in one of `groups`. 1 to 100 ids in all |
| `{"in_group_param": {"principal", "group"}}` | The person in the one input is in the team in the other. Both must be required inputs with the matching `x-nava-ref`. The caller of this package looks the pair up and decides who counts as a member (A3-9) |

**Letter case.** Only ids given to an input ignore it. For a top-level input with
`type: string` and `format: uuid`:

- A `param` leaf (`eq`, `ne`, `in`) and the input's own `enum` ignore letter case.
- `ValidateInputs` puts the given id in lower case, so `Patch` writes it so too.

All other text is compared exactly, dates and date-times included:
`2026-02-28T10:00:00Z` and `2026-02-28T10:00:00.0Z` are different. A `field`
leaf is exact for ids too:

- **Team, assignee and requester:** records hold these ids in lower case, so
  `Check` refuses capitals there.
- **A type's own `format: uuid` field:** it is stored as it was sent. A `field`
  leaf on it compares exactly, capitals included, and `Check` doesn't refuse
  them.

Only `field` reads the record. So `Action.HiddenFields` finds every field the
criteria depend on by name. If the caller's mask hides one of them, `Evaluate`
is false whatever the rest says (A3-8). Without that check a hidden field would
be a missing one, and "legal hold is not true" would pass. A path inside a
hidden field counts as hidden.

**In a workflow's `when`,** only `all`, `any`, `not` and `field` are accepted.
`linked` answers `not_available`, and every other key `invalid`.

## Problems

A problem is an RFC 6901 pointer into the document and a rule, never a value.
Problems are sorted by pointer, then by rule, and the first 100 are returned.
What has no single meaning (below the table) is reported in the order of the
document instead: reading stops at the 100th such problem, and the ones found
until then are returned, sorted. A place that is wrong twice counts twice.

`Parse` answers these:

| Rule | When | Pointer |
|---|---|---|
| `invalid` | Not JSON in UTF-8, a wrong JSON type, a bad key or name, a length or count outside the tables above, an unknown `op`, a wrong `type` or `format`, a tree over its limits, `param` and `value` in one edit (at `value`), half a surrogate pair, a number over the limit below | The member; `""` if it isn't JSON |
| `required` | A required member is missing. An edit with neither `param` nor `value` reports `value` | Where the member would be |
| `unknown_member` | A member the format lacks | That member |
| `unsupported_keyword` | The same, in `params` or an input schema | That keyword |
| `unknown_condition` | A criteria key that is no condition | That key |
| `duplicate_key` | A JSON object repeats a member | The repeated member |
| `nul_character` | `\u0000` in a string or a name | The string, or the object that holds the name |
| `limit_exceeded` | Over a limit | `""`, `/actions`, or the action's `params` (its paths), `params/properties`, `edits` or `side_effects`, or a number of an `enum`, `minimum` or `maximum`. For the inputs of a run: `/inputs` |
| `empty` | No edit and no side effect | The action |
| `duplicate_field`, `duplicate_workflow` | The second use | The second `field` or `workflow` |
| `input_default` | A `default` | The `default` |
| `unknown_input` | An edit, a leaf or `params/required` names an input the action lacks | The member that holds the name |
| `required_reference_input` | An input of `in_group_param` is optional, or has another `x-nava-ref` | The leaf's `principal` or `group` |
| `input_field_comparison` | A `field` leaf with `param`, or a `param` leaf with `field` or `path` | The leaf |
| `condition_not_allowed` | `cmp`, `ref`, `under`, `shared` | That key |
| `not_available` | `linked`, `link`, `unlink`, another side effect, another `x-nava-ref`, anything in `rule_sets`, `finished_states` or `paused_states` | The refused member |

Bytes that have no single meaning (not JSON, a repeated member, `\u0000`, half a
surrogate pair, a number over its limit, nesting or a name over its limit)
are reported alone. The rest is checked once they are gone.

**Numbers** must be within the range of a float64, with an exponent from -308 to
308 and at most 1,000 characters. This limit is ours, so that Go compares them
safely. PostgreSQL's `jsonb` holds larger ones. The numbers of an `enum`,
`minimum` or `maximum` have the smaller limits above.

`Document.Check` compares with the record type and with what the caller looked up:

| Rule | When |
|---|---|
| `unknown_field`, `secret_field` | An edit or a criterion names a field the type lacks, or a secret one |
| `unknown_state` | A literal set on the state field, an `enum` value of the input that sets it, a literal that a `field` leaf compares the state with, or a literal that a `param` leaf compares the input that sets it with, isn't a state of the type. In an edit or an `enum`, `null` isn't one either |
| `null_comparison` | A `field` or `param` leaf compares with `null`: as its `value` (`eq`, `ne`), or as an element of an `in` list. A missing field or input equals nothing, not even `null`, so `ne null` would be true for every record. Points to the `value` or the element, and is the only problem there. `null` deeper inside a list or object value is allowed. `Parse` accepts all of these, so a stored document stays readable |
| `invalid_value` | A literal's JSON type doesn't fit the field. Only edits are checked; a criterion of another type is never equal |
| `unknown_reference` | One of the ids listed below isn't this tenant's. The answer is the same for another tenant's |
| `required_reference_input` | An input sets the type's team field without `x-nava-ref: group`, or a person field without `x-nava-ref: principal`. The input may be optional. Points to the edit's `param` |
| `unknown_workflow` | The workflow isn't this tenant's, or belongs to another record type |

The ids that `References` lists and `Check` looks for:

| Where | `null` | Capitals |
|---|---|---|
| `member_of` | Refused by `Parse` | Allowed |
| A literal set on a team or person field | Allowed: it clears the field | Allowed |
| A literal that a `field` leaf compares a team or person field with | `null_comparison` | `unknown_reference` |
| A literal that a `param` leaf compares an `x-nava-ref` input with | `null_comparison` | Allowed |
| A value of that input's `enum` | `unknown_reference`: an input is never `null` | Allowed |

For state, team and person, a `field` leaf counts only if its path is exactly
that field. A problem in an `in` list points to the one value.

`Action.ValidateInputs` points to `/inputs/<name>` or below, with `unknown_input`,
`required`, `type` (also for `null`), `enum`, `format`, `length`, `range` or
`items`. `\u0000` in a string is `format`, at any depth; in a member name it is
`format` at the object that holds the name. That and a number over the limit
(`range`) are reported alone, as in `Parse`.

## Running an action

`POST /api/v1/records/{entity}/{id}/actions/{key}` runs one action of the
type's newest document on one record. Code: `internal/records/actionrun` (all
checks and the run, no HTTP), `internal/server/records_actions.go` (the route)
and `internal/records/pipeline/actionrun.go` (the audit entry).

Everything happens in one transaction. A refusal rolls it back, so it leaves no
record change, audit entry, workflow start or idempotency key.

```mermaid
flowchart TB
  K["Key already used?<br/>stored answer or 409"] --> N["Record, type and action exist<br/>and the caller may read the record<br/>404"]
  N --> V["If-Match<br/>428, 412"] --> A["May write the record<br/>and every field the edits name<br/>403"]
  A --> I["Inputs<br/>422 action_inputs_invalid"] --> C["Criteria<br/>422 action_criteria_failed"]
  C --> S["One pipeline.Write<br/>its refusals as for PATCH"] --> W[Start the workflows] --> E[action_run entry] --> D[Complete the key]
```

**Why this order**

- **404 before 428 and 412:** a caller who can't read the record doesn't learn that it exists.
- **403 before the inputs:** it counts every field the edits name, also when the
  input for it isn't given, so a refusal never depends on the inputs. A field
  that is masked for the caller counts as not writable.
- **Criteria last:** a criterion that reads a field hidden from the caller
  refuses, whatever the field holds. The answer is the same as for a criterion
  that doesn't hold, and names no field.
- **403 from the save:** a caller who may not write the record *as it would
  become* gets 403 too, not the pointers that `PATCH` gives.

**Two limits on the inputs** keep checking them cheap for the other tenants on
the server. They can be raised without breaking a published document.

- **The paths of all given inputs may be 65,536 bytes long together,** counted
  from `/inputs` on. That is room for a list of about 4,700 values. More is
  `limit_exceeded` at `/inputs`, and nothing else is checked. Without it, 1 MB
  with one very long name over a long list took 140 seconds.
- **A number may have 32 characters and an exponent from -32 to 32,** as in an
  `enum`. Any other is `range` at that number.

**Input problems come in two rounds.** First everything the input schema
refuses. When that passes, ids that are unknown, removed or another tenant's
(`unknown_reference`) and values the audit log takes for a secret
(`audit_secret_in_diff`), together. No answer repeats a value.

**One save.** The edits are one merge patch, saved on the version the criteria
were checked on, so a save in between gives 412. An action with only side
effects saves as well: the version goes up by one.

**Workflows.** Each `start_workflow` starts the workflow's current version,
whatever the workflow's own trigger and `when` say.

- The start is claimed with `cascade.ClaimStart`, for the cause of the save. So
  each workflow runs at most once on a record for one cause, and an action and a
  workflow that call each other stop.
- **A refused start doesn't fail the action.** It gives one `cascade_cycle`
  entry, and the workflow's key is in `refused`. This also happens when the save
  itself already started the workflow through its trigger.
- **A workflow that is switched off** (ADR-024 D5) doesn't start, and doesn't
  fail the action either. Its key is in `refused`, but no start is claimed and
  there is no `cascade_cycle` entry, as this is no loop. Switched on again, it
  can start, even for the same cause.
- **A workflow that doesn't exist** is a defect, as publishing checks it: 500,
  and nothing is saved.
- `currentWorkflowSQL` is the one place that picks the version and reads whether
  the workflow is switched on.

**The `action_run` entry** has the same record versions and cause as the save's
own `record` entry. Its diff:

```json
[
  { "op": "add", "path": "/action_run", "value": { "action": "assign_to_person", "document_version": 3, "outcome": "ran", "started": [], "refused": [], "inputs": {} } },
  { "op": "add", "path": "/action_run/inputs/person", "value": { "value": "0192…", "fields": ["assignee"] } }
]
```

`fields` are the record fields the input sets, so a reader's masks can be
applied without the old document. Each input is an op of its own: when the log
cuts a long diff, only inputs are lost.

**Who sees the inputs.** Only
`GET /api/v1/records/{entity}/{id}/decisions` shows them, to a caller who may
read the record. An input is shown when the caller can read every field in its
`fields` by today's access rules. It is hidden when it lists no field, or when
the type's current version lacks one of the fields or marks it as a secret. The
audit list and export replace the whole diff for everyone, and a record's
history leaves these entries out. Details:
[the audit log](../data/audit-log.md#who-sees-an-actions-inputs).

**The document cache** keeps parsed documents per process, by tenant, type and
version. A version never changes. Which one is the newest is read on every run,
so a publish counts at once.

- **The limit is 64 MiB of memory,** shared by all tenants of the process. The
  document used the longest ago goes first.
- **Each document is charged 128 times its stored size.** The compiled input
  schema keeps the whole path of every schema inside it. An ordinary document
  takes 5 to 40 times its stored size. Many small properties under long nested
  names took 87 times, the most that the limit on paths allows.
- **So the cache holds 512 KiB of stored documents:** two of the largest size,
  or many ordinary ones. One that was dropped is parsed again on its next run.

## The ready-made actions (TICK-1647)

`defaultActions` in `internal/onboard/actions.go` builds the document with
"Assign to team" and "Assign to person" for one type, from the type's own names
of its team and person fields. Onboarding and the command
`nava-onboard reconcile-default-actions` write it as version 1, through
`actionstore`, with the same lock and checks as any publish.

- **One transaction per type.** Two runs that take several types in a different
  order can't deadlock.
- **`published_by` is empty,** and the audit entry names the writer
  (`actionstore.System`).
- **A type that has any version keeps it,** also one without actions.
- The operator's side is in
  [the onboarding guide](../operator/onboarding.md#ready-made-actions-for-tenants-that-existed-before-s80-tick-1647).
