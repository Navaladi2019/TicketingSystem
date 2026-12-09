---
type: rfc
id: RFC-032
title: "ADR-013 erratum E1: where Me.tenant_display_name comes from"
status: REVISED (rev 1)
date: 2026-12-09
issue: TICK-1391
amends: ADR-013 D8 ("Names"), the "Additive API" consequence line, the `GET /api/v1/me` row of the API test scenarios; PLAN-014 C3 (`Me.tenant_display_name` type)
target: ADR-013-E1 (erratum)
author: Solution Architect
critique: "round 1: Technical Architect (CHANGES, F1 blocking), Security & Multi-Tenancy (APPROVE), Postgres (no new blocking; agrees F1); CTO rulings in comment 01a258df-e5fa"
---

# RFC-032 rev 1: where `Me.tenant_display_name` comes from (ADR-013 erratum E1)

> **Invariants:** the project description is still empty. Round 1 checked this RFC against I1–I9 in `docs/adr/ADR-001-platform-blueprint.md` §1, and §6 now uses that list. The gap in the project description is still open and is not part of this erratum.

## Changelog (rev 0 → rev 1)

| # | Source | Change |
|---|---|---|
| 1 | TA F1 (blocking), CTO ruling | **I4:** `GET` returns a value-hash `ETag`. `PUT` requires `If-Match`: a missing header gives `428 if_match_required`, a stale one gives `412 version_conflict`. **The `time_zone` route gets the same fix in P14-04b**, through the shared code path. (§4.3) |
| 2 | Security Q1, TA F8, Postgres C1–C4, CTO ruling | Content policy replaced: refuse `@` after NFKC; refuse Cc/Cf/Co/Cs/Zl/Zp; Go and the DB share one trim set; store NFC. One named CHECK with explicit code points, no locale classes, `IS NFC NORMALIZED`. Go and the DB must agree on the whole corpus. (§4.1) |
| 3 | Postgres Q3, CTO ruling | `tenants_time_zone_update` is renamed `tenants_own_row_update` in the same migration. No second policy. (§4.2) |
| 4 | Postgres R2 (supersedes TA F10) | The initial name goes into the onboarding platform audit entry (`TenantDetail.DisplayName`). (§4.4) |
| 5 | TA F5, Security I3, Postgres R1 | Grant and audit-manifest conditions are spelled out. (§4.2) |
| 6 | Security, TA F6 | New rules: no UNIQUE constraint on `display_name`; a name change writes no outbox row; the name is never logged; the D3 tenant switcher is out of scope. (§4.6) |
| 7 | Security I7 | Settings `PUT` goes through `idempotency.CompleteInTx`, and an unchanged value writes no audit row. rev 0 called it "naturally idempotent"; that wording is withdrawn. (§4.3) |
| 8 | Security test shape | The cross-tenant tests are reshaped: the route takes no tenant id, so "B reads A" cannot be sent as a request. (§5) |
| 9 | TA Q2, CTO ruling | Settings route stays in P14-04b, as `SetDisplayName` beside `SetTimeZone` in `internal/tenantsettings`. (§5) |

## 1. Decision

**Option A, unchanged in substance.**
- Add a nullable column `tenants.display_name`.
- The operator may set it with an optional field in the onboarding request.
- The tenant admin sets or changes it through `PUT /api/v1/tenant/settings/display-name`, with `If-Match`.
- `Me.tenant_display_name` is `string | null`, read from the tenant's own row under RLS.
- When it is `null`, the console shows no tenant label. It never falls back to an email, the tenant id or the org alias.

## 2. Problem (unchanged)

ADR-013 D8 promised a tenant name "from the tenant's own row". `tenants` has no name column, and onboarding asks for no name. The Keycloak organization's `name` is its alias, `t-<tenant_id>` (`CreateTenantOrg`), so the IdP cannot supply one either. PR #1175 shipped without the field. P14-05 (TICK-1377) shows it.

## 3. Options (summary; rev 0 §3 stands)

