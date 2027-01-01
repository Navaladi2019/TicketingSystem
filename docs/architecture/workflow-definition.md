# Workflow definition format v1 (`nava.workflow/v1`)

Package `internal/workflow/def` (P3-20, TICK-347; PLAN-003 D-3-11, D-3-12, D-3-15, D-3-18). Pure Go, no Temporal import. It is the port the interpreter (P3-22a), the publish path (P3-41) and the Epic 12 canvas share.

## Shape

`schema.json` (JSON Schema 2020-12, embedded) is the shape contract:

```json
{ "format": "nava.workflow/v1",
  "trigger": { "on": "record.created" | "record.updated" | "date.due", "entity": "<entity key>",
               "when": <condition>, "field": "<date property>", "offset": "-P30D" },
  "start": "<step key>",
  "steps": [ { "key": "<step key>", "type": "...", ... } ] }
```

| Type | Fields | Out-edges |
|---|---|---|
| `condition` | `field` (JSON Pointer), `op` (`eq`/`ne`/`in`), `value` | `then`, `else` |
| `branch` | `cases[]` of `{field, op, value, next}` (1..50) | `cases[].next`, `default` |
| `timer` | `duration` | `next` |
| `wait_signal` | `name`, `timeout` (required in v1) | `next` (signalled), `on_timeout` |
| `update_record` | `set`: field → literal (1..100) | `next`, `on_rejected` (optional: the change was refused) |
| `ai_classify`, `ai_decide`, `ai_draft`, `agent` | see [AI steps](#ai-steps-adr-012-tick-1354) | `next`, `on_rejected`, `on_timeout`, `on_error`, all required |
| `end` | `result` (optional): `^[a-z][a-z0-9_]{0,39}$` | none |

Unknown fields are refused everywhere, so a client cannot send a step `id`, an expression or a field reference in a duration or edge. Durations and edges are literals of the definition (TICK-363).

- **`end.result`** (ADR-024 D12) names how the run ended, for people. The interpreter ignores it.
- **`update_record.on_rejected`** (ADR-024 D14) is the step a run goes to when the record's own rules refuse the change. Without it a refused change fails the run. See [A refused change that goes on](workflow-interpreter.md#a-refused-change-that-goes-on-adr-024-d14-tick-1881).
- **Both can be published** (TICK-1883). `workflowdefs.PublishResultAndOnRejected` is the switch; with `false`, publish answers 422 `not_available` at `/steps/<key>/result` and `/steps/<key>/on_rejected`.

> **Deploy note.** Publish may accept `on_rejected` only once **every** worker and API process runs the code of TICK-1881. An older worker refuses such a step, and an older process can't read a `no_write` key row, so a run would fail during a rolling deploy. If a customer installation exists when this ships, the switch stays `false` for one release (PLAN-019 D-19-1).

## AI steps (ADR-012, TICK-1354)

The four types have one shape (`$defs/ai_step`) and run the same way. **Publish refuses all four, and a condition on `applied`, with `not_available`** (release N). S40 turns on `agent`; the others wait for a design (ADR-012-A3 P13).

| Field | Format |
|---|---|
| `agent` | required: `{"key", "version"}` of an `agent_version`; its existence isn't checked here |
| `autonomy` | `suggest` (if missing), `apply` or `act` |
| `threshold` | 0 to 1; nothing acts on it before S45 |
| `budget` | `max_turns` (1..50), `max_tool_calls` (0..100), `max_input_tokens` and `max_output_tokens` for each turn (up to the model port's constants), `max_cost` in millionths. A missing limit has its highest value; a missing `max_cost` is no limit |
| `apply` | required: `{"actions": [...]}`, 1 to 20 different names. There is no `apply.fields` (ADR-019 D13) |
| `approval_timeout` | a duration of at most 30 days, which is also the value if it is missing |

- **The run leaves an AI step once,** by one of the four paths. `agent.Outcome.Exit` (`internal/ai/agent`) is the table "Which path" of ADR-012-A3.
- **`{"type": "condition", "applied": "<AI step>"}`** holds if at least one action of that step ran (P15). `workerguard.AppliedActions` answers it from the run's own `agent_run`, else from `workflow_ref.ai_applied` (the copy a Retry makes, P16), else "no". While the agent is open, or if it was stopped, the answer is an error and never "no".
- **Both read `AllFields`:** what an agent did can depend on any field.

## Step types (ADR-024 D13, TICK-1881)

Each step type is one package below `internal/workflow/steptype`, and one value of `steptype.Type` says everything the platform knows about it:

```mermaid
flowchart LR
  subgraph P["steptype/condition, branch, timer, waitsignal, updaterecord, end"]
    T["steptype.Type"]
  end
  T --> R["steptype/registry<br/>All(), ByName()"]
  R -- "Reads, Decision, Directive" --> I["interp.NextStep"]
  R -- "Describe()" --> B["the builder: form, ways out,<br/>defaults, JSON Schema"]
  R -- "Kinds" --> G["tests: every kind is a rule<br/>of workerguard, and back"]
```

| Part of `Type` | Used for |
|---|---|
| `Name`, `Label`, `Description`, `Publishable`, `Defaults`, `Form`, `WaysOut`, `ReadOnlyIf` | the builder. `Describe()` adds the JSON Schema and puts them in the shape of the step types contract (`registry/testdata/step-types.json`) |
| `Reads` | what the way out depends on: a list of fields, every field, or an access policy |
| `Decision` | `condition`, `branch`: which step comes next. A pure function; call it through `Type.Decide` |
| `Directive`, `Kinds` | every other type: the engine's instruction, and the kinds it may have |
| `Suspension` | held or exempt while the tenant is suspended. All six are held |

- **A decision sees only what it lists.** `Type.Decide` passes the part of the record that `Reads` names, so a field that is read but not listed is never found.
- **`All()` is a list in a fixed order**, never a map and never filled by `init`: map order would break replay.
- **To add a step type:** its schema in `def/schema.json`, its package, one entry in `All()`. `registry`'s tests fail on a missing part, on an import of `interp`, of `internal/records`, of `internal/entitytypes` or of a database package, on `time.Now` and on a range over a map.

## Triggers (ADR-019 D7, D10, D11)

| `on` | `when` | `field`, `offset` |
|---|---|---|
| `record.created`, `record.updated` | optional | refused |
| `date.due` | optional | both required |

- `field` is a top-level property key (`end_date`), not a pointer. `offset` matches `^[+-]?P(0\|[1-9][0-9]{0,3})D$` and lies within ±3650 days; `-P30D` is 30 days before. `Trigger.OffsetDays()` returns it, 0 for the record events.
- `when` is a tree from `internal/condition`: one key per node, `{"all": [...]}`, `{"any": [...]}`, `{"not": {...}}` (ADR-010's shape) or a leaf `{"field": {"path", "op", "value"}}`, whose `eq`/`ne`/`in` mean exactly what a `condition` step means (`Condition.Holds` calls `condition.Field.Holds`). Limits: 1..16 children, 64 leaves, depth 8, 1..100 `in` values. `schema.json` checks only that `when` is an object; `condition.Parse` checks the rest and its pointers are reported under `/trigger/when`.
- The checks of a trigger against its record type are in [Check and publish](#check-and-publish-adr-024-d1-d4).

## Check and publish (ADR-024 D1, D4)

One function, `Store.check` in `internal/workflowdefs/check.go`, finds every
problem of a body. A check of a draft, a trial run and both ways to publish
call it, so they give the same answer for the same body.

```mermaid
flowchart LR
  C1["POST .../draft:check"] --> K
  C2["POST .../versions?dry_run=true"] --> K
  C3["POST .../versions"] --> K
  C4["POST .../draft:publish"] --> K
  subgraph K["Store.check"]
    direction TB
    D["def.Check<br/>shape, graph, when"] --> A["step types and features<br/>that can be published"]
    A --> E["checkSets, checkTrigger<br/>against the record type"]
  end
  K -- problems --> P["draft:check: 200 with problems<br/>the others: 422 with the same codes"]
  K -- "ok, check or trial run" --> T["the publish's audit entry,<br/>checked and not written,<br/>then names, labels, layout"]
  T -- "secret, or too large" --> Q["422 config_secret_in_content<br/>or change_too_large"]
  T -- ok --> N["count what is already due,<br/>write nothing"]
  K -- "ok, publish" --> V{"draft: is base_version<br/>still current?"}
  V -- no --> X["409 version_changed"]
  V -- "yes, or no draft" --> W["write version, date_sweep_state,<br/>chain, audit entry; delete the draft"]
  W -- "secret, or too large:<br/>all of it is undone" --> Q
```

- **Every check that can run runs**, on the parts that have the right shape.
  An answer has one problem for each pointer and at most 100, in a fixed order.
- **A very long path is shortened to its nearest parent.** If the path to a
  problem is longer than 1,024 bytes, the problem is `invalid` at the nearest
  parent whose path isn't. Several such problems under one parent are one
  problem.
- **Pointers name a step by its key** (`/steps/wait/next`). The second step
  with a key is named by its position (`/steps/2/key`).

| Code | Where |
|---|---|
| `loop` | the edge that closes a loop |
| `unreachable` | the step nothing leads to |
| `missing_target` | the edge, or `/start`, that names no step |
| `duration_out_of_range` | a wait under 1 second or over 30 days |
| `duplicate_key` | the second step's `/key` |
| `required` | the missing property, or a blank value (`""`) in a step's `set` for a field whose schema refuses it. A field that accepts an empty text may be blank: that clears it |
| `unknown_entity`, `entity_change` | `/trigger/entity`: no such record type; not the type this workflow has |
| `unknown_field` | a step's `set`, or `/trigger/when`: the record type has no such field |
| `secret_field` | a step's `set/<field>`, the `field` of a condition or a branch case, or the `path` of a leaf in `/trigger/when`: the record type marks the field `x-nava-secret` or `writeOnly` (ADR-004 R6). A version and its audit entry would hold the value, and auditors read both. Any value is refused, a blank one too. Stored versions still load and run |
| `null_comparison` | the `value` of a leaf in `/trigger/when`, of a condition or of a branch case that is `null`, or the `null` element of an `in` list (`/value/1`). An empty field is missing from the record and equals nothing, not even `null`, so `ne null` would be true for every record and `eq null` would find no empty field (ADR-019-E2 E2-4). `null` deeper inside a list or object value is allowed. `def.Parse` still accepts all of these, so stored versions load and run unchanged, and a draft with them can be saved |
| `entity_type_mismatch` | a condition's `policy/entity_type`: not the trigger's record type |
| `date_field_required` | `/trigger/field`: no filterable `format: date` property |
| `not_available` | a step type, or `linked` in `when`, that can't be used yet |
| `key` | the workflow's own key |
| `invalid` | everything else |

- **A trial run and `draft:check` refuse what the audit entry would refuse**:
  a value that looks like a secret, and a change too large or nested too deep
  to check. Both build the entry of the real publish (`versionEntry`), its diff
  from the newest version included, and pass it to `audit.Check`, which `audit.Append` runs
  too. The answer names the same place as the publish and never the value.
  `draft:check` does this only while the draft's `base_version` is current; a
  publish answers 409 first otherwise.
- **Names, labels and layout are checked too** (`checkShown`), after the body.
  They are not in the audit entry, so a publish and a trial run pass them to
  the same secret check themselves: all of what the new version stores, not
  only what changed. The answer points to `/name`, `/labels/<step>`,
  `/result_labels/<result>` or a place in `/layout`; for a secret in a key of
  the layout, to its parent.
- **`POST .../versions` can answer 422 for a place that isn't in its body**: it
  keeps the names, labels and layout of the previous version, and a version
  published before this check can hold a secret there. The way out is to
  publish a draft with a corrected name, label or layout.
- **A new version keeps** the name and layout of the previous one, and the
  labels of the steps and results it still has. `draft:publish` takes all of
  them from the draft.
- **`draft:publish` compares twice.** `If-Match` must name the draft (412), and
  the draft's `base_version` must be the current version (409
  `version_changed`, with who published the other one and when). After a
  refusal the draft is as it was.
- **On `draft:publish` and on discarding a draft, `If-Match` belongs to the
  request an `Idempotency-Key` stands for** (`idempotency.HashIfMatch`): the same key with another ETag is
  409 and does not replay the answer for an earlier draft.
- **`draft:check` counts open runs** by version, over at most 1,000 of them;
  `open_runs_capped` says there are more.

`GET /workflow-step-types` serves `Type.Describe()` of every type with
`Publishable`. Publish reads the same list, so the builder offers exactly what
publish accepts.

## Drafts (ADR-024 D1)

A workflow has at most one draft, shared by the tenant's admins, in
`workflow_drafts`. Its body is stored as sent and may be no valid definition:
only a check and a publish parse it. `internal/workflowdefs/drafts.go` holds the rules.

```mermaid
sequenceDiagram
    participant A as admin
    participant S as nava-core
    participant D as workflow_drafts
    A->>S: PUT .../draft, If-None-Match: * or If-Match
    S->>S: admin? key, body and sizes?
    opt create
        S->>D: lock the tenant's creates, count (at most 500)
    end
    S->>D: lock the row, compare the ETag
    alt another draft is there
        S-->>A: 412, current ETag, who saved it and when
    else
        S->>D: insert, or update with version + 1
        S-->>A: 200, new ETag
    end
```

- The ETag is `"<draft id>-<version>"`. The id is new for every new draft, so
  the ETag of a discarded draft never fits a later one.
- Label sizes are measured as PostgreSQL writes the `jsonb` (`LabelsSize`), so
  the API refuses exactly what the table's CHECK would.
- A draft writes no audit entry: it changes nothing that runs.
- Saving a draft doesn't look for secrets; publishing it does
  ([AR-TICK-1883-02](../security/accepted-risks.md)).
- Tenant admins only. The list and published versions are also for auditors,
  who see neither drafts nor keys that have only a draft.
- For a key that has only a draft, the list reads what starts it from the
  draft's body, in Go (`draftTrigger`): a `json` body may hold U+0000, which
  PostgreSQL refuses when it reads a member. A missing or malformed member
  makes the value null.

## On and off (ADR-024 D5)

`PUT .../state` (`Store.SetEnabled`) sets `enabled` and `switched_off_at` and
writes one `enable` or `disable` audit entry in the same transaction. Asking
for the state it has writes nothing. A workflow that is off starts nothing new;
its open runs go on, and it can be read and published, and stays off.

Switching a `date.due` workflow on again makes sure the tenant has a sweep
chain, and decides what happens to dates that passed meanwhile:

| Since the switch-off | `date_sweep_state` | Records that came due while it was off |
|---|---|---|
| Same day in the tenant's time zone | left alone | start at the next sweep |
| An earlier day | `sweep_from` and `swept_through` become today | do not start |
| `include_already_due` not swept yet (`swept_through` is NULL) | left alone | start, as the publish asked |

## Parse

`def.Check` returns the first 100 problems, sorted by path, and the parts that
have the right shape; `def.Parse` is `Check` that accepts no problem.

```mermaid
flowchart TB
  B[bytes] --> J{JSON?}
  J -- no --> E["'' invalid"]
  J -- yes --> S["schema.json, condition.Parse,<br/>values jsonb can't hold:<br/>required, invalid"]
  S --> U["durations 1s..30d:<br/>duration_out_of_range"]
  U --> K{"keys readable<br/>and unique?"}
  K -- no --> E3["duplicate_key;<br/>no check of the graph"]
  K -- yes --> G["edges and start: missing_target<br/>edges that close a loop: loop"]
  G --> H{"start and every edge<br/>are known?"}
  H -- yes --> R["steps not reached: unreachable"]
  H -- no --> O
  R --> O["sorted problems, or *Definition"]
```

- Paths are RFC 6901 pointers into the submitted document, sorted, one problem for each; a missing or extra property points at the property (`/steps/3/timeout`). The error never carries values.
- **Edges of a malformed step count** as far as they have the right shape: a timer without a duration still leads to its `next`. Steps are called `unreachable` only when every edge is known; a mistake in `format` or `trigger` doesn't matter for that.
- **Values PostgreSQL's `jsonb` can't hold are `invalid`** where they stand (`storable.go`): a string with `\u0000` or half a surrogate pair, and a number outside `numeric`, such as `1e999999`. Publish reads the stored body as `jsonb`. A draft may hold them.
- **Memory stays small for any body.** `condition.Problems` holds the limits on the number of problems and the length of a path while they are collected. Of a list with more than 200 steps, or more than 50 cases, only the first 201 or 51 items are checked against the schema; the list itself is `invalid`. A step with more than 50 cases counts as having an unknown edge.
- The schema is compiled per call with a loader that refuses every URL (D-3-18).
- `update_record.set` is checked against the entity schema at publish (P3-41), not here.

## Durations

`ParseDuration` is hand-written: `PnDTnHnMnS` only, each designator at most once and in order, at most 7 digits each, total within `MinWaitSeconds`..`MaxWaitSeconds` (1..2592000, the `workerguard.Directive` range). `Y`, months, `W`, fractions and signs are refused. `Step.WaitSeconds()` returns the parsed value.

## Conditions (`NextStep` contract)

`Condition.Holds(record)`: `eq` compares decoded JSON values (`1` equals `1.0`, no coercion of `"1"`); `ne` is its negation; `in` is `eq` against any element. A missing field equals nothing: `eq` and `in` are false, `ne` is true. JSON `null` present equals `null`; publishing refuses a comparison with `null` (`null_comparison`). Numbers compare by decimal value whether the record was decoded to `float64` or `json.Number`: a `float64` is taken at its shortest round-trip text, so `0.1` equals `0.1` and `1e-1`.

A `branch` evaluates its `cases` in array order; the first case that holds wins and its `next` is taken; `default` applies when none holds.

## Step and signal ids

`AssignStepIDs(def, prev)` keeps `prev`'s id for every key still present and draws `uuid.New()` (v4, crypto/rand) for new keys. Ids are never derived from a key. Signal ids share the map under `signal:<name>`. P3-41 calls it at publish and stores the map in the immutable version row.

Fixtures `testdata/fixture-v1.json` and `fixture-v2.json` (v2 changes the condition value after the timer) commit their maps in `*.ids.json`; v2 reuses v1's ids, so recorded histories replay.
