---
type: adr-erratum
id: ADR-013-E2
title: "Erratum E2 to ADR-013 D6: every member reads the tenant time zone from Me.tenant_time_zone; the time-zone settings route stays tenant-admin only"
status: ACCEPTED
accepted: 2026-12-09 (Solution Architect verdict, TICK-1438, PR #1191)
date: 2026-12-09
issue: TICK-1438
rfc: docs/adr/ADR-013/E2/rfc/rev-0/RFC-035-adr-013-e2-me-tenant-time-zone.md (rev 0)
supersedes: none
amends: "[[ADR-013-console-frontend-stack]] D6 ('The tenant time zone only, with the zone shown'), the `GET /api/v1/me` row of the API test scenarios; RFC-031 §5 (which role reads the zone, and from where); PLAN-014 C3 (`Me` gains `tenant_time_zone`)"
source: "Solution Architect ADR-013 review of the Epic 26 Iteration 3 designs (TICK-1367). `console/src/hooks/useTenantTimeZone.ts` on `TICK-1369/s46-console-foundation` (ea1e0f541) falls back to UTC on 403 for every non-admin."
evidence: "docs/adr/ADR-013/E2/critique/ (Security round 1 APPROVE; Technical Architect round 1, no blocking findings, apidiff run). Code read at `TICK-1369/s46-console-foundation` ea1e0f541: `internal/server/principals.go` callerNames, `api/paths/me.yaml`, `db/grants.yaml:64`, `db/migrations/20261113210400_tenants_time_zone.sql`, `console/src/hooks/useTenantTimeZone.ts`, `console/src/hooks/useMe.ts`, `console/src/i18n/TenantDateTime.tsx`."
deciders: "Solution Architect (author, verdict); Technical Architect (round 1: no blocking findings; Q1, Q2, Q4 confirmed); Security & Multi-Tenancy Reviewer (round 1: VERDICT: APPROVE); CTO (no tie-break needed)"
---

# ADR-013 erratum E2: every role sees ticket times in the tenant's time zone

> **Status: ACCEPTED** on 2026-12-09 by the Solution Architect (TICK-1438, PR #1191). Security & Multi-Tenancy round 1: APPROVE. Technical Architect round 1: no blocking findings. Q1 (fail closed), Q2 (apidiff treats a new required response property as additive; checked with a run) and Q4 (S46 placement) are confirmed. Nothing was contested, so no CTO tie-break was needed. The reviewers' non-blocking notes are folded into the delivery task, not the rules. Delivery: TICK-1440 (P14-04c).
>
> **Invariants source.** The project description is empty. This erratum is checked against I1–I9 in [[ADR-001-platform-blueprint]] §1, as ADR-013-E1 was.

## In plain words

- **What was wrong:** ADR-013 says the console shows times in the tenant's time zone, with the zone named. The design assumed every user could ask the server for that zone. Only tenant admins can: the route that returns it is the admin settings route, and everyone else gets "forbidden". So the console shows UTC to requesters and fulfillers. It says "UTC" honestly, but a fulfiller in Berlin reads every ticket time in UTC.
- **What changes:**
  - The "who am I" answer (`GET /api/v1/me`), which every signed-in user already loads, also carries the tenant's time zone.
  - The console reads the zone from there for everyone, admins included.
  - The admin settings route does not change. Only admins can still change the zone, and only admins can call that route.
- **What it costs:** one extra column in one query that already runs. No new route, no new permission, no database change.
- **Codes used below:**
  - **D6**: ADR-013's accessibility and language decision, which includes "the tenant time zone only, with the zone shown".
  - **E1**: ADR-013 erratum 1, which added `Me.tenant_display_name` the same way.
  - **IANA zone**: a time-zone name such as `Europe/Berlin`.
  - **RLS**: PostgreSQL row-level security; it limits a session to its own tenant's row.
  - **I1–I9**: the platform invariants in ADR-001.

## What was wrong

| ADR-013 / RFC-031 says | What exists (`TICK-1369/s46-console-foundation` ea1e0f541) |
|---|---|
| D6: "the tenant time zone only, with the zone shown" | True for tenant admins only. |
| RFC-031 §5: the console reads `GET /api/v1/tenant/settings/time-zone` | That route is tenant-admin only; every other role gets `403`. |
| (implied) every role can learn the zone | `useTenantTimeZone` maps `403` to `UTC`, so requesters and fulfillers always see UTC. |

The fallback is correct behaviour for a missing permission. The design is what is wrong: it gave a value that every member needs only to admins.

## Options considered

| Option | Verdict |
|---|---|
| **A. Additive `Me.tenant_time_zone`, read in the statement `/me` already runs** | **Chosen.** Every member already loads `/me` at sign-in. The `nava_app` role already has `SELECT` on `tenants.time_zone` (`db/grants.yaml:64`), and the `tenants_tenant` RLS policy already limits the read to the caller's own row. No route, grant, policy or migration changes. |
| B. Open `GET /tenant/settings/time-zone` to every member | Rejected. It mixes a member read into an admin settings route, which then needs per-method role gates, and it hands out the `ETag` that admins use to write. It is also a second request on every screen that shows a time. |
| C. A new member route, `GET /api/v1/tenant/time-zone` | Rejected. A new public route, spec entry, Bruno case and isolation test for one string that `/me` can carry for free. |
| D. Put the zone in the access token as a claim | Rejected. The zone is tenant data in our database, not identity data. A claim means a Keycloak mapper per tenant, and a changed zone stays stale until every token is refreshed. |
| E. Use the browser's zone for non-admins | Rejected. D6 says the tenant zone only. Two fulfillers in different places would read different times for the same ticket. |

## Correction

D6's time-zone clause reads from this erratum on. Everything else in ADR-013 and ADR-013-E1 is unchanged.

| # | Rule |
|---|---|
| **E2-1** | **Field.** `Me.tenant_time_zone: string`, an IANA zone name, **required and never null**. `tenants.time_zone` is `NOT NULL DEFAULT 'UTC'` (`20261113210400_tenants_time_zone.sql`), so a value always exists. OpenAPI: added to `Me.properties` and to `Me.required` in `api/paths/me.yaml`. The change is additive for clients; `apidiff` must report it as non-breaking, and `api/approved-breaking-changes.txt` gets no entry. PLAN-014 C3 now lists `tenant_time_zone: string`. |
| **E2-2** | **Read path.** A third scalar subquery in the one statement `callerNames` already runs (E1-10): `(SELECT time_zone FROM tenants WHERE id = $1)`, inside the same `tenancy.InTenantTx`. No extra round trip and no new transaction. `$1` is the token's tenant (I2). The caller supplies no tenant id. |
| **E2-3** | **A NULL is an error, never UTC.** The column cannot be NULL, so a NULL from the subquery means the caller's own tenant row is not visible under RLS. That is a fault, not a default: `/me` returns `500` and logs `tenant_id` only. The server never substitutes `UTC`, because that would hide a broken tenant context. The only exception is a process wired without a database (`h.pool == nil`, unit-test wiring), which returns `"UTC"`, the column default. |
| **E2-4** | **The settings route does not change.** `GET` and `PUT /api/v1/tenant/settings/time-zone` stay tenant-admin only, with E1-8's `ETag` and `If-Match`. A non-admin still gets `403` there. The only new read is the zone *value*, for the caller's own tenant, through `/me`. `Me` never carries the `ETag`. |
| **E2-5** | **Console.** `useTenantTimeZone()` takes no argument and reads `useMe().data.tenant_time_zone`. It never calls `/tenant/settings/time-zone` and has no `403` branch. `TenantDateTime` drops its `tenantId` prop. `UTC` remains only for a zone string that `isValidZone` rejects, and the UI still names the zone it used. While `Me` is loading, no time is rendered. The shell already waits for `Me`. `ConsoleMe` loses its hand-written widening once the regenerated SDK `Me` type has both `tenant_display_name` and `tenant_time_zone`. |
| **E2-6** | **Freshness.** `Me` is cached for 60 s (`staleTime` in `useMe`). After an admin changes the zone, other users see the new zone on their next `Me` refetch: within about a minute, or at once on reload. When the console gains a time-zone editor, a successful `PUT` invalidates `ME_KEY`, so the admin sees the change at once. Zone changes are rare admin actions, so no push or event is added (I6 is not engaged). |

```mermaid
sequenceDiagram
  participant U as Fulfiller (non-admin)
  participant C as Console
  participant API as nava-core /me
  participant DB as tenants (RLS: own row)
  U->>C: sign in
  C->>API: GET /api/v1/me (token: tenant A)
  API->>DB: one SELECT: principal name, tenant name, tenant time_zone
  DB-->>API: ..., "Europe/Berlin"
  API-->>C: 200 {..., tenant_time_zone: "Europe/Berlin"}
  C-->>U: "09:30 Europe/Berlin" on every ticket time
  Note over C,API: /tenant/settings/time-zone is never called for a non-admin
```

## Competitive Gate (ADR-008)

**Result:** N/A. The erratum makes an accepted ADR-013 promise (D6) true for every role. It moves no product axis.

## Delivery

One task under S46 (TICK-1369), on the story branch `TICK-1369/s46-console-foundation`: **TICK-1440, "P14-04c: Me.tenant_time_zone, console reads the zone from Me"**. One PR, TDD, Go and console together, because the change is one contract with one producer and one consumer. **P14-04c merges before P14-08 (Handbook update) starts, and P14-08 covers the new `Me` field and the console's new time-zone source** (TA Q4 condition). The task description carries E2-1 to E2-6 and these tests:

1. **Integration** (`internal/server/tenantsettings_displayname_integration_test.go` or a sibling): `/me` for a requester, a fulfiller and a tenant admin returns the tenant's zone. After the admin `PUT`s a new zone, `/me` returns it.
2. **Cross-tenant:** tenant A is set to `Asia/Kolkata`, tenant B to `America/New_York`. Each tenant's `/me` returns only its own zone, checked in both directions. A client-override probe (A's token sends `?tenant_id=<B>` and `X-Tenant-Id: <B>`) still returns A's zone and A's `tenant_id` (Security note 3).
3. **NULL is an error (E2-3):** run at handler level against real Postgres, not over HTTP: the resolver rejects such a token before `/me` runs (TA N1). A hand-built `identity.Principal` whose `TenantID` has no `tenants` row gets a named error, scanned through `*string` rather than a driver error (Security note 1). That error becomes a `500` problem body with no zone in it, never `"UTC"`. The log line carries `tenant_id` and no row data.
4. **Contract:** `apidiff` reports the `Me` change as additive, and `internal/platform/apidiff/matrix_test.go` gains a row that pins "new required response property is additive". The regenerated `api.gen.go` and SDK type carry `tenant_time_zone` as a non-null string.
5. **Console fixtures (TA N2):** every `/me` fixture in `console/e2e` and `console/test` carries `tenant_time_zone` and is typed as the SDK `Me`. Without this, a stale fixture would pass by quietly rendering UTC.
6. **Console unit tests:** a non-admin `Me` with `Europe/Berlin` renders the time in Berlin and names the zone. The hook makes no request to `/tenant/settings/time-zone` (asserted on the mock API). An invalid zone string renders `UTC` and says so.
7. **Handbook flag in the PR description:** `Me` gains a field, and the console time-zone source changes.

It does not block S47–S49. Until it lands, the UTC fallback stays correct and labelled.

## Invariant check (ADR-001 §1)

| Inv. | Result |
|---|---|
| I1 tenant isolation | Holds. The read goes through the existing `tenants_tenant` SELECT policy, which limits it to the caller's own row. Test 2 covers it. |
| I2 tenant from token | Holds. `$1` is `p.TenantID` from the token. The console hook loses its `tenantId` argument, so no client-chosen tenant reaches the read. |
| I3 grants from manifests | Holds with no change. `nava_app` already has `SELECT (time_zone)` on `tenants` (`db/grants.yaml:64`). |
| I4 versioned writes | Not engaged: this is a read. The only write path stays the E1-8 `If-Match` route. |
| I5 least exposure | Holds. The zone is shown next to every time in the console by design (D6), so every member already sees it. `/me` adds no `ETag`, no audit data, and nothing about other tenants. |
| I6 / I9 outbox and causation | Not engaged (E2-6). |
| I7 idempotency | Not engaged: `GET` only. |
| I8 no tenant-driven DDL | Holds. No DDL at all. |

## Residual risks accepted

| Risk | Rating | Why accepted |
|---|---|---|
| Other users see a changed zone up to about 60 s late | Low | Zone changes are rare admin actions. A reload shows the new zone at once, and every time is labelled with the zone it uses, so a stale view is never ambiguous. |
| A tenant row hidden by a broken tenant context takes `/me` down (`500`) | Accepted on purpose | Failing closed is the point of E2-3. A silent `UTC` would hide the fault. |
