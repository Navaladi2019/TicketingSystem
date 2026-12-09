---
type: adr-amendment
id: ADR-013-A1
title: "Amendment A1 to ADR-013 D6: each person may set their own display time zone (tenant zone is the fallback); business time always uses a calendar's zone, never the viewer's"
status: PROPOSED
date: 2026-12-09
issue: TICK-1448
rfc: docs/adr/ADR-013/A1/rfc/rev-0/RFC-036-adr-013-a1-per-user-time-zone.md (rev 0)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D6 ('The tenant time zone only, with the zone shown'); [[ADR-013-E2-me-tenant-time-zone]] E2-5 (which zone `useTenantTimeZone()` returns). E2-1 to E2-4 and E2-6 are unchanged."
source: "Owner question on TICK-1440 (2026-12-09 16:39, 16:44): how does a tenant that serves several countries set its time zone? Frame decided by the Technical Lead on TICK-1448."
evidence: "Code read at `main` ae9f429c9 and `TICK-1369/s46-console-foundation`: `db/migrations/00003_identity_tables.sql` (principals, RLS), `db/grants.yaml:64,111,501`, `db/audited-tables.yaml` (principals, tenants), `db/migrations/20261113210400_tenants_time_zone.sql`, `internal/server/principals.go` callerNames, `internal/server/tenantsettings.go` (value-derived ETag), `api/paths/me.yaml`, `console/src/hooks/useTenantTimeZone.ts`. Vendor docs checked 2026-12-09 (see 'Reference products')."
deciders: "Solution Architect (author, verdict); Technical Architect (critique); Postgres & Data Modeling Specialist (table and RLS); Security & Multi-Tenancy Reviewer (new tenant-scoped write path); CTO (tie-break if needed)"
---

# ADR-013 amendment A1: your own time zone on screen, a calendar's zone for business time

> **Status: PROPOSED.** Awaiting Technical Architect critique; the new table and its RLS need the Postgres & Data Modeling Specialist, and the new self-service write needs the Security & Multi-Tenancy Reviewer.
>
> **Invariants source.** The project description is empty. This amendment is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1, as ADR-013-E1 and E2 were.

## In plain words

