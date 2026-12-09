---
type: rfc
id: RFC-035
title: "ADR-013 erratum E2: every member reads the tenant time zone from Me"
status: ACCEPTED (rev 0, no revision needed)
date: 2026-12-09
issue: TICK-1438
amends: ADR-013 D6 (time-zone clause); RFC-031 §5; PLAN-014 C3
target: ADR-013-E2 (erratum)
author: Solution Architect
critique: "round 1: Technical Architect (no blocking findings), Security & Multi-Tenancy (APPROVE); see ../../critique/"
---

# RFC-035 rev 0: `Me.tenant_time_zone` (ADR-013 erratum E2)

> **Numbering:** RFC-034 is the highest number found in the repo on any branch, so this is RFC-035.
> **Invariants:** the project description is empty. This RFC uses I1–I9 from `docs/adr/ADR-001-platform-blueprint.md` §1.

## 1. Decision

Add `tenant_time_zone: string` (IANA, required, non-null) to `Me`. It is read as a third scalar subquery in the one statement `callerNames` already runs for `display_name` and `tenant_display_name`. The console's `useTenantTimeZone` reads it from `useMe()` and stops calling the admin-only `GET /tenant/settings/time-zone`. That route stays admin-only and unchanged.

The full rule set (E2-1 to E2-6), options, tests and invariant check are in the erratum draft, `docs/adr/ADR-013-E2-me-tenant-time-zone.md`. This RFC records only the framing and the questions for reviewers.

## 2. Problem

ADR-013 D6 promises "the tenant time zone only, with the zone shown". RFC-031 §5 assumed every role reads `GET /api/v1/tenant/settings/time-zone`. That route is tenant-admin only, so `console/src/hooks/useTenantTimeZone.ts` (S46 branch, ea1e0f541) maps the non-admin `403` to `UTC`. Requesters and fulfillers therefore always see UTC.

## 3. Facts the design rests on (code read at ea1e0f541)

| Fact | Where |
|---|---|
| `tenants.time_zone text NOT NULL DEFAULT 'UTC'`, CHECK on the shape | `db/migrations/20261113210400_tenants_time_zone.sql` |
| `nava_app` already has `SELECT (id, state, time_zone)` on `tenants` | `db/grants.yaml:64` |
| `tenants_tenant` SELECT policy: own row only | `db/migrations/00002_platform_tables.sql:35` |
| `/me` runs one statement with two scalar subqueries in `tenancy.InTenantTx` | `internal/server/principals.go` `callerNames` |
| `Me.required` lists `display_name, tenant_display_name` | `api/paths/me.yaml` |
| `useMe` caches `Me` for 60 s; the shell waits for it | `console/src/hooks/useMe.ts`, `console/src/routes/router.tsx` |

## 4. Questions for reviewers

1. **TA:** E2-3 makes a NULL subquery result a `500` instead of `UTC`. Do you agree that failing `/me` closed is right for a row hidden under RLS, given that it blocks sign-in for that tenant?
2. **TA:** E2-1 adds the field to `Me.required`. Confirm `apidiff` treats a new required *response* property as additive (E1 relied on the same rule).
3. **Security:** I5. Is exposing the zone value to every member of the tenant acceptable, given that D6 already prints the zone next to every time shown in the console?
4. **TA / Technical Lead:** delivery as one task on the S46 story branch (Go and console in one PR). Object if S46 is closing and it should go under S47 instead.
