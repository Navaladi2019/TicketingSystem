---
type: plan
id: PLAN-033
title: Implementing ADR-033 (files on tickets)
adr: "[[ADR-033-ticket-attachments]] (ACCEPTED 2027-01-01, TICK-1998; PR #1677); RFC-067 final text is normative with it"
issue: TICK-2015
status: APPROVED (2027-01-01, PLAN VERDICT by the Solution Architect on TICK-2015, six corrections folded into the tasks)
date: 2027-01-01
owner: Technical Lead
---

# PLAN-033: files on tickets

## Summary

**Decided: three stories, one after the other, and one task in S64 (removing a customer).** The screens and the speed test SP-F2 wait for nothing and start when this plan is approved. The stories wait for S40, the first AI feature, because the owner put AI first and both need the same people.

| Order | Work | Issue | What people get | Starts after |
|---|---|---|---|---|
| 0 | P33-01, no story | TICK-2020 | The screens, designed | plan approved |
| 0 | **SP-F2** (P33-02), `Design spike` | TICK-2021 | We know whether 32 transfers at once slow down creating tickets | plan approved; the full run needs the owner's CPU slot |
| 1 | **S122** | TICK-2017 | A file store, and a command that proves it is safe to use, for our store or a client's own | S40; no open story that changes `compose.yaml` |
| 2 | **S123** | TICK-2018 | Staff attach files; each is checked for viruses first | S122 in `main`; its content routes also need SP-F2 **passed** |
| 3 | **S124** | TICK-2019 | Customers attach files on the support page and in the widget | S123 in `main` |
| with S64 | P33-20 | TICK-2039 | Removing a customer removes its files, with proof | S123 in `main`, and S64's export and delete job |

**The one risk that matters most: a file reaching someone who may not know it exists.** Lists, counts, limits, errors, timing of cleanup and a broken store can each reveal it. So the database refuses it first (P33-07), one function decides visibility for every operation (P33-10), each block is checked before it is sent (P33-11), and outside users are let in only in a story of its own (S124), after staff have used it.

```mermaid
flowchart LR
  S40["S40<br/>first AI feature"]:::ext --> A3
  A1["01<br/>Stitch"]
  A2["02<br/>SP-F2"]:::spike
  subgraph S122["S122 file store"]
    A3["03<br/>store, keys"] --> A4["04<br/>port, check"] --> A5["05, 06<br/>kit, handbook"]
  end
  subgraph S123["S123 staff"]
    A7["07<br/>tables"] --> A9["09<br/>scan workflow"]
    A8["08<br/>scanner"] --> A9
    A7 --> A10["10<br/>reserve, list,<br/>delete, settings"]
    A7 --> A12["12<br/>cleanup"]
    A9 --> A11["11<br/>upload, download"]
    A10 --> A11
    A11 --> A13["13<br/>console"]
    A13 --> A14["14, 15<br/>kit, handbook"]
    A12 --> A14
  end
  subgraph S124["S124 customers"]
    A16["16<br/>open the routes"] --> A17["17<br/>portal, widget"] --> A18["18, 19<br/>kit, handbook"]
  end
  A5 --> A7
  A5 --> A8
  A2 --> A11
  A1 --> A13
  A1 --> A17
  A14 --> A16
  A14 --> A20["20<br/>files in S64"]
  S64["S64<br/>export, delete job"]:::ext --> A20
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
  classDef spike fill:#fff3cd,stroke:#b58900,color:#222
```

