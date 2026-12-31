---
title: "Core: metadata engine (entity definitions and versions)"
section: system
status: delivered
normative: docs/architecture/metadata-engine.md
sources: [docs/architecture/metadata-engine.md, internal/metadata/compile.go, internal/metadata/classify.go, internal/metadata/layout.go, internal/metadata/validate.go, internal/metadata/worklimit.go, internal/metadata/metadata.go, internal/entitytypes/entitytypes.go, internal/entitytypes/audit.go, internal/entitytypes/secretrequired.go, internal/server/entitytypes.go, internal/entitytypes/backfill.go, internal/entitytypes/fieldindex.go, internal/tenantlimits/tenantlimits.go, internal/entitytypes/numbering.go, internal/metadata/categories.go, internal/metadata/filterable.go, internal/metadata/formschema.go, internal/entitytypes/externalaccess.go, internal/externalaccess/externalaccess.go]
packages: [internal/metadata, internal/entitytypes]
adrs: [ADR-001, ADR-004-E5, ADR-006, ADR-009, ADR-014, ADR-015, ADR-017]
stories: [S21, S22, S29, S19, S54, S59, S78, S69]
invariants: [I4, I8]
operations: [createEntityType, publishEntityTypeVersion, getEntityType, getEntityTypeVersion, listEntityTypes, listEntityTypeBackfillFailures]
tables: [entity_definitions, entity_definition_versions, schema_backfills, tenant_limits]
tests: [TestCheckTriggerReferences, TestEntityTypeProtectsTheDateTriggerField, TestDateFilterable, TestDateTriggerPublishRacesAnUnflag, TestCompileRefusesExternalRefs, TestCompilerLoaderDeniesEverything, TestSharedCompilerWouldLeak, TestNoDatabaseOrNetworkImports, TestCompileCapsAreInclusive, TestClassify, TestCheckSchemaSecretRequired, TestPublishRefusalsAndFailures, TestCreateRefusals, TestValidateReportsEachKindOfFailure, TestApplyDefaults, TestUpdateUnderNewVersionFillsDefaults, TestClassifyRequiredWithExistingDefault, TestCompileNewRefusesDefaultWithUnique, TestPublishAddingADefaultWritesOneJobAndOneOutboxRow, TestPublishAddingNoDefaultWritesNoJob, TestPublishDefaultWithUniqueIsRefusedAndWritesNothing, TestRolledBackPublishAfterJobInsertWritesNoJobAndNoOutboxRow, TestPublishReplayWithADefaultKeepsOneVersionOneJobOneOutboxRow, TestStoredDefaultWithUniqueStillReadsAndWritesButPublishIsRefused, TestPublishUnflagFlipsToRemoving, TestPublishReflagWhileRemovingIsBusyThenBackfills, TestPublishHonoursTheTenantsRaisedLimit, TestGetEntityTypeCarriesTheNewestBackfillJob, TestGetEntityTypeBackfillRemainingIsCappedAt1001, TestListBackfillFailuresPagesThroughEveryFailureOnce, TestBackfillRoutesDoNotSayWhetherATypeExists, TestListBackfillFailuresRefusesABadLimitAndWritesNothing, TestImmutableKeywordCompiles, TestImmutableKeywordMisplaced, TestClassifyImmutableKeyword, TestRequiredPropertiesAndPropertyEnum, TestFieldTokenPublishRules, TestFieldTokenKeptLinkIsRechecked, TestLayoutRefused, TestLayoutAccepted, TestLayoutRequiredExemptions, TestLayoutErrorsAreCapped, TestLayoutRoundTrips, TestClassifyIgnoresTheLayout, TestLayoutStaysValidWhenAPropertyIsAdded, TestPublishReportsABreakingChangeBeforeAKeptLayout, TestKeptLayoutDoesNotHideABreakingChange, TestLayoutOnlyPublishIsCompatibleAndTouchesNoRecord, TestLayoutRefusalsNameThePointerAndWriteNothing, TestPublishWithoutALayoutKeepsItAndNullRemovesIt, TestRepublishLinkedKeepsTheLayout, TestCreateWithALayoutIsRefusedAndWritesNothing, TestCategoriesAccepted, TestCategoriesRefused, TestCategoryFieldConflict, TestClassifyCategories, TestFormSchema, TestCompileCacheSeparatesCategories, TestCompileKeyCoversEveryDefinitionField, TestCategoriesSearchQuota, TestCategoriesAreStoredReadAndAbsentWithoutThem, TestCategoriesPublishKeepsClearsAndRefuses, TestCategoriesSwitchOffRefusesAndWritesNothing, TestCategoriesAccessMaskCapabilitiesAndNoComputedMask, TestPublishRefusesAnExposedWritableUniqueFieldEvenWhileAccessIsOff, TestPublishRefusesAListedTypeWithNoRequesterColumn, TestCreateRefusesAListedTypeWithAWritableUniqueField, TestCreateRefusesAListedTypeWithNoRequesterColumn, TestRecordOverTheWorkLimitIsRefused, TestSlowRecordsAreCountedAsSlow, TestValidateKeepsTheFirstProblems, TestCategoryProblemsAreLimited, TestDefaultsOverTheWorkLimit]
---

