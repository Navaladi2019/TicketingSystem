---
type: plan
id: PLAN-016-A1
title: Implementing ADR-016-A1 (the operator service no longer holds access to every customer's data)
adr: "[[ADR-016-A1-operator-service-least-access]] (ACCEPTED 2026-12-27, TICK-1733; PR #1514, `main` at `e80e9975c`); RFC-056 final text and the upgrade runbook are normative with it"
issue: TICK-1857
status: APPROVED (2026-12-27, PLAN VERDICT by the Solution Architect on TICK-1857, edits folded in)
date: 2026-12-27
owner: Technical Lead
---

# PLAN-016-A1: the operator service without access to customers' data

> **Changed on 2026-12-28 by [PLAN-007-A4](plan-adr-007-a4.md):** S95 is never open together with S118 (TICK-1905). If both can start, S95 goes first. TICK-1915 extends the drift check after both.

## Summary

**Decided: one story, S95 (TICK-1731), after S104 and erratum E1. The 15-minute token limit ships before it, on its own.**

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | P16A1-01, no story | TICK-1858 | A sign-in token made to last for years is refused | TICK-1776 (PR #1509) |
| 1 | **S95** | TICK-1731 | A break-in at `nava-onboard` no longer reaches customers' tickets, and a check finds what a break-in left in Keycloak | S104 (TICK-1802); erratum E1 (TICK-1869) |
| 2 | P16A1-09, no story | TICK-1866 | `nava_app` loses a right it no longer uses | S95 is rolled out |
| 3 | P16A1-10, a design | TICK-1867 | The check runs on a schedule (R5) and its blind spots are settled (R6) | S95; **built before the first production customer** |

**The one risk that matters most: the upgrade as a whole.** Each part was tested, but never all of them in order. If the realm keys are replaced before the 5-minute wait, an attacker can keep a token that no check finds. P16A1-07 runs all steps in order, waits the real 5 minutes, and shows once that the wrong order fails.

**Until S95 is in, the High risk AR-TICK-1479-01 stays open.** No customer is live. S95 goes ahead of every other story that waits for S104.

```mermaid
flowchart LR
  K["TICK-1776<br/>PR #1509"]:::ext --> A1["01<br/>15-minute limit"]
  S104["S104<br/>certificates"]:::ext --> A2
  A1 --> A2
  E1["TICK-1869<br/>erratum E1"]:::ext --> A2
  subgraph S95["S95"]
    A2["02<br/>database"] --> A3["03<br/>without nava_app"]
    A2 --> A4["04<br/>nava-directory"]
    A3 --> A5["05<br/>no Keycloak<br/>secrets"]
    A4 --> A5
    A5 --> A6["06<br/>drift check,<br/>new keys"]
    A6 --> A7["07, 08<br/>whole upgrade,<br/>kit, handbook"]
  end
  A7 --> A9["09<br/>next release"]
  A7 --> A10["10<br/>schedule, R6"]
  A10 --> G["TICK-1814<br/>go-live gate"]:::ext
  A7 --> N["S100, S101,<br/>S106"]:::ext
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P16A1-01 | TICK-1858 | `core-dev` | A1-11, upgrade step 0. Standalone PR into `main` | TICK-1776 |
| P16A1-02 | TICK-1859 | `postgres-dev` | A1-2: rights, policies with tenant states, slot guard, two tables, two roles, 300 connections | story start |
| P16A1-03 | TICK-1860 | `backend-dev` | A1-1 (database), A1-7 in part, A1-10: seven uses move off `nava_app` | 02 |
| P16A1-04 | TICK-1861 | `core-dev` | A1-4, A1-5, A1-8: the program, its limits, its network, its alerts | 02 |
| P16A1-05 | TICK-1862 | `core-dev` | A1-1 (Keycloak), A1-3, A1-6, A1-7: the switch; `manage-realm` and `nava-platform` go | 03, 04 |
| P16A1-06 | TICK-1863 | `core-dev` | A1-9: the drift check, `--record-idp`, new keys and registration tokens, deleting `nava-platform` | 05 |
| P16A1-07 | TICK-1864 | `qa` | Whole upgrade in order, both runbooks, kit, risk register | 06 |
| P16A1-08 | TICK-1865 | Technical Lead | Handbook | all of S95 |
| P16A1-09 | TICK-1866 | `postgres-dev` | Upgrade step 9. Standalone PR into `main` | S95 rolled out |
| P16A1-10 | TICK-1867 | Architecture squad, `Design spike` | R5, R6, and the timing of the check | S95 |

**Critical path:** S85, S104, then 02, 04, 05, 06, 07, 08. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 10 to 20 in all, plus reviews. P16A1-04 and 06 are the least certain. No dates and no gantt: the start depends on S85 and S104.

**Reviewers:** the Security & Multi-Tenancy Reviewer on every task; the Postgres & Data Modeling Specialist on 03 (02 and 09 are theirs, so the Principal Software Engineer reviews those); the Technical Architect on 04 to 07; the CTO signs off the isolation lists in 02.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-16A1-1** | **The token limit goes first, alone,** and brings step 0 of the upgrade with it: `realm-upgrade --check-token-lifetimes`. Without that check, an installation with longer tokens could lock everybody out with this one release. |
| **D-16A1-2** | **S95 waits for S104.** `nava-directory` must use its certificates and its connection function (A1-4), and both change `cmd/`, `config`, `compose.yaml` and the Keycloak adapter. The database half could start earlier. It doesn't, because it changes the same start-up files, and no customer is live. |
| **D-16A1-3** | **`nava-directory` gets its own binary and image,** as every service here has. Sharing an image with `nava-onboard` would put both programs' code into the container that is easiest to attack, and saves nothing. |
| **D-16A1-4** | **Two ways in parallel after 02:** the database half (03) and the new program (04), by two engineers. They meet in 05, the only task that changes what operators depend on. Until then the old Keycloak path works. |
| **D-16A1-5** | **Realm changes come in two steps, as in the upgrade:** 04 only adds, 05 removes. So every state between two merges works, and each `realm-upgrade` option is tested with the change it makes. |
| **D-16A1-6** | **The limits and their tests are one PR** (CI-A4 and CI-A5 in 04). Nothing calls the program before that PR is merged. |
| **D-16A1-7** | **Step 9 is outside the story,** because an old `nava-onboard` still needs the right during the upgrade. |
| **D-16A1-8** | **R5, R6 and the timing are one issue.** The schedule depends on how long the check takes, and what it should look at is the same design. The go-live gate TICK-1814 names it, so it can't be forgotten. |
| **D-16A1-9** | **Order after S104: S95, then S100, S101 and S106.** S95 closes a High risk. S100 was already placed behind it (D-29-3). |
| **D-16A1-10** | **No grooming meeting** (as D-27-8, D-29-9): three reviewers checked the design twice and the CTO ruled on it. Fresh readers checked the story and tasks 01, 02 and 04: no blocker, and the gaps they found are closed in the texts. 03, 05, 06 and 07 get that check just before the story starts. |

## Confirmed by the Solution Architect

The ADR left these open, or the code shows something it doesn't mention. Security reviews Q5 in erratum E1 (TICK-1869).

| # | Question | Answer |
|---|---|---|
| **Q1** | `reconcile-auditors` works on **active** tenants. `nava-directory` allows that call only while `provisioning`. Which credential does the job use (A1-7)? | Keycloak's administrator, typed in by the person who runs it, as for the drift check. No standing secret, and the limit in A1-5 stays as it is |
| **Q2** | The production realm file ships `nava-web` **without redirect addresses**; each installation adds its own. The check would always report them | The expected-items file lists the redirect addresses and web origins of our own clients too, not only those of host applications |
| **Q3** | Does the check cover the operators' realm? | No, only `nava`. Neither account of the old service has a right in `nava-operators` |
| **Q4** | The register has one rating, but A1 lowers it for each installation | The new texts go in with S95. Each says: High until step 8 has passed on that installation, Medium after. A new installation has no step 8: there it is High until its first drift check has passed. The kit's run isn't an installation |
| **Q5** | S64's delete job (TICK-1610) expects "the Keycloak client as in ADR-018". After S95 only `nava-directory` holds that secret, and the check reports any other account with admin rights | Keycloak's administrator, typed in on the operator host. No new account and no stored secret. The job signs in once before its first delete, and again when its Keycloak step starts |

**The gap the verdict found:** step 5 disables `nava-platform` but leaves it there with its admin rights, so the drift check could never pass. Step 6, part 1, now also deletes it, before the 5-minute wait. Step 5 still only disables it, so going back stays possible until then. Erratum E1 corrects the ADR and the runbook.

## Contracts between the tasks

1. **Rights, roles, tables** (02 builds; 03, 04 and 06 use): the ADR's section "Database" and RFC-056 §4. 02 changes nothing that the old code uses.
2. **`internal/directoryapi`** (04 builds; 05 uses): paths, bodies, codes and client in one package. The codes turn back into the Go errors of today.
3. **`tenant_idp_settings`** (02 builds; 03 writes version 1; 06 compares and adds versions): `settings` is what setup sent, without the client secret.
4. **`realm-upgrade` options:** `--check-token-lifetimes` (01), `--directory-account` (04), `--retire-manage-realm` (05), `--delete-platform-client`, `--replace-registration-tokens`, `--replace-realm-keys`, `--end-sessions` (06). 07 calls them in the runbook's order.
5. **`check-drift`** (06 builds; 07 and P16A1-10 use): exit codes 0, 1, 2, 3 and the expected-items file.

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `internal/identity/keycloak`, `internal/identitystack` | 01, 04, 05 | TICK-1776, S104, S20, S64, S101 |
| `tools/realm-upgrade`, `deploy/keycloak`, `deploy/compose/keycloak` | 01, 04, 05, 06 | TICK-1776, S104, S20 |
| `cmd/nava-onboard`, `internal/onboard`, `internal/server/operator*.go` | 03, 05 | S100, S101, S113, S64 |
| `internal/platform/config`, `compose.yaml`, `pgbouncer.ini` | 02 to 06 | S104, S106, S85, S72 |
| `internal/fieldindex/promote` | 03 | none open |
| `cmd/nava-directory`, `internal/directoryapi` (new) | 04, 05, 06 | nobody |
| Migrations, permission and isolation lists | 02, 09 | nearly every story; shared only as `branching-strategy.md` allows |

**So S95 is never open together with S20, S64, S100, S101, S106 or S113.** The Technical Lead compares the lists again before the story branch is created.

**Fit with ADR-029:** TICK-1776 merges first, and 04 keeps its scope and locks. The rights of S100 and S101 are on their own tables, and their code uses only `nava_onboard`, so there is nothing for S95 to undo or for them to bring back. If S101 is in `main` first, 03 tests a live support approval too (CI-A1).

## Upgrade

The runbook's steps 0 to 9, as corrected by erratum E1 (TICK-1869). Step 0 belongs to 01's release, steps 1 to 8 to S95's, step 9 to the next.

- **It interrupts customers:** one PostgreSQL restart (300 connections), two restarts of `nava-core`, and one new sign-in for everybody. No production installation exists.
- **After step 5,** going back to the old release needs `manage-realm` and `nava-platform` restored first. After step 6, part 1, `nava-platform` is deleted.
- **Not measured:** the memory effect of 300 connections. 02 recounts the connections, because S85 and others may add some; the limit is 297.

## Before the first production customer

| What | Owner | Where |
|---|---|---|
| Alerts reach two people | Technical Lead | S103 builds the mail; the names are in TICK-1814. S95 starts after S103's alerting, so A1-8's gap never exists |
| Scheduled drift check (R5) | Solution Architect | P16A1-10 |
| What the check can't see (R6) | Security & Multi-Tenancy Reviewer | P16A1-10 |
| Steps 0 to 8 done on that installation | Technical Lead | TICK-1814 |

**CPU slot:** only P16A1-10 needs one, to time the check on 20,000 users. It holds up no code. 06 counts the calls instead.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| The drift check on a schedule | Before the first production customer | Solution Architect |
| A second copy of `nava-directory` (R4: setup stops while it is down) | A second outage in a quarter | Technical Lead |
| ~~Integration accounts that operators register (R1)~~ **Removed before S95** by [PLAN-007-A3](plan-adr-007-a3.md) (TICK-1898). `nava-directory` never gets the two integration calls or the alert `IntegrationAccountBound` | — | Technical Lead |

**No isolation work is cut:** A1-2 is in 02, A1-5 in 04, A1-9 in 06.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-A1 | 03 |
| CI-A2 | 03 (database), 05 (Keycloak) |
| CI-A3 | 05 |
| CI-A4, A5, A9 | 04 |
| CI-A6 | 02 |
| CI-A7 | 03 (database), 05 (Keycloak) |
| CI-A8 | 07 |
| CI-A10 | 06 |
| CI-A11 | 01 |
| API scenarios of the ADR | 03 (403 and 401, promote and demote), 05 (503, repeats, integration), 01 (token limit) |

## Changes to issues that existed already

| Issue | Change |
|---|---|
| TICK-1731 (S95) | New text and acceptance points. The kit says openly that `nava-directory`'s secret can reset a password |
| TICK-1610 (S64, delete job) | Q5. It replaces "Keycloak admin client as ADR-018" in PLAN-022, contract C2 |
| TICK-1788 (S101, runbook "Remove an operator") | Restart `nava-directory` too |
| TICK-1814 (go-live gate) | The table "Before the first production customer" |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 02: own tenant and named states in every policy; 04: no call changes a live tenant's sign-in; CI-A1, A4, A6 |
| I2 tenant from a verified source | 01: long-lived tokens refused; 04: the operator's token is checked again, and the binding row isn't trusted |
| I3 least privilege | 02, 05: two database passwords and five Keycloak rights, each pinned by a test |
| I4 one write path | 02, 03: every change commits with its audit entry; `tenant_idp_settings` only grows |
| I5 one authorization layer, I8 contracts | 04: a versioned internal API. No public operation changes shape |
| I7 nothing twice | 03: keys in `operator_idempotency_keys`; 04, 05: a repeat finds what exists |
| I6, I9 | Not touched |
