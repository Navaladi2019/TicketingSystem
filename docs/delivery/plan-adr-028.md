---
type: plan
id: PLAN-028
title: Implementing ADR-028 (four environments, customer data only in production, and a label in every database that programs check)
adr: "[[ADR-028-environments-and-where-customer-data-lives]] (ACCEPTED 2026-12-26, TICK-39; PR #1491); RFC-053 §3 Part B and §5 are normative with it"
issue: TICK-1743
status: PROPOSED (2026-12-26, waits for the Solution Architect's PLAN VERDICT)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-028: environments and database labels

## Summary

**Decided: three stories. Labels first, as soon as the encrypted connections of ADR-027 are in. Staging and the practice restore wait for answers we don't have.**

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | **S106** | TICK-1792 | A program refuses a database of another environment, and any practice copy | The story of ADR-027 that encrypts database connections (Plan: TICK-1742) |
| 2 | **S107** | TICK-1793 | Each release is rehearsed on staging, which can't reach production | O1 and O2 answered; S106; ADR-027's stories |
| 3 | **S108** | TICK-1794 | One backup restored as practice, with a report | S106; TICK-1732 (backup design, on hold) accepted and built; S64 with TICK-1610; O1 |

**The one risk that matters most: marking live production as a practice copy.** Every new connection would then fail, and no command removes the mark. P28-04 has a task and a review of its own for this: it checks all four databases first, refuses while anything is connected, asks for typed words, and checks the connections again before it writes.

```mermaid
flowchart LR
  E["ADR-027: encrypted<br/>database connections"]:::ext --> A1
  subgraph S106["S106 labels and mark"]
    A1["01 tables, nava-db,<br/>migrate, db-roles"] --> A2["02 services,<br/>settings, compose"]
    A1 --> A3["03 Temporal,<br/>Keycloak"]
    A1 --> A4["04 practice mark"]
    A2 --> A5["05 kit,<br/>runbook"]
    A3 --> A5
    A4 --> A5
    A5 --> A6["06 handbook"]
  end
  O["O1, O2: owner"]:::ext --> S107["S107 staging"]
  S106 --> S107
  N["ADR-027: alerts"]:::ext --> S107
  S106 --> S108["S108 practice restore"]
  O --> S108
  B["TICK-1732<br/>backups, on hold"]:::ext --> S108
  D["S64, TICK-1610<br/>deletion job"]:::ext --> S108
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

All are in `backlog`. S107 and S108 have no tasks yet (D-28-3).

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P28-01 | TICK-1795 | `postgres-dev` | The two tables in four databases; `nava-db label` and `check-label`; `migrate` and `db-roles` write and check | story start |
| P28-02 | TICK-1796 | `core-dev` | Every service checks on each new connection; `NAVA_ENV`, `NAVA_POD` required; localhost switch; compose and CI | 01 |
| P28-03 | TICK-1797 | `core-dev` | `temporal-server`, `setup-schema.sh` and Keycloak check before they start | 01 |
| P28-04 | TICK-1798 | `postgres-dev` | `nava-db restore-drill` with M2 and M3 | 01 |
| P28-05 | TICK-1799 | `qa` | Kit, CI-9 and CI-10 on the whole stack, runbook `docs/operator/environments.md` | 02, 03, 04 |
| P28-06 | TICK-1800 | Technical Lead | Handbook | 05 |

**Critical path:** ADR-027's certificates, then 01, 02, 05, 06. Tasks 02, 03 and 04 can run at the same time. **Size, a guess from tasks of similar shape:** 1 to 2 agent runs per task, 7 to 12 in all, plus reviews. P28-02 is the least certain, because it touches every program. No dates and no gantt: the start depends on ADR-027. No step needs a CPU slot.

**Reviewers:** the Security & Multi-Tenancy Reviewer on 01 to 05; the Postgres & Data Modeling Specialist on 01 and 04.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-28-1** | **S106 waits for ADR-027's story about database connections.** Both change the function through which every program connects, `compose.yaml`, `db-roles` and `temporal-server`. ADR-028 prefers this order too. If ADR-027's story is held up, S106 can go first; the Technical Lead then swaps the two. |
| **D-28-2** | **`main` gets the required settings in one step: S106's story pull request.** It carries the code, compose and CI together. Until then the tasks merge only into the story branch, and each sets what it requires in compose. Developers with an existing database volume recreate it or label it once. |
| **D-28-3** | **No tasks for S107 and S108 yet.** The hosting vendor decides how environments are kept apart; the backup design decides how a copy is restored and where the list of deleted customers is. Tasks written now would be guesses. The Technical Lead writes them in the run in which the last answer arrives. |
| **D-28-4** | **The label tables aren't a goose migration.** The label must exist before the first migration, and Temporal's and Keycloak's databases have no migrations of ours. One package, `internal/db/installation`, creates them everywhere. In the platform's database `nava_migrator` owns them, so that `db/grants.yaml` stays the only source of rights. |
| **D-28-5** | **The rule is written twice.** `temporal-server` is a Go module with its own build folder and can't import our package, so it has a small check of its own. Both are tested against the same tables and cases. Keycloak's image gets a small program, `nava-dbcheck`, instead of `nava-db`: otherwise every code change would rebuild that published image. |
| **D-28-6** | **A running service that meets a wrong label doesn't exit.** The connection is refused, requests fail and `/readyz` is 503, as when the database is gone. At start it exits. |
| **D-28-7** | **The deletion mode for marked copies is built in S108, after S64.** TICK-1610 stays as it is while it is held. When it is updated for the backup design, the Technical Lead checks that its table step can run without its Temporal and Keycloak steps. |
| **D-28-8** | **No grooming meeting** (as D-23A1-7): three reviewers checked the design twice and the CTO ruled on it. Fresh readers checked the three stories. The readiness check on S106's tasks runs just before their release, because ADR-027's code will by then have given the shared function its name. |

## Questions for the Solution Architect

| # | Question | The plan assumes |
|---|---|---|
| **Q1** | "Service logins can only read it." `nava_migrator` owns the platform's label table (D-28-4), so the login of `migrate` could change a label, although no command does. Is that login outside the rule? | Yes: no service runs with it, and CI-10 covers every other login |
| **Q2** | If `db-roles` stops between creating Temporal's or Keycloak's database and labelling it, may the next run refuse until an operator runs `nava-db label`? | Yes: it can no longer tell that it created the database |
| **Q3** | Is D-28-6 what "refuses" means for a program that is already running? | Yes |

## Contracts between the tasks

1. **C1, tables:** names, columns, checks, schema, owner and rights in the text of P28-01 (TICK-1795). `restore_drill` is created empty with `installation` (M1).
2. **C2, `internal/db/installation`:** `Label`, `ParseLabel`, `Check`, `Attach` and `*RefusedError`; 01 builds, 02 and 03 use. A mark wins over a matching label.
3. **C3, settings:** `NAVA_ENV` and `NAVA_POD` everywhere, `shared` for Keycloak, `NAVA_ALLOW_LOCALHOST_ORIGINS` in `nava-core` only. Compose defaults to `dev` and `pod1`; stacks in GitHub Actions use `ci`.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/db/{installation,migrate,roles}`, `cmd/nava-db`, `db/grants.yaml` | 01, 04 | ADR-027's stories; nearly every story with a table (`db/grants.yaml`, own entries only) |
| `db/global-tables.yaml` | 01 | Only one open story may change it |
| `internal/platform/{config,db,health}`, `cmd/*` | 02 | ADR-027's stories, S85, S95, S36, S64 |
| `compose.yaml`, `deploy/compose`, `.github/workflows`, `scripts/dev` | 01 to 03, 05 | ADR-027's stories, S85 and others that add a service or a setting |
| `temporal-server`, Keycloak's image | 03 | ADR-027's stories |

**S106 touches every program's start, so it can't run beside a story that changes these files.** It takes a place in the queue of open stories after ADR-027's story. The lists are compared again before it starts.

## Where each acceptance test is

| Test | Where |
|---|---|
| CI-9 | 01 (`migrate`, `db-roles`), 02 (services), 03 (Temporal, Keycloak), 04 (each marked database), 05 (whole stack; the relay sends nothing) |
| CI-10 | 01 (who may write), 02 and 03 (unset settings), 05 |
| CI-11, CI-14 | S107 |
| CI-8 | ADR-027's plan names it; it runs in S107, because it needs staging |

## Conditions for the first customer

| ADR-028 condition | Issue |
|---|---|
| 5, labels and checks | TICK-1792 (S106) |
| 6, staging without a route to production | TICK-1793 (S107) |
| 7, one practised restore | TICK-1794 (S108) |

The Solution Architect adds these ids to the ADR's list. The other five conditions have their own issues there.

## Waiting for vknavaladi

| # | Question | What it holds up |
|---|---|---|
| **O1** | Where does production run? | S107, S108 and TICK-1737 |
| **O2** | Is staging permanent? | S107. A "no" amends D9 and D13 first |
| **O5** | Do we run PostgreSQL ourselves, or rent it? | Nothing in S106 today. If rented, we usually get no superuser, so P28-01 and P28-04, which use one, are reviewed again |
| **O6** | Who holds the certificate and backup keys? | S108, through the backup design |

## Where the other decisions go

| Decision | Where |
|---|---|
| D10, the data rule | Runbook and a line in `CLAUDE.md` (P28-05). It is a rule for people and agents; TICK-40's access design backs it up |
| D13, releases by digest | S107 |
| D14, trying out configuration | TICK-31 |
| D17, encrypted backups | TICK-1732 |

## The cut

Nothing is cut. S107 and S108 are held, with the triggers above. No label, check or mark work waits for them.

## Invariants check (ADR-001)

| # | Effect |
|---|---|
| I1 tenants apart | The label tables hold no tenant data. A service can't write one environment's tenants into another's database |
| I2 tenant from a verified source | The label names an environment and a pod, never a tenant |
| I3 least privilege | 01: read rights only, tested for every login of the manifest |
| I6 sends only through the outbox | 02, 05: a relay on a refused database claims no row |
| I7 nothing twice | 04, 05: a practice copy sends nothing again |
| I4, I5, I8, I9 | Not touched |
