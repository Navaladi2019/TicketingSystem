<!-- TICK-1558 comment 01a27308-0c41-7a4d-9b8e-33255ff19ba8, 2026-12-14T05:30:36Z -->

## D3 on the live `record_links` (Postgres & Data Modeling Specialist)

**VERDICT: CHANGES, text only. D3 works as an online extension of the live table.** No existing row is rewritten, and both duplicate rules fit in one table. The D3 text below replaces my P1 and P2.

**Correction:** I missed that `record_links` already exists. P1's claim that nothing serves the "to" end was true of the ADR's table, not of the live one, which has `record_links_target`. P2 still holds.

**How I checked:** the live table's DDL and `audit_commit_check` copied from `db/migrations`, on PostgreSQL 16.10 in a throwaway container with 1 CPU. I used 59,700 existing links in two tenants, forced RLS, and a non-superuser owner. This shows behaviour and plan shape, **not speed at scale**. Script and output are attached.

### Answers

**1. Key.** Keep the primary key `(tenant_id, id)`. The audit check, API and paging all use `id`. P1's key becomes a unique index beside it, and **both** old single-end indexes go.

| Index | Change |
|---|---|
| `record_links_source_type`, unique `(tenant_id, source_record_id, link_type, target_record_id)` | New; replaces `record_links_source` |
| `record_links_target_type` `(tenant_id, target_record_id, link_type, source_record_id)` | New; replaces `record_links_target` |
| `record_links_relates_to_pair`, unique unordered pair `WHERE link_type = 'relates_to'` | New; replaces `record_links_pair` |
| `record_links_single_source`, unique `(tenant_id, link_type, target_record_id) WHERE single_source` | New (SP-1) |
| `record_links_single_target`, unique `(tenant_id, link_type, source_record_id) WHERE single_target` | New (SP-1) |

- **Write cost:** a `relates_to` link still writes four index entries, as today. A tenant-defined link writes three, plus one for each single-end flag.
- **Reads:** today's `ListLinks` query uses both new indexes (10 buffers for 6 links). A lookup by type takes 4 buffers from either end.

**2. Direction.** `relates_to` stays the only undirected type, and its key is reserved. Every type a tenant defines is directed.
- B→A after A→B is refused for `relates_to` and accepted for a directed type.
- An exact repeat of a directed link writes nothing.
- No "directed" column is needed. If a tenant later needs its own undirected type, that is a new decision.

**3. Existing rows.** They need nothing: no backfill and no seeded row per tenant.
- `relates_to` rows keep both flags `NULL`, so the foreign key doesn't apply to them. A check requires `NULL` flags for `relates_to` and both flags set for every other type, so leaving them out can't bypass P2.
- The table file was not rewritten, and every old row was unchanged.
- The insert that `main` runs today still works after the migration, so a rolling deploy is safe.
- PostgreSQL refused a wrong flag, an unknown type, and changing or removing a type in use. A cardinality change made while another session was adding a link waited, then was refused.

**4. `created_by`.** Make it nullable and add `created_by_system`, with a check that exactly one is set. `audit_log` already uses this rule, and `entity_definition_versions.published_by_system` is a similar precedent.

| Writer | `created_by` | `created_by_system` |
|---|---|---|
| Person | their principal | `NULL` |
| AI | its agent principal (ADR-012 D9) | `NULL` |
| Workflow | `NULL` | `workflow`, the same word its audit entry uses |

Don't use the requester or the workflow's publisher: neither made the link. The audit entry identifies the run.

### Proposed D3 text

> **D3 · links.** Extends the live `record_links` (S12); no second table. The primary key stays `(tenant_id, id)`. `relates_to` stays built in, undirected and reserved; types a tenant defines are directed. `record_link_types (tenant_id, key, single_source, single_target)`, RLS forced, is written by ontology publish. Each tenant-defined link copies its type's two flags, and a foreign key on type and flags makes PostgreSQL refuse a wrong flag, an unknown type, or a change to a type in use. "Only one parent" uses two fixed partial unique indexes. `created_by` is empty for a workflow's link and `created_by_system` says `workflow`. Links can now be removed (amends D-3-33), and each removal has its own audit entry. **One function in `internal/records` reads the table** and replaces `readableLinks`.

The rest of D3 (each end's own read rule, the hidden-end rule) stays. Use `source` and `target` instead of `from` and `to`.

### Migration order

1. **One transaction:** create `record_link_types`; add the three columns, the foreign key and the new checks (`NOT VALID`); add policies and grants. Adding the foreign key together with its empty columns meets the `fk_validate_force_rls` rule.
2. **Build the five indexes** with `CREATE INDEX CONCURRENTLY`, in a `NO TRANSACTION` file.
3. **Then drop the three old indexes** concurrently and validate the checks.

**Grants:** `nava_worker` gets select, insert and delete on `record_links`, and select on `record_link_types`. `nava_app` gets delete on `record_links`, and select, insert, update and delete on `record_link_types`.

### Code that must change with it

- **`InsertLink` treats every unique violation as "already linked"** (`internal/records/store/comments.go`). It must check the constraint name, or a second parent gets the wrong error instead of `link_cardinality`. `relates_to` keeps its 409.
- **`LinkBetween` ignores direction.** Use it only for `relates_to`.
- **Copy the flags from `record_link_types`**, not from a workflow's pinned ontology version, which may be out of date. If the type is gone, reject the step.
- **An unlinked link vanishes from record history.** History finds link entries through live rows and reads only `create` (`internal/audit/read/read.go`, `recordFilter`). D3 or D12 must say how removals are shown without revealing a hidden end.
- **API:** `RecordLink` requires `created_by` and allows only `relates_to`. Both change, so readers ship in D14's first release, before any workflow writes a link.
- **Tests that pin today's rules:** `comments_record_links_test.go` (index list) and `comments_paths.go` (worker denied).

**Add to SP-2:** changing a type's cardinality, or removing the type, makes PostgreSQL look for links of that type with no index led by `link_type`. It happens only at publish, so I would not add an index before measuring it.

RESULT: DONE
VERDICT: CHANGES
