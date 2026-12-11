---
type: plan
id: PLAN-018
title: Implementing ADR-018 (operator cancels a customer setup that failed halfway)
adr: "[[ADR-018-abandon-failed-onboarding]] (ACCEPTED 2026-12-11, TICK-1486; PR #1255)"
issue: TICK-1519
status: APPROVED (2026-12-11, PLAN VERDICT by the Solution Architect on TICK-1519)
date: 2026-12-11
owner: Technical Lead
---

# PLAN-018: ADR-018 cancelling a failed setup

## Summary

**What ships:** one story under TICK-1475, **S75** (TICK-1521): the operator cancels a failed customer setup with `nava-operator tenant abandon`, and can then set that customer up again.

| Task | Issue | Role | What | ADR-018 | Depends on |
|---|---|---|---|---|---|
| P18-01 | TICK-1522 | `postgres-dev` | Migration: `abandoned`, policies, binding delete check, the existing tests to fix | D1, D9 | — |
| P18-02 | TICK-1523 | `core-dev` | Remove the organization, IdP, accounts and group from Keycloak | D4 (step 2), D7 | — |
| P18-03 | TICK-1524 | `core-dev` | The checks added to setup; the old key is refused | D5, D6 | P18-01 |
| P18-04 | TICK-1525 | `backend-dev` | API, command, list, audit, runbook, S75 kit | D2 to D4, D6, D8, D10, D11 | P18-01 to P18-03 |
| P18-05 | TICK-1526 | Technical Lead | Handbook | | P18-01 to P18-04 |

**The one risk that matters most:** P18-02 deletes people's accounts. A mistake in its rule removes a live customer's user. So the rule is one pure function with a table test, every fact is read again just before each delete, and Security reviews it.

```mermaid
flowchart LR
  S67["S67<br/>merged"] --> A["P18-01<br/>migration"]
  S67 --> K["P18-02<br/>Keycloak removal"]
  A --> C["P18-03<br/>checks in setup"]
  A --> R["P18-04<br/>cancel + kit"]
  K --> R
  C --> R
  R --> H["P18-05<br/>handbook"]
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Agent-days from the day S75 starts (guesses)
  section Database
  P18-01 :a, 2026-01-01, 2d
  section Core
  P18-02 :b, 2026-01-01, 4d
  P18-03 :c, after b, 2d
  section Cancel
  P18-04 :d, after c, 3d
  P18-05 and acceptance :e, after d, 1d
```

**Estimate:** 8 to 12 days, counting one review round per task. A guess; P18-02 is the widest. One engineer does P18-02 and P18-03, so they run one after the other. No CPU slot.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-18-1** | **S75 starts after S67 at the earliest, and by board priority after S74.** It shares files with S69 to S73 (below), and stories may not. Those are high priority; S75 is medium. **I recommend putting it right after S67 instead,** before S69: it would delay outside users (S70) by 8 to 12 days, but otherwise a failed setup keeps its domain locked for about 50 more. That is vknavaladi's choice. It can be made any time before S67 is merged, and needs no change to this plan. |
| **D-18-2** | **One story.** Nothing smaller can be tried: the cancel needs all four parts. |
| **D-18-3** | **Codes the ADR left unnamed:** 422 is `invalid_abandon_request`; `PUT …/state` on a cancelled tenant is 409 `tenant_abandoned`. `api/errors.yaml` allows one status per code, so neither could reuse an existing one. |
| **D-18-4** | **CI-5's "member added by hand"** is one whose email is outside the tenant's domains. One inside them and created after the tenant passes D7's second proof, so D7 deletes it. |
| **D-18-5** | **On a repeat, the command sends the tenant's id as `confirm_domain`,** because D2 requires the field and D3 stops checking it. |
| **D-18-6** | **No grooming meeting** (precedent D-16-7): the ADR had a critique round and a re-check, and fixes the tests. The comprehension Goldfish ran on the story, the readiness Goldfish on the four code tasks. |

## Files shared with other stories

| Files | Also changed by |
|---|---|
| `db/migrations/*`, `db/grants.yaml`, `internal/db/**`, `internal/tenancy/isolation/**` | S63, S67, S69 to S73 |
| `internal/onboard/**`, `internal/audit/platform/**`, `internal/operatorcli/**` | S63, S67 |
| `internal/identity/keycloak/**` | S67, S69, S70 |
| `internal/server/**`, `api/**`, `sdk/ts/**` | S63, S67, S69 to S73 |
| `operator-console/**` (one label, only if S65 is merged) | S65 |

Outside these: `internal/identitystack/**`, `db/audited-tables.yaml`, `docs/operator/onboarding.md`, `docs/security/accepted-risks.md`, `docs/acceptance/S75/**`, `tools/bruno/**`, `scripts/acceptance/s75.sh` and its workflow.

## Upgrade, for an installation that already has tenants

1. Deploy S75 to **every** `nava-onboard`. An older one would resume a cancelled setup.
2. `nava-operator tenant list --state provisioning` lists the stuck setups. Cancel the ones that can't be finished, including any from before operators moved to their own realm in S67.

There is no going back once a tenant is cancelled: an older `nava-onboard` doesn't know the state.

## The cut

Nothing from ADR-018 is cut. **A cancel button on the operator web site** is not in it, since the ADR decides a command. Trigger: vknavaladi asks for one, or cancels become common.

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P18-01: CI-1 and CI-2. P18-02: CI-4, CI-5, CI-11. Security reviews every task but the handbook |
| I2 tenant from a verified source | P18-04: the id is parsed once, after the operator token is verified; a tenant token is refused (D11) |
| I3 least privilege | P18-01: one DELETE and one column, own tenant and `abandoned` only |
| I7 nothing twice | P18-04: CI-7 and CI-10, a repeat finishes or changes nothing. P18-03: CI-9, the old key can't revive a setup |

Where each acceptance test is: CI-1, CI-2: P18-01. CI-4, CI-5: P18-02. CI-9: P18-03. CI-3, CI-6, CI-7, CI-10: P18-04. CI-8: P18-03 and P18-04. CI-11: P18-02 and P18-04.
