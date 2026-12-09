---
type: adr-erratum
id: ADR-013-E1
title: "Erratum E1 to ADR-013 D8: Me.tenant_display_name comes from a new nullable tenants.display_name, set optionally at onboarding and edited by the tenant admin through a versioned (If-Match) settings route; time_zone gets the same If-Match"
status: ACCEPTED
accepted: 2026-12-09 (Solution Architect verdict, TICK-1391 comment 01a258e9, PR #1176)
date: 2026-12-09
issue: TICK-1391
rfc: docs/adr/ADR-013/E1/rfc/rev-1/RFC-032-adr-013-e1-tenant-display-name.md (rev 1; rev-0/ archived)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D8 ('Names'), the 'Additive API' consequence line, the `GET /api/v1/me` row of the API test scenarios; PLAN-014 C3 (`Me.tenant_display_name` type)"
source: "TICK-1375 (P14-04, PR #1175), which shipped without the field because `tenants` has no name column; story TICK-1369 (S46); blocks P14-05 (TICK-1377)"
evidence: "docs/adr/ADR-013/E1/critique/ (Technical Architect round 1 and re-check, Security & Multi-Tenancy round 1, Postgres round 1, CTO rulings); code read at main 9dce5c2b4"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES F1 blocking; re-check VERDICT: APPROVE with two text corrections, folded in); Security & Multi-Tenancy Reviewer (round 1 APPROVE); Postgres & Data Modeling Specialist (round 1, no new blocking item, agreed F1); CTO (chair, rulings on I4, Q1, Q2, Q3, provenance)"
---

# ADR-013 erratum E1: where the tenant's display name comes from

