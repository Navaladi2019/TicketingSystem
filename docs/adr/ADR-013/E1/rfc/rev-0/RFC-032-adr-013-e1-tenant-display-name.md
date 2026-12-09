---
type: rfc
id: RFC-032
title: "ADR-013 erratum E1: where Me.tenant_display_name comes from"
status: DRAFT (rev 0)
date: 2026-12-09
issue: TICK-1391
amends: ADR-013 D8 ("Names"), the "Additive API" consequence line, and the `GET /api/v1/me` row of the API test scenarios
target: ADR-013-E1 (erratum)
author: Solution Architect
---

# RFC-032: where `Me.tenant_display_name` comes from (ADR-013 erratum E1)

> **Invariants:** the project description of "Ticket Management System" is empty, so the eight architectural invariants could not be loaded from it. The invariant checks in section 6 are **incomplete**. They test against the rules ADR-001 and ADR-013 already state: tenant isolation by RLS, Keycloak admin API kept off the request path, additive API changes, and idempotent onboarding.

## 1. Decision (proposed)

**Option A.** Add a nullable column `tenants.display_name`. The operator can set it in the onboarding request (an optional new field). The tenant admin sets or changes it later through `PUT /api/v1/tenant/settings/display-name`, which follows the `time_zone` route exactly. `Me.tenant_display_name` is `string | null`, read from the tenant's own row in the same `InTenantTx` that serves `/me`. When the value is `null`, the console shows no tenant label. It never falls back to an email, the tenant id or the organization alias.

The rest of this RFC sets out why.

## 2. The problem in plain words

ADR-013 D8 promised the console header a tenant name "from the tenant's own row". That row (`tenants`: `id, state, onboarding_request_hash, created_at, time_zone`) has no name column, and onboarding never asks for one. The Keycloak organization cannot stand in either. `CreateTenantOrg` (`internal/identity/keycloak/directory.go`, the org-create call) sets `name = alias = t-<tenant_id>`, so the only "name" the IdP holds is a UUID. PR #1175 (P14-04) correctly shipped without the field. P14-05 (TICK-1377), the console shell, renders the name and waits on this decision.

## 3. Options

Each option below is measured on the three axes the CTO asked for, plus S46 cost.

