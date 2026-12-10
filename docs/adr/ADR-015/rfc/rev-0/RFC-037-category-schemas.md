---
type: rfc
id: RFC-037
title: "Category fields inside one entity type"
status: DRAFT (rev 0)
date: 2026-12-10
issue: TICK-1457
target_adr: ADR-015 (assumed next free number)
base: main @ c9acda9ad
---

# RFC-037: category fields inside one entity type

> **Invariant check: incomplete.** The project description is empty and defines no invariants. Checked against ADR-001 I1–I9 instead (§6).

**What changes:** one ticket type, such as Incident, can have categories. Each category adds its own fields to the fields every ticket shares.
**Why:** today an admin puts every category's fields on every ticket, or splits Incident into several types and loses the single queue and number series.
**What you'll see when it's done:** choose Hardware on a new incident and "Device model" appears and must be filled in. Choose Software and it is gone. Both tickets are in one list, numbered in one series.
**Codes used below:** ADR-001 = the platform's ground rules, I1–I9. ADR-006 = searchable custom fields. ADR-009 = filling new defaults into old tickets. ADR-010 = access rules. ADR-014 = form layout. TICK-1456 = the story that shows and requires fields by category, on hold for this. D1–D12 = the decisions here.

## 1. Summary

- **Choose B: the type's definition version holds a small set of extra fields per category.** Field names stay in one flat list per type, so masks, filters, layout and audit keep naming fields as they do today.
- **Main trade-off:** a required category field is enforced when a ticket is created or enters the category. Tickets already missing it are left alone. In return, an admin can add a required field later without a data migration.
- **Changing category loses nothing.** The old category's values are set aside and come back if the ticket returns.
- **Option A fails on change, not on function.** `if/then` validates correctly, but every edit to it on a published type is refused as Breaking (measured, §3).
- **TICK-1456 is narrowed, not cancelled.**
- **Nothing here is benchmarked.** The search-quota change (D9) waits for a measurement; everything else can be built without one.

## 2. Decisions

Terms: the **selector** is the shared field that holds the category. A **category field** is one that a category adds. **Set-aside** values belong to a category the ticket has left.

| # | Decision | Why / what it prevents |
|---|---|---|
| **D1 · model** | `Definition` gains an optional `categories` member, stored in a new nullable column on `entity_definition_versions` (`json`, exact bytes with a SHA-256 check, like `schema`):<br>`{"format":1,"field":"category","items":{"hardware":{"properties":{…},"required":["device_model"]}}}`<br>The selector is a shared, top-level, string `enum` property. It maps to no fixed column and has no secret marker and no `x-nava-rule`. Every item key is one of its enum values; a value without an item adds no fields. At most 50 items and 64 KiB. | One version chain. `records.schema_version` still names everything a ticket was checked against. |
| **D2 · add only** | A category field may not reuse a shared field's name. Two categories may share a name only if `type`, `format`, the array item type and the `x-nava-filterable` and secret markers match. Title, enum, length and `required` may differ. Otherwise 422 `category_field_conflict`. | One name means one kind of value, which the registry, masks and layout rely on. |
| **D3 · v1 limits** | A category field may not carry `default`, `x-nava-unique`, `x-nava-immutable` or `x-nava-rule`. A category cannot define states, numbering or access rules. One level only. `category` may be optional; a ticket without one has shared fields only. | A per-category default would make ADR-009's "field is absent" filter match other categories' tickets. A unique or immutable value contradicts being set aside. |
| **D4 · check on save** | The check uses shared fields plus the ticket's own category; any other category's field is 422 `not_in_category`. A category's `required` is enforced by the pipeline (code `required`), not by the compiled schema: a missing field is refused on create, when the category changes, or when this write removes it. | An unrelated edit, a workflow step or the ADR-009 backfill never fails on an old ticket because an admin added a required field. |
| **D5 · changing category** | In the same write, old-category values move from `records.data` to a new nullable column `records.dormant_data jsonb`. Set-aside values named by the new category move back if still valid and not sent by the caller. The API does not return set-aside values; history shows the move. The moves are the server's, not the caller's, so write masks do not apply to them. | `data` always matches the current category, so search triggers, filters and lists need no change. Deleting instead would let a user destroy values they may not write. |
| **D6 · versioning** | `Classify` gains the rules in §4. Publishing one category's change writes no tickets and changes no ETag. A publish that omits `categories` keeps the current ones, as `layout` does. | Other categories' tickets are untouched. |
| **D7 · masks** | A mask on a category field works as it does today. **A caller who may not read the selector may not read or write any category field, or write the selector.** This is applied when the policy is read, not stored. | Otherwise the presence of `device_model`, or a 422 after guessing a category, tells the caller the hidden category. |
| **D8 · no leak through set-aside values** | On a category change, a required field the caller may not read, and did not send, counts as missing (422 `required`) whether or not a set-aside value exists. | Otherwise 200 against 422 tells the caller that a hidden value exists. Same reasoning as TICK-633. |
| **D9 · search quota** | Until spike SP-1 reports, ADR-006 D12 stands: 5 filterable fields per type, all categories together. Target rule: **shared + the largest category ≤ 5** (10 with operator approval), at most 15 registry rows per type. The 50-per-tenant cap and promoted slots do not change. | A save writes index rows only for fields it holds (`record_field_values_sync` skips absent ones), but still loops over all the type's registry rows. That loop's cost is **unmeasured**. |
| **D10 · API** | `GET /entity-types/{key}` keeps `schema` byte for byte (shared fields) and, for a type with categories only, adds `categories` and `form_schema`. `form_schema` is one generated schema: all fields, with an `x-nava-rule` SHOW on each category field. `capabilities` keeps its shape and lists every field. | A type without categories responds exactly as today. `form_schema` uses a rule the v1 widget already applies. |
| **D11 · layout** | ADR-014 names resolve against shared and category fields. A field outside the ticket's category is not drawn; an empty section is hidden. A required category field must be in `portal.fields`, as a required shared field must. | No change to the layout format. |
| **D12 · compile cache key** | `compileKey` (`internal/entitytypes/entitytypes.go`) must hash `categories`. | The cache is process-wide and keyed by content. Without this, two tenants with the same shared schema and different categories would be checked against **each other's** rules (I1). |

