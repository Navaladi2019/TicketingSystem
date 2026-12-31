# Metadata engine: compiling and classifying entity definitions

`internal/metadata` (P3-03, TICK-341; PLAN-003 D-3-2, D-3-4, D-3-5, D-3-18)
turns a tenant's entity definition into a `*Compiled` that validates records,
fills defaults and is compared with the previous version. The package is pure:
no database, network or file-system code (`import_test.go` checks the graph).

```mermaid
flowchart LR
  D[Definition<br/>key, schema, prefix,<br/>fixed columns, states] --> S[scan: size, depth,<br/>duplicate keys]
  S --> W[walk: local $ref only,<br/>top-level default,<br/>x-nava-unique and<br/>x-nava-filterable only]
  W -- "x-nava-searchable or<br/>nested x-nava-filterable" --> R[RefusalError]
  W --> J[fresh jsonschema.Compiler<br/>deny-all loader, format asserted]
  J --> X[defaults satisfy own schema,<br/>fixed-column types, state enum]
  X --> C[*Compiled]
  C --> V[Validate → FieldError path, keyword]
  C --> A[ApplyDefaults → copy, missing keys only]
  C --> F[Filterable → Key, ValueType]
  C --> K[Classify prev, next → Compat, paths]
```

## Closed root

The root must set `"additionalProperties": false` and must not use
`patternProperties` (TICK-341 review). Otherwise a row could already hold a key
that a later version types, and "add an optional property" would not be
provably Compatible. A local `$ref` must target a subschema the walker checks
(or an anchor one declares), and `$id` is allowed only at the root.

## Rules that are review blockers

- **No loader.** v6's `NewCompiler()` installs `FileLoader{}`. Every compiler
  gets `UseLoader(denyAllLoader{})`. A `$ref`/`$dynamicRef` that does not start
  with `#` is refused before compiling; the loader is the backstop.
- **One compiler per `Compile`.** A compiler caches resources and compiled
  schemas; a shared one could hand tenant B tenant A's schema.
- **Fail-closed classification.** Only the listed changes are Compatible or
  NeedsBackfill; anything else, including widening `maxLength`, dropping
  `pattern` or any unknown keyword change, is Breaking.

## Caps

| Constant | Value | Meaning |
| --- | --- | --- |
| `MaxSchemaBytes` | 64 KiB | Largest `Definition.Schema` |
| `MaxSchemaDepth` | 32 | Deepest object/array nesting, in `Schema` and in `Categories`; the root is depth 1 |
| `MaxCategoriesBytes` | 64 KiB | Largest `Definition.Categories` |
| `MaxCategories` | 50 | Most categories in one definition |

## Secret-marked properties (`writeOnly`)

A top-level property may carry `x-nava-secret: true` or `writeOnly: true`. On
this platform, for a record, `writeOnly` is narrowed from JSON Schema's
"accepted, not returned" to **"never accepted in a record"**: a value at a
marked path is refused with `422 audit_secret_in_diff`. The marker is also a
definition-time rule (ADR-004-E5 D9): create and publish refuse a definition
that requires a marked property, through `required` or `dependentRequired`, at
the root or in any subschema that applies at the root instance location
(`allOf`, `anyOf`, `oneOf`, `if`, `then`, `else`, `not`, `dependentSchemas`),
with `422 definition_secret_required` and `errors[].pointer` naming the
offending entry. No record could satisfy such a definition. The marker itself,
on a property that is not required, stays legal.

## Filterable properties (`x-nava-filterable`)

ADR-006 D8 (P7-03, TICK-743). `"x-nava-filterable": true` is allowed only
directly on a top-level property, and `Compiled.Filterable()` lists the
flagged properties, sorted, with the `fieldindex.ValueType` their values are
stored as:

| Property schema | `ValueType` |
| --- | --- |
| `"type": "string"` (any other `format`, with or without `enum`), or no `type` and an `enum` of strings only | `text` |
| `"type": "string"` with `format: date-time` or `date` | `ts` |
| `"type": "number"` or `"integer"` | `num` |
| `"type": "boolean"` | `bool` |
| `"type": "array"` whose `items` is one of the above | the element's type |

The value type is read from the property's own `type`, `format` and `enum`,
so a flagged property may not use `$ref`, `$dynamicRef`, `allOf`, `anyOf`,
`oneOf`, `not` or `if`/`then`/`else` (nor `prefixItems`/`contains` for an
array). A type list such as `["string","null"]` is refused too.

| Case | Answer |
| --- | --- |
| The flag anywhere else (nested, `$defs`, in an applicator, `items`, the root), with any value | `*RefusalError` → 422 `filterable_field_not_top_level` |
| `x-nava-searchable` anywhere, with any value (reserved until RFC-016) | `*RefusalError` → 422 `searchable_not_available` |
| A top-level flag with a non-boolean value or a type outside the table | `*ErrInvalidDefinition` → 422 `invalid_definition` at the flag |
| `Classify`: a property flagged in `prev` whose value type in `next` differs (or is unsupported), flagged in `next` or not | `*RefusalError` → 422 `filterable_field_type_change` at the property |