> **Status: ACCEPTED** on 2026-12-09 by the Solution Architect (TICK-1391, PR #1176), under the merge policy set by vknavaladi. The Technical Architect's round 1 had one blocking item, F1 (I4); the re-check was APPROVE, and its two corrections are E1-8 and E1-9. Security & Multi-Tenancy: APPROVE. Postgres: no blocking items. The CTO's round-1 rulings settled I4, Q1, Q2, Q3 and provenance, and nothing was contested after them. Delivery: P14-04b under S46 (`Plan ADR-013-E1`).
>
> **Invariants source.** The project description is empty. This erratum is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1.

## In plain words

- **What was wrong:** ADR-013 promised the console header would show the tenant's name, read "from the tenant's own row". That row has no name, and onboarding never asks for one. The sign-in system (Keycloak) cannot supply one either: it stores the tenant's organization under the machine name `t-<tenant id>`.
- **What changes:**
  - The tenant row gets an optional name.
  - The operator can give a name when creating the tenant.
  - The tenant's admin can set or change it later.
  - The console shows it when it is set, and shows nothing for the tenant when it is not. It never shows an email or an id instead.
- **What else changes:** saving the name, or the tenant's time zone, now needs proof that the admin saw the current value: the `If-Match` header. Two admins editing at once get a clear "someone changed this" answer instead of one silently overwriting the other. This is a breaking change for the existing time-zone route. Only in-repo callers use it.
- **Codes used below:**
  - **D8**: ADR-013's screens-and-names decision.
  - **I1–I9**: the platform invariants in ADR-001.
  - **ETag**: a short fingerprint of the current value.
  - **NFC / NFKC**: Unicode normal forms. NFC is the standard stored form. NFKC also folds look-alikes such as the fullwidth `＠` to `@`.
  - **RLS**: PostgreSQL row-level security.
  - **P14-04b**: the one delivery task this erratum creates.

## What was wrong

| ADR-013 says | What exists (`main` 9dce5c2b4) |
|---|---|
| D8: `Me.tenant_display_name`, "from the tenant's own row" | `tenants` is `id, state, onboarding_request_hash, created_at, time_zone`, with no name. `OnboardTenantRequest` collects no name. |
| (implied) the IdP knows the tenant's name | `CreateTenantOrg` creates the Keycloak organization with `name = alias = t-<tenant_id>`. |
| PLAN-014 C3: `Me.tenant_display_name` (string) | A required string has no honest value for tenants onboarded before this change. |

PR #1175 (P14-04) correctly shipped without the field rather than invent a value.

## Options considered

| Option | Verdict |
|---|---|
| **A. New nullable `tenants.display_name`, optional at onboarding, edited by the tenant admin** | **Chosen.** It reuses the `time_zone` pattern: column, own-row policy, column grant, tenant-admin route and audit. It needs one task. |
| B. Derive it from the IdP (Keycloak organization name) | Rejected. The org name is a UUID today. B would still need the name collected at onboarding, plus a second write into Keycloak inside the onboarding retry and rollback. Only an operator or a Keycloak admin could edit it, and giving a tenant admin that access means a Keycloak admin path, which ADR-013 forbids. |
| C. Drop `tenant_display_name` from `Me` for S46 | Rejected; kept as a fallback. It is cheapest now, but it reopens an accepted ADR later and removes the user's only cue about which tenant they are in. |
| D. Reuse `identity_provider.display_name` | Rejected. It labels a login button ("Okta"), not the tenant, and a tenant can have several IdPs (`idp_aliases` is an array). |
| I4 by a scoped reading ("settings are not records") | Rejected by CTO ruling. Narrowing an invariant needs a superseding ADR. |

## Correction

D8's "Names" clause reads from this erratum on. Everything else in ADR-013 is unchanged.

| # | Rule |
|---|---|
| **E1-1** | **Column.** `tenants.display_name text NULL`. There is no backfill: existing tenants stay `NULL` until their admin sets a name. There is no index, because both reads are `tenants_pkey` probes and updates stay HOT-eligible. **No UNIQUE constraint or unique index, ever.** A global unique constraint would let one tenant probe for another tenant's name through a `409` (I1, I5). Duplicate names across tenants are allowed. |
| **E1-2** | **Content policy, enforced by Go first.** In order:<br/>1. Normalise to NFC.<br/>2. Trim the shared trim set from both ends: U+0009–000D, U+0020, U+0085, U+00A0, U+1680, U+2000–200B, U+2028, U+2029, U+202F, U+205F, U+3000, U+FEFF. Use an explicit function, not `strings.TrimSpace`.<br/>3. Refuse an empty result. `""` is `422`; only `null` clears the name.<br/>4. Refuse more than 128 code points (`utf8.RuneCountInString` = `char_length`).<br/>5. Refuse any code point in Unicode categories Cc, Cf, Co, Cs, Zl or Zp.<br/>6. Refuse the value if its NFKC form contains `@`. "Never an email" is enforced without an email regex.<br/>7. Store the NFC value.<br/>A refusal is `422` naming `/display_name`. The value is never echoed. `golang.org/x/text` becomes a direct, pinned dependency. |
| **E1-3** | **DB backstop: one named constraint, `tenants_display_name_check`.** No locale-dependent classes (`[[:cntrl:]]`, `\s` and similar are banned). It holds when the value is `NULL`, or all of the following are true:<br/>- `char_length` is 1–128.<br/>- `IS NFC NORMALIZED`.<br/>- `position('@' in normalize(display_name, NFKC)) = 0`.<br/>- No code point in the explicit ranges generated from Go's `unicode.Cc`, `Cf`, `Co`, `Zl` and `Zp` tables at the pinned toolchain. Cs cannot occur in valid UTF8 text. The literal is committed, and a unit test regenerates it and fails on drift.<br/>- No trim-set character at either end.<br/>If `normalize` is not accepted in a CHECK, the migration fails in CI. The fallback is an explicit `[@﹫＠]` list plus a corpus case for every NFKC preimage of `@` in Go's tables. **Agreement test (required):** every corpus case goes through both the Go validator and a real `INSERT`/`UPDATE`, and the verdicts must match. The corpus is listed in RFC-032 rev 1 §4.1. |
| **E1-4** | **Migrations, expand only.** Run them before the deploy, under `SET LOCAL lock_timeout = '5s'`. Every step is catalogue-only under ACCESS EXCLUSIVE:<br/>- **Migration 1:** `ADD COLUMN`; `ADD CONSTRAINT … NOT VALID`; `ALTER POLICY tenants_time_zone_update ON tenants RENAME TO tenants_own_row_update`, with a comment that the policy restricts rows and the column grants restrict columns. No second policy. Down renames the policy back, then drops the column.<br/>- **Migration 2:** `VALIDATE CONSTRAINT`, under SHARE UPDATE EXCLUSIVE. |
| **E1-5** | **Grants and audit manifest (I3).**<br/>- `db/grants.yaml`, `nava_app`: `tenants: { SELECT: [id, state, time_zone, display_name], UPDATE: [time_zone, display_name] }`.<br/>- `db/grants.yaml`, `nava_onboard`: `INSERT` gains `display_name`. Its `SELECT` and `UPDATE` do not change.<br/>- `db/grants.yaml`, `nava_worker`: does **not** get the column.<br/>- `db/audited-tables.yaml`: `tenants.mirror_exempt` for `nava_app` `UPDATE` becomes `[time_zone, display_name]`, audited as `tenant_setting`. |
| **E1-6** | **Onboarding.** `OnboardTenantRequest.display_name` is optional and validated by E1-2 before `Begin`. `Begin` writes it in the existing insert as `nava_onboard`. The name is in the raw-body request hash, which has these effects:<br/>- An old body without the field still replays.<br/>- The same key with a different name gives `409 idempotency_key_reuse`.<br/>- An active tenant returns before any write, so a replay never overwrites a later admin edit.<br/>**Provenance:** `platform.TenantDetail` gains `DisplayName` (`json:"display_name,omitempty"`), set in `Begin`'s platform audit entry in the same transaction. Later changes are audited as `tenant_setting`. Responses are unchanged. |
| **E1-7** | **Settings route.** `GET` and `PUT /api/v1/tenant/settings/display-name` are tenant admin only, with the `time-zone` gate. A non-admin gets `403`. The tenant comes only from the token, and there is no tenant id in the path.<br/>- `GET` returns `200 {display_name: string\|null}` with an `ETag`.<br/>- `PUT` takes `{display_name: string\|null}`; `null` clears the name.<br/>The code is `SetDisplayName` beside `SetTimeZone` in `internal/tenantsettings`. Both share one lock, compare, ETag, update and audit path behind a closed column set. There is no second package. |
| **E1-8** | **I4: versioned writes, on both settings routes** (`display-name` and the existing `time-zone`).<br/>**ETag** = `"<hex sha256 of the canonical JSON {"<setting>": value}>"`, the document that `tenant_setting` audit already hashes as `content_sha256`.<br/>**`PUT` order:**<br/>1. Missing `If-Match` or `*` → `428 if_match_required`.<br/>2. Read the row with `SELECT … FOR UPDATE`.<br/>3. Stale ETag → `412 version_conflict` with the current `ETag`. Nothing is written or audited.<br/>4. Unchanged value → no write and no audit.<br/>5. Otherwise `UPDATE`. `RowsAffected() != 1` → `ErrNotFound`, never success.<br/>6. One `tenant_setting` audit row in the same transaction.<br/>7. Finish through `idempotency.CompleteInTx`.<br/>**`PUT` 200 returns the new `ETag`**, so a client can edit again without a `GET`.<br/>`If-Match` is declared `required: false` in the spec, as on records, so that its absence is the registered `428` and not a generic `400`. An A→B→A sequence lets an old `If-Match: A` succeed. That is accepted: the admin overwrites exactly the value they saw. |
| **E1-9** | **The `time-zone` break is recorded in `api/CHANGELOG.md`**, under `## Unreleased`, `### Changed (breaking)`. The entry names `PUT /api/v1/tenant/settings/time-zone` → `428 if_match_required`, cites ADR-013-E1 and ADR-001 I4, and says the P14-04b PR updates the in-repo callers: Bruno `S18-TZ/S18T-3,5,6,7,8,11`, `S18/S18N-5`, `S19/S19F-4`, and the integration tests. The spec diff is additive (the header stays optional in the contract), so `api/approved-breaking-changes.txt` gets **no** entry. The `if_match_required` and `version_conflict` detail text in `api/errors.yaml` changes from "record" to "resource". The codes do not change. |
| **E1-10** | **`Me`.** `tenant_display_name: string \| null` is additive. PLAN-014 C3 now reads "string, nullable". It is read in the transaction that already serves `Me.display_name`, with one statement holding two scalar subqueries, so `/me` gets no extra round trip. **Console:** shows the name as text, never as HTML. When the name is `null` it shows no tenant label, never the tenant id, the org alias or an email. |
| **E1-11** | **Rules that hold beyond P14-04b:**<br/>(a) A name change emits **no outbox row**. Any future "tenant renamed" event goes through the outbox with causation (I6, I9).<br/>(b) **The name is never logged.** Handlers log `tenant_id` only. Error paths never log the Postgres error detail of a CHECK failure, because that detail contains the row.<br/>(c) **The D3 tenant switcher is out of scope.** Listing several tenants' names reads outside `app.tenant_id`, which needs an allow-listed policy (I1, Annex A.3) and its own security review. |

```mermaid
sequenceDiagram
  participant Op as Operator
  participant On as nava-onboard
  participant DB as tenants (RLS)
  participant Adm as Tenant admin
  participant API as nava-core
  Op->>On: POST /operator/tenants {…, display_name?}
  On->>DB: INSERT (provisioning, hash, display_name) + platform audit TenantDetail
  Adm->>API: GET /tenant/settings/display-name
  API->>DB: SELECT own row
  API-->>Adm: 200 {display_name} ETag: "h1"
  Adm->>API: PUT … If-Match: "h1" {display_name: "Acme Support"}
  API->>DB: SELECT … FOR UPDATE, compare ETag, UPDATE, tenant_setting audit
  API-->>Adm: 200 ETag: "h2"
  Note over Adm,API: stale If-Match → 412 version_conflict; none → 428
```

## Competitive Gate (ADR-008)

**Result:** N/A. The erratum corrects a field the accepted ADR-013 already promised. It moves no product axis and adds no competitive capability; I4 on the settings routes is an invariant fix.

## Delivery

Delivery creates one task under S46: **"P14-04b: tenant display name + settings If-Match"**, owned by `backend-dev`, one PR, TDD. Its description carries:
- E1-1 to E1-11.
- TA F7–F9.
- Postgres C1–C4 and the lock profile.
- Security cross-tenant tests 1–5 (`internal/server/tenantsettings_isolation_integration_test.go`).
- The I4 tests: a stale `If-Match` gives `412` and a missing one gives `428`, on both routes, with row and audit unchanged; `PUT` 200 carries an `ETag`, and a second `PUT` with it succeeds.
- The onboarding replay test (an old body completes).
- The E1-3 agreement test.
- The renamed-policy test (`internal/db/dbtest/tenants_time_zone_update_test.go`).
- A handbook flag in the PR description: `tenants` schema, policy rename, new route, and the `time-zone` `If-Match`.

P14-05 codes against `string | null` now, and needs P14-04b merged only before its acceptance run. If P14-04b slips, option C is the fallback, and P14-05 works under both.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation | Holds. The own-row policy is renamed, not widened. No UNIQUE constraint, so no existence oracle. The switcher is out of scope. |
| I2 tenant from token | Holds. No tenant id in the routes. The name never resolves a tenant. |
| I3 grants from manifests | Holds through E1-5. |
| I4 versioned writes | Holds through E1-8. This also closes the existing `time_zone` gap. |
| I5 least exposure | Holds. Members read the name through `/me`; only admins write it; it is never logged. |
| I6 / I9 outbox and causation | Not engaged (E1-11a). |
| I7 idempotency | Holds. The onboarding hash covers the raw body, and the PUTs go through `CompleteInTx`. |
| I8 no tenant-driven DDL | Holds. Platform DDL only. |

## Residual risks accepted

| Risk | Rating | Why accepted |
|---|---|---|
| A tenant admin picks a misleading name (for example "Nava Support"): **AR-TICK-1391-01** in `docs/security/accepted-risks.md` | Low (Security) | It is visible only to that tenant's own users, and choosing the name is the admin's right. |
| Tenants onboarded before this change show no tenant label until their admin sets a name | Low | The UI degrades honestly, and the settings route fixes it without SQL. |
| `time-zone` `PUT` callers without `If-Match` get `428` | Low | Only in-repo callers exist (Bruno, tests), and they are updated in the same PR. I4 allows no compatible alternative (TA re-check). |
| A→B→A lets a stale `If-Match` succeed | Accepted | For a single value nothing is lost: the admin overwrites exactly the value they saw. |