- **What changes:** a tenant that serves several countries is no longer stuck with one time zone on screen. Each person can pick their own zone in their profile. If they have not picked one, they see the tenant's zone, as today. Every time on screen still names its zone.
- **What does not change:** times are stored in UTC. Business time (business hours, SLA clocks, the date parts of ticket numbers) never follows the person looking at the screen; it follows a zone stored on the calendar, the numbering format or the tenant.
- **Example:** the tenant default is `Asia/Kolkata`. A fulfiller in Berlin sets `Europe/Berlin` and sees "10:30 Europe/Berlin". A colleague who never set a zone sees "15:00 Asia/Kolkata" for the same moment.
- **What it costs:** one small new table, one new self-service route (read and set your own zone), one new field on `/me`, one profile control in the console. No change to tickets, numbering or the tenant settings route.
- **Codes used below:** **D6** (ADR-013's display rule), **E2-n** (ADR-013-E2 rules), **IANA zone** (a zone name such as `Europe/Berlin`), **RLS** (PostgreSQL row-level security), **ETag / If-Match** (a version tag the client sends back so two edits cannot silently overwrite each other), **I1–I9** (ADR-001 invariants).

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
| **A. New table `principal_preferences`, one row per principal (per user per tenant), nullable `time_zone`** | **Chosen.** Tenant-scoped like every other row (I1). `principals` stays write-only for group sync, so the API role still cannot change identity data. Room for later preferences (date format, locale override) without touching the sync mirror. |
| B. Column `principals.time_zone`, `nava_app` gets `UPDATE (time_zone)` | Rejected. Today `nava_app` has no write on `principals` (`db/grants.yaml:111`); only `nava_groupsync` writes it. Giving the request role its first write on the identity mirror widens what a bug in the API can change. The audit exemption for `principals` ("mirror of the identity provider") would also stop being true. |
| C. Per identity across tenants: a Keycloak user attribute mapped to the OIDC `zoneinfo` claim | Rejected for now. nava-core would need Keycloak admin write rights; a change stays stale until the token refreshes; the value would cross the tenant boundary. A person in two tenants setting the zone twice is a small cost. Revisit trigger: a tenant asks to provision zones from its IdP. |
| D. Keep D6 (tenant zone only) and let tenants pick one zone | Rejected. This is the problem the owner raised. |
| E. Use the browser's zone | Rejected (as in E2). A shared screen, VPN or travel shows a zone the person never chose. An explicit choice is predictable, and the zone is always named. |

## Decision

D6's time-zone clause reads from this amendment on. E2-5 is changed by A1-4.

| # | Rule |
|---|---|
| **A1-1** | **Display zone.** The effective display zone is the caller's own zone if set and valid, else the tenant zone (`tenants.time_zone`), else `UTC` (E2-5). Every rendered time names the zone it used. Storage stays UTC everywhere; a zone changes presentation only. |
| **A1-2** | **Storage: per principal, per tenant.** New table `principal_preferences (tenant_id uuid, principal_id uuid, time_zone text NULL, updated_at timestamptz)`, primary key `(tenant_id, principal_id)`, foreign key to `principals (tenant_id, id)`. `time_zone` has the same shape CHECK as `tenants_time_zone_check`; existence is checked in Go against the binary's tzdata at the write (as for the tenant zone). RLS enabled and forced; `nava_app` SELECT/INSERT/UPDATE policies on `tenant_id = app.tenant_id`. The principal is an application predicate (`principal_id = <token principal>`), as for idempotency keys: there is no `app.principal_id` setting (ADR-001 A.3). No row means "not set". A person in two tenants has two independent settings. Final column list, grants and the `db/audited-tables.yaml` entry are the Postgres & Data Modeling Specialist's, within these rules. |
| **A1-3** | **API.** (a) `Me.time_zone: string \| null`, required and nullable (`type: [string, "null"]`), the caller's own setting; null when not set. Read by a fourth scalar subquery in the one `callerNames` statement (E1-10, E2-2): `(SELECT time_zone FROM principal_preferences WHERE tenant_id = $1 AND principal_id = $2)`. Unlike E2-3, NULL here is normal. `Me.tenant_time_zone` is unchanged. Additive for clients; `apidiff` must report it non-breaking. (b) `GET /api/v1/me/time-zone` returns `{time_zone: string \| null}` with an `ETag` derived from the value (same scheme as `tenantsettings.TimeZoneETag`, a distinct ETag for null). (c) `PUT /api/v1/me/time-zone`, body `{time_zone: string \| null}` (null clears it), `If-Match` required: missing → `428`, stale → `412` with the current `ETag`, unknown or malformed zone → `422` problem naming the field. The route takes no principal or tenant id: both come from the token (I2). Only principals of kind `user` may call it; an integration principal gets `403`. (d) After a successful `PUT`, the console invalidates `ME_KEY` (E2-6). |
| **A1-4** | **Console.** `useTenantTimeZone()` is replaced by `useDisplayTimeZone()`, which returns `{zone, source: "user" \| "tenant" \| "utc", rejected?: string}` from `useMe()`: `time_zone` if `isValidZone`, else `tenant_time_zone` if valid, else `UTC`. Every `TenantDateTime` (renamed as the implementer sees fit) renders with it and names the zone. A profile control lets the person pick a zone from the IANA list or clear it ("Use tenant default: Asia/Kolkata"). |
| **A1-5** | **Business time is pinned to a stored zone, never the viewer's (binding constraint).** Any design that computes business time (business hours, SLA targets and breaches, escalation timers, the `{yyyy}{MM}{dd}` parts of record numbers) takes its zone from a stored attribute of the configuration or the ticket: the calendar assigned to a queue or group, the numbering format (ADR-005, unchanged), or a stored attribute of the ticket such as the requester's location. It never takes the effective display zone of whoever is viewing or calling. A Temporal workflow receives that zone as input pinned at start (or recorded in history), never reads a preference, so replay stays deterministic. No SLA or business-hours model exists today, so this is a rule for the future SLA ADR, not a build item. **Revisit trigger:** the first RFC that introduces business hours or SLA clocks. |
| **A1-6** | **Edge cases.** (a) **Zone removed from tzdata after it was saved:** the console's `isValidZone` rejects it, uses the tenant zone, labels the time with the tenant zone, and the profile control shows "Your saved zone X is not recognised; showing the tenant default". The server returns the stored string as is; the next `PUT` validates again. (b) **A person in two tenants:** each tenant has its own row; switching tenant reloads `Me` for that tenant, so the console shows that tenant's setting. (c) **Notifications and exports (none exist yet):** text written for a person (email body, PDF or human-readable CSV) uses the **recipient's** effective zone (their own, else the recipient tenant's), and names it. A recipient with no principal (an external requester) gets the tenant zone. Machine output (API, JSON, audit export, CSV meant for import) stays UTC ISO-8601 with `Z`. (d) **Ticket numbers:** unchanged; ADR-005's numbering zone is business time (A1-5). (e) **Audit:** setting a personal display zone changes no tenant data and no access; the table is listed in `db/audited-tables.yaml` as exempt with that reason. Open question for Security (below). |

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

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation | Holds. New table carries `tenant_id`, RLS forced, policies on `app.tenant_id`; the FK includes `tenant_id`, so a row cannot point at another tenant's principal. Cross-tenant test required (Delivery 2). |
| I2 tenant from token | Holds. The route takes no tenant or principal id; both come from the token. A client-override probe is a required test. |
| I3 grants from manifests | Holds. New grants go in `db/grants.yaml` only. `nava_app` gains nothing on `principals`. |
| I4 versioned writes | Holds. `If-Match` on a value-derived `ETag`; the upsert writes only if the current value still matches. |
| I5 least exposure | Holds. A person reads and writes only their own zone. No route returns another person's zone. |
| I6 / I9 outbox, causation | Not engaged: no event on a preference change. |
| I7 idempotency | `PUT` of a value is idempotent by nature; the standard idempotency middleware applies if the route class requires it. |
| I8 no tenant-driven DDL | Holds. One platform migration. |

