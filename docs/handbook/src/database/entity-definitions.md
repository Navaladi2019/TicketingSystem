---
title: "Entity definitions"
section: database
status: delivered
tables: [entity_definitions, entity_definition_versions, entity_action_versions]
adrs: [ADR-001, ADR-004, ADR-005, ADR-006, ADR-010, ADR-014, ADR-015, ADR-019, ADR-019-A3]
stories: [S22, S31, S54, S59, S80]
sources: [docs/data/platform-tables.md, docs/data/entity-definition-versions-layout.md, db/migrations/20261210120000_entity_definition_versions_layout.sql, db/migrations/20261210130000_entity_definition_versions_layout_check.sql, docs/data/entity-def-versions-jsonb-check.md, docs/data/entity-versions-org-unit-id-reserved.md, db/migrations/20261120235900_entity_versions_org_unit_id_reserved.sql, docs/data/entity-versions-published-by-system.md, db/migrations/20261127110800_entity_versions_published_by_system.sql, db/migrations/20261127110900_entity_versions_published_by_system_validate.sql, docs/data/category-fields.md, db/migrations/20261211070000_entity_definition_versions_categories.sql, db/migrations/20261211070100_entity_definition_versions_categories_validate.sql, docs/data/entity-actions.md, db/migrations/20261230010100_entity_action_versions.sql]
tests: [TestTICK1115MigrationRefusesStoredOrgUnitID, TestTICK1115InsertRefusesOrgUnitID, TestTICK1125Repairs, TestTICK1425GrantsApplyBeforeAndAfterLayout, TestLayoutOnlyPublishIsCompatibleAndTouchesNoRecord, TestTICK1455LayoutMustBeAnObject, TestTICK1644TenantIsolation, TestTICK1644CrossTenantForeignKeys, TestTICK1644Checks, TestTICK1644AuditAtCommit, TestTICK1644UpDownUp, TestTICK1644MigrateBesideACreate]
---

An entity type (`entity_definitions`) is a per-tenant row, not a table, so
a tenant defines its own types with no DDL. Its JSON Schema lives in
`entity_definition_versions`, one immutable row per published version.
Publishing inserts a version and moves `entity_definitions.current_version`.
The platform never updates a version, so a record written under version 3 can always be
read against version 3.

`key` and `number_prefix` are set once. `numbering_mode` (`gaps` or
`gapless`, ADR-005) decides how the type's record numbers are allocated (see
[numbering](numbering.md)). Onboarding seeds a provisioning tenant's default
types under pinned policies. Both tables are audited.

## The reserved name `org_unit_id` (S31)

S31 keeps a ticket's org unit in `records.org_unit_id`, so a type may not have
a top-level property of that name. Two layers refuse it:

| Layer | Refuses |
|---|---|
| The schema compiler | Publish and create: `422 invalid_definition` at `/definition/schema/properties/org_unit_id` |
| CHECK `entity_definition_versions_org_unit_id_reserved` (TICK-1115) | Any insert, from any role, with 23514. It also stops the S31 upgrade when a stored version has the property, and refuses a publish by an old replica during the rollout |

The CHECK finds an escaped spelling such as `\u006frg_unit_id`, and adds 0.16
to 0.23 ms to a publish of a 2.4 kB schema (10,000 inserts, three runs,
PostgreSQL 16.10, loaded host).