| | A (chosen) | B: IdP / Keycloak org name | C: drop for S46 |
|---|---|---|---|
| Onboarding write | Optional field, written in `Begin`'s existing insert as `nava_onboard`, and audited in the same transaction | Needs the same field plus a second write into Keycloak inside the step-3 retry/rollback | none |
| Replay | The raw body is hashed (`RequestHash`, TA F2). An old body still replays. A different name gives `409 idempotency_key_reuse`. A replay never overwrites a later admin edit, because an active tenant returns before writing. | New branch: org exists but its name differs | n/a |
| Who edits | Tenant admin only, own row, `If-Match`, audited | Operator or a Keycloak admin only; giving tenant admins this needs an admin-API path, which ADR-013 forbids | nobody |
| S46 cost | One task | More than A, plus a Security re-review of onboarding | Zero now; the same question comes back later |

Rejected D: `identity_provider.display_name`. It labels a login button, and a tenant may later have several IdPs.

## 4. Contract

### 4.1 Content policy: one rule set, two enforcers

Go (`internal/tenantsettings`, the primary check) runs these steps in order:
1. Normalise the input to **NFC**.
2. Trim the **shared trim set** from both ends.
3. Refuse the value if it is empty after trimming. `""` is 422 and does not clear the name; only `null` clears it (Postgres C4).
4. Refuse it if its length is more than 128 code points (`utf8.RuneCountInString`, which matches `char_length`).
5. Refuse it if any code point is in Unicode category **Cc, Cf, Co, Cs, Zl or Zp**.
6. Refuse it if `norm.NFKC.String(v)` contains `@`. This catches `＠` U+FF20, `﹫` U+FE6B and any other NFKC fold to `@`.
7. Store the NFC value.

- A refusal is `422` naming `/display_name`. The value is never echoed.
- `golang.org/x/text` becomes a direct, pinned dependency. It is already in the module graph (TA F9).

**DB backstop:** one named constraint, `tenants_display_name_check`. It has no locale-dependent classes (`[[:cntrl:]]`, `\s` and similar are banned). Its parts are:
- `display_name IS NULL OR (` …all of the below… `)`
- `char_length(display_name) BETWEEN 1 AND 128`
- `display_name IS NFC NORMALIZED` (PG 13+; the database is UTF8)
- `position('@' in normalize(display_name, NFKC)) = 0`. *The migration itself proves this:* if `normalize` were not IMMUTABLE, the `ADD CONSTRAINT` would fail in CI. If that happens, the fallback is an explicit list, `[@﹫＠]`, plus a corpus case for every NFKC preimage of `@` in Go's tables.
- `display_name !~ '[<explicit ranges>]'`, where the ranges are **generated** from Go's `unicode.Cc`, `Cf`, `Co`, `Zl` and `Zp` range tables at the pinned Go toolchain. Cs (surrogates) cannot occur in valid UTF8 text in PostgreSQL, so it needs no range. The generated literal is committed in the migration, and a unit test regenerates it and fails on any drift.
- `display_name !~ '^[<trim set>]|[<trim set>]$'`, where the trim set is the Postgres C2 set: U+0009–000D, U+0020, U+0085, U+00A0, U+1680, U+2000–200B, U+2028, U+2029, U+202F, U+205F, U+3000, U+FEFF. Go trims exactly this set, with an explicit function, not `strings.TrimSpace`. A name that is only a zero-width space is therefore refused.

**Agreement test (required):** one table test runs every corpus case through the Go validator and through a real `INSERT`/`UPDATE` against the CHECK. Every verdict must match.
- Minimum corpus (TA list plus additions): `"a@b"`, `"x＠y"`, `"x﹫y"`, `" x"`, `"x "`, `" x"`, `"x　"`, `"​"`, `U+0085`, `U+009F`, `U+00AD`, `U+2028`, `U+2029`, `U+202E`, `U+2066`, `U+FEFF`, `U+E000`, 128 and 129 code points, and NFD `"é"`.
- For the NFD case, Go stores the NFC form, and the DB refuses the raw NFD form.

**Console:** render the name as text, never as HTML.