## 3. Options

| Option | Result | Reason |
|---|---|---|
| **A. `x-nava-rule` + `if/then` in one schema** | Rejected for required fields; kept for show/hide | Desk spike on `main`: `if/then` refuses Hardware without `device_model` at `/device_model`, as wanted. But adding it, removing it, or adding a second category's rule is **Breaking**, so it is frozen at first publish. A Software ticket carrying `device_model` also passes. Teaching `Classify` to reason about arbitrary `if/then` is harder than B. |
| **B. Fields per category, in the definition version** | **Chosen** | Structured, so each change can be classified on its own (§4). |
| **B2. As B, each category versioned separately** | Rejected | A ticket would need two version numbers, and every reader two lookups. Gains nothing: B already leaves other categories alone. |
| **B3. As B, old values kept in `data`** | Rejected | A Software ticket would still match `filter[device_model]`, so list and ticket disagree: the bug class ADR-009 fixed. |
| **C. One type per category** | Rejected as the answer; still available | Splits queue, numbering and access rules. Right when categories need different states. |

The Technical Lead's lean to B holds, but for versioning rather than field count.

Spike output (`internal/metadata`, 2026-12-10):

```text
if/then, hardware, no device_model   [{/device_model required}]
if/then, hardware + device_model     []
if/then, software                    []
if/then, software + device_model     []          <- accepted
Classify: add if/then                breaking [/schema/if /schema/then]
Classify: remove if/then             breaking [/schema/if /schema/then]
Classify: second category's rule     breaking [/schema/allOf]
```

## 4. The seven questions

**1. Model.** D1–D3.

**2. Changing category.**

| Case | Result |
|---|---|
| Hardware → Software, `app_name` sent | 200. `device_model` is set aside. |
| Hardware → Software, no `app_name` | 422 `required` at `/app_name`; nothing written. |
| Back to Hardware | 200; `device_model` restored without being sent. |
| Back to Hardware, set-aside value no longer valid | It is not restored. If required: 422 `required`. |
| A field both categories name | Kept if valid in the new category, otherwise set aside. |
| Workflow in flight | Keeps running. A later step that sets an old-category field fails that step with the validation error it gets today. Workflow publish cannot catch this, because the category is known only at run time. |

**3. Versioning.**

| Change | Class |
|---|---|
| Add `categories` to a type; add an item; add a category field, optional or required | Compatible |
| Make a category field required or optional | Compatible (D4) |
| Change a category field's type, narrow its enum, remove it | Breaking, as for a shared field |
| Remove an item or `categories`, change the selector, remove its enum value | Breaking |
| Set `"retired": true` on an item (no new tickets may enter; existing ones keep working) | Compatible |
| **Move a shared field into a category** | **Breaking; deferred.** Tickets of other categories may hold a value. Trigger: a tenant needs to convert an existing type. |