## Tasks

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P33-01 | TICK-2020 | — | UX Design Lead | Console, portal and widget screens, every state | none |
| P33-02 | TICK-2021 | — | `postgres-dev`, `Design spike` | SP-F2 | none; CPU slot |
| P33-03 | TICK-2022 | S122 | `core-dev` | Versity in the stack, `nava-files init`, four keys, policy template | story start |
| P33-04 | TICK-2023 | S122 | `core-dev` | `files.Store`, `s3store`, the suite ST-1 to ST-7, `nava-files check`, the gate | 03 |
| P33-05 | TICK-2024 | S122 | `qa` | Kit, and the guide for an owner's own store | 04 |
| P33-06 | TICK-2025 | S122 | Technical Lead | Handbook | all of S122 |
| P33-07 | TICK-2026 | S123 | `postgres-dev` | Three tables, rights, purge policies, limits, `legal_hold` | story start; TICK-2040 |
| P33-08 | TICK-2027 | S123 | `core-dev` | ClamAV, opening archives | story start |
| P33-09 | TICK-2028 | S123 | `core-dev` | `nava.file_scan` | 07, 08 |
| P33-10 | TICK-2029 | S123 | `backend-dev` | Reserve, list, delete, settings, limits | 07 |
| P33-11 | TICK-2030 | S123 | `backend-dev` | Upload and download | 09, 10, **02 passed** |
| P33-12 | TICK-2031 | S123 | `core-dev` | Cleanup, `reconcile` | 07 |
| P33-13 | TICK-2032 | S123 | `frontend-dev` | Console | 01, 10, 11 |
| P33-14 | TICK-2033 | S123 | `qa` | Kit, runbook | 09, 12, 13 |
| P33-15 | TICK-2034 | S123 | Technical Lead | Handbook | all of S123 |
| P33-16 | TICK-2035 | S124 | `backend-dev` | The five operations for outside users | S123 |
| P33-17 | TICK-2036 | S124 | `frontend-dev` | Portal and widget | 01, 16 |
| P33-18 | TICK-2037 | S124 | `qa` | Kit | 17 |
| P33-19 | TICK-2038 | S124 | Technical Lead | Handbook | all of S124 |
| P33-20 | TICK-2039 | S64 | `core-dev` | Files in export, deletion and proof | 07, 12; TICK-1608, TICK-1610 |

**S123 has nine tasks,** one more than usual: upload and download are apart from the other routes only because they wait for SP-F2, and nothing else should.

**Critical path:** S40, 03, 04, 05, 06, then 07, 09, 11, 13, 14, 15, then S124. SP-F2 is not on it if the slot comes before P33-10 is done. **Size, a guess from tasks of similar shape:** 1 to 3 agent runs per task, 25 to 45 in all, plus reviews. The widest are 04, 10 and 11. No dates and no gantt, because S40 hasn't started.

**Reviewers:** the Security & Multi-Tenancy Reviewer on 03, 04, 07 to 14, 16 to 18 and 20; the Postgres & Data Modeling Specialist on 10, 12 and 20; the Technical Architect on 02, 03, 04, 08 and 09; the UX Design Lead on 13 and 17. The CTO signs off the isolation lists in 07.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-33-1** | **Three stories.** Each can be tried alone: an operator checks a store, staff attach files, customers attach files. Customers come last, because every mistake about internal files would show there. The limits are built for both groups in S123; S124 opens the routes and proves it over HTTP. |
| **D-33-2** | **SP-F2 starts first and waits for nothing.** It uses throwaway routes, tables and store client, so it needs neither S122 nor S123. Both deployments (one process, two processes) are built before the slot, so a fail and its fix are measured in the same slot. Only P33-11 waits for it, and only a **pass** releases P33-11. |
| **D-33-3** | **The store check comes before the switch.** `nava-files check` ships with the store, in S122. Without a `passed` record an administrator can't switch files on (501), for Versity and for a client's own store alike. New uploads are refused too, as the ADR says. |
| **D-33-4** | **No tenant with files may be removed before P33-20 is merged.** (1) Today nothing can remove a tenant. (2) P33-20 is a task of S64, and S64's kit removes a tenant that has files, so S64 can't be accepted without it if S123 is in `main`. (3) If S64 reaches `main` first, P33-07 makes its delete job refuse a tenant with a row in any of the three tables, and P33-20 moves to S123. Whichever is second carries the work; there is no state in which a removal skips files. |
| **D-33-5** | **AI first** (TICK-2003). The stories need the Principal and the Senior Software Engineer, who work on S38, S40 and S91. P33-01 and P33-02 need neither. |
| **D-33-6** | **Never open beside certain stories:** S122 beside S104 or S106 (`compose.yaml`); S123 beside S40, S81 or S82 (`cmd/nava-worker`, `temporal-server/authz`); S124 beside S72, S74, S119 or S120 (ticket screens in the portal). |
| **D-33-7** | **Checks by fresh readers instead of a grooming meeting** (as D-31-8): three reviewers went through the design twice, and the CTO ruled on it. Fresh readers checked the three stories and tasks 02 to 04, 07 to 12, 16 and 20; all but 16 were read again after the first fixes. They found four blockers and two gaps around the legal hold and tenant removal. All are answered in the task texts, which weren't read a third time; the ones that touch the design are below. 05, 13, 14, 17 and 18 get that check before their story leaves `backlog`. |

## Confirmed by the Solution Architect

The ADR or RFC leaves these open, or the check of the plan found a gap. **Q1 to Q4 touch isolation or the legal hold.** All ten are confirmed, with the additions below the table.

