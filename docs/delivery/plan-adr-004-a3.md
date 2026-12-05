---
type: plan
id: PLAN-005-A3
title: Implementing ADR-004 amendment A3 (platform_audit_log, the platform audit sink for operator actions and tenant lifecycle)
adr: "[[ADR-004-A3-platform-audit-sink]] (ACCEPTED 2026-12-04, TICK-1260; docs PR #1077)"
issue: TICK-1265
status: PROPOSED
date: 2026-12-04
owner: Technical Lead
---

# PLAN-005-A3: ADR-004 amendment A3

## Summary

**What ships:** the ADR's Task A as two tasks inside story S23 (TICK-802), so TICK-814 can write its audit entry and S23 can be accepted on ADR-007 D13 "audited". The ADR's Task B as a new story, S33 (TICK-1268), cut from `main` after S23 merges. Task C (the operator read route) is deferred.

| Task | Issue | Story | Role | Outcome |
|---|---|---|---|---|
| T-A3-1 | TICK-1266 | S23 | `postgres-dev` | `platform_audit_log` (A3-2, A3-3), append-only assert and statement guard (A3-5), grants, two RLS policies, allow-list and `global-tables.yaml` (A3-6), pins C1–C3 (A3-7), `platform_audit_commit_check` attached to `embedding_client_registry` (A3-9, A3-11), the `platform:` manifest with CI-A3 reading `events`/`when` (A3-10), the `subjects.Platform` list and drift test (A3-4), registry fixture helper. PA-1, 2, 3, 4 (A), 9 (A), 10. |
| T-A3-2 | TICK-1267 | S23 | `core-dev` | `audit.AppendPlatform` in `internal/audit/platform` with typed detail and `secrets.Check` (A3-12), the operator/system actor (A3-13), `ErrDuplicateEntry`, the Go lint (A3-8). PA-6, PA-8. |
| T-A3-3 | TICK-1269 | S33 | `qa` | One tenant fixture helper that writes the platform entry; the ~209 writes in ~72 files moved to it; a guard test. |
| T-A3-4 | TICK-1270 | S33 | `backend-dev` | Lifecycle triggers (A3-11) and onboarding entries under the rows-changed rule (A3-14, A3-15) in one PR; `mirror_exempt`; CI-A3 rules (i), (ii); five tables out of `exempt:`. PA-4 (B), PA-7, PA-9 (B). |
| T-A3-5 | TICK-1271 | S33 | `qa` | `scripts/acceptance/platform-audit.sh`, the S33 kit. |
| T-A3-6 | TICK-1272 | S33 | Technical Lead | S33 handbook update. |

**Existing S23 issues amended:**
- TICK-814 (P8-09, the operator POST) calls `AppendPlatform` and owns PA-5. It cannot merge before TICK-1267.
- TICK-819 (S23 kit) gains one check: one `platform_audit_log` row for `kit-host`, none in either tenant's `audit_log`. It now depends on TICK-1266 and TICK-1267.
- TICK-820 (S23 handbook) gains the platform-sink sections of `database/audit.md` and `database/roles-and-grants.md`. It now depends on TICK-1266 and TICK-1267.

