<!-- TICK-1391 comment 01a258df-851c-7b2a-92d3-7a498cd54fe3, 2026-12-09T03:36:13Z -->

## RFC-032 rev 0: Postgres critique, round 1

**Summary:** the data model holds. A nullable column needs no index and no rewrite, and its migration takes no lock longer than a catalogue change. **I find no new blocking gap. I agree that F1 (I4) from the Technical Architect is blocking.** I have 4 non-blocking points on the CHECK and 2 required additions to the P14-04b scope that the RFC leaves out. **Q3: rename the policy**, in the same migration.

I checked against `main` @ `9dce5c2b4`, invariants I1–I9 in `docs/adr/ADR-001-platform-blueprint.md` §1, and the `time_zone` migrations `20261113210400`, `…210500` and `…210900`. Everything below comes from reading the source and the PG docs. I ran nothing; no CPU slot is needed.

### Invariants, data side

| Inv. | Verdict | Why |
|---|---|---|
| I1 | holds | `tenants` is the root table and `id` is the tenant key. The existing policies use the canonical predicate. The new column adds no policy. |
| I3 | holds, if the grants are in the manifest | Same entries as TA F5 in `db/grants.yaml`. Also needed: the audit manifest. See R1 below. |
| **I4** | **blocking (agree with TA F1)** | Data-side view on F1 option (a): a value-hash ETag fits a single scalar resource. An A→B→A sequence lets a stale `If-Match: A` succeed, but it overwrites exactly the value the admin saw, so no update is lost. A `version` column would add a column, a migration and a write on every change for no gain. It only becomes worth adding if settings grow into one document with several fields. |
| I7 | holds | Agree with TA F2 and F3. |
| I8 | holds | This is platform DDL with no per-tenant DDL. |

### Lock profile (P14-04b migration)

| Step | Lock | Cost |
|---|---|---|
| `ADD COLUMN display_name text` (nullable, no default) | ACCESS EXCLUSIVE, catalogue only | No rewrite and no scan. |
| `ADD CONSTRAINT tenants_display_name_check … NOT VALID` | ACCESS EXCLUSIVE, same transaction | Catalogue only. |
| `ALTER POLICY … RENAME TO` (Q3) | already held | Catalogue only, no extra lock window. |
| `VALIDATE CONSTRAINT` (next migration) | SHARE UPDATE EXCLUSIVE | Scans one row per tenant. Reads and writes continue. |

- Keep `SET LOCAL lock_timeout = '5s'`, as the `time_zone` files do. The only real risk is queuing. ACCESS EXCLUSIVE waits behind any open transaction that has read `tenants`, for example a worker counter upsert (`scopeZoneSQL`). New `/me` reads then queue behind the migration. The 5 s timeout caps that wait and rolls the file back cleanly, so it can be rerun.
- On an all-NULL new column, NOT VALID plus VALIDATE is strictly redundant. Keep it anyway. Adding the CHECK in the same statement as the column would scan under ACCESS EXCLUSIVE, and the split keeps the migration consistent with the `time_zone` pattern.
- **Expand-only, no contract step.** The one production insert lists its columns (`internal/onboard/store.go:101`), and `nava_app` reads by column grant, so old binaries keep working on the new schema. Migrate before you deploy.
- No index. Both reads are `tenants_pkey` probes. With no index on the column, updates stay HOT-eligible, so write amplification is zero. Storage is at most 128 characters per tenant.

### CHECK constraint (non-blocking, fold into P14-04b)

- **C1. `[[:cntrl:]]` depends on the locale.** Postgres resolves it through the database's `LC_CTYPE`. Compose runs `postgres:16.10`, whose image initdb defaults to `en_US.utf8`, where C1 controls match. A cluster created under `C` would accept C1. A CHECK should not change meaning from one deployment to another. I agree with TA F8: list explicit code points, kept identical to the Go set.
- **C2. Trim mismatch.** `btrim(x)` strips only ASCII spaces. Go's `strings.TrimSpace` strips all Unicode White_Space. Values written through Go are fine, but the DB still accepts names padded with NBSP or U+3000 from other writers, such as seed SQL. Fix: replace `= btrim(...)` with an explicit end-anchored refusal: `display_name !~ '^[    -​  　﻿]|[    -​  　﻿]$'`. Go trims the same set. This also stops a name made of a single zero-width space, which would show as a blank label. Security owns the final content policy (Q1).
- **C3. The database can enforce NFC too.** Add `display_name IS NFC NORMALIZED` (PG 13+). It needs a UTF8 database. `is_normalized` is IMMUTABLE, so a CHECK can use it. The DB and Go would then agree on normalisation as well as on characters. Add NFD `"é"` to the agreement corpus TA proposed.
- **C4. An empty string is refused, not cleared.** The CHECK refuses `''`, so Go should return 422 for `""` (or for input that is blank after trimming) and keep `null` as the only way to clear. Keep all the rules in one named constraint, so the handler's 23514 backstop maps one constraint name to `422 /display_name`.

### Required additions the RFC omits

- **R1. `db/audited-tables.yaml`.** `tenants.mirror_exempt` (`:282`) lists `{role: nava_app, privilege: UPDATE, columns: [time_zone]}`. It must become `[time_zone, display_name]`, with the same reason (audited as `tenant_setting`). Without it, the new column grant falls outside the audit manifest. This is a security-review file.
- **R2. Provenance at onboarding (corrects TA F10).** The onboarding insert *is* audited: `Begin` writes a `platform_audit_log` entry with `TenantDetail{State, EmailDomains}` in the same transaction (`internal/onboard/store.go:115`). Add `DisplayName string `json:"display_name,omitempty"`` to `platform.TenantDetail` (`internal/audit/platform/detail.go:39`) and set it there. The initial name is then audited too, and the erratum can say "the initial value is in the tenant's platform audit entry; later changes are audited as `tenant_setting`".

### Q3: rename `tenants_time_zone_update`?

**Rename it to `tenants_own_row_update`, in the same migration.** Do **not** add a second policy.
- The policy restricts rows. The column grant restricts columns. A name that says `time_zone` invites a reviewer to assume the policy restricts columns, and that is the wrong mental model for the one policy that lets `nava_app` write `tenants`.
- The cost is low and partly paid already. `internal/db/dbtest/tenants_time_zone_update_test.go:31,35` asserts both the policy name and `UPDATE` = `time_zone`, so P14-04b has to edit that test regardless. The other references are the comment at `db/grants.yaml:63` and the generated handbook files (`docs/handbook/src/database/schema.json`, `migration-history.json`, `numbering.md`).
- The rename is catalogue-only and runs inside the ACCESS EXCLUSIVE window the migration already holds. Down renames it back before dropping the column.
- A second permissive policy per column would OR together with the first and restrict nothing more. It would only double what a reviewer has to read.

**For rev 1:** F1 (I4) from the TA. R1 and R2 can go in the P14-04b task description, along with C1–C4. The P14-04b PR description should flag the `tenants` schema change and the policy rename so the handbook database pages get updated.
