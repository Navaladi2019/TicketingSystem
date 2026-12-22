---
type: plan
id: PLAN-016
title: Implementing ADR-016 (operator lists, suspends and sees tenants)
adr: "[[ADR-016-operator-tenant-management]] (ACCEPTED 2026-12-10, TICK-1479; PR #1239)"
issue: TICK-1487
status: APPROVED (2026-12-11, PLAN VERDICT by the Solution Architect on TICK-1487)
date: 2026-12-11
owner: Technical Lead
---

# PLAN-016: ADR-016 operator tenant management

## Summary

**What ships:** three stories under TICK-1475, one after another, each its own release.

| Story | What the operator can try | ADR-016 |
|---|---|---|
| **S63** (TICK-1480, narrowed) | List tenants and look one up | D1, D2, D3 (database), D6 |
| **S67** (TICK-1488, new) | Sign in with a one-time code; suspend, reactivate, read a tenant's history | D4, D5, D7 to D10, D12 |
| **S65** (TICK-1482) | Do all of it on a web site | D11, D12's web client |

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P16-01 | TICK-1489 | `postgres-dev` | Migration: list role, `suspended`, trigger, grants, the existing tests to fix | — |
| P16-02 | TICK-1490 | `core-dev` | Workers hold a suspended tenant's workflows (inert until S67) | P16-01 |
| P16-03 | TICK-1491 | `backend-dev` | List and look-up API, command, S63 kit | P16-01 |
| P16-04 | TICK-1492 | Technical Lead | Handbook (S63) | P16-01 to P16-03 |
| P16-05 | TICK-1493 | `backend-dev` | Operators' own realm; every kit and test sends a code | TICK-1485 |
| P16-06 | TICK-1494 | `core-dev` | 403 `tenant_suspended`; onboarding replay refused | S63 |
| P16-07 | TICK-1495 | `backend-dev` | Suspend, reactivate, history, **alert**, command, S67 kit | P16-05, P16-06 |
| P16-08 | TICK-1496 | `frontend-dev` | Console notice | P16-06 |
| P16-09 | TICK-1497 | Technical Lead | Handbook (S67) | P16-05 to P16-08 |
| P16-10 | TICK-1498 | `backend-dev` | Serve the web app: network, sign-in client | S67 |
| P16-11 | TICK-1499 | `frontend-dev` | Web screens, S65 kit | P16-10 |
| P16-12 | TICK-1500 | Technical Lead | Handbook (S65) | P16-10, P16-11 |

**The one risk that matters most:** P16-05. About 60 files name today's operator user or client; every one that gets an operator token must send a one-time code, or CI turns red. It starts on S67's first day.

```mermaid
flowchart LR
  Q["S50, S59, S53<br/>merged"] --> A
  B["S62 and TICK-1485<br/>done"] --> A
  subgraph S63
    A["P16-01<br/>migration"] --> W["P16-02<br/>workers hold"]
    A --> L["P16-03<br/>list + kit"]
    W --> H1["P16-04<br/>handbook"]
    L --> H1
  end
  subgraph S67
    R["P16-05<br/>own realm"] --> P["P16-07<br/>suspend + alert + kit"]
    F["P16-06<br/>403"] --> P
    F --> N["P16-08<br/>console notice"]
    P --> H2["P16-09<br/>handbook"]
    N --> H2
  end
  subgraph S65
    V["P16-10<br/>serving"] --> U["P16-11<br/>screens + kit"] --> H3["P16-12<br/>handbook"]
  end
  H1 --> R
  H1 --> F
  H2 --> V
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Agent-days from the day S63 starts (guesses)
  section S63
  P16-01 :a, 2026-01-01, 2d
  P16-02 :b, after a, 2d
  P16-03 :c, after a, 2d
  P16-04 and acceptance :d, after c, 1d
  section S67
  P16-05 :e, after d, 4d
  P16-06 :f, after d, 2d
  P16-08 :g, after f, 1d
  P16-07 :h, after e, 3d
  P16-09 and acceptance :i, after h, 2d
  section S65
  P16-10 :j, after i, 2d
  P16-11 :k, after j, 3d
  P16-12 and acceptance :l, after k, 2d
```