## Purpose

A tenant describes each entity type (incident, request, change, or its own) as
a JSON Schema 2020-12 document plus a number prefix, fixed-column mapping and
state model. The metadata engine turns that definition into a
`*metadata.Compiled`, the one object every record write validates against, and
decides whether a new version can be published over the current one. This
page shows where each step lives; the rules themselves are in the normative
[metadata-engine.md](../../../architecture/metadata-engine.md).

## Entry point

- HTTP: `createEntityType` and `publishEntityTypeVersion` in
  `internal/server/entitytypes.go`.
- Go: `entitytypes.Store.Create` and `entitytypes.Store.Publish`
  (`internal/entitytypes/entitytypes.go`), which call `metadata.Compile` and
  `metadata.Classify`.
- Read side, used by the record pipeline: `entitytypes.Store.Current` and
  `entitytypes.Store.Version` (the `pipeline.DefinitionReader` interface), and
  `entitytypes.Store.QueueCurrent` for the batched prefetch.

`internal/metadata` is pure: no database, network or file-system import.
`internal/entitytypes` is the database half.

```mermaid
flowchart TD
  R[POST or PUT entity type] --> SS["entitytypes.CheckSchemaSecrets<br/>CheckSchemaSecretRequired"]
  SS --> C["metadata.Compile(Definition)<br/>compile.go"]
  C -- invalid --> E1[ErrInvalidDefinition]
  C --> P{create or publish?}
  P -- create --> I1["Store.Create: key and prefix free,<br/>INSERT entity_definitions + version 1,<br/>auditVersion"]
  P -- publish --> L["Store.Publish: SELECT ... FOR UPDATE<br/>on entity_definitions"]
  L --> K["metadata.Classify(prev, next)<br/>classify.go"]
  K -- Breaking --> E2[BreakingError paths]
  K -- Compatible / NeedsBackfill --> Y["Compiled.CheckLayout<br/>layout.go"]
  Y -- invalid --> E3[ErrInvalidLayout]
  Y -- valid or no layout --> I2["INSERT entity_definition_versions N+1,<br/>UPDATE current_version, auditVersion"]
  I1 --> D[(entity_definitions,<br/>entity_definition_versions)]
  I2 --> D
  D --> W["record pipeline:<br/>Store.Current -> Compiled.ApplyDefaults,<br/>Compiled.Validate"]
```

## Steps

