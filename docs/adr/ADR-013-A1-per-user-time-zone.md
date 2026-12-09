---
type: adr-amendment
id: ADR-013-A1
title: "Amendment A1 to ADR-013 D6: each person may set their own display time zone (tenant zone is the fallback); business time always uses a calendar's zone, never the viewer's"
status: ACCEPTED
accepted: 2026-12-09 (Solution Architect verdict, TICK-1448, PR #1196)
date: 2026-12-09
issue: TICK-1448
rfc: docs/adr/ADR-013/A1/rfc/rev-0/RFC-036-adr-013-a1-per-user-time-zone.md (rev 0; revision 1 is this text)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D6 ('The tenant time zone only, with the zone shown'); [[ADR-013-E2-me-tenant-time-zone]] E2-5 (which zone the console's time-zone hook returns). E2-1 to E2-4 and E2-6 are unchanged."
source: "Owner question on TICK-1440 (2026-12-09 16:39, 16:44): how does a tenant that serves several countries set its time zone? Frame decided by the Technical Lead on TICK-1448."
evidence: "docs/adr/ADR-013/A1/critique/ (Postgres round 1: option A confirmed; Security round 1: VERDICT APPROVE with conditions; Technical Architect round 1: nothing blocking, compare-and-set spike T1-T5 on postgres:16.10). Code read at `main` ae9f429c9 and `TICK-1369/s46-console-foundation`. Vendor docs checked 2026-12-09."
deciders: "Solution Architect (author, verdict); Technical Architect (round 1, nothing blocking); Postgres & Data Modeling Specialist (round 1, option A confirmed); Security & Multi-Tenancy Reviewer (round 1, APPROVE with four conditions); CTO (no tie-break needed: the one split, F3 vs. S2, is settled by a form all three reviewers named as acceptable)"
---

# ADR-013 amendment A1: your own time zone on screen, a calendar's zone for business time

> **Status: ACCEPTED** on 2026-12-09 by the Solution Architect (TICK-1448, PR #1196). Postgres round 1 confirmed option A, with one required change to the write SQL. Security round 1: APPROVE, with four conditions. Technical Architect round 1: nothing blocking; the compare-and-set rule is proven by spike. All conditions are written into A1-2, A1-3, A1-5 and A1-6 below (revision 1). Reviews archived in `docs/adr/ADR-013/A1/critique/`.
>
> **Invariants source.** The project description is empty. This amendment is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1, as ADR-013-E1 and E2 were.

## In plain words

- **What changes:** a tenant that serves several countries is no longer stuck with one time zone on screen. Each person can pick their own zone in their profile. If they have not picked one, they see the tenant's zone, as today. Every time on screen still names its zone.
- **What does not change:** times are stored in UTC. Business time (business hours, SLA clocks, the date parts of ticket numbers) never follows the person looking at the screen. It follows a zone stored on the calendar, the numbering format or the tenant.
- **Example:** the tenant default is `Asia/Kolkata`. A fulfiller in Berlin sets `Europe/Berlin` and sees "10:30 Europe/Berlin". A colleague who never set a zone sees "15:00 Asia/Kolkata" for the same moment.
- **What it costs:** one small new table, one new self-service route (read and set your own zone), one new field on `/me`, one profile control in the console, and one unique index on `principals`. No change to tickets, numbering or the tenant settings route.
- **Codes used below:** **D6** (ADR-013's display rule), **E2-n** (ADR-013-E2 rules), **IANA zone** (a zone name such as `Europe/Berlin`), **tzdata** (the zone-rule database a program ships with), **RLS** (PostgreSQL row-level security), **ETag / If-Match** (a tag of the current value that the client sends back, so two edits cannot silently overwrite each other), **compare-and-set** (a write that succeeds only if the value is still what the writer last saw), **I1–I9** (ADR-001 invariants).

## Reference products (checked against vendor docs, 2026-12-09)

| Product | Display zone | Business-time zone | Matches our frame? |
|---|---|---|---|
| ServiceNow | User's profile zone, else system default (`glide.sys.default.tz`); stored UTC | SLA definition picks a "time zone source": the definition's own zone, or a source such as the caller's profile zone | Yes, with one note: an SLA zone may come from the **caller** (requester). That is a stored attribute of the ticket, not the viewer. A1-5 allows it. |
| Freshdesk | Agent sets own zone in Profile Settings | Each business-hours calendar has its zone and is mapped to a group; SLA "due by" follows the group's calendar | Yes |
| Zoho Desk | Not confirmed in vendor docs found today | Each business-hours entry has its own zone; SLAs count only business hours | Business-time layer yes; display layer unverified, so not cited as evidence |
| SAP Service Cloud | Cloud for Customer: My Settings › Regional Settings. Service Cloud V2: the **browser's** zone | Each SLA has one zone (Operating Hours) | Business-time layer yes. V2's browser zone is the option we reject (option E below). |

The pattern holds: storage in UTC, a per-person display zone with an org default, and business time in a zone owned by the calendar or SLA.

## Options considered

| Option | Verdict |
|---|---|
| **A. New table `principal_preferences`, one row per principal (per user per tenant), nullable `time_zone`** | **Chosen** (Postgres confirmed). Tenant-scoped like every other row (I1). `principals` stays write-only for group sync, so the API role still cannot change identity data. The primary key serves the `/me` read as one index probe. Room for later preferences without touching the sync mirror. |
| B. Column `principals.time_zone`, `nava_app` gets `UPDATE (time_zone)` | Rejected. Today `nava_app` has no write on `principals` (`db/grants.yaml:111`); only `nava_groupsync` writes it. It would also break the `principals` audit exemption ("mirror of the identity provider"). |
| C. Per identity across tenants: a Keycloak user attribute mapped to the OIDC `zoneinfo` claim | Rejected for now. nava-core would need Keycloak admin write rights; a change stays stale until the token refreshes; the value would cross the tenant boundary. Cost of A instead: a person in two tenants sets the zone twice. **Revisit trigger:** a tenant asks to provision zones from its IdP. |
| D. Keep D6 (tenant zone only) | Rejected. This is the problem the owner raised. |
| E. Use the browser's zone | Rejected (as in E2). A shared screen, VPN or travel shows a zone the person never chose. |

## Decision

D6's time-zone clause reads from this amendment on. E2-5 is changed by A1-4.

| # | Rule |
|---|---|
| **A1-1** | **Display zone.** The effective display zone is the caller's own zone if set and valid, else the tenant zone (`tenants.time_zone`), else `UTC` (E2-5). Every rendered time names the zone it used. Storage stays UTC everywhere; a zone changes presentation only. |
| **A1-2** | **Storage: per principal, per tenant.** (a) **Table** (new, so the FK and CHECKs need no `NOT VALID` step): `principal_preferences (tenant_id uuid NOT NULL, principal_id uuid NOT NULL, principal_kind text NOT NULL DEFAULT 'user' CHECK (principal_kind = 'user'), time_zone text NULL CHECK (time_zone ~ '^[A-Za-z][A-Za-z0-9_+./-]{0,63}$'), updated_at timestamptz NOT NULL DEFAULT now())`, primary key `(tenant_id, principal_id)`, foreign key `(tenant_id, principal_id, principal_kind) REFERENCES principals (tenant_id, id, kind) ON DELETE CASCADE`. No extra index on this table. (b) **"People only" is declarative (settles Security S2 vs. TA F3):** the composite FK plus the `principal_kind = 'user'` CHECK mean the database refuses a row for an integration principal. It does this without a subquery in a policy, so policies keep the one canonical predicate (Postgres point 2). The FK needs a unique constraint `principals (tenant_id, id, kind)`, built `CONCURRENTLY` in its own migration. `principals.kind` never changes after insert (`20261205172632`), so the FK can never go stale. The handler maps the FK violation (`23503`) to `403`. (c) **RLS:** enabled and forced. One command per policy, `TO nava_app`, canonical predicate `tenant_id = NULLIF(current_setting('app.tenant_id', true), '')::uuid`: SELECT (`USING`), INSERT (`WITH CHECK`), UPDATE (`USING` + `WITH CHECK`). No DELETE policy. (d) **Grants (`db/grants.yaml`):** `nava_app: principal_preferences: { SELECT: [], INSERT: [], UPDATE: [time_zone, updated_at] }`. No DELETE: clearing the zone sets `time_zone = NULL` and the row stays. `tenant_id`, `principal_id` and `principal_kind` can never be updated. **No other role gets any privilege**: in particular not `nava_worker` or `nava_relay`, so no workflow or activity can read a display preference (enforces A1-5 by grant, Security S4), and not `nava_groupsync`. (e) **Registries:** the table goes in `internal/tenancy/isolation/registry.go` with seed data, and in the forced-RLS sweep. (f) **Audit:** listed in `db/audited-tables.yaml` as exempt, with this reason: "Personal display preference. Only the principal can write it, and it is read only for display (ADR-013-A1). A route that lets anyone else write it, or any non-display reader, ends this exemption." (g) **Principal scoping is in the application** (no `app.principal_id`, ADR-001 A.3): the store functions take `identity.Principal` and use only `p.TenantID` and `p.PrincipalID`. They never take an id from the path, body or query. A person in two tenants has two independent rows. |
| **A1-3** | **API.** (a) **`Me.time_zone: string \| null`**, required and nullable (`type: [string, "null"]`), the caller's own setting; null when not set. Read by a fourth scalar subquery in the one `callerNames` statement (E1-10, E2-2): `(SELECT time_zone FROM principal_preferences WHERE tenant_id = $1 AND principal_id = $2)`, where `$1`/`$2` come from the token. Unlike E2-3, NULL here is normal. `Me.tenant_time_zone` is unchanged. Additive; `apidiff` must report it non-breaking. (b) **`GET /api/v1/me/time-zone`** returns `{time_zone: string \| null}` with an `ETag`. The ETag is a digest of the value under its own key, `principal_time_zone` (TA F7), so a tenant-settings ETag is never accepted here. "No row" and "null" are the same state and share one ETag. (c) **`PUT /api/v1/me/time-zone`**, body `{time_zone: string \| null}` (null clears it), schema `additionalProperties: false` (a body carrying `principal_id` or `tenant_id` gets `400`). `If-Match` missing → `428`; unknown or malformed zone → `422` problem naming the field, checked with `tenantsettings.CheckTimeZone` (never a bare `time.LoadLocation`, which accepts `"Local"`); integration principal → `403` (FK, A1-2b). **The `If-Match` check is a compare-and-set in the write statement, never "lock-read, then write"**: the row may not exist, and `FOR UPDATE` on a missing row locks nothing (TA spike T1: lost update). The handler reads the current value (no lock). If its ETag is not in `If-Match`, it returns `412` with the current ETag. Otherwise it writes with the plaintext value it read as the precondition (the ETag is a digest, so Go cannot recover a value from it). If the read value was null or there was no row: `INSERT ... VALUES ($t, $p, $new) ON CONFLICT (tenant_id, principal_id) DO UPDATE SET time_zone = EXCLUDED.time_zone, updated_at = now() WHERE principal_preferences.time_zone IS NULL RETURNING time_zone`. If it was a value: `UPDATE principal_preferences SET time_zone = $new, updated_at = now() WHERE tenant_id = $t AND principal_id = $p AND time_zone = $read RETURNING time_zone`. Zero rows means a concurrent change: re-read and return `412` with the current ETag. Both forms hold under READ COMMITTED (spike T2–T4). An A→B→A sequence lets a client holding ETag(A) write; that is correct for one value owned by one person, so no version column is needed. (d) **Idempotency (TA F2):** the `PUT` carries `Idempotency-Key`, which is mandatory as for every write. The handler completes the key in its write transaction (`idempotency.CompleteInTx`), as `PutTenantTimeZone` does. A replay after success returns the stored `200`, not `412`. The console's SDK call sends the key. (e) After a successful `PUT`, the console invalidates `ME_KEY` (E2-6). |
| **A1-4** | **Console.** `useTenantTimeZone()` is replaced by a display-zone hook returning `{zone, source: "user" \| "tenant" \| "utc", rejected?: string}` from `useMe()`: `time_zone` if `isValidZone`, else `tenant_time_zone` if valid, else `UTC`. Every rendered time uses it and names the zone, rendered as text (no `dangerouslySetInnerHTML`). A profile control lets the person pick a zone from `Intl.supportedValuesOf('timeZone')` or clear it ("Use tenant default: Asia/Kolkata"). It shows a `422` next to the field. |
| **A1-5** | **Business time is pinned to a stored zone, never the viewer's (binding constraint).** Any design that computes business time (business hours, SLA targets and breaches, escalation timers, the `{yyyy}{MM}{dd}` parts of record numbers) takes its zone from a stored attribute of the configuration or the ticket: the calendar assigned to a queue or group, the numbering format (ADR-005, unchanged), or a stored ticket attribute such as the requester's location. It never takes the display zone of whoever is viewing or calling. A1-2d enforces this by grant: the Temporal and relay roles cannot read `principal_preferences`. A Temporal workflow receives the zone **name** as input pinned at start. **Workflow code never calls `time.LoadLocation` or does wall-clock arithmetic.** Business-time deadlines are computed in an activity from the pinned zone name, so the result is recorded in history and a tzdata change in a later worker build cannot break replay (TA F4). No SLA or business-hours model exists today, so this is a rule for the future SLA ADR, not a build item. **Revisit trigger:** the first RFC that introduces business hours or SLA clocks. That RFC runs the TA's replay spike: one workflow history against two worker builds with different tzdata. |
| **A1-6** | **Edge cases.** (a) **A saved zone this browser does not recognise** (server and browser tzdata versions differ; IANA keeps retired names as links, so names do not disappear): the console uses the tenant zone, labels the time with it, and the profile control shows "Your saved zone X is not recognised by this browser; showing the tenant default". The server returns the stored string as is. The reverse case (the browser offers a zone the server's tzdata lacks) is the `422` in A1-4. (b) **A person in two tenants:** each tenant has its own row; switching tenant means a new token and a new `Me`. (c) **Notifications and exports (none exist yet):** text written for a person (email body, PDF, human-readable CSV) uses the **recipient's** effective zone and names it. The zone is read in the request path and passed as input, because workers cannot read preferences (A1-2d). Revisit the grant when emails exist. A recipient with no principal gets the tenant zone. Machine output (API, JSON, audit export, CSV for import) stays UTC ISO-8601 with `Z`. (d) **Ticket numbers:** unchanged; ADR-005's numbering zone is business time (A1-5). (e) **One column, two roles (Postgres point 4):** `tenants.time_zone` is both ADR-005's numbering zone and the display default, so an admin who changes the display default also moves ticket-number date boundaries. **Revisit trigger:** a tenant needs the two to differ. Then split by expand and contract (`tenants.display_time_zone`, backfill, switch readers). |

```mermaid
flowchart LR
  M["GET /me"] --> U{"Me.time_zone set and valid?"}
  U -- yes --> Z1["show in user's zone, named"]
  U -- no --> T{"tenant_time_zone valid?"}
  T -- yes --> Z2["show in tenant zone, named"]
  T -- no --> Z3["show in UTC, named"]
  B["Business hours / SLA / numbering"] --> C["zone stored on calendar, format or ticket"]
  C -.never.-> U
```

## Competitive Gate (ADR-008)

**Result:** N/A. This is table-stakes parity with the incumbents checked above (per-person display zone, business time owned by a calendar). It moves no ADR-008 axis and repeats no catalogued pain point. A1-5 guards against a known incumbent failure (deadlines that shift with whoever is looking) as a rule for the future SLA ADR; that ADR carries its own gate.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation | Holds. New table carries `tenant_id`, RLS forced, canonical policies; the FK includes `tenant_id`, so a row cannot point at another tenant's principal (TA spike T5: a write under another tenant's `app.tenant_id` fails `WITH CHECK`). |
| I2 tenant from token | Holds. The route takes no tenant or principal id; the body schema refuses extra properties. |
| I3 grants from manifests | Holds. New grants in `db/grants.yaml` only; `nava_app` gains nothing on `principals`; no other role is granted the table. |
| I4 versioned writes | Holds. `If-Match` on a value-derived ETag, enforced as a compare-and-set inside the write statement (A1-3c). |
| I5 least exposure | Holds across tenants by RLS. Within a tenant, the principal predicate is enforced by the application only (A1-2g, AR-TICK-1448-01). No route returns another person's zone. |
| I6 / I9 outbox, causation | Not engaged: no event on a preference change. |
| I7 idempotency | Holds. `Idempotency-Key` mandatory, completed in the write transaction (A1-3d). |
| I8 no tenant-driven DDL | Holds. Platform migrations only. |

## Delivery

One task (planned by the Technical Lead): schema, API and console, Senior Software Engineer, TDD; the Postgres specialist reviews the migrations (including `EXPLAIN (ANALYZE, BUFFERS)` of `callerNames` with the 4th subquery; no CPU slot), and Security reviews the tests. Tests:

1. **Integration:** a fulfiller with no row sees `Me.time_zone: null`. After `PUT Europe/Berlin` with the ETag from `GET`, `/me` returns it. `PUT null` clears it. Stale `If-Match` → `412`; missing → `428`; `Mars/Olympus` and `Local` → `422`; a replayed `Idempotency-Key` after success → stored `200`.
2. **Compare-and-set race:** two concurrent first-time `PUT`s with the null ETag (two transactions): exactly one gets `200` and the other `412`. The same check runs for the value form.
3. **Cross-tenant probe:** A's token on `PUT` and `GET /me/time-zone` with `X-Tenant-Id: B`, `?tenant_id=B` and a body carrying `tenant_id: B`. Only A's row changes; B's row and ETag stay byte-identical. The same person in A and B has independent settings.
4. **Same-tenant probe:** P1's `PUT` with a body carrying `principal_id: P2` gets `400`, and P2's row is unchanged.
5. **Kind check:** an integration-token `PUT` gets `403`. A raw INSERT as `nava_app` for an integration principal fails on the FK/CHECK.
6. **Grants and RLS:** the grants manifest test shows `nava_worker`, `nava_relay` and `nava_groupsync` have no privilege on `principal_preferences`, and `nava_app` has no DELETE and no UPDATE on `tenant_id`, `principal_id` or `principal_kind`. The table appears in the forced-RLS sweep and the isolation registry.
7. **Contract:** `apidiff` reports the `Me` change and the new paths as additive.
8. **Console:** the user zone wins; unset → tenant zone; a saved zone the browser rejects → tenant zone plus the notice; a `422` shows at the field; every rendered time names its zone; a successful `PUT` sends `Idempotency-Key` and invalidates `ME_KEY`.
9. **Handbook flag in the PR description:** `Me` gains a field, a new route, and the console's time-zone source changes.

## Residual risks accepted

| Risk | Rating | Why accepted |
|---|---|---|
| AR-TICK-1448-01: within a tenant, only the application stops one principal reading or writing another's row | Low | No `app.principal_id` exists (ADR-001 A.3). The store takes `identity.Principal`; the body refuses ids; test 4 covers it. Revisit if `app.principal_id` is introduced. |
| AR-TICK-1448-02: changes to your own display zone are not audited | Low | It changes no tenant data, access or business time. The exemption holds only while A1-2f's two conditions hold. |
| Two people read the same moment in different zones | Low | Every time names its zone (D6 kept). |
| A person in two tenants sets the zone twice | Low | Option C costs more. Revisit trigger recorded. |
| Display default and numbering zone are one column | Low | Revisit trigger in A1-6e. |

## Revision 1 changelog (response to round 1)

| Item | Resolution |
|---|---|
| Postgres 1, 2 | Accepted: DDL, grants, no DELETE, registries (A1-2). |
| Postgres 3 / TA F1 | Accepted: compare-and-set statements and the race test (A1-3c, test 2). |
| Postgres 4 | Accepted as a revisit trigger (A1-6e). |
| Security Q1 | Accepted with both conditions in the audit reason (A1-2f). |
| Security S1 | Accepted (A1-2g, `additionalProperties: false`, test 4). |
| Security S2 vs. TA F3 / Postgres 2 | **Settled declaratively:** composite FK to `principals (tenant_id, id, kind)` plus `CHECK (principal_kind = 'user')`. This is the database guarantee Security asked for, with no policy subquery (Postgres), in the form the TA named as acceptable. Cost: one unique index on `principals`. The TA judged that not worth it; I judge a fail-closed database check worth one index on a small table. |
| Security S3, S4 | Accepted (A1-2c, A1-2d, test 6). |
| TA F2 | Accepted (A1-3d, I7 row). |
| TA F4 | Accepted (A1-5). |
| TA F5 | Accepted (A1-6a, A1-4 picker and `422`). |
| TA F6, F7 | `CheckTimeZone` reuse written into A1-3c; ETag key `principal_time_zone` (A1-3b). |