**Estimates:** S63 5 to 7 days, S67 8 to 11, S65 6 to 8, counting one review round per task. All are guesses; P16-05 is the widest range. No CPU slot.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-16-1** | **S63 becomes two stories, because it needs two releases.** The ADR wants workers upgraded before anyone can suspend, and stuck onboardings finished by the old operator accounts before the move. But D12's `nava-onboard` won't start with the old accounts, so one release can't do both. S63 ships the list and, inert, the worker hold. S67 then ships the realm and the suspend route together. No on/off switch is needed. |
| **D-16-2** | **The realm move does not wait for TICK-1486** (how to cancel a failed setup). Waiting would gain nothing: a setup that can't be finished today can't be finished after the move either, and the ADR already accepts that (AR-036). **It does wait for TICK-1485**, which makes one known kind of stuck setup finishable (missing OIDC settings), by repeating the original request. **One condition on TICK-1486:** cancelling must find the tenant by its id, not by the operator and request key, since the move changes the operator's id. Owner: the Solution Architect. |
| **D-16-3** | **S63's list uses today's operator sign-in**, with no one-time code, until S67. This is the ADR's own order (list, then move). |
| **D-16-4** | **The suspension alert.** Metric: the counter `operator_tenant_state_changes_total{to="suspended" or "active"}` on `nava-onboard`, with no tenant label. Rule: `OperatorTenantSuspended` = `sum(increase(operator_tenant_state_changes_total{to="suspended"}[15m])) > 0`, severity `warning`, in `deploy/compose/prometheus/rules/operator.yml`, tested with `promtool`. The tenant, operator and reason are on a WARN log line. Limit: a process that dies between the commit and the next 15 s scrape raises no alert; the audit entry is the record. Locally it shows on the Prometheus Alerts page; there is no Alertmanager, so a production installation must route it. |
| **D-16-5** | **Order on the board: S50, S59, S53, then S63.** They share `api/**`, `db/grants.yaml`, `internal/server/**` and `internal/tenancy/isolation/**`, and stories may not share files. S59 and S53 are high priority, S63 medium. If the owner wants suspension sooner, S63 can go before S53, or before S59, with no rework. |
| **D-16-6** | **The console notice is in S67**, where it can first be seen. It touches files every console story touches, so it starts when none is open. S67 is not accepted without it. |
| **D-16-7** | **No grooming meeting** (precedent D-15-8): the ADR had a critique round and a re-check, and fixes the tests. The comprehension Goldfish ran on the three stories, the readiness Goldfish on the nine code tasks. |

## Question, answered by the Solution Architect (TICK-1487, 2026-12-11)

| # | Question | Answer |
|---|---|---|
| Q1 | The ADR gave onboarding replayed on a suspended tenant "409 `tenant_suspended`". `api/errors.yaml` allows one status per code, and D5 makes that code a 403. | A second code, `onboarding_tenant_suspended` (409); ADR-016 now says so |

## Upgrade, for an installation that already has tenants

1. Deploy S63 everywhere, every worker included.
2. `nava-operator tenant list --state provisioning`. Finish each by repeating its original request with its original key. The rest stay stuck. **Start no new onboarding from here until step 4 is done.**
3. Import the realm `nava-operators`, create each operator, have them set up their code.
4. List `provisioning` tenants again and finish any new one. Then deploy S67 with the new `NAVA_OPERATORS` and issuers.
5. `tools/realm-upgrade --remove-operators`.

There is no going back past step 4 once a tenant is suspended: an older `nava-onboard` can't reactivate it.

## Files

**S63:** `db/migrations/*`, `db/grants.yaml`, `internal/db/**`, `internal/tenancy/isolation/**`, `internal/workflow/interp/**`, `internal/workerguard/**`, `cmd/nava-worker/**`, `cmd/nava-onboard/**`, `internal/operatorcli/**`, `internal/server/**`, `internal/platform/config/**`, `api/**`, `sdk/ts/**`, `compose.yaml`, `deploy/compose/pgbouncer/**`, `docs/budgets.md`, acceptance and handbook pages.

**S67:** `deploy/keycloak/**`, `deploy/compose/keycloak/**`, `tools/realm-upgrade/**`, `internal/identity/**`, `internal/platform/auth/**`, `internal/onboard/**`, `internal/audit/platform/**`, `internal/server/**`, `internal/operatorcli/**`, `cmd/nava-onboard/**`, `api/**`, `sdk/ts/**`, `compose.yaml`, `deploy/compose/prometheus/**`, `console/src/**`, every kit that uses an operator token.

**S65:** `operator-console/**`, `internal/consolebundle/**`, `cmd/nava-onboard/**`, both `nava-operators` realm files, `compose.yaml`, `package-lock.json`, `.github/workflows/ci.yml`. Added for P16-10 (TICK-1498): `package.json`, `eslint.config.mjs`, `.gitignore`, `Taskfile.yml`, `make/*.mk`, `tools/ci/consoleembed/**`, `tools/ci/cichanged/**`, `tools/ci/cisteps/**`, `scripts/ci/**`, `tools/realm-upgrade/**`, `deploy/compose/compose.internal.yaml`, `deploy/compose/nava-onboard/Dockerfile`, `deploy/compose/test/cases/temporal_operator_reach.sh`, `docs/operator/operators-realm.md`, `internal/identitystack/**`, tests in `deploy/compose/` and `cmd/nava-core/`, `internal/identity/keycloak/realm_template_test.go`, `docs/acceptance/guide/tools/tunnels.sh`, `docs/acceptance/S62/README.md`, `docs/operator/onboarding.md`, `tools/dev/kcpool/**`, `docs/quality/ci-pipeline.md`, `internal/platform/config/onboard.go` and its test, `.dockerignore`.

## The cut

Nothing from ADR-016 is cut. Removing a tenant (S64) and cancelling a failed setup (TICK-1486) are separate designs.

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P16-01: CI-1 and CI-2, before any route uses the list role. P16-07: the two-tenant tests. The Security & Multi-Tenancy Reviewer reviews every task but the handbook and P16-08 |
| I3 least privilege | P16-01: the role owns nothing, belongs to nothing, cannot write |
| I6 replay | P16-02: all recorded histories replay, and a held run joins them |
| I7 nothing twice | P16-02: one write after a hold. P16-07: a retry writes nothing |