| | **A. `tenants.display_name` column** (recommended) | **B. From the IdP (Keycloak org name)** | **C. Drop it for S46** |
|---|---|---|---|
| **Onboarding write path** | Optional `display_name` on `OnboardTenantRequest`. Written by `Store.Begin` in the same insert as the `provisioning` row and its request hash, as `nava_onboard`. One column added to its `INSERT` grant. Nothing is written at activation. | Onboarding still has to collect the name, then also write it to the Keycloak organization `name` (today the alias). That is a second write in a second system, inside the step-3 retry/rollback logic. | None. |
| **Idempotency on replay** | The name is in the body, so it is in `idempotency.RequestHash`. Same key + same body: replay with the name unchanged. Same key + different name: `409 idempotency_key_reuse`. A `provisioning` tenant retried with the same body finds its row with the name already stored. The field is optional, so a key started before this change and replayed with its original body still matches its hash and completes. If the field were required, that replay would fail with 422. | The org may already exist on retry. "Found org, name differs" becomes a new branch: either rename (a write the retry path does not do today) or conflict. This adds a new state to the most audited path we have. | Unchanged. |
| **Who can edit** | Tenant admin only, through `PUT /api/v1/tenant/settings/display-name` as `nava_app`. Own row only via the existing `tenants_time_zone_update` policy (it is column-agnostic: `id = app.tenant_id`). Column grant `UPDATE (display_name)`. Audited as `subjects.TenantSetting` `{"display_name": …}`, like `time_zone`. The operator sets it once at onboarding and has no update route. | Whoever can rename the organization in Keycloak, which is the operator account or a Keycloak admin. A tenant admin cannot. Giving them that access means a Keycloak admin path for tenant users, which ADR-013 forbids (`/principals` "never the Keycloak admin API"). | Nobody (deferred). |
| **Read path for `/me`** | One `SELECT display_name FROM tenants WHERE id = $1` under RLS, the `tenants_pkey` probe. `nava_app` `SELECT` grant gains `display_name`. | Either an admin-API read per `/me` (refused, see above) or a token claim. The `organization` claim carries the alias, not the name. A custom mapper is a realm change, and the name could not change without a token refresh. *Verify-by-spike if B is revived.* | n/a |
| **S46 critical path** | One task, about 1 to 2 runs: migration (column + CHECK `NOT VALID` / validate), grants, onboarding field, `/me` field, settings route, Bruno, isolation-registry entry, SDK regen. P14-05 can code against `string \| null` **now**. | Larger than A (A's work plus Keycloak write, retry branch and claim mapper), and touches identity. Would need a Security re-review of onboarding. | Zero now. P14-05 ships the header with `Me.display_name` only. ADR-013 D8 is narrowed, and a later story reopens the same design question. |
| **Milestone 1 fit** | In scope: D8 already lists the field, and this is the smallest way to make it true. | Out of proportion for a label. | Fits, but leaves a known gap in an accepted ADR. |

**Rejected D (noted for completeness): reuse `identity_provider.display_name`.** It is already collected ("Acme SSO"), but it labels a login button, not a tenant. It is often "Okta" or "Corporate SSO", and `tenant_identity_binding.idp_aliases` is an array, so a tenant can have more than one IdP later. It would show the wrong thing with confidence.

**Why not C:** C costs nothing today, but the cost comes back later. It reopens an accepted ADR, and the header loses the only cue telling a user which tenant they are in, which matters as soon as "switch tenant" (D3) is used. A is about one extra task on a story that is already open. C remains the fallback if A's task slips past the rest of S46. P14-05 written against a nullable field works under both.

## 4. Contract (Option A)

**Column.** `tenants.display_name text NULL`, plus
`CONSTRAINT tenants_display_name_check CHECK (display_name IS NULL OR (char_length(display_name) BETWEEN 1 AND 128 AND display_name !~ '[[:cntrl:]@]' AND display_name = btrim(display_name)))`,
added `NOT VALID` and validated in the next migration (the `time_zone` pattern). No backfill: existing tenants stay `NULL` until their admin sets a name.

**Validation in Go**, same rules, before the write:
- NFC-normalised, trimmed, 1–128 characters.
- No control characters and no `@`. The issue's "never an email" constraint is enforced by refusing `@` outright, which is cheaper and harder to get around than an email regex.
- A refusal is `422` naming `/display_name`. The value is never echoed (the `time_zone` handler does the same).

**Onboarding.** `OnboardTenantRequest.display_name` is optional, with the same rules. The `201` / `200` responses are unchanged.

**Settings route.**
- `GET` and `PUT /api/v1/tenant/settings/display-name` take a tenant-admin role only, with the same gate as `time-zone`.
- `PUT {display_name: string|null}`: `null` clears the name.
- Each change writes one `tenant_setting` audit row.
- The route gets an isolation-registry entry. Tenant B's admin cannot read or change tenant A's name: RLS returns zero rows, and the route answers as if the name were unset.

**`Me`.** `tenant_display_name: string | null`. This is additive: the field is new, so a nullable type breaks no client. PLAN-014 C3 had it as `string`. The erratum corrects that line to `string, nullable`, matching `Me.display_name`.

**Console (P14-05).** The header shows `tenant_display_name` when it is non-null. Otherwise it shows nothing for the tenant. It never shows the tenant id, the org alias or an email.

## 5. Sequencing

1. Erratum accepted (ADR-013-E1 `.md` + `.html` in a docs PR under `docs/adr/`).
2. Delivery adds **one** task under S46, called "P14-04b: tenant display name", owned by `backend-dev`. Everything in section 4 goes in that one PR, tests included (TDD; cross-tenant test required).
3. P14-05 does not wait for step 2's merge to start. It codes against the nullable contract and only needs it merged before its own acceptance run.

## 6. Invariant checks (incomplete: invariants not loaded, see header)

| Check | Result |
|---|---|
| Tenant isolation | Holds. Reads and writes go through existing own-row RLS policies and column grants. There is no new policy, no new role and no cross-tenant path. |
| Identity path | Unchanged. No new claim, no Keycloak write and no admin-API read. |
| Idempotent side effects | Holds. The name is inside the existing onboarding request hash. Settings `PUT` is naturally idempotent (sets a value). |
| Additive API | Holds. There is one optional request field, one nullable response field and one new route. |
| Configuration over code | Holds. The name is tenant-admin metadata, not code. |

## 7. Open questions for critique round 1

1. **Security & Multi-Tenancy:** is the tenant name safe to show in the console header before tenant selection settles? It is only in `/me`, after tenant resolution, so I believe the answer is yes. Is refusing `@` enough for "never an email"?
2. **Technical Architect:** should the settings route ship in P14-04b or be split out? I keep it in. Without it, every tenant onboarded before this change has no way to get a name except SQL.
3. **Postgres specialist:** does reusing `tenants_time_zone_update` for a second column need a rename (to `tenants_settings_update`)? I propose to leave the name unchanged and add a comment, because a rename is churn with no effect.