Refusals come ahead of every other problem in the definition, searchable
first. Adding or removing the flag is Compatible; any other change to the
property keeps its usual class (`integer` → `number` stays Breaking on the
`type` keyword but keeps `num`, so it is not a type-change refusal).

## Categories

`Definition.Categories` gives each category of a type its own fields, on top
of the shared ones (ADR-015 D1 to D3, TICK-1462). The rules are the ADR's; this
is where they run.

```mermaid
flowchart LR
  L["Compile: every read"] --> P["parseCategories:<br/>shape, selector, names"]
  N["CompileNew: create, publish, seed"] --> P
  P -- "a name defined twice, nothing else wrong" --> X["CategoryFieldConflictError"]
  P --> C["*Compiled"]
  N --> M["checkMerged: all of Compile's schema<br/>checks, once per category"]
  C -- "first record of a category" --> S["that category's merged schema"]
```

- **Cache.** `entitytypes.compileKey` hashes `Categories`. All tenants share
  the cache, so an input left out would let one tenant's definition check
  another's records.
- **`Validate`** takes the fields of other categories out of the record,
  reports each as `not_in_category`, and checks the rest. It never reports a
  missing category-required field: the write pipeline does (D4).
- **Publish** keeps the stored categories when the request has none
  (`PublishInput.ClearCategories` says the request sent `null`).
- **Search quota (D9).** Shared plus the largest category's flagged fields, in
  the new version, stay within the type's limit; at most 15 registry rows, those
  being removed included.

## Limits on one validation

A record of under 1 MB could keep a core busy for over a minute (TICK-1954).
`Validate` therefore has two limits (`worklimit.go`, `validate.go`):

```mermaid
flowchart LR
  R["record"] --> W{"work over maxWork?"}
  W -- yes --> X["one problem:<br/>path empty, code schema"]
  W -- no --> L["jsonschema library<br/>and our own checks"]
  L --> P["first 100 problems<br/>by path, then code"]
```

- **Work.** Before the library is called, `checker.work` walks the plan of the
  schema and the record together and adds the cost of each rule on each value.
  It counts steps, never time, so a record gets the same answer on every server.
  It is meant to be too high rather than too low: every rule that can fail
  counts as failed, and every branch of an `anyOf` as tried.
- **Nesting.** A record on which the library would nest its calls deeper than
  `maxNested` is refused in the same way, as that could use up the stack.
- **Problems.** `AddFieldError` keeps the limit where the write pipeline adds
  problems of its own.
- **Default values.** All defaults of a type together have the work limit of one
  validation. `CompileNew` refuses a type over it, at the default that goes
  over. `Compile`, which reads published types, leaves that default and those
  after it unchecked. Nothing else about a type is limited.
- **A new keyword** needs its cost in `planWork` and its subschemas in `link`,
  and a row in `BenchmarkAtTheLimit`.

### Measured times

The target is at most 2 s for one validation. Measured on 2026-12-30 on a cloud
server (AMD EPYC, exact model not shown, 4 cores, 8 GB) with Go 1.27.5, at least
five runs each. **A slower server needs longer**: the first case below took 24 to
29 s on a laptop before the limit.

Records just under the limit (`BenchmarkAtTheLimit`), the slowest kinds:

| Kind of work | Median | Slowest |
| --- | --- | --- |
| items of the right type | 1.8 s | 1.96 s |
| unknown members | 1.6 s | 1.7 s |
| `uniqueItems` on a large object | 1.2 s | 1.5 s |
| length of a long text | 1.1 s | 1.2 s |
| every other kind | under 0.9 s | under 0.9 s |

The records that were slow (`BenchmarkSlowRecords`), median before and after the
limit. "Most" is as many branches as fit in a type of 64 KB.

| Record | Branches | Before | After |
| --- | --- | --- | --- |
| 400,000 items of a wrong type | 25 | 6.4 s | 8 ms |
| 400,000 items of a wrong type | most | not run: needs too much memory | 8 ms |
| `uniqueItems` on 150,000 items | 25 | 0.29 s | 0.25 s |
| `uniqueItems` on 150,000 items | 200 | 2.2 s | 11 ms |
| `uniqueItems` on 150,000 items | most | 22 s | 11 ms |
| `multipleOf` with 21 digits | 1,620 | 1.6 s | under 1 ms |
| `multipleOf` with 21 digits | most | 2.0 s | under 1 ms |
| `multipleOf` with 40 digits | 1,000 | 0.76 s | under 1 ms |
| `multipleOf` with 40 digits | most | 0.87 s | under 1 ms |

All but `uniqueItems` with 25 branches are now refused for too much work.

## Values the database can't store

A JSON number can be larger, or have more decimals, than PostgreSQL's `numeric`
holds, and a `jsonb` column refuses it: more than 131,072 digits before the
point or 16,383 after it. `1e999999` is one in 8 characters. Such a number was
a 500 (TICK-1956). `jsonnum.FitsNumeric` decides from the text alone, without
writing the number out:

| Where | Checked by | Answer |
| --- | --- | --- |
| a record: create, update, and every other write of the pipeline | `AddUnstorable`, after `Validate` | 422 `record_invalid`, rule `range`, at the number |
| a type: create and publish | `CheckStorable` | 422 `invalid_definition`, rule `invalid`, at the number |
| a workflow | `def.Check` | a problem with rule `invalid`, at the number |

Each reports at most 100 problems of one document.

`jsonb` can't hold a NUL character (`\u0000`) either. The same three checks
refuse a text or a name with one: rule `characters` in a record, `invalid` in a
type or a workflow.

## Numbers that are long when written out

`1e131071` fits in the database, but PostgreSQL and the server write it out as
131,072 digits in every answer. A request of 2 KB could store a record whose
answer was 31 MB (TICK-1967). So the numbers of one document may take 1 MiB
(1,048,576 characters, `jsonnum.MaxWrittenLength`) together.
`jsonnum.WrittenLength` works out the length PostgreSQL prints from the text
alone; `TestNumberLengthIsPostgreSQLs` compares the two. A number the database
can't store counts as 0 and keeps its own error.

| Where | Checked by | Answer |
| --- | --- | --- |
| a record: create, update, an action's edits | `checkNumbers` in `internal/records/pipeline/numbers.go` | 422 `record_invalid`, rule `numbers_too_long` |
| a type: create and publish, schema and categories together | `CheckStorable` | 422 `invalid_definition`, rule `invalid`, at the larger of the two |
| a workflow: check and publish | `workflowdefs.Store.checkBody` | 422 `workflow_definition_invalid`, rule `invalid`, at `""` |
| an action document: trial and publish | `actionstore.Store.Publish` | 422 `invalid_actions`, rule `limit_exceeded`, at `""` |

The last three run only on a publish, so what was stored earlier still loads.

For a record:

- **Two limits.** `data` and `dormant_data` have 1 MiB each. `dormant_data` is
  checked only when the category changes.
- **Growth only.** A column over the limit is accepted if it gets no longer.
- **Defaults don't count.** The check runs before `ApplyDefaults`, and the
  schema backfill (`OpMaterialize`) skips it. The type's limit bounds what
  defaults add.
- **Hidden fields.** A refusal must not tell how long a number is that the
  caller may not read. For a user's or an AI's write, a hidden field counts only
  with the numbers sent in it, never with the stored or merged value, and not at
  all in the total before the write.
- **Writes without a user's permissions** (`rule`, `workflow`, `function`,
  `system`) count only the numbers they send, 1 MiB together. What is stored
  never counts, in `data` or `dormant_data`. Otherwise a user could fill a
  record, see whether a workflow's write was saved, and learn the length of a
  number they may not read. They could also block the workflow's step.
  **A source of these that can send values read from a record needs a new
  decision:** today a workflow sends only fixed values from its definition.
- **The field named** is the sent one with the longest numbers, or the category
  field if none has a number.

```mermaid
flowchart TD
  S{"a user's or an AI's write?"}
  S -- no --> T["count only the numbers sent"]
  T --> U{"over 1 MiB?"}
  U -- no --> OK
  U -- yes --> F
  S -- yes --> A["data and dormant_data after the write:<br/>count every number"]
  A --> B{"either over 1 MiB?"}
  B -- no --> OK["go on"]
  B -- yes --> C["look up the caller's hidden fields"]
  C --> D["count again: readable fields,<br/>and what was sent in hidden ones"]
  D --> E{"over 1 MiB, and<br/>longer than before?"}
  E -- no --> OK
  E -- yes --> F["422 numbers_too_long"]
```

## Compatibility classes

| Class | Changes |
| --- | --- |
| Compatible | add an optional property (with or without a default); widen an `enum`; add a state or transition; change `title`, `description`, `$comment`, `examples`; add or remove `x-nava-filterable`; add, change or remove the form layout (ADR-014 L3); add categories, a category or a category field; change what a category requires; retire a category or undo it (ADR-015 D6) |
| NeedsBackfill | add a required property that has a default; add a default to an existing property; make an existing property required when the next version has a default for it (ADR-009 D14) |
| Breaking | everything else: change a `type`, narrow or add an `enum`, add a required property with no default, remove a property, change `FixedColumns` or `NumberPrefix`, change or remove a default, add or remove `x-nava-unique`, make a property required without a default, make a property optional, remove a state or transition, change the initial state, remove categories, a category or a category field, change the selector, any other keyword change |

A NeedsBackfill version, and any version that adds a top-level default,
queues a schema backfill in the publish transaction (ADR-009 D1). Compile
refuses a property that has both a `default` and `x-nava-unique` when a
definition is created, published or seeded (`metadata.CompileNew`, ADR-009
D13): a backfill would write the same value into every record that lacks the
key. A stored version that already has the pair still compiles when it is
read.

Paths are JSON pointers into the definition's JSON form
(`/schema/properties/priority/default`, `/states/initial`). Seed definitions
`incident`, `request` and `change` are in `internal/metadata/templates/`
(`metadata.Template(key)`, used by P3-06).