| # | Question | Answer |
|---|---|---|
| **Q1** | RFC §3 says every purge policy requires a tenant without a hold. If that also covers reading `file_objects`, `reconcile` sees no rows for a held tenant and could take its files for files without a row, **and delete evidence**. | The hold limits what purge may change and delete, not what it may read. `reconcile` reads hold and state again before every batch (P33-07, 12) |
| **Q2** | Cleanup deletes an unfinished upload after its day, but not under a hold. The next day `PUT` to the old id would be 404 without a hold and 409 with one, **which reveals the hold**. | Once it is expired and its UTC day is over, always 404 (P33-11) |
| **Q3** | The same for "uploads per person and hour": around midnight cleanup changes that count, but not under a hold. | Count the last hour within the current UTC day (P33-10) |
| **Q4** | `reconcile` must tell `closing`, `deleting` and `deleted` from "no row", but ADR-022's D-22-17 hides closed tenants from purge. | Purge may read `id`, `state` and `legal_hold` of every tenant, nothing else (P33-07) |
| **Q5** | What may be done while the tenant's own switch is off? The ADR's 501 "when switched off" reads as if it covered it. | 501 is for the installation. Tenant's switch off: `POST` and `PUT` are 422 `attachments_not_enabled`; files already there can be listed, downloaded and deleted |
| **Q6** | Does `PUT` also answer 501 without a passed check, or when the owner switched uploads off? RFC D17 names only `POST`. | Yes. Otherwise a late `PUT` writes to the old store during a move |
| **Q7** | Which failures of `PUT` give a new id? RFC §3 says it only for a dropped browser. | All failures after the attempt is claimed: the same rule, charged again. Refused before the claim: nothing changes |
| **Q8** | How does the bucket carry the environment label (RFC §6), when purge may list only `t/`? | In its name, `…-<label>`; programs compare it with their own setting |
| **Q9** | Which reason has an encrypted ZIP entry? RFC §4.3 says `archive_rejected`, and also that the person sees "Password-protected files can't be checked". | `encrypted` |
| **Q10** | The admin's switch without a passed check: the ADR closes only uploads. | 501, as the plan's order asks (D-33-3) |

**Added with the verdict:**

- **Q1:** cleanup's own queries leave out held and closed tenants, or 1,000 held rows would stop it for everyone. `reconcile` confirms that its read policy exists before it deletes, because a missing policy looks like "no rows". Purge reads only `tenant_id`, `id`, `state` and `expires_at` of `file_objects` (P33-07, 12; TICK-1605).
- **Q3:** around midnight someone can reserve up to twice the hourly number. Accepted: the daily limit still caps the bytes.
- **Q6:** `PUT` answers in a fixed order, and an attached file is 200 also when uploads are off (P33-11).
- **Q7:** access lost during the upload, and an expired reservation, end the upload without a new id (P33-11).
- **Q8:** the label is the value of `NAVA_ENV`.
- **Q10:** while the store is unreachable, switching on is 503, not 501 (P33-10).
- **Changing the store:** wait 11 minutes after uploads are off before copying (P33-05).

The erratum [ADR-033-E1](../adr/ADR-033-E1-what-the-plan-check-settled.md) (ACCEPTED 2027-01-02, TICK-2040) records these and wins where it differs: `reconcile` checks what its read policy says, not only that it exists; `nava-purge uploads-idle` replaces the wait of 11 minutes; an upload ends after 10 attempts or its UTC day. P33-07 waits for it; P33-01, SP-F2 and S122 don't.

## Contracts between the tasks

1. **`files.Store` and `files.Gate`:** TICK-2023. 09 to 12 and 20 use them.
2. **Table, rights, settings and limit columns:** RFC §3, with the names in TICK-2026.
3. **`scan.Scanner` and the reasons:** TICK-2027.
4. **`outbox.EnqueueFileScan`:** TICK-2028; 11 calls it.
5. **Answers of the API:** TICK-2029; 11, 13 and 17 use them.
6. **Who writes what:** 10 reservations and deletes; 11 attempts and attachments; 09 scan results; 12 `doomed` and the removal of rows.

## Files, and who else changes them