The API cannot repair a stored version that has the property, so an operator
does: [Migration history](migrations.md#upgrading-to-s31). That repair is the one
case where a stored version's schema changes. Decision and figures:
[entity-versions-org-unit-id-reserved.md](../../../data/entity-versions-org-unit-id-reserved.md).

## Who published a version: `published_by_system` (S22)

Onboarding seeds version 1 of each seed type, with its filterable fields
flagged, while the tenant is still provisioning and has no principal. That row
has `published_by` NULL and `published_by_system = 'onboarding'`.
`RegisterSeedFilterable` runs as `nava_app` and registers the field index only
for a version 1 marked this way. A version 1 with neither column set was
seeded before the column existed and flags nothing. So a version names its
publisher in one of two columns:

| Rule | Constraint |
|---|---|
| `published_by_system` is NULL or `'onboarding'` | `entity_definition_versions_published_by_system_check` |
| `version = 1 OR num_nonnulls(published_by, published_by_system) = 1` | `entity_definition_versions_published_by_check` |

Version 1 accepts any combination, as before. A later version names exactly
one publisher; neither, both, or another word is refused with `23514` for
every role. `nava_app` may insert every column but `published_by_system`, so
only onboarding writes it. Both CHECKs were added `NOT VALID` and validated in
a second migration. Decision: [entity-versions-published-by-system.md](../../../data/entity-versions-published-by-system.md).

## The form layout: `layout` (S54)

`entity_definition_versions.layout` (`jsonb`, nullable) holds how a version's
form is arranged: pinned fields, sections and the portal form
([ADR-014](../adr/adr-014.md)). NULL means the default rendering, and is what
every version stored before the column has.

| Point | How |
|---|---|
| Schema hash | The column is outside the `schema` bytes, so a layout never changes `schema_sha256`. |
| Who writes it | `nava_app`, on INSERT only. No role can update it, so changing a layout means a new version. |
| Tenant isolation | The table's row-level security covers it. It names fields, never values. |
| Record writes | Each reads the column with the version row and does not decode it. |
| Audit | The version's [audit entry](audit.md#what-an-entity-type-versions-entry-covers) hashes and diffs the layout with the schema, `fixed_columns`, `states` and the number format. |
| Growth | Every layout publish is a version row and takes a version number, so a type's versions include its layout edits. Revisit above 100 versions on one type (ADR-014 L-R3). |

The database checks only that a layout is a JSON object or NULL
(`entity_definition_versions_layout_check`, TICK-1455), as `fixed_columns` and
`states` must be objects; the publish checks the content. See
[the metadata engine](../system/core-metadata.md#form-layout-s54) for the shape
and the rules. Decision:
[entity-definition-versions-layout.md](../../../data/entity-definition-versions-layout.md).

## Categories: `categories` (S59)

Built by [S59](../stories/s59.md) ([ADR-015](../adr/adr-015.md) D1; TICK-1461). Two nullable columns hold a version's [categories](../system/core-metadata.md#categories-s59): the fields each category adds. NULL in both means the type has no categories, and is what every version stored before S59 has.

| Point | How |
|---|---|
| `categories json` | Stored byte for byte, as `schema` is, so its hash is of the exact bytes the admin sent |
| `categories_sha256 bytea` | SHA-256 of `convert_to(categories::text, 'UTF8')` |
| Checks | a JSON object; both columns NULL or both set; the checksum matches; at most 65,536 bytes. Added `NOT VALID` (`20261211070000`) and validated in a second file (`20261211070100`), so the scan blocks neither reads nor publishes |
| Who writes it | `nava_app`, on INSERT (column-listed grant). `nava_onboard` could through its whole-table INSERT, but seeding refuses categories. No role updates a version |
| Who reads it | `nava_app` and `nava_worker`. Every query that loads a definition selects it (D10) |
| Tenant isolation | The table's forced row-level security covers the columns |
| Audit | The version's [audit entry](audit.md#what-an-entity-type-versions-entry-covers) hashes and diffs `categories` with the rest of the version |
| Down | Drops both columns: every category definition is lost for good |

Decision and figures: [category-fields.md](../../../data/category-fields.md). Tests: `TestTICK1461MigrationUpDownUp`, `TestTICK1461CategoriesChecks`, `TestTICK1461Grants`.

## Action documents: `entity_action_versions` (S80)

[S80](../stories/s80.md) ([ADR-019-A3](../adr/adr-019-a3.md); TICK-1644, PR #1528). One row per published version of a record type's [named actions](../workflows/named-actions.md). The highest version is the one people run; `entity_definitions` has no pointer to it.

| Point | How |
|---|---|
| Key | `(tenant_id, entity_definition_id, version)`. The foreign key to the type includes the tenant (`TestTICK1644CrossTenantForeignKeys`) |
| `doc json`, `doc_sha256` | The exact bytes that were sent, and their hash |
| `published_by` | The administrator. Empty when onboarding or the operator's command wrote the ready-made actions; the audit entry names which |
| Rights | `nava_app` reads and inserts, `nava_worker` reads. **No role updates or deletes a version** |
| Tenant isolation | Forced row-level security, a select and an insert policy, both the plain tenant test (`TestTICK1644TenantIsolation`) |
| Audit | A version without its `publish` entry on `entity_actions` fails at commit (`TestTICK1644AuditAtCommit`) |

A publish locks the type's row in `entity_definitions` first, so two publishes run one after the other. Saves of records don't wait for it.

**Migrations:** `20261230010000` to `20261230010300`. They run as four transactions, so that they can't deadlock with a request that uses the same tables (`TestTICK1644MigrateBesideACreate`). A rollback is refused with `55006` while a document, an action's audit entry or a workflow's pin exists (`TestTICK1644UpDownUp`). Design note: [entity-actions.md](../../../data/entity-actions.md).

## Diagram

<!-- gen:er area=entity-definitions -->

## Tables

<!-- gen:tables area=entity-definitions -->