### 4.2 Schema, policy, grants, audit manifest

**Migration 1** (`SET LOCAL lock_timeout = '5s'`):
- `ADD COLUMN display_name text` (nullable, no default).
- `ADD CONSTRAINT tenants_display_name_check … NOT VALID`.
- `ALTER POLICY tenants_time_zone_update ON tenants RENAME TO tenants_own_row_update`, with a comment that the policy restricts rows and the column grants restrict columns.
- Down renames the policy back, then drops the column.

**Migration 2:** `VALIDATE CONSTRAINT`. No backfill: existing tenants stay `NULL`.

The rollout only adds (no contract step): migrate, then deploy.

**I3 grants** go in `db/grants.yaml` only:
- `nava_app`: `tenants: { SELECT: [id, state, time_zone, display_name], UPDATE: [time_zone, display_name] }`.
- `nava_onboard`: `INSERT` gains `display_name`. Its `SELECT` and `UPDATE` do not change.
- `nava_worker`: does **not** get the column.

**Audit manifest:** in `db/audited-tables.yaml`, `tenants.mirror_exempt` for `nava_app` `UPDATE` becomes `[time_zone, display_name]`, with the same reason (audited as `tenant_setting`).

### 4.3 Settings routes and I4

- `GET /api/v1/tenant/settings/display-name` returns `200 {display_name: string|null}` with an `ETag`.
- `PUT /api/v1/tenant/settings/display-name` takes `{display_name: string|null}`. `null` clears the name.
- Both routes are **tenant admin only**, with the `time-zone` gate. A non-admin gets `403`. The tenant comes only from the token, and the path carries no tenant id.

**ETag:** `"<hex sha256 of the canonical JSON {"display_name": value}>"`. This is the same document whose hash `tenant_setting` audit entries already store as `content_sha256`.

**PUT order of operations** (shared with `time_zone`):
1. `If-Match` missing, or `*`: `428 if_match_required`.
2. Lock the row with `SELECT … FOR UPDATE`.
3. Compute the current ETag. If it differs from `If-Match`: `412 version_conflict`, with the current `ETag` header. Nothing is written and no audit row is added.
4. If the value is unchanged, write nothing and add no audit row.
5. Otherwise `UPDATE`. If `RowsAffected() != 1`, return `ErrNotFound` and never report success.
6. Write one `tenant_setting` audit row in the same transaction.
7. Finish through `idempotency.CompleteInTx`, so a replayed `Idempotency-Key` returns the stored response and never writes again.

An A→B→A sequence lets an old `If-Match: A` succeed. That is accepted: the admin overwrites exactly the value they saw, so no update is lost (Postgres I4 note).

**`time_zone` gets the same fix in P14-04b.** `PUT /api/v1/tenant/settings/time-zone` now requires `If-Match` and `GET` returns an `ETag`. Making the header required is a breaking change to an existing route, so the P14-04b PR adds an `api/approved-breaking-changes.txt` entry citing this erratum and ADR-001 I4. It also updates Bruno and every caller (no console screen uses it yet). The `if_match_required` and `version_conflict` detail text in `api/errors.yaml` says "record". P14-04b makes it generic ("resource") and keeps the codes unchanged.

### 4.4 Onboarding

- `OnboardTenantRequest.display_name` is optional and goes through the §4.1 rules in Go before `Begin`.
- `Begin` writes it in the existing insert.
- `platform.TenantDetail` gains `DisplayName string \`json:"display_name,omitempty"\``. `Begin` sets it in the same transaction's `platform_audit_log` entry, so the initial value is audited.
- Later changes are audited as `tenant_setting`.
- Responses are unchanged. The replay semantics are as in §3.

### 4.5 `Me`

- `tenant_display_name: string | null` is additive (a new field).
- PLAN-014 C3's "`string`" is corrected to "string, nullable".
- It is read in the transaction that already serves `Me.display_name`, with one statement holding two scalar subqueries (TA F7). `/me` gets no extra pool round trip.

### 4.6 Rules the erratum records

