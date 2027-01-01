---
type: plan
id: PLAN-031
title: Implementing ADR-031 and ADR-016-A2 (a customer without an administrator gets one again)
adr: "[[ADR-031-restore-an-administrator]] and [[ADR-016-A2-restores-through-nava-directory]] (ACCEPTED 2027-01-01, TICK-1790; PR #1663, `main` at `11ab0f10bb7`); RFC-064 sections 3, 6 and 10 are normative with them"
issue: TICK-1982
status: APPROVED (2027-01-01, PLAN VERDICT by the Solution Architect on TICK-1982, three corrections folded in)
date: 2027-01-01
owner: Technical Lead
---

# PLAN-031: giving a customer an administrator again

## Summary

**Decided: one story, S102 (TICK-1775), with seven tasks, after S95 and S100. The database rules come first, then three parts side by side.** Only the Stitch screens can start now.

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | P31-01, no story | TICK-1983 | The screens, designed | plan approved |
| 1 | **S102** | TICK-1775 | Two operators name one of the customer's people; the customer sees it, agrees or stops it; then that person is administrator | S95 (TICK-1731) and S100 (TICK-1773) in `main` |

**The one risk that matters most: the step from our database to Keycloak and back** (P31-04). The rules passed 28 trial cases on PostgreSQL, and the session call works on Keycloak, but the two never ran together, and no Go code exists. If the order is wrong, a person is administrator while no waiting period runs. So P31-04 tests a crash before and after every commit, and stalls of 8 days.