| # | Step | Where | Invariant | Proving test |
|---|---|---|---|---|
| 1 | Refuse a schema that marks a property secret and also requires it, or carries a secret-looking default | `entitytypes.CheckSchemaSecrets` (`audit.go`), `entitytypes.CheckSchemaSecretRequired` (`secretrequired.go`) | ADR-004-E5 D9 | `TestCheckSchemaSecretRequired`, `TestAdversarialSecretDefaultIsRefused` |
| 2 | Scan size and depth, walk the schema (local `$ref` only, closed root), compile with a fresh `jsonschema` compiler and a deny-all loader | `metadata.Compile` (`compile.go`), `denyAllLoader`, `walker.walk`, `walker.checkRefs` | One compiler per call, so no tenant sees another's schema | `TestCompileRefusesExternalRefs`, `TestCompilerLoaderDeniesEverything`, `TestSharedCompilerWouldLeak`, `TestCompileCapsAreInclusive` |
| 3 | Check defaults against their own schema, fixed-column types and the state enum | `metadata.Compile` | A definition the pipeline cannot satisfy never stores | `TestCompileRefusesBadStateModelsAndShapes`, `TestCompileAcceptsBaseDefinition` |
| 3a | Create, publish and seed only: refuse a property with both `default` and `x-nava-unique` (S29, ADR-009 D13). A stored version that already has the pair still compiles on read | `metadata.CompileNew` (`compile.go`) | A backfill never writes one value into a unique field twice | `TestCompileNewRefusesDefaultWithUnique`, `TestPublishDefaultWithUniqueIsRefusedAndWritesNothing`, `TestStoredDefaultWithUniqueStillReadsAndWritesButPublishIsRefused` |
| 4 | Create: key, then prefix uniqueness; insert type and version 1 with `compat = 'initial'`; append the config audit entry | `entitytypes.Store.Create`, `auditVersion` | Every config change is audited in the same transaction | `TestCreateRefusals` |
| 4a | S78, on a publish: refuse a version that removes, un-flags or changes the `format: date` of a field that the current version of a `date.due` workflow uses. It runs under step 5's row lock but before the classification, because this refusal can name the workflow | `entitytypes.checkTriggerReferences`, `metadata.Compiled.DateFilterable` | ADR-019 D10: a date trigger never loses the index the sweep reads | `TestEntityTypeProtectsTheDateTriggerField`, `TestCheckTriggerReferences`, `TestDateTriggerPublishRacesAnUnflag` |
| 4b | S69, on create and publish: refuse a type on the tenant's outside-access list that has a unique field outside users may write, or no requester column | `entitytypes.checkExternalAccess` (`externalaccess.go`) | ADR-017 D17: [why](#types-outside-users-can-reach-s69) | `TestPublishRefusesAnExposedWritableUniqueFieldEvenWhileAccessIsOff`, `TestPublishRefusesAListedTypeWithNoRequesterColumn` |
| 5 | Publish: lock the type row, compile the next version, classify it against the current one | `entitytypes.Store.Publish`, `metadata.Classify` (`classify.go`) | Fail-closed classification: anything not listed is Breaking | `TestClassify`, `TestClassifyRemoveTransition`, `TestPublishRefusalsAndFailures` |
| 5a | S54: check the form layout, sent or kept, against the new schema. It runs after step 5, so a removed property is reported as breaking even when a kept layout names it | `metadata.Compiled.CheckLayout` (`layout.go`), called from `Store.Publish` | ADR-014 L2 | `TestLayoutRefused`, `TestKeptLayoutDoesNotHideABreakingChange` |
| 6 | Insert version N+1 (number from `max(version) + 1` under the row lock), move `current_version`, audit | `entitytypes.Store.Publish` | Concurrent publishes queue and number with no gap or duplicate | `TestPublishRefusalsAndFailures` |
| 6a | When the new version adds a top-level default, or is NeedsBackfill: insert a `pending` `schema_backfills` job and its `schema.backfill` outbox row in the same transaction (S29, ADR-009 D1). A version that adds no default writes neither | `entitytypes.queueBackfill` (`backfill.go`), `outbox.EnqueueSchemaBackfill` | I6: the job and its start commit with the version or not at all | `TestPublishAddingADefaultWritesOneJobAndOneOutboxRow`, `TestPublishAddingNoDefaultWritesNoJob`, `TestRolledBackPublishAfterJobInsertWritesNoJobAndNoOutboxRow`, `TestPublishReplayWithADefaultKeepsOneVersionOneJobOneOutboxRow` |
| 6b | S19: when the new version links a number format with `{field:<key>}` tokens (a new link or a kept one), check each token's property: `required`, `x-nava-immutable`, an `enum` of strings every value of which the format maps, not masked (the type's current ACL) and not secret | `entitytypes.checkFieldTokens` (`numbering.go`), called from `Store.Publish` | ADR-005 §3.4 rules 1-4; a schema upgrade cannot drop a rule the format relies on | `TestFieldTokenPublishRules`, `TestFieldTokenKeptLinkIsRechecked`, `TestFieldNumberAttackSchemaUpgradeCannotDropAFieldRule` |
| 7 | Change numbering mode (`gaps` or `gapless`) with its own audited config entry | `entitytypes.Store.SetNumberingMode` | See [core-numbering](core-numbering.md) | `TestP336fSetNumberingMode`, `TestP336fNumberingModeCrossTenant` |
| 8 | Use at write time: defaults then validation against the **current** version; stored rows are read under the version they were written with | `metadata.Compiled.ApplyDefaults`, `metadata.Compiled.Validate` (`validate.go`), called from `pipeline.write.create` / `write.update` | I4: JSON Schema runs before every write | `TestApplyDefaults`, `TestValidateReportsEachKindOfFailure`, `TestUpdateUnderNewVersionFillsDefaults` |