**The one risk that matters most:** the commit-check trigger lands on a table some code or fixture writes without an entry, and CI (or onboarding in production) fails at COMMIT. Task A has only a handful of registry writers on the S23 branch, so T-A3-1 sweeps them in the same PR. Task B touches ~72 files, so its sweep (T-A3-3) merges **before** the triggers (T-A3-4), while the entries are still harmless extra rows.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-A3-1** | **Task A is split into two tasks by role**: the schema, guards, grants, pins and manifest to the Postgres specialist (T-A3-1); the Go writer, actor rule and lint to the Principal Software Engineer (T-A3-2), who owns `internal/audit`. Each is a full PR on its own; together they are too large for one context. T-A3-2 starts when T-A3-1 merges (its integration tests need the table). |
| **D-A3-2** | **Task A goes into S23, not a new story.** TICK-814 and S23 acceptance need it (ADR Consequences). It ships on `TICK-802/embedding-gate` and reaches `main` with S23. |
| **D-A3-3** | **T-A3-1 sweeps the registry fixtures in its own PR.** Attaching the registry trigger without them breaks `embedding_client_test.go`, `clientgate_integration_test.go` and the isolation `seed.sql`. PRs #1072 (TICK-815) and #1078 (TICK-1263) are open on the same branch; whichever merges second covers the other's registry INSERTs. T-A3-1 starts now and rebases right before merge. |
| **D-A3-4** | **Task B is a new story, S33.** It changes onboarding, which a human can try, and its fixture sweep touches ~72 files across the repo. Inside S23 it would overlap with S23's open tasks and delay S23. S33 waits in `backlog` until S23 merges to `main`. At release the Technical Lead re-checks the sweep's file list against every open story branch; an overlapping story merges first. |
| **D-A3-5** | **The Task B sweep is its own task (T-A3-3), before the code.** RFC-026 §8 leaves this to the Technical Lead. Fixture entries are valid rows before any lifecycle trigger exists, so the sweep can merge first and green. The triggers and the onboarding code cannot be split (onboarding would fail at COMMIT), so T-A3-4 carries both. |
| **D-A3-6** | **Each story's kit checks its own sink entries.** The S23 kit checks the registry entry (PA-5 end to end); the S33 kit checks the onboarding entries and the tenant-side refusals. There is no read route, so both read as `nava_onboard` through the stack's Postgres container. |
| **D-A3-7** | **No separate security task.** The isolation tests (PA-1, PA-2, PA-6) are inside T-A3-1 and T-A3-2, and the Security reviewer reviews both (`global-tables.yaml` is a D-P10 change) and T-A3-4 (`mirror_exempt`, CI-A3). |
| **D-A3-8** | **No grooming meeting.** The acceptance tests are the ADR's PA-1 to PA-10, already reviewed by the Technical Architect, Security and the Postgres specialist on TICK-1260. The Solution Architect's plan verdict is the check, as in D-E9-7. |

## Task graph

```mermaid
flowchart LR
    ADR[ADR-004-A3<br/>ACCEPTED, PR #1077]:::done
    A1[T-A3-1 TICK-1266 postgres-dev<br/>table, guards, grants, pins,<br/>registry commit-check]
    A2[T-A3-2 TICK-1267 core-dev<br/>AppendPlatform, actor, lint]
    P9[TICK-814 P8-09<br/>operator POST + PA-5]
    K23[TICK-819 S23 kit]
    H23[TICK-820 S23 handbook]
    S23[TICK-802 S23 verdict, merge to main]
    B3[T-A3-3 TICK-1269 qa<br/>tenant fixture helper + sweep]
    B4[T-A3-4 TICK-1270 backend-dev<br/>onboarding entries + triggers + CI-A3 i, ii]
    B5[T-A3-5 TICK-1271 qa<br/>S33 kit]
    B6[T-A3-6 TICK-1272<br/>S33 handbook]
    S33[TICK-1268 S33 verdict]
    ADR --> A1 --> A2 --> P9 --> K23 --> H23 --> S23
    S23 --> B3 --> B4 --> B5 --> B6 --> S33
    classDef done fill:#bbf7d0,stroke:#15803d
```

**Critical path:** T-A3-1 → T-A3-2 → TICK-814 merge → S23 kit and handbook → S23 verdict. S33 is off S23's critical path entirely.

```mermaid
gantt
  title PLAN-005-A3 (agent-days, from plan approval)
  dateFormat YYYY-MM-DD
  T-A3-1 table, guards, pins          :a1, 2026-12-05, 2d
  T-A3-2 AppendPlatform, lint         :a2, after a1, 2d
  TICK-814 audit call + PA-5          :p9, after a2, 1d
  S23 merged to main (assumed)        :milestone, m, after p9, 0d
  T-A3-3 fixture helper + sweep       :b3, after p9, 2d
  T-A3-4 onboarding entries           :b4, after b3, 2d
  T-A3-5 S33 kit                      :b5, after b4, 1d
```

**Estimates (agent-days):**
- **T-A3-1: 1.5–2.** The commit-check pattern exists (`internal/db/dbtest/audit_commit_check_test.go`); the statement guard and C1–C3 pins are new. The upper end covers PA-10's catalogue snapshot and the CI-A3 manifest reader.
- **T-A3-2: 1–2.** Small package; the lint analyzer and PA-6's byte-identical chain check are most of it.
- **T-A3-3: 1–2. A guess:** the count (209 writes, 72 files) comes from RFC-026 N3 and has not been re-counted on the current `main`.
- **T-A3-4: 1.5–2.** Five call sites, `RowsAffected` plumbing, one migration, two CI-A3 rules.
- **T-A3-5: 0.5–1.** Reuses `embedding-tenants.sh`.

## Files per task