## Delivery

One task (planned by the Technical Lead): schema + API + console, Senior Software Engineer, Postgres specialist reviews the migration. TDD. Tests:

1. **Integration:** a fulfiller with no row sees `Me.time_zone: null`; after `PUT Europe/Berlin` with the `ETag` from `GET`, `/me` returns it; `PUT null` clears it. Stale `If-Match` → `412`; missing → `428`; `Mars/Olympus` → `422`.
2. **Cross-tenant:** principal P in tenant A sets `Europe/Berlin`; the same person in tenant B still reads null. A's token with `X-Tenant-Id: B` or `?tenant_id=B` writes A's row only. A direct `SELECT` as `nava_app` with `app.tenant_id = B` sees none of A's rows.
3. **Least exposure:** no route reads another principal's zone; an integration principal gets `403` on `PUT`.
4. **Contract:** `apidiff` reports the `Me` change and the new paths as additive.
5. **Console:** user zone wins; unset → tenant zone; saved-but-invalid zone → tenant zone plus the notice; every rendered time names its zone; a successful `PUT` invalidates `ME_KEY`.
6. **Handbook flag:** `Me` gains a field; a new route; the console's time-zone source changes.

## Residual risks accepted

| Risk | Rating | Why accepted |
|---|---|---|
| Two people read the same moment in different zones | Low | Every time names its zone (D6 kept). This is the point of the change. |
| A person in two tenants sets the zone twice | Low | Option C's cost (Keycloak write, cross-tenant value) is higher. Revisit trigger recorded. |
| A saved zone later removed from tzdata | Low | Falls back to the tenant zone and says so (A1-6a). |
| Preference changes are not audited | Low | No tenant data or access changes. Security may overturn this (open question). |

## Open questions for reviewers

1. **Security:** is an audit exemption for a personal display preference acceptable, or should `PUT` write a `principal_setting` audit entry?
2. **Postgres:** separate table (A) versus a column on `principals` (B): confirm A, and the policy shape for INSERT ... ON CONFLICT DO UPDATE under forced RLS.
3. **Technical Architect:** confirm a value-derived `ETag` for a possibly-absent row (null vs. no row are the same state) needs no version column.
