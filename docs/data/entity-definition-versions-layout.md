# The form layout of a definition version (S54, ADR-014)

Migration: `db/migrations/20261210120000_entity_definition_versions_layout.sql`.
Tests: `internal/server/entitytypes_layout_integration_test.go`.

`entity_definition_versions.layout` is `jsonb NULL`. NULL is the default
rendering, so every version stored before the migration reads as it did. The
column is outside the hashed `schema` bytes, so `schema_sha256` is unchanged.

```mermaid
flowchart LR
  P["POST .../versions<br/>definition.layout"] --> S{"member"}
  S -- absent --> K["keep the current version's"]
  S -- null --> N["no layout (NULL)"]
  S -- object --> C["ParseLayout: shape"]
  C --> B{"schema change<br/>Breaking?"}
  K --> B
  N --> B
  B -- yes --> X["422 schema_breaking_change<br/>nothing written"]
  B -- no --> V["CheckLayout: ADR-014 L2<br/>against this version's schema"]
  V -- refused --> E["422 invalid_layout<br/>nothing written"]
  V --> W["version N+1"]
```

| Point | How |
|---|---|
| Lock | `ADD COLUMN` with no default is a catalogue change: no rewrite, no scan. `lock_timeout` is 5 s. |
| Who writes it | `nava_app`, on INSERT only (`db/grants.yaml`). No role updates a version. |
| Tenant isolation | The table's forced RLS policies are per row and cover the column. |
| A publish with no layout | Keeps the stored one, as it keeps the pinned number format. Re-publish linked types and the coupled publish of `PUT .../access` do too. A kept layout stays valid: every change that could break it (removing a property, a new required property with no default, a moved fixed column) is Breaking and refused. |
| Top-level type | An object or NULL, for every role: `entity_definition_versions_layout_check` (TICK-1455). |
| Audit | The version's entry hashes and diffs it: `docs/data/audit-log.md`. |
| Record writes | Read the column with the version row and do not decode it. |
