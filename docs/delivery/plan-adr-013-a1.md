---
type: plan
id: PLAN-014-A1
title: Implementing ADR-013 amendment A1 (per-user display time zone)
adr: "[[ADR-013-A1-per-user-time-zone]] (ACCEPTED 2026-12-09, TICK-1448; PR #1196 merged at 0c0b89160)"
issue: TICK-1449
status: DRAFT (awaiting the Solution Architect's PLAN VERDICT on TICK-1449)
date: 2026-12-09
owner: Technical Lead
---

# PLAN-014-A1: ADR-013 amendment A1

## Summary

**What ships:** A1-1 to A1-4 and A1-6 as **one** task, P14A1-01 (**TICK-1451**), owned by the Senior Software Engineer: the `principals (tenant_id, id, kind)` unique constraint, the `principal_preferences` table, `Me.time_zone`, `GET`/`PUT /api/v1/me/time-zone`, the console's display-zone hook and profile control, and the S58 acceptance kit. It sits in a **new story, S58 (TICK-1450)**, under Epic 26, not in S46. A1-5 is a rule for the future SLA design, not a build item.

| Item | Issue | Owner | Depends on |
|---|---|---|---|
| **S58** Your own time zone in the console | TICK-1450 | Technical Lead | TICK-1369 (S46) merged into `main` |
| P14A1-01 Schema, API, console, S58 kit | TICK-1451 | Senior Software Engineer (`backend-dev`, `frontend-dev`) | TICK-1369 merged into `main` |
| P14A1-02 Handbook update (S58) | TICK-1452 | Technical Lead | TICK-1451 |

**Order:** S46's story PR #1198 merges into `main` → the Technical Lead creates `TICK-1450/s58-own-time-zone` from `main` → TICK-1451 (PR into the story branch) → TICK-1452 → S58 kit on a fresh stack → `VERDICT` → story PR into `main`.

**The one risk that matters most:** the compare-and-set race (test 2). A "lock-read, then write" implementation passes every single-request test and loses an update under concurrency (TA spike T1). The two SQL forms are written into the task body verbatim and test 2 is an acceptance criterion, so a wrong implementation fails CI, not production. **Second risk:** the `CONCURRENTLY` migration must be non-transactional and must come before the table that references it; the task names an existing migration to copy.

```mermaid
flowchart LR
  S46["S46 PR #1198 merged to main"] --> B["create TICK-1450/s58-own-time-zone"]
  B --> T1["TICK-1451 P14A1-01<br/>schema + API + console + kit"]
  T1 --> T2["TICK-1452 P14A1-02<br/>Handbook update"]
  T2 --> K["S58 kit, fresh stack"] --> V["VERDICT, story PR to main"]
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  title S58 (estimates, guesses marked in text)
  section Prerequisite
  S46 acceptance and merge        :s46, 2026-12-10, 1d
  section S58
  P14A1-01 (1-2 runs + review + CI) :t1, after s46, 3d
  P14A1-02 Handbook update          :t2, after t1, 1d
  Kit and verdict                   :k, after t2, 1d
```

**Estimates:** 4 to 6 agent-days from S46's merge. P14A1-01 is 1 to 2 runs plus one review round per reviewer (Postgres, Security) and a CI round; the guess is the console part (dialog, zone picker, three component tests), which has no precedent in the console yet. No CPU slot: the `EXPLAIN (ANALYZE, BUFFERS)` is one statement on the dev stack (ADR Delivery).

## Where the task sits (what TICK-1449 asked the plan to confirm)

S46 (TICK-1369) is in acceptance: all ten tasks are `done`, its Handbook update (TICK-1380, PR #1192) has merged, the kit re-run passed at `97b5d7f` (PR #1199) and the story PR #1198 is open. TICK-1449's condition for putting the task into S46 ("it must merge before S46's Handbook update task starts") can no longer be met, because that task is finished. Putting it there anyway would reopen a finished handbook task, re-run a passed kit and hold back S46 and every story behind it (S47, S57's merge). See D-14A1-1.

## Handbook

P14A1-02 (TICK-1452) covers it, `Depends on: TICK-1451`. Pages: the new `stories/s58.md` and its `stories.yaml` entry; the new `adr/adr-013-a1.md` summary page (missing from `main`: PR #1196 shipped only `docs/adr/ADR-013-A1-*`), linked from `adr/adr-013.md` and `adr/adr-013-e2.md`; `adr/adr-013-e2.md` (E2-5 amended by A1-4); the `/me` API page and `system/console.md` (`Me.time_zone`, the new route, the console's time-zone source); `database/identity.md` and the regenerated schema files (`principal_preferences`, the `principals` constraint); the grants / identity-boundary page (no worker, relay or groupsync access; AR-TICK-1448-01). It also replaces the stale "TICK-1440, in progress" sentence in `system/console.md` (on the S46 branch at line 88).

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-14A1-1** | **New story S58, not S46.** S46's handbook task is done and its kit has passed; adding the task would reopen both and delay S46's acceptance for a feature S46 never promised. S58 is a slice the owner can try (pick a zone, see times change), so it is a story, not a lone task into `main`. |
| **D-14A1-2** | **One task, as the ADR's Delivery section says.** Schema, API and console are one change with one owner. The S58 kit is folded into it (no separate kit task, precedent: P14-06 built the S46 kit inside its test task). The nine ADR tests are copied verbatim as acceptance criteria. Reviewers: Postgres & Data Modeling Specialist (migrations, grants, `EXPLAIN (ANALYZE, BUFFERS)` of `callerNames`), Security & Multi-Tenancy Reviewer (tests). |
| **D-14A1-3** | **Migration order:** the `principals (tenant_id, id, kind)` unique index is built `CONCURRENTLY` in its own non-transactional migration, then attached as a unique constraint, before the `principal_preferences` migration that references it. |
| **D-14A1-4** | **Isolation work stays inside the task, none cut:** forced RLS with one policy per command, no DELETE; grants only to `nava_app` (no `nava_worker`, `nava_relay`, `nava_groupsync`); isolation registry and forced-RLS sweep; tests 3–6 (cross-tenant, same-tenant, kind, grants). |
| **D-14A1-5** | **The profile control is a dialog from the shell's user menu, not a route.** This keeps S58 out of `console/src/routes/router.tsx`, which S57 (TICK-1443) and S47 edit. |
| **D-14A1-6** | **Story overlap, accepted with a rule.** S58's files (below) overlap S57 in `console/src/shell/Shell.tsx` (S57: 4 lines; S58: one menu item) and S47 in the console i18n catalog (S58 adds keys under `profile.timeZone.*` only). Both overlaps are additive and small, so S58 runs **beside** S47 once S46 merges rather than behind it; whichever story merges into `main` second rebases. No other open story touches S58's files: S50 (`api/openapi.yaml`, `sdk/ts`) is in `backlog` behind S47 and is checked when released. |
| **D-14A1-7** | **No grooming meeting** (precedents D-14-11, D-14E1-6). Every rule and test comes from an amendment reviewed by the Technical Architect, Postgres and Security with all conditions written in. The readiness Goldfish ran on TICK-1451's body; its blockers are answered there. |
| **D-14A1-8** | **Release on approval.** On `PLAN VERDICT: APPROVED`, S58 stays in `backlog` until S46 (TICK-1369) is `done`; then the Technical Lead creates the story branch, moves S58 to `in_progress` and TICK-1451 to `todo`. |

## Files the story is expected to change

`db/migrations/*` (two new files), `db/grants.yaml`, `db/audited-tables.yaml`, `internal/tenancy/isolation/registry.go` (and its seed data), the forced-RLS sweep and grants manifest tests, `internal/server/principals.go` (`callerNames`), `internal/server/api.go` (`/me`), a new `internal/server` handler file for `/me/time-zone`, a new store for `principal_preferences`, `api/openapi.yaml`, `sdk/ts/**` (regenerated), the Bruno collection, `console/src/hooks/useTenantTimeZone.ts` (replaced), `console/src/i18n/TenantDateTime.tsx`, `console/src/i18n/time.ts`, `console/src/shell/Shell.tsx` (one menu item), `console/src/profile/**` (new), the console i18n catalog, console tests, `docs/acceptance/S58/**`, and the handbook pages above.

## The cut

Nothing from the amendment's build items is cut. Not built, by design, with the ADR's triggers: business-hours calendars and SLA clocks (A1-5, trigger: the first RFC with business hours or SLA clocks); recipient zones for notifications and exports (A1-6c, trigger: the first email or human-readable export); splitting `tenants.time_zone` (A1-6e, trigger: a tenant needs display and numbering zones to differ); zones from the IdP (option C, trigger: a tenant asks).