| Files | Task | Also |
|---|---|---|
| `compose.yaml`, `deploy/compose` | 03, 08 | S104, S106, S95 |
| `cmd/nava-files`, `internal/files` (new) | 03, 04, 08 | nobody |
| `internal/attachments`, `internal/filescan` (new) | 09, 10, 11 | nobody |
| `cmd/nava-worker`, `temporal-server/authz` | 09 | S38, S40, S81, S82, S97 |
| `internal/purge`, `cmd/nava-purge` | 12 | S64 (policies) |
| `internal/platform/apihttp`, `internal/platform/idempotency` | 11 | S64 (request limits) |
| `internal/tenantlimits`, `internal/server/operator_limits.go` | 10 | S95 |
| `console/src/workspace/ticket`, `console/src/admin` | 13, 17 | S74 and the other console stories |
| `portal/src/screens/Ticket.tsx`, `widget/src/v2` | 17 | S72, S74, S119, S120 |
| `cmd/nava-offboard`, `internal/offboard` | 20 | S64 |
| Migrations, permission, isolation and registration lists, API definitions | 07, 09, 10, 11, 16 | nearly every story; shared only as `branching-strategy.md` allows |

The Technical Lead compares the lists again before each story branch is created.

**Impact on existing code, checked at `27555816b9` (TICK-2003 asks for it):** no work is added to saving a ticket, and no workflow step type is new. Two shared body readers change (11), which every route passes through, so 11 is reviewed by the Principal Software Engineer as well. `comments` gets one more unique index.

## Upgrade and rollback

Order of the first release with S123: migrations, store and scanner (signatures downloaded), `temporal-server`, `nava-worker`, `nava-purge`, `nava-core`, then the switch per tenant. Existing tickets start with no files.

**Rollback:** switch uploads off and go back to the older programs; files stay stored. An older `nava-purge` doesn't clean files, so expired ones wait until the new one is back. Migrations roll forward only.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Stores that don't speak S3; a store per tenant; files from email; searching inside files | In `docs/future-enhancements/README.md` | Solution Architect |
| Trying a second store **product** in our tests (S122 uses a second Versity) | The first client with its own store (R17) | Technical Lead |
| Backups of the store (R8) | TICK-1732, before the first production tenant | Technical Lead |
| A power cut with `--fsync` | The first lost or returned file | Technical Architect |
| Moving a tenant's files between pods (ADR-021) | Moves are planned | Solution Architect |

No isolation, audit, legal hold or idempotency work is cut.

## Where each acceptance test is

| Test | Task | Test | Task |
|---|---|---|---|
| CI-1 | 10, 11, 14, 16 | CI-16, CI-17, CI-22 | 11 |
| CI-2 | 10, 16 | CI-18 | 09 |
| CI-3 | 11, 16 | CI-19 | 10 (staff), 16 |
| CI-4 | 08, 09 | CI-20 | 16 |
| CI-5 | 08, 09 | CI-21 | 10, 11 |
| CI-6 | 11, 12 | CI-23 | 10 |
| CI-7 | 09, 10, 11 | CI-24 | 12, 20 |
| CI-8, CI-9, CI-11, CI-26 | 10 | CI-25 | 07, 11, 12 |
| CI-10, CI-27 | 07 | CI-28 | 10, 11 (functions), 16 (HTTP) |
| CI-12 | 07, 10, 12, 16 | CI-29 | 08 |
| CI-13 | 20 | CI-14 | 03, 04, 11, 20 |
| CI-15 | 11 | | |

## Carried from TICK-2015

| Condition | Where |
|---|---|
| SP-F2 is its own issue with the label; the content routes depend on it | TICK-2021; TICK-2030 `Depends on:` |
| Ask for the slot early | The owner is told on TICK-2021 now; the request follows when the harness is reviewed |
| No tenant with files may be removed before the removal step | D-33-4; TICK-2039, TICK-2026, TICK-1481, TICK-1610, TICK-1611 |
| The store check before the switch, for both kinds of store | D-33-3; TICK-2023, TICK-2029; S123's first acceptance point |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | 07: forced row security, tenant in every key; 04: object names and listings; 11: blocks checked before sending; 20: only the tenant's own prefix |
| I2 tenant from a verified source | 10, 11: from the caller's token; 12: from the row; 20: from the operator |
| I3 least privilege | 03: four narrow store keys; 07: rights by column, no new database role |
| I4 a write commits with its audit entry | 09, 10, 11 |
| I5 one authorization layer | 10: `AddComment`'s and the comment list's checks, reused |
| I6 only the relay starts workflows | 09 |
| I7 nothing twice | 09, 10, 11, 12, 20: each has a test that repeats or kills it |
| I8 contracts | 10, 11: OpenAPI; apps and AI have no route |
| I9 | Not touched: no event |
