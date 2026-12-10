---
type: adr
id: ADR-015
title: "Category fields: one entity type whose categories each add their own fields, stored inside the definition version"
status: ACCEPTED
date: 2026-12-10
accepted: 2026-12-10
issue: TICK-1457
rfc: RFC-037 rev 1 (docs/adr/ADR-015/rfc/RFC-037-category-schemas.md)
supersedes: none
amends: "ADR-004 R7 (D7); ADR-006 D12 (D9)"
---

# ADR-015: Category fields

**Status: ACCEPTED** on 2026-12-10 by the Solution Architect, after the comprehension check (TICK-1457, PR #1229). Round 1: the Technical Architect, the Postgres & Data Modeling Specialist and the Security & Multi-Tenancy Reviewer each returned CHANGES, and every blocking item was accepted. Re-check: the Technical Architect (also covering the Postgres item) and Security approved on condition of the final wording of D1 and D7, which is applied. No tie-break was needed.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead. Touched: I1 (D10), I4 (D5, D6), I5 (D7, D8) and I8 (D1). The others are unchanged.

**What changes:** a ticket type, such as Incident, can have categories. Each category adds its own fields to the ones every ticket has.
**Why:** today an admin must show every category's fields on every ticket, or split Incident into several types and lose the single queue and number series.
**What you'll see when it's done:** choose Hardware on a new incident and "Device model" appears and must be filled in. Choose Software and it is gone. Both tickets are in one list and numbered in one series.

**Codes used below:**
- ADR-001 = the platform's ground rules, I1–I9: I1 customers kept apart, I4 one checked way to save a ticket, I5 hidden fields stay hidden, I8 configuration without database changes per customer.
- ADR-004 = the audit log; its rule R7 hides masked values when the log is read. ADR-006 = searchable custom fields; its rule D12 caps them. ADR-009 = the background job that writes a new default into old tickets. ADR-010 = access rules. ADR-014 = form layout.
- TICK-1456 = the story for forms that change with category. TICK-1370, TICK-1371 = the portal and workspace stories. Epic 30 = the future work to erase a person's data.

**Terms:**
- **Selector:** the shared field that holds the category. **Category field:** a field one category adds. **Set aside:** kept on the ticket but not shown, because the ticket left that category.
- **Definition version:** one published, unchangeable edition of a ticket type, holding its `schema` (the list of fields and their rules). **Mask:** a rule that hides a field from some users, or stops them changing it. **Compatible** / **Breaking:** whether a new edition of a type can be published without harming existing tickets; a Breaking one is refused. **`x-nava-rule`:** the existing marker that shows or hides one field depending on another. **Registry:** the table listing which fields of a type are searchable (`record_index_fields`).

## Decision

| # | Decision |
|---|---|
| **D1 · model** | A definition gains an optional `categories` member, in a new nullable column on `entity_definition_versions` (`json`, with a SHA-256 check like `schema`):<br>`{"format":1,"field":"category","items":{"hardware":{"properties":{…},"required":["device_model"]}}}`<br>The selector is a shared, top-level, string `enum` field. It has no `default`, fixed column, secret marker or `x-nava-rule`. Each item key is one of its values; a value with no item adds no fields. At most 50 items and 64 KiB.<br>**Safety:** the raw bytes are scanned for duplicate keys, depth and invalid UTF-8. Then each category's fields are merged into the shared `properties`, and all of `metadata.Compile` runs on the result with a fresh compiler. On a type with categories, the schema root may hold only `$schema`, `$id`, `$comment`, `title`, `description`, `type`, `properties`, `required`, `additionalProperties` and `$defs`. `required` may name only shared fields. Anything else is refused: 422. Otherwise a shared rule could let a hidden category field decide an answer. |
| **D2 · add only** | A category field may not reuse a shared field's name. Two categories may use one name only with an **identical** definition; only `required` may differ. Otherwise 422 `category_field_conflict`. |
| **D3 · v1 limits** | A category field may not carry `default`, `x-nava-unique`, `x-nava-immutable`, `x-nava-rule`, `x-nava-secret` or `writeOnly`. A category has no states, numbering or access rules of its own. One level only. A ticket with no category has the shared fields only. |
| **D4 · check on save** | A ticket is checked against the shared fields plus its own category's. Another category's field is refused: 422, rule `not_in_category`. A category's `required` is enforced by the pipeline on create, on a category change, and when a write removes the field. A ticket already missing it can still be edited. |
| **D5 · changing category** | In the same write, values move between `records.data` and a new nullable column, `records.dormant_data jsonb`, keyed by category: `{"hardware":{"device_model":"X1"}}`.<br>• **Leaving:** fields the new category lacks are set aside.<br>• **Entering:** each field takes the sent value, else the current one, else that category's set-aside value. The category's entry is then cleared. If a sent or current value won, the older set-aside copy is dropped; history still shows when it was entered. If two categories share a field, its value is set aside under the category the ticket last left, and returns only with that category.<br>The server makes these moves, so write masks do not apply, and the audit entry says so without naming fields. The column is written only on a category change, stays out of `store.Record`, and is not returned by the API. |
| **D6 · versioning** | Publishing a category change writes no tickets. **Compatible:** adding categories, an item or a field; making a category field required or optional; retiring an item, or undoing that (`"retired": true` on the item: no ticket may enter or return, those in it keep working). **Breaking**, so the publish is refused: removing any of these, changing a field's type, narrowing its enum, changing the selector, moving a shared field into a category. So `categories` can be retired item by item but never removed. A publish that omits it keeps it. |
| **D7 · hidden category** | A user who may not read the selector may not read or write any category field, or write the selector. This is computed in the unexported `ACL.policy` (which both reads and `CanWriteFields` use), `ACL.ReadMasks` and `ExplainAccess`. If the definition cannot be read, the request fails. `PolicyStore.Newest` leaves these computed masks out, or an admin editing the rules would save them by accident.<br>**Amends ADR-004 R7:** in the audit log and its export, an entry that touches the selector or any category field has its **whole diff** redacted for that user. |
| **D8 · no leak by error** | On a category change, a required field the user may not read and did not send counts as missing, wherever its value is. Otherwise the error would reveal that a hidden value exists. A user who can neither read nor write a required field cannot move a ticket into that category. That is intended. |
| **D9 · search quota** | **Amends ADR-006 D12.** Shared plus the largest category's searchable fields ≤ 5 per type (10 with operator approval), counted from the new version. At most 15 registry rows per type, including those being removed. The 50-per-tenant cap stands. |
| **D10 · cache key** | `compileKey` hashes `categories`. The cache is shared by all tenants and keyed by content: without this, one tenant's tickets could be checked, and its fields hidden, by another's rules. A test fails when a `metadata.Definition` field is missing from the key. Every query that loads a definition selects `categories`. |
| **D11 · API and forms** | `GET /entity-types/{key}` keeps `schema` unchanged. For a type with categories it adds `categories` and a generated `form_schema`: every field, with an `x-nava-rule` that shows each category field. Clients read "required" from `categories`. `capabilities` and ADR-014 layout cover category fields. A required category field must be on the portal form. |
| **D12 · rollout** | A platform setting, off by default, refuses publishing categories (422 `categories_not_enabled`). The operator turns it on once every API and worker instance runs the new build. An old build would drop `categories` when it publishes. |

## The issue's seven questions

| Question | Answer |
|---|---|
| 1 Model | D1–D3 |
| 2 Changing category | D4, D5, D8. History shows the move. Running workflows continue; a step that sets another category's field fails with a validation error. |
| 3 Versioning | D6. ADR-009's job is unaffected: neither category fields nor the selector have defaults. |
| 4 Search | One name cannot have two types (D2). The cap counts per category (D9). Promoted slots are unchanged. |
| 5 Access and masks | D7, D8. **Access rules that depend on category are deferred** until ADR-010 allows conditions on ticket fields, or a tenant asks. |
| 6 API and forms | D11. Existing types and clients are unaffected. An older widget on a type with categories shows shared fields only, and gets a 422 naming a missing required field. |
| 7 TICK-1456 | **Narrow it** to forms, reading `form_schema` and `categories`, with no `if/then`. It starts after this ADR's server story. TICK-1370 and TICK-1371 do not wait. |

## Context it rests on

- `if/then` validates correctly on `main`, but any edit to it on a published type is Breaking (`docs/adr/ADR-015/spikes/desk/`).
- The index trigger skips searchable fields a ticket lacks (`record_field_values_sync`).
- All ticket-data writes pass one of three validation points (`pipeline.go:842`, `:1032`, `:1171`; Technical Architect).

## Consequences

- **One migration:** two nullable columns, `UPDATE (dormant_data)` grants for `nava_app` and `nava_worker`, the `db/audited-tables.yaml` entry, and a recreated `records_audit_commit_check`. No table rewrite.
- **Code that reads only `schema` and must learn categories:** `versionMembers` (adding the member only when set, so existing `content_sha256` values hold), `schemaProperties`, `CheckStorable`, `CheckSchemaSecrets`, `CheckSchemaSecretRequired`, `CheckLayout`, `PropertyTypes`, `Filterable`, `Classify`, `CompileNew`.
- **List query:** the `SELECT r.*` at `internal/records/store/list.go:645` names its columns, so `dormant_data` is not carried.
- **Validators** compile on first use: up to 50 per version and 512 cached versions.
- **Unmeasured:** compile cost, D7's extra query on the audit timeline, and saves at 15 registry rows. Existing runs cover up to 10 rows, at −3% to −6%, within noise.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `POST /entity-types`, `POST …/versions` | 201 with categories; 201 for each Compatible change. Breaking changes are refused as today. 422 for each D1–D3 breach, a remote `$ref`, a root `$ref`, duplicate key or excess depth; over quota; layout missing a required category field; switch off. Every refusal writes nothing. 412 on stale `If-Match`. Replay writes once. Another tenant's key 404. The audit entry covers categories. |
| `GET /entity-types/{key}`, `…/capabilities` | 200 with `categories` and `form_schema`; a type without categories is byte-identical to before. Hidden selector: no category field in `capabilities`. Cross-tenant 404. |
| `POST` and `PATCH` records | 201/200 per category. 422 for a missing required, foreign or unknown field; nothing written. Hardware → Software → Hardware restores the value; an ordinary save and a backfill leave `dormant_data` unchanged. An old ticket missing a new required field can be edited. D8: same response wherever the hidden value is. Hidden selector: sending the selector or any category field gives 422 `field_not_writable`; nothing written. Stale version 412; replay writes once; cross-tenant 404. |
| Record list and read, history, audit log, audit export | `filter[device_model]` misses a ticket that left Hardware. Hidden selector: no category field name or value appears anywhere; filtering on one gives 400 `masked_field`. |
| `PUT …/access` | A mask on a category field gives 200. GET then PUT does not store D7's computed masks. |
| Isolation | Two tenants, same `schema`, different categories, in both load orders: each gets its own checks and masks. One tenant's publish never changes the other's. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | Old tickets may lack a required category field (D4) | Solution Architect | A tenant needs it enforced on them |
| R2 | Set-aside values are personal data no one can see or delete through the API. Erasure must clear them, and a person's data export must include them, marked as set aside. | Security & Multi-Tenancy Reviewer | Epic 30 starts |
| R3 | A user can take a field they may not write off a ticket by changing category, and bring back an outdated value by changing back. Control: a write mask on the selector. | Security & Multi-Tenancy Reviewer | A tenant uses a category field as an approval |
| R4 | A type that already keeps every category's fields in one schema cannot be converted | Solution Architect | A tenant asks |
| R5 | Saves slow down at 15 registry rows (D9) | Postgres & Data Modeling Specialist | ADR-006 R-b's insert-rate trigger |

R2 and R3 are in `docs/security/accepted-risks.md`.

## Rejected options

| Option | Why |
|---|---|
| A: rules in one schema (`x-nava-rule`, `if/then`) | Every later edit to a required rule is Breaking, and a Software ticket may carry Hardware's fields. `x-nava-rule` alone remains fine for show and hide. |
| C: one type per category | Splits the queue, numbering and access rules. Still available, and right when categories need different states. |
| Categories versioned separately | A ticket would need two version numbers, for no gain. |
| Old values left in `data` | A Software ticket would still match a search on device model. |
| Old values deleted | Loses data, including values the user may not write. |
| Set-aside values in a side table | Needs its own policies, keys and grants, for a value read only on a category change. |
| Redacting only each category-field change in the audit log | The number of changes still hints at the category. |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost): adding a category, or a required field to one, is one publish with no migration. Today it means a new type, or a rule that cannot be edited later.
2. **Pain points:** avoids CP-SN-03 (changes that force a review of existing records). Risks repeating: none.
3. **Measured by:** M-X2 (planned).
4. **Parity:** I1–I9 unchanged.