| Task | Expected files |
|---|---|
| T-A3-1 | new `db/migrations/<ts>_platform_audit_log*.sql`; `db/grants.yaml`, `db/global-tables.yaml`, `db/audited-tables.yaml`; `internal/db/catalog/*`, `internal/db/audited/*`; `internal/audit/subjects/*`; `internal/db/dbtest/*`; registry fixtures in `internal/db/dbtest/embedding_client_test.go`, `internal/server/clientgate_integration_test.go`, `internal/tenancy/isolation/testdata/seed.sql` |
| T-A3-2 | new `internal/audit/platform/*`; `tools/navalint/*` (new analyzer); `internal/audit/read`, `export` tests (PA-6) |
| TICK-814 | `internal/server/operator_embedding.go` and its tests (already in PR #1071) |
| T-A3-3 | `internal/db/dbtest/*` (helper), ~72 test and compose-case files |
| T-A3-4 | `internal/onboard/*`, new migration, `db/audited-tables.yaml`, `internal/db/audited/*` |
| T-A3-5 | new `scripts/acceptance/platform-audit.sh`, `docs/acceptance/*` |

**Overlap:**
- T-A3-1 and T-A3-2 share no file. T-A3-1 overlaps PR #1071 (TICK-814) on `embedding_client_test.go` and the isolation `seed.sql`, and PR #1072 (TICK-815) on the same seed; D-A3-3 orders them.
- T-A3-4 and T-A3-1 both touch `db/audited-tables.yaml` and `internal/db/audited`, but in different stories, in sequence.
- S33's sweep is checked against open story branches at release (D-A3-4).

## ADR coverage

| A3 item | Task |
|---|---|
| A3-1 routing, D13 meaning | T-A3-2 (API), TICK-814 (registry), T-A3-4 (tenant) |
| A3-2 table, A3-3 indexes | T-A3-1 |
| A3-4 vocabulary + drift test | T-A3-1 |
| A3-5 append-only | T-A3-1 |
| A3-6 grants + RLS + global table | T-A3-1 |
| A3-7 pins C1–C3 | T-A3-1 |
| A3-8 reachability lint | T-A3-2 |
| A3-9 commit-check | T-A3-1 |
| A3-10 manifest, CI-A3 `events`/`when` | T-A3-1; rules (i), (ii) T-A3-4 |
| A3-11 attachments | registry T-A3-1; onboarding tables and `mirror_exempt` T-A3-4 |
| A3-12 writer, A3-13 actor | T-A3-2 |
| A3-14 rows-changed, A3-15 flows | registry TICK-814; onboarding T-A3-4 |
| Fixture helper and sweep | registry T-A3-1; tenants T-A3-3 |
| TRUNCATE-based test resets skip the table | T-A3-1 |
| Handbook `database/audit.md`, `roles-and-grants.md` | TICK-820 (registry), T-A3-6 (onboarding) |
| PA-1, 2, 3, 4 (A), 9 (A), 10 | T-A3-1 |
| PA-5 | TICK-814 |
| PA-6, PA-8 | T-A3-2 |
| PA-4 (B), PA-7, PA-9 (B) | T-A3-4 |
| Task C (read route and its index) | cut, see below |

## Invariant coverage

| Invariant | Enforced by |
|---|---|
| I1 | T-A3-1: FORCE RLS, two pinned `TO nava_onboard` policies, PA-1/PA-2; PA-10 proves `audit_log` untouched. T-A3-2: PA-6, lint. |
| I2 | T-A3-4 reads the tenant key from the platform-written row, never the request. |
| I3 | T-A3-1: grants from the manifest, C2 (no members of `nava_onboard`), no `SECURITY DEFINER`. |
| I7 | T-A3-1: `_commit_key`; T-A3-4 and TICK-814: rows-changed rule, PA-7 replays write nothing. |
| I8 | T-A3-1: platform subject types by migration, drift test. |

Nothing that enforces an invariant is cut.

## The cut

- **Task C, the operator read route and its subject-history index:** deferred (CTO ruling Q4; not in M1). Operators read the table as `nava_onboard`. Trigger: an operator or auditor needs platform audit entries through the API or the UI, or M1 closes. Owner: the Technical Lead, who then asks the Solution Architect whether it needs an RFC (the route is new API surface).
- **Backfill of pre-S33 tenants:** not planned (R-A3-4). Trigger: an auditor asks for pre-S33 lifecycle evidence. Owner: the Technical Lead.
- **Dissent:** none.