Backfill is unaffected: category fields have no defaults. A default on the selector itself is an ordinary `needs_backfill`; D4 does not enforce `required` on tickets the backfill puts in a category.

**4. Search.** Same name with different types: no (D2); use two names. Cap per category: yes, after SP-1 (D9). A promoted slot belongs to a field, so it works unchanged.

**5. Access and masks.** D7, D8. **Rules that depend on category: deferred.** ADR-010 D13 already excludes conditions on JSON fields. Trigger: ADR-010's `field` leaf is taken up, or a tenant asks. The likely answer is a fixed `records.category` column.

**6. API and forms.** D10, D11. Existing clients on existing types are unaffected. On a type with categories, a widget or SDK build older than this change draws shared fields only, so a create that misses a required category field gets a 422 naming it. The shipped widget reads `form_schema ?? schema`.

**7. TICK-1456: narrow it.** Keep the forms work (portal, workspace, masks, layout, seeded example), reading `form_schema` and `categories`. Remove `if/then`. Its "switch and switch back" acceptance is met by D5. It starts after the server story for this ADR.

## 5. Write path

```mermaid
flowchart TD
  A["caller's patch"] --> B["mask write check (D7)"]
  B -->|refused| X["422 field_not_writable"]
  B --> C["merge and defaults"]
  C --> D{"category changed?"}
  D -->|yes| E["set aside old fields, restore new ones (D5, D8)"]
  D -->|no| F["validate shared + own category (D4)"]
  E --> F
  F -->|invalid| Y["422, nothing written"]
  F --> G["access, unique, audit, commit (unchanged)"]
```

## 6. Invariants (ADR-001)

| # | Effect |
|---|---|
| I1 tenant wall | D12 is mandatory. No new table; both new columns sit on tables already under forced row-level security. |
| I4 one write pipeline | Kept. Every set-aside move happens inside `pipeline.Write`. `dormant_data` joins `records.audited_columns` in `db/audited-tables.yaml`. |
| I5 masks | D7, D8. |
| I6 determinism | No workflow code changes. |
| I8 no DDL per tenant | One platform migration adds two nullable columns. Adding or changing a category is a row insert. |
| I2, I3, I7, I9 | Unchanged. |

## 7. Risks

| # | Risk | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Old tickets can lack a required category field (D4). Reports must not assume it is there. | Solution Architect | A tenant needs it enforced on old tickets |
| R2 | Set-aside values are invisible except in history | Technical Lead | An admin or an erasure request needs to see them |
| R3 | A type already using one big schema cannot be converted (§4.3) | Solution Architect | First tenant that asks |
| R4 | Compiling up to 50 category validators per version: cost **unmeasured** | Technical Architect | Publish or cache-miss time shows up in telemetry |
| R5 | D7 needs the definition when the policy is read; extra lookup **unmeasured** (the definition is normally already read in that transaction) | Technical Architect | The list budget (ADR-006 D13) is missed |

**SP-1** (`Performance pending`; needs a CPU slot from the owner): insert and update rate with 5 flagged fields per save and 5, 10 and 15 registry rows on the type. It tunes D9's number and blocks nothing else.

## 8. Acceptance tests

| # | Test | Catches |
|---|---|---|
| CI-1 | Two tenants, same shared schema, different categories: each is checked by its own rules | D12 left out |
| CI-2 | Create and patch per category × required, foreign and unknown field; invalid input writes nothing | D4 |
| CI-3 | Hardware → Software → Hardware restores the value; `filter[device_model]` misses it while Software | D5 |
| CI-4 | Caller cannot read the selector: read, list, filter, history, capabilities and patch reveal neither category nor fields | D7 |
| CI-5 | Category change with an unreadable required field: identical response with and without a set-aside value | D8 |
| CI-6 | Each row of the §4.3 table through `Classify` and publish | D6 |
| CI-7 | Add a required field, then edit an old ticket, run a workflow step on it and run a backfill: all succeed | D4 |
| CI-8 | A type without categories: `GET` body and a create are byte-identical to before | D10 |
| CI-9 | Publish with categories: cross-tenant 404, stale `If-Match` 412, idempotent replay writes once | API rule |

## 9. Questions for reviewers

1. **Postgres & Data Modeling Specialist:** is `records.dormant_data` right, against a side table? Is `SP-1` the right measurement, and does any existing one already answer it?
2. **Security & Multi-Tenancy Reviewer:** do D7 and D8 close every path that reveals a masked category or value? Should set-aside values appear in exports or erasure?
3. **Technical Architect:** does D4's "required on entry" hold on every write path, `OpMaterialize` included? Is D12 the only cache keyed on definition content?