```mermaid
flowchart LR
  S95["S95<br/>nava-directory"]:::ext --> A2
  S100["S100<br/>support requests"]:::ext --> A2
  A1["01<br/>Stitch"] --> A6
  subgraph S102["S102"]
    A2["02<br/>table, trigger,<br/>waiting period"] --> A3["03<br/>file, confirm, stop<br/>by operators"]
    A2 --> A4["04<br/>group sync<br/>and Keycloak"]
    A2 --> A5["05<br/>notice, agree, stop,<br/>approvals wait"]
    A3 --> A6["06<br/>screens"]
    A5 --> A6
    A4 --> A7["07<br/>kit, runbook"]
    A6 --> A7
    A7 --> A8["08<br/>handbook"]
  end
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P31-01 | TICK-1983 | UX Design Lead | Notice with **I agree** and **Stop this**; operator screens; the "not before" message on approvals | none |
| P31-02 | TICK-1984 | `postgres-dev` | D1 to D3, D5 to D10, D12, D13, A2-2 to A2-4: `admin_restore`, moves, rights, hand-written policies, the waiting period on both approval tables | story start |
| P31-03 | TICK-1985 | `core-dev` | A2-1, A2-5, D3, D4: three calls in `nava-directory`, operator routes, alert | 02 |
| P31-04 | TICK-1986 | `core-dev` | D4, D7, D8, D12 and "The order in `nava-groupsync`"; CI-R13 | 02 |
| P31-05 | TICK-1987 | `backend-dev` | D5 to D7, D9, D11: `GET /me`, agree, stop, 409 `admin_restore_wait`, two-person rule | 02 |
| P31-06 | TICK-1988 | `frontend-dev` | Screens in both consoles | 01, 03, 05 |
| P31-07 | TICK-1989 | `qa` | Kit, runbook with the stuck restore, risk register | 04, 06 |
| P31-08 | TICK-1990 | Technical Lead | Handbook | all of S102 |

**Critical path:** S95, S100, then 02, 05 (or 03), 06, 07, 08. 04 runs beside it and is the least certain. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 9 to 18 in all, plus reviews. No dates and no gantt, because neither S95 nor S100 has started. **No step needs a CPU slot.**

**Reviewers:** the Security & Multi-Tenancy Reviewer on every PR of the story; the Postgres & Data Modeling Specialist writes 02, so the Principal Software Engineer reviews it, and reviews 04's transactions; the Technical Architect on 04; the UX Design Lead on 06. The CTO signs off the isolation lists in 02.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-31-1** | **One story.** No part can be tried alone: without the notice, an operator's request does nothing a customer can see, and without group sync nobody becomes administrator. |
| **D-31-2** | **All database rules are one PR (02),** waiting period included. From its merge on, the database refuses what the design forbids, whatever the later code does. It ships with CI-R1, R4, R8 and R12, on the real `support_grant` and `nava_directory`, each role on its own connection. |
| **D-31-3** | **S101 (support reads tickets) goes first if both can start.** It gives more customers more. The two are never open together. The notice is never shown to a support session: S102 builds that if S101 is in `main`, otherwise S101 does. |
| **D-31-4** | **Time in tests and in the kit is moved as database superuser,** with `session_replication_role = replica`, by moving a restore's dates back. The periods stay constants (D10), and no production code or setting can shorten them. |
| **D-31-5** | **`PlaceInvitee` is split, not copied** (04): one set of checks for invitations and restores. Invitations keep their behaviour and their tests. |
| **D-31-6** | **Expected refusals in `nava-directory` have their own codes** (03). S95 raises a critical alert for every `directory_refused`; an operator who confirms their own request isn't an attack. |
| **D-31-7** | **The runbook comes with the kit** (07), so that the step for a stuck restore is tried once on a real stack. |
| **D-31-8** | **No grooming meeting** (as D-29-9, D-16A1-10): three reviewers checked the design twice, and the CTO ruled on it. Fresh readers checked the story, 01, 02 and 04. They found one blocker, in 04 (what a failed Keycloak call undoes); it and the other gaps that change what is built are answered in the texts. 03, 05, 06 and 07 get that check before the story leaves `backlog`, because they build on code of S95 and S100 that doesn't exist yet. |
| **D-31-9** | **Priority medium,** as before. The owner can move it forward by raising S102; no task changes. |

## Confirmed by the Solution Architect

The ADR leaves these open, or the code shows something it doesn't mention. All seven are confirmed.

| # | Question | Answer |
|---|---|---|
| **Q1** | Which answers are missing from the ADR's table? | 409 `idempotency_key_reuse` for the same key with other content or from another operator, as in S100. 409 `tenant_not_active` also for confirm and an operator's stop, because A2-1 allows the calls for `active` tenants only. 409 `operator_profile_incomplete` also for confirm, because D4 needs the second operator's address. 422 is called `invalid_admin_restore`. After a suspension, an operator's stop waits until the tenant is active; nobody can be placed meanwhile |
| **Q2** | The waiting period covers "a request for wider access". Does it cover the request that switches the two-person rule off? | Yes: the trigger covers every kind of `access_change_request`, app keys (S91) included. The trial tested exactly that kind (T3) |
| **Q3** | `nava_app` can't read the operators' addresses, so `GET /me` can't know that a person uses one. | `can_agree` may then be true, and the click is refused with 403 `not_a_colleague` by the trigger. No new right |
| **Q4** | What if Keycloak answers only some session calls? | Nobody is placed in that cycle. D8 doesn't list this case; it follows "fails closed". What the cycle already closed stays closed. These calls also get 10 seconds together, like those in D12's step. The limit doesn't cover the database transaction |
| **Q5** | Who at the customer sees who stopped a restore? RFC-064 D10 says colleagues do, but the notice ends with the stop. | Only the customer's log and the operators' list say it. No extra notice |
| **Q6** | Two restores can count at once: a new one, beside one closed as `not_added` less than 7 days ago, or beside one whose person has been administrator for less than 7 days. The new one lists that person; the first doesn't. | An approver must be listed in both, so that person is still refused (CI-R8). The notice shows the unfinished one |
| **Q7** | `stopped_by_operator` is one column in the RFC. | Three, like the other two operators: issuer, subject, name |

## Contracts between the tasks

1. **Table, moves, refusal codes and the function `admin_restore_waits`:** TICK-1984. 05 uses the function for approvals and for the two-person rule, so both follow the same rule as the trigger.
2. **`AdminRestore`** in the OpenAPI file (03 builds, 06 uses): fields in TICK-1985.
3. **`admin_restore` in `GET /me`** (05 builds, 06 uses): fields in TICK-1987.
4. **Who writes what:** 03 `filed`, `open`, and an operator's stop; 05 the agreement and a person's stop; 04 everything else. The trigger refuses any other split.
5. **The test helper `dbtest.ShiftRestore`** (02 builds; 03, 04 and 05 use).

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `internal/groupsync`, `internal/identity/keycloak`, `deploy/keycloak`, `deploy/compose/keycloak` | 04 | S95, S20, S118 |
| `cmd/nava-directory`, `internal/directoryapi`, `rules/directory.yml` | 03 | S95 |
| `cmd/nava-onboard`, `internal/server/operator*.go`, `operator-console/src` | 03, 06 | S95, S100, S101, S64, S106, S118 |
| `internal/authz` (`twoperson.go`, `changerequest.go`), the approval of S100 in `internal/supportgrant` | 05 | S91, S101, S118 |
| `GetMe` in `internal/server/api.go` | 05: one call | any story that changes the sign-in checks |
| `console/src/shell`, `console/src/admin` | 06 | S100, S101, S118 and the other console stories |
| `internal/adminrestore` (new) | 05 | nobody |
| Migrations, permission, isolation and registration lists, API definitions | 02, 03, 05 | nearly every story; shared only as `branching-strategy.md` allows |

The Technical Lead compares the lists again before the story branch is created. S91 and S102: whichever is second makes the check for app keys use the two-person condition of D11. S64 (removing a customer) and S102: whichever is second lists the table for export and deletion.

## Upgrade

Migrations, then `nava-directory`, `nava-core` and `nava-groupsync`, then `nava-onboard`. No restore can exist before `nava-onboard` and `nava-directory` are new, so the older versions of the others meet none. **After a rollback of `nava-groupsync` nobody is placed,** and a working administrator no longer stops a restore by signing in; the notice's end is checked again when it is back. Waiting approvals need no change.

**Before a rollback of `nava-core`, operators stop every `filed` or `open` restore.** The notice, **I agree** and **Stop this** disappear with the old version, but the notice period runs on, and without a colleague the person could be placed although nobody could see it. For a restore that is already `placed`, the database still makes approvals wait, but the two-person condition (D11) is off until `nava-core` is back. The runbook (07) says so too.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Email to a customer's staff about the notice (R-1, R-2) | The first mail to a tenant's staff ships | Security & Multi-Tenancy Reviewer |
| Closing a stuck restore in code (R-11) | A second stuck restore | Technical Lead |
| A command in `nava-operator` for restores | An operator can't use the web console | Technical Lead |
| Removing the gone administrator; a broken company sign-in; suspended tenants | The ADR leaves them out; the first case | Solution Architect |

No isolation, consent or audit work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-R1, CI-R12 | 02 |
| CI-R2 | 03 |
| CI-R3 | 02 (database), 03 (routes) |
| CI-R4 | 02 |
| CI-R5, CI-R7 | 02 (database), 04 |
| CI-R6, CI-R9, CI-R13 | 04 |
| CI-R8 | 02 (database), 05 (API) |
| CI-R10 | 05 |
| CI-R11 | 03 (operators), 05 (tenant) |
| CI-A4 / CI-A6 (ADR-016-A2) | 03 / 02 |

## Carried from TICK-1982

| Condition | Where |
|---|---|
| After S95 and S100; S95 doesn't grow | Story's `Depends on:` |
| D6, D8, D9, A2-4 not cut, tests with the code | 02, D-31-2 |
| Again on the real `support_grant` and `nava_directory`; Keycloak and the database together | 02; 04, 07 |
| D11: only the check at publishing uses the new condition | 05 |
| Runbook for a stuck restore | 07 |
| TICK-1775's criteria updated | Done: 7 criteria. The old number 4 is now 4 and 5, and covers a listed administrator who is gone |
| Reviews | "Reviewers" above |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 02: forced row security, one policy per role, own tenant only; 04: tests with two tenants |
| I2 tenant from a verified source | 03: after the operator's token check; 05: from the caller's token |
| I3 least privilege | 02: rights by column; `nava_directory` writes only restores and their log entries |
| I4 a write commits with its audit entry | 02 (commit check on both logs), 03, 04, 05 |
| I5 one authorization layer | 05: the same function for the trigger, approvals and the two-person rule |
| I7 nothing twice | 03, 05: a repeat finds the row; 04: every step can be repeated |
| I8 contracts | 03, 05: OpenAPI; no route is open to host applications |
| I6, I9 | Not touched |