The tenant on every statement comes from the caller's `tenancy.InTenantTx`
transaction (row-level security plus the explicit `tenant_id` the inserts
take). See [core-tenancy](core-tenancy.md).

## Errors

| Error | Where | HTTP |
|---|---|---|
| `*metadata.ErrInvalidDefinition` (sorted JSON pointers) | `metadata.Compile` | `422 invalid_definition` |
| `*metadata.ErrInvalidLayout` (S54; at most 100 errors, sorted by pointer) | `metadata.ParseLayout`, `Compiled.CheckLayout` | `422 invalid_layout` |
| `entitytypes.ErrKeyExists` | `Store.Create` | `409 entity_type_exists` |
| `entitytypes.ErrPrefixTaken` | `Store.Create` | `409 number_prefix_taken` |
| `*entitytypes.BreakingError{Paths}` | `Store.Publish` | `422 schema_breaking_change` |
| `*entitytypes.TriggerReferenceError{Refs}` (S78) | `Store.Publish` (`checkTriggerReferences`) | `422 trigger_reference` at `/definition/schema/properties/<field>`, with the workflow's key in `detail` ([Date sweep](../workflows/date-sweep.md#the-date-field-is-protected)) |
| `*entitytypes.ExternalAccessError{Violations}` (S69) | `Store.Create`, `Store.Publish` (`checkExternalAccess`) | `422 external_unique_field` or `422 external_requester_missing` |
| `*entitytypes.SecretRequiredError` | `CheckSchemaSecretRequired` | `422 definition_secret_required` |
| `*entitytypes.SecretInContentError` | `CheckSchemaSecrets` | `422 config_secret_in_content` |
| `*entitytypes.FieldTokenError{Rule, Field, Format}` (S19) | `Store.Publish` (`checkFieldTokens`) | `422 number_format_invalid` at `/definition/schema/properties/<key>`, rule `required`, `immutable`, `enum` or `masked` |
| `entitytypes.ErrNotFound` | `Store.Publish`, `Store.GetVersion` | `404 not_found` (another tenant's type is the same 404) |

The mapping is in `internal/server/entitytypes.go`; codes and statuses are in
`api/errors.yaml`.

## Limits on checking one record

A small record can be slow to check against a type with many rules. Two limits
in `Compiled.Validate` keep one check short:

- **Work.** The work is counted before the check starts. A record over the limit
  is refused with one problem: path `""`, code `schema`. The count uses steps,
  not time, so every server gives the same answer
  (`TestRecordOverTheWorkLimitIsRefused`, `TestSlowRecordsAreCountedAsSlow`).
- **Problems.** A refusal lists at most 100 problems: the first by path, then by
  code. This includes the problems the write pipeline adds for categories
  (`TestValidateKeepsTheFirstProblems`, `TestCategoryProblemsAreLimited`).

The default values of a type have the same work limit. Creating or publishing a
type over it is refused at the path of that default. A type that is already
published still loads (`TestDefaultsOverTheWorkLimit`).

The target is 2 s for one check. The slowest kind of record just under the limit
took 1.96 s on the server used for the timing; a slower server needs longer. The
costs and all times are in
[metadata-engine.md](../../../architecture/metadata-engine.md#limits-on-one-validation).

## Compatibility classes

The full lists are in the normative note. In short:

| Class | Publish | Example |
|---|---|---|
| Compatible | accepted | add an optional property; widen an enum; add or remove `x-nava-filterable` or `x-nava-immutable`; add, change or remove the form layout; add or retire a category or a category field (S59) |
| NeedsBackfill | accepted, and a schema backfill is queued | add a required property with a default; add a default to an existing property; **make an existing property required when the next version gives it a default** (ADR-009 D14, S29) |
| Breaking | `422 schema_breaking_change` | change a type; remove a property; change or remove a default; make a property required without a default; remove a category or a category field (S59) |

Adding an optional property **with** a default is Compatible, but it also
queues a backfill, so old records get the value stored (ADR-009 D1). The job
is described on [Schema backfill](../workflows/schema-backfill.md), and its
tables on [Schema backfill tables](../database/schema-backfill.md).

## Backfill progress on the entity type (S29, story branch)

ADR-009 D10, TICK-1192. Both routes read the job tables as `nava_app`, SELECT
only, in the request's tenant transaction.

- `getEntityType` carries a `backfill` object from the type's newest job (the
  highest `target_version`): `state`, `target_version`, `rewritten`,
  `skipped`, `failed`, `remaining`, `started_at`, `finished_at` (UTC). It is
  absent when the type has no job, and always for an outside user (S69). `remaining` is the job's queued plus failed
  records, counted up to 1,001, where 1,001 means "more than 1,000".
- `GET /api/v1/entity-types/{key}/backfill/failures`
  (`listEntityTypeBackfillFailures`) lists the newest job's failed records as
  `{items: [{record_id, code}], next_cursor}`, keyset by `record_id`, `limit`
  1 to 100 (default 50). It never returns a value. It needs the entity-type
  admin permission that publish needs. Anyone else, an unknown key and another
  tenant's key all get the same `404 not_found`. An admin's own type with no
  job gets `200` with empty `items`. A bad `limit` or cursor is `400
  validation_failed`, refused before the database is read.

## Transition labels (S50)

Delivered by [S50](../stories/s50.md). An edge of
the state model may carry an optional `label` per language, for example
`{"from": "resolved", "to": "in_progress", "label": {"en": "Reopen"}}`. It names a
button and grants nothing. How the language is picked is on
[the write pipeline](core-write-pipeline.md#transitions-the-state-only-update-s50).
The `incident` template gains the state `cancelled`, reached from `new` and
`in_progress`, and the labels "Reopen" and "Cancel request".

## Filterable fields (S21, S22)

ADR-006 D8, D11, D12 (TICK-743, TICK-744, TICK-750, TICK-751):

- `metadata.Compile` accepts `"x-nava-filterable": true` only directly on a
  top-level property, and maps the property's JSON Schema type to a value type
  (`text`, `num`, `ts`, `bool`; `internal/metadata/filterable.go`). Adding the
  flag is a Compatible change. `x-nava-searchable` is reserved and refused
  anywhere.
- `Store.Create` (version 1) and `Store.Publish` write, inside the audited
  version write, one `record_index_fields` row (`backfilling`, progress 0,
  `requested_version` = the version) and one `field_index.backfill` outbox row
  per newly flagged field (`internal/entitytypes/fieldindex.go`). A tenant
  advisory lock around the quota count stops two concurrent publishes from both
  passing. This is the only `nava_app` path that writes the registry. See
  [Field index](../database/field-index.md) and
  [Field-index backfill](../workflows/field-index-backfill.md).
- **Unflag (S22).** A publish that drops the flag is accepted. In the same
  transaction the registry row flips to `removing` and one `field_index.remove`
  outbox row is written per unflagged field (`entitytypes.retireFilterable`).
  A filter on the field answers `400 field_not_filterable` from that commit
  on; flagging it again is `409 field_index_busy` until the removal ends. See
  [removal](../workflows/field-index-backfill.md#removal).
- **Per-tenant quota (S22).** The per-type limit is 5, or the tenant's
  `tenant_limits.filterable_fields_per_type` (up to 10) when an operator has
  raised it, read through `tenantlimits.PerType`. See
  [Tenancy](../database/tenancy.md).

| Error | Where | HTTP |
|---|---|---|
| `*metadata.RefusalError` `filterable_field_not_top_level` | `metadata.Compile` | `422` |
| `*metadata.RefusalError` `searchable_not_available` | `metadata.Compile` | `422` |
| `*metadata.RefusalError` `filterable_field_type_change` | `metadata.Classify` | `422` |
| `*entitytypes.IndexQuotaError` (5 per type, or the tenant's raised limit up to 10; 50 per tenant) | `entitytypes.Store.Create`, `Store.Publish` | `422 index_quota_exceeded` |
| `*entitytypes.FieldIndexBusyError` (the field's index is being removed) | `entitytypes.Store.Publish` | `409 field_index_busy` |
| Deleting a flagged property outright | `metadata.Classify` | `422 schema_breaking_change` (removing a property is breaking) |

## Immutable properties (S19, story branch)

On the story branch `TICK-678/field-number-tokens` (ADR-005 §3.4 rule 2,
Sec C7; TICK-679). `"x-nava-immutable": true` on a **top-level** property
means the property keeps its value once it has one. The keyword follows the
`x-nava-unique` rule: a boolean, top-level only; anywhere else, or not a
boolean, is refused by `metadata.Compile` like a misplaced `x-nava-unique`.
`false` is the same as absent. `(*Compiled).ImmutableProperties()` lists the
marked properties, sorted.

- Adding or removing the keyword is **Compatible**: configuration, and
  stored rows read unchanged. Removing it from a property a number format
  uses is refused by the field-token check (step 6b, rule `immutable`).
- The write pipeline enforces it on every update path; see
  [core-write-pipeline](core-write-pipeline.md#immutable-properties-s19-story-branch).
- `(*Compiled).RequiredProperties()` and `PropertyEnum` give the field-token
  check its `required` and `enum` answers.

## Form layout (S54)

A definition can carry a `layout`: how the type's form is arranged
([ADR-014](../adr/adr-014.md)). The console's Layout tab edits
it, and the portal form and the ticket page follow it ([S55](../stories/s55.md)). It is sent as
`definition.layout`:

```json
{"format": 1,
 "pinned": ["priority", "category"],
 "sections": [{"key": "location", "title": "Location", "fields": ["short_description", "site"]},
              {"key": "device", "title": "Device", "fields": ["device_name"]}],
 "portal": {"fields": ["short_description", "category", "device_name"],
            "steps": ["location", "device"]}}
```

A field is a top-level property name; an object property is placed as one
unit. At the top level only `format` is required. A section needs
`key`, `title` and `fields`; `portal` needs `fields`.

**What a publish does with it.** The same holds for the coupled publish of
`PUT …/access`.

| `definition.layout` | Result |
|---|---|
| absent | the current version's layout is kept |
| `null` | the layout is removed |
| an object | it replaces the layout |

Creating a type with a layout is refused: publish it as the next version.
`getEntityType` and `getEntityTypeVersion` always send `layout`, the object or
`null`.

**What is checked.** A refusal is `422 invalid_layout` and writes nothing. It
lists up to 100 errors, each with a pointer under `/definition/layout`.

| Rule | Limit | `errors[].rule` |
|---|---|---|
| Shape | known members only, the right JSON types, `format` 1 | `required`, `unknown_member`, `type`, `unsupported` |
| Every named field | is a property of this version's schema | `unknown_property` |
| Pinned and section fields | each field placed at most once | `duplicate` |
| Pinned | at most 6 | `max_items` |
| Sections | at most 50 | `max_items` |
| Section key | `^[a-z][a-z0-9_]{0,40}$`, unique | `pattern`, `duplicate` |
| Section title | 1 to 80 characters, no NUL | `length`, `invalid_character` |
| `portal.fields` | each field once | `duplicate` |
| `portal.fields` | has every required property, except one with a default or mapped to the state or requester column | `required:<property>`, pointing at the list |
| `portal.steps` | existing section keys, once each | `unknown_section`, `duplicate` |
| With steps | every portal field is pinned or in a listed step's section | `not_in_step` |
| On create | no layout | `not_on_create` |

A property that no list names is legal: it goes in a trailing "Other" section.

**Why it is always compatible.** A layout says where fields go, not what a
record may hold, so it cannot make a stored record invalid. A `Compiled` does
not hold the layout, so `Classify` never sees it: a layout-only publish is
Compatible, starts no backfill and rewrites no record. It also cannot hide a
breaking schema change, which is refused before the layout is checked against
the schema. Only a layout with the wrong shape is refused sooner, when the
body is parsed. A kept layout stays valid,
because any schema change that could break it is already Breaking.

**Versions.** Each layout publish is a full version of the type, so the type's
versions include its layout edits (ADR-014 L-R3: revisit above 100 on one
type). Each also writes its `publish` audit entry, whose diff shows the layout
before and after ([what the entry covers](../database/audit.md#what-an-entity-type-versions-entry-covers)).

## Categories (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md) D1 to D3, D6, D9 to D12; TICK-1462, TICK-1465). A definition may carry `categories`: each category of the type adds its own fields to the shared ones. It is sent as `definition.categories` on create, publish and the coupled publish of `PUT …/access`, and stored in its own column ([Entity definitions](../database/entity-definitions.md#categories-categories-s59)):

```json
{"format": 1, "field": "category",
 "items": {"hardware": {"properties": {"device_model": {"type": "string"},
                                       "serial_number": {"type": "string"}},
                        "required": ["device_model"]},
           "software": {"properties": {"app_name": {"type": "string"}},
                        "required": ["app_name"]},
           "network":  {"properties": {}, "retired": true}}}
```

```mermaid
flowchart LR
  L["Compile: every read"] --> P["parseCategories:<br/>shape, selector, names"]
  N["CompileNew: create, publish, seed"] --> P
  P -- "a name defined twice differently,<br/>or a shared name reused" --> X["422 invalid_definition,<br/>rule category_field_conflict"]
  P --> C["*Compiled"]
  N --> M["checkMerged: every Compile check,<br/>once per category"]
  C -- "first record of a category" --> S["that category's merged schema,<br/>compiled once and cached"]
```

| Rule | What is checked |
|---|---|
| The selector (`field`) | a shared, top-level string `enum`; no `default`, fixed column, secret marker or `x-nava-rule`. Each item key is one of its values; a value with no item adds no fields |
| Size | at most 50 categories and 64 KiB; the raw bytes are scanned for duplicate keys, depth (32) and invalid UTF-8 first |
| The schema root of a type with categories | only `$schema`, `$id`, `$comment`, `title`, `description`, `type`, `properties`, `required`, `additionalProperties`, `$defs`; `required` names shared fields only |
| Category fields | may not reuse a shared field's name; two categories may share a name only with an identical definition (`required` may differ), else rule `category_field_conflict`. No `default`, `x-nava-unique`, `x-nava-immutable`, `x-nava-rule`, `x-nava-secret` or `writeOnly`. One level only |
| An item | `properties`, `required` and `retired` only. `"retired": true`: no ticket may enter or return; those in it keep working |
| Each category merged | all of `metadata.Compile`'s checks run on the shared fields plus that category's, with a fresh compiler |

A refusal is `422 invalid_definition` with pointers under `/definition/categories`, and nothing is written. The secret scan (`CheckSchemaSecrets`, `CheckSchemaSecretRequired`) and the layout check also cover category fields: a layout may place them, and a required category field must be on the portal form.

**What a publish does with it.** The same holds for the coupled publish of `PUT …/access`.

| `definition.categories` | Result |
|---|---|
| absent | the current version's categories are kept |
| `null` | removes them: Breaking on a type that has them, so refused |
| an object | replaces them, classified as below |
| any object, switch off | `422 categories_not_enabled` (see [Turn on categories](../operations/categories.md)) |

**Versioning (D6).** Publishing a category change writes no ticket.

| Class | Category changes |
|---|---|
| Compatible | add categories, a category or a category field; make a category field required or optional; retire a category or undo it |
| Breaking (`422 schema_breaking_change`) | remove categories, a category or a category field; change a field's type; narrow its enum; change the selector; move a shared field into a category |

**Search quota (D9, amends ADR-006 D12).** The shared plus the largest category's `x-nava-filterable` fields, counted in the new version, stay within the type's limit (5, or up to 10 when an operator raised it). At most 15 registry rows per type, including those being removed. The 50 per tenant stands. See [Field index](../database/field-index.md#categories-and-the-quota-s59).

**The cache key (D10).** `entitytypes.compileKey` hashes `categories`. The compile cache is shared by every tenant and keyed by content, so without it one tenant's tickets could be checked, and its fields hidden, by another tenant's rules. `TestCompileKeyCoversEveryDefinitionField` fails when a `metadata.Definition` field is missing from the key; `TestTwoTenantsOtherCategoriesBothLoadOrders` proves it through HTTP in both load orders.

**What `getEntityType` returns (D11).** `schema` is unchanged, byte for byte, except for an outside user (S69, below). A type with categories also returns `categories` as stored and a generated `form_schema` (`Compiled.FormSchema`, `formschema.go`): every shared field, then every category field in written order, each with an `x-nava-rule` that shows it only for the categories that have it. Clients read "required" from `categories`, not from `form_schema`; the forms that do are [S60](../stories/s60.md). A type without categories returns neither member, so its body is the same as before S59. `getEntityTypeVersion` returns `categories` with the version.

**Who can read them.** `getEntityType` returns `categories` and `form_schema` to all staff and integrations of the tenant, including a user who may not read the selector. That user learns the category field names and their definitions, never a value. `schema` already shows masked fields the same way. This is by design (ADR-015 D11, TICK-1465 security review), not a leak: masks hide values, not the type's shape. `capabilities` does leave category fields out for that user. **An outside user gets only the fields they may read or write;** see [Types and fields](core-acl.md#types-and-fields).

## Types outside users can reach (S69)

Built by [S69](../stories/s69.md) (TICK-1515, [ADR-017](../adr/adr-017.md) D17).
A tenant lists the types and fields its outside users may use in
[`external_access_settings`](../database/identity.md#outside-users-s69). A type on
that list can't be created or published when:

| The type has | Refused with | Why |
|---|---|---|
| an `x-nava-unique` field on its `write` list | `external_unique_field` | "Already used" would tell a customer about someone else's ticket |
| no field mapped to the requester | `external_requester_missing` | Its tickets would have no owner, so nobody outside could see them |

- **Both apply while outside access is off,** so switching it on later is safe.
- A type that is not on the list is never refused. A unique field that outside
  users may only read is fine.
- **One lock:** the check takes a per-tenant advisory lock before it reads the
  settings. The settings API takes the same one (S70), so a publish and a settings
  change can't pass each other. It refuses the same two things.

## Notes

- `org_unit_id` is a reserved property name (S31): the compiler refuses a
  schema that declares it, because the write pipeline owns
  `records.org_unit_id` and puts it in the audit payload under that name
  (ADR-010 D8).

- Seed definitions `incident`, `request` and `change` live in
  `internal/metadata/templates/` (`metadata.Template`) and are seeded at
  onboarding by `entitytypes.Store.Seed`.
- The caps are listed only in the normative note; this page does not repeat
  them.

## Links

- Tables: [database section](../database/index.md) (`entity_definitions`,
  `entity_definition_versions`).
- Next step of a write: [core-write-pipeline](core-write-pipeline.md).
- ADR-001 I4 and I8 (configuration, not code): [ADR summaries](../adr/index.md).