1. **No UNIQUE constraint or unique index on `display_name`.** A global unique would let one tenant probe for another tenant's name through a `409` (I1, I5). Duplicate names across tenants are allowed.
2. **A name change emits no outbox row.** Any future "tenant renamed" event goes through the outbox with causation (I6, I9).
3. **The name is never logged.** Handlers log `tenant_id` only. Error paths never log the Postgres error detail of a CHECK failure, because that detail contains the row.
4. **The D3 tenant switcher is out of scope.** A picker that lists the names of several tenants reads outside `app.tenant_id`. It needs an allow-listed policy (I1, Annex A.3) and its own security review.

## 5. Sequencing and the P14-04b task

1. ADR-013-E1 (`.md` + `.html`, with this RFC archived under `docs/adr/ADR-013/E1/`) in a docs PR. Verdict after that.
2. Delivery creates **one** task under S46: "P14-04b: tenant display name + settings If-Match", `backend-dev`, one PR, TDD. Its description carries:
   - **This erratum's §4**, in full.
   - **TA F7:** one statement for both names in `/me`.
   - **TA F8 and F9:** code-point set; `x/text` pin; length counted in code points after NFC.
   - **Postgres C1–C4 and lock profile:** 5 s `lock_timeout`, NOT VALID then VALIDATE, no index (updates stay HOT), migrate before deploy.
   - **`SetDisplayName`** beside `SetTimeZone`, sharing the lock, compare, ETag, update and audit path behind a closed column set. No second package.
   - **`CompleteInTx`** on both PUTs.
   - **Security cross-tenant tests 1–5**, extending `internal/server/tenantsettings_isolation_integration_test.go`:
     1. DB layer: in A's transaction, nava_app `UPDATE … WHERE id = B` affects 0 rows; with no tenant context it affects 0 rows; `state` plus `display_name` gives 42501.
     2. B reusing A's `Idempotency-Key` gets its own write, never A's stored response.
     3. The audit actor comes only from the principal.
     4. A path that names tenant B gives the same bytes as one that names no tenant.
     5. A non-admin member of A gets the name from `/me` and `403` on GET and PUT, and A's row and audit are unchanged.
   - **I4 tests:** a stale `If-Match` gives `412` and a missing one gives `428`, on both routes, with row and audit unchanged.
   - **Replay test:** an onboarding body without `display_name`, hashed before the change, completes after it.
   - **The §4.1 agreement test.**
   - **Renamed-policy test:** `internal/db/dbtest/tenants_time_zone_update_test.go` is updated for the new policy name and the two-column `UPDATE`.
   - **Handbook flag in the PR description:** `tenants` schema, policy rename, the new route and the `time-zone` `If-Match` change.
3. P14-05 codes against `string | null` now. It needs P14-04b merged only before its acceptance run. If P14-04b slips, C is the fallback, and P14-05 works under both.

## 6. Invariant checks (ADR-001 §1, I1–I9)

| Inv. | Result |
|---|---|
| I1 tenant isolation | Holds. The existing own-row policy is renamed, not widened. There is no UNIQUE constraint, so no existence oracle. The switcher is out of scope. |
| I2 tenant from token | Holds. The routes take no tenant id. The name is never used to resolve a tenant. |
| I3 grants from manifests | Holds, given the §4.2 `grants.yaml` and `audited-tables.yaml` entries. |
| I4 versioned writes | **Now holds:** value-hash ETag with `If-Match`, `428`/`412`. This also closes the existing `time_zone` gap. |
| I5 least exposure | Holds. Every member gets the name through `/me`, and only admins can write it. It is never logged. |
| I6 / I9 outbox and causation | Not engaged: no outbox row. A future rename event must use the outbox. |
| I7 idempotency | Holds. The onboarding hash covers the raw body. The PUTs go through `CompleteInTx`, and an unchanged value is a no-op. |
| I8 no tenant-driven DDL | Holds. This is platform DDL only. |

## 7. Open questions

None blocking. The `normalize(…, NFKC)` immutability is settled by the migration in CI, and §4.1 gives the fallback.
