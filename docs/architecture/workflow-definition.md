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
| `end` | `result` (optional): `^[a-z][a-z0-9_]{0,39}$` | none |

Unknown fields are refused everywhere, so a client cannot send a step `id`, an expression or a field reference in a duration or edge. Durations and edges are literals of the definition (TICK-363).

- **`end.result`** (ADR-024 D12) names how the run ended, for people. The interpreter ignores it.
- **`update_record.on_rejected`** (ADR-024 D14) is the step a run goes to when the record's own rules refuse the change. Without it a refused change fails the run. See [A refused change that goes on](workflow-interpreter.md#a-refused-change-that-goes-on-adr-024-d14-tick-1881).
- **Neither can be published yet.** `workflowdefs.Store.Publish` answers 422 `not_available` at `/steps/<key>/result` and `/steps/<key>/on_rejected`, one entry each, on a dry run too. A stored version that has them loads and runs.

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
- **Publish checks (P19-07).** `workflowdefs.Store.Publish` adds three 422s that need more than the definition: `unknown_field` inside `/trigger/when` (a leaf names a property the entity lacks), `date_field_required` at `/trigger/field` (not a filterable `format: date` property) and `invalid` at `/trigger/on` (`include_already_due` with another trigger). A malformed `when` is `invalid`. One refused publish reports at most 100 malformed places (`parseFields`). S77 read both features but refused to publish them (D14); S78 removed that refusal.

```mermaid
flowchart LR
  P[publish body] --> D["def.Parse<br/>(schema + condition.Parse)"]
  D -- problems --> I["422 invalid"]
  D -- ok --> A{"checkSets, checkTrigger<br/>(entity schema)"}
  A -- problems --> N["422 unknown_field,<br/>date_field_required, ..."]
  A -- "ok, dry_run" --> C["count already due,<br/>write nothing"]
  A -- ok --> W["write version,<br/>date_sweep_state, chain"]
  S[stored version] --> D2[def.Parse] --> R[interpreter]
```

## Drafts (ADR-024 D1)

A workflow has at most one draft, shared by the tenant's admins, in
`workflow_drafts`. Its body is stored as sent and may be no valid definition:
only publish parses it. `internal/workflowdefs/drafts.go` holds the rules.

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
- Tenant admins only. The list and published versions are also for auditors,
  who see neither drafts nor keys that have only a draft.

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

```mermaid
flowchart LR
  B[bytes] --> J{JSON?}
  J -- no --> E["ErrInvalidDefinition{Paths: ['']}"]
  J -- yes --> S{schema.json}
  S -- fail --> E2["ErrInvalidDefinition{leaf pointers}"]
  S -- ok --> K{keys unique}
  K -- fail --> E3[".../key"]
  K -- ok --> G{edges + start known,<br/>durations 1s..30d}
  G -- fail --> E4[".../next, .../duration, /start"]
  G -- ok --> C{acyclic}
  C -- fail --> E5["edge closing the cycle"]
  C -- ok --> R{all reachable<br/>from start}
  R -- fail --> E6["/steps/i"]
  R -- ok --> D[*Definition]
```

- Paths are RFC 6901 pointers into the submitted document, sorted, deduplicated; a missing or extra property points at the property (`/steps/3/timeout`). The error never carries values.
- The schema is compiled per call with a loader that refuses every URL (D-3-18).
- `update_record.set` is checked against the entity schema at publish (P3-41), not here.

## Durations

`ParseDuration` is hand-written: `PnDTnHnMnS` only, each designator at most once and in order, at most 7 digits each, total within `MinWaitSeconds`..`MaxWaitSeconds` (1..2592000, the `workerguard.Directive` range). `Y`, months, `W`, fractions and signs are refused. `Step.WaitSeconds()` returns the parsed value.

## Conditions (`NextStep` contract)

`Condition.Holds(record)`: `eq` compares decoded JSON values (`1` equals `1.0`, no coercion of `"1"`); `ne` is its negation; `in` is `eq` against any element. A missing field equals nothing: `eq` and `in` are false, `ne` is true. JSON `null` present equals `null`. Numbers compare by decimal value whether the record was decoded to `float64` or `json.Number`: a `float64` is taken at its shortest round-trip text, so `0.1` equals `0.1` and `1e-1`.

A `branch` evaluates its `cases` in array order; the first case that holds wins and its `next` is taken; `default` applies when none holds.

## Step and signal ids

`AssignStepIDs(def, prev)` keeps `prev`'s id for every key still present and draws `uuid.New()` (v4, crypto/rand) for new keys. Ids are never derived from a key. Signal ids share the map under `signal:<name>`. P3-41 calls it at publish and stores the map in the immutable version row.

Fixtures `testdata/fixture-v1.json` and `fixture-v2.json` (v2 changes the condition value after the timer) commit their maps in `*.ids.json`; v2 reuses v1's ids, so recorded histories replay.
