---
type: plan
id: PLAN-030
title: Implementing ADR-030 (notifications as a separate product) and ADR-022-A2 (removing a tenant reaches it)
adr: "[[ADR-030-notification-product]] and [[ADR-022-A2-delete-in-the-notification-product]] (both ACCEPTED 2026-12-26, TICK-478; PR #1482)"
issue: TICK-1791
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1791, seven edits folded in)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-030: the notification product

## Summary

**Seven stories: four build the product up to release 1.0, then three connect the ticket platform.** The four product stories are about 21 tasks, plus the speed test and a design task. The first platform story is 5 tasks. The last two are guesses of 5 to 6 and 4 to 5 tasks.

| Order | Story | Issue | What people get | Starts after |
|---|---|---|---|---|
| 1 | **S109** | TICK-1817 | Install the service; register an application and its customers | This plan's approval; a free InstaBox machine |
| 2 | **SP-1**, the speed test | TICK-1830 | We know whether PostgreSQL alone is fast enough | S109's tables and encryption; the owner's go-ahead |
| 3 | **S110** | TICK-1818 | One email per person, never twice; one-time codes | S109's API; its scheduler also needs SP-1 |
| 4 | **S111** | TICK-1819 | An inbox on any application's pages, and muting | S110's handover |
| 5 | **S112** | TICK-1820 | Deletes, key change, example application, **release 1.0** | S110, S111 |
| 6 | **S113** | TICK-1821 | The platform's customer emails go through the product; removing a customer reaches it | S112, S73, S64 |
| 7 | **S114**, **S115** | TICK-1822, TICK-1823 | Staff see notices in the console; administrators change the texts | S113; S114 also needs three open points |

**The one risk that matters most: SP-1 can reopen the design.** If both ways miss a mark at 1,000 tenants, the scheduler is designed again. So SP-1 runs as soon as the tables and the encryption exist, and nothing of the scheduler is written before it.

**The narrowest point is InstaBox.** Its current plan allows one machine at a time, and each run may last 120 minutes. Agents can write code in parallel, but their test runs queue.

**It doesn't delay Milestone 1.** The four product stories change nothing in the ticket platform's code. The platform's stories come after S73 and S64.

```mermaid
flowchart LR
  subgraph S109["S109 install, register"]
    P1["P30-01<br/>repository,<br/>one test command"] --> P2["P30-02<br/>all tables, roles"]
    P1 --> P3["P30-03<br/>encryption"]
    P2 --> P3
    P2 --> P4["P30-04<br/>API"]
    P3 --> P4
    P4 --> P5["P30-05, 06<br/>kit, handbook"]
  end
  P2 --> SP["P30-07<br/>SP-1 speed test"]:::spike
  P3 --> SP
  subgraph S110["S110 one email"]
    P8["P30-08<br/>handover"]
    P9["P30-09<br/>mail adapter"]
    P10["P30-10<br/>scheduler"]
    P11["P30-11<br/>secret topics"]
    P12["P30-12, 13<br/>kit, handbook"]
    P8 --> P10
    P9 --> P10
    P10 --> P11 --> P12
  end
  P4 --> P8
  P1 --> P9
  SP --> P10
  subgraph S111["S111 inbox"]
    P14["P30-14<br/>inbox API"] --> P15["P30-15<br/>component"] --> P17["P30-17, 18<br/>kit, handbook"]
    P16["P30-16<br/>Stitch"] --> P15
  end
  P8 --> P14
  P10 --> P14
  subgraph S112["S112 release 1.0"]
    P19["P30-19<br/>deletes"] --> P20["P30-20<br/>key change"] --> P21["P30-21<br/>example, release"] --> P22["P30-22, 23<br/>kit, handbook"]
  end
  S110 --> S112
  S111 --> S112
  S112 --> S113["S113 platform<br/>P30-24 to 28"]
  S73["S73, S64"]:::ext --> S113
  S113 --> S114["S114 console"]
  S113 --> S115["S115 texts"]
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
  classDef spike fill:#fff3cd,stroke:#b58900,color:#222
```

## Tasks

| Task | Issue | Story | Role | What | Depends on |
|---|---|---|---|---|---|
| P30-01 | TICK-1824 | S109 | `core-dev` | Repository, `make check`, the merge rule; can InstaBox run it all? | InstaBox |
| P30-02 | TICK-1825 | S109 | `postgres-dev` | All tables of the first release, seven roles, tests that keep tenants apart | P30-01, ADR-030-E1 (TICK-1834) |
| P30-03 | TICK-1826 | S109 | `core-dev` | Encryption, `notify key new` and `key add` | P30-01, P30-02 |
| P30-04 | TICK-1827 | S109 | `backend-dev` | Keys and scopes; tenants, people, topics, texts | P30-02, P30-03 |
| P30-05, 06 | TICK-1828, 1829 | S109 | `qa`, Technical Lead | Kit, handbook | all of S109 |
| P30-07 | TICK-1830 | — | `postgres-dev`, `Design spike` | SP-1 | P30-02, P30-03; go-ahead |
| P30-08 | later | S110 | `backend-dev` | Handover of events, repeats, state per person; a cap on sends per application (429) | P30-04 |
| P30-09 | TICK-1831 | S110 | `backend-dev` | Mail adapter and its test suite | P30-01 |
| P30-10 | later | S110 | `core-dev` | Scheduler, worker, delay, expiry, alerts | P30-07, 08, 09 |
| P30-11 | later | S110 | `core-dev` | Secret topics | P30-10 |
| P30-12, 13 | later | S110 | `qa`, Technical Lead | Kit, handbook | all of S110 |
| P30-14 | later | S111 | `backend-dev` | Browser tokens, inbox, preferences | P30-08, P30-10 |
| P30-15 | later | S111 | `frontend-dev` | React component | P30-14, P30-16 |
| P30-16 | TICK-1832 | S111 | UX Design Lead | Stitch screens | none |
| P30-17, 18 | later | S111 | `qa`, Technical Lead | Kit, handbook | all of S111 |
| P30-19 | later | S112 | `core-dev` | Three deletes, retention, `notify after-restore` | S110, S111 |
| P30-20 | later | S112 | `core-dev` | `notify rekey` | P30-19 |
| P30-21 | later | S112 | `backend-dev` | Example host, install package, guides, release 1.0.0 | P30-19, P30-20 |
| P30-22, 23 | later | S112 | `qa`, Technical Lead | Kit, handbook | all of S112 |
| P30-24 | later | S113 | `core-dev` | Saved connection, key files, generated client | S112, S73, S64 |
| P30-25 | later | S113 | `core-dev` | Removal step 2b, `product-delete`, restore guide | P30-24 |
| P30-26 | later | S113 | `backend-dev` | Registration, suspension passed on, the switch to version 2 | P30-24, P30-25 |
| P30-27, 28 | later | S113 | `qa`, Technical Lead | Kit, handbook | all of S113 |

**Critical path to release 1.0:** P30-01, 02, 03, 07 (SP-1), 10, 14, 15, 17, 18, then P30-19 to 23. SP-1 and P30-10 are the least certain. No dates: the start waits for InstaBox, and SP-1 for its go-ahead.

**What can run in parallel**

| While this runs | This can run too |
|---|---|
| P30-01 | P30-16 (design, needs no test machine) |
| P30-02 | P30-09, and the first half of P30-03 |
| SP-1 | P30-04, P30-08, P30-09. Not their test runs while SP-1 measures: it needs the one machine for itself |
| P30-10 | The inbox part of P30-14 |
| S114 | S115 |

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-30-1** | **SP-1 is an issue of its own and blocks P30-10 only,** not all of S110. The mail adapter doesn't depend on its result. The handover does only if the small table wins: then P30-10 adds the update of `next_due_at` to it, and Security reviews the new table's policies and grants. Its harness is written and tried with 1% of the data first. Then the issue is set to `blocked` and asks the owner. |
| **D-30-2** | **The merge rule.** `make check` prints the commit, whether the tree was clean, and the result. The PR shows those lines, and the whole log is on the issue. The reviewer compares the commit with the PR's newest one and checks that the branch contains the current `main`. The merge names that commit (`--match-head-commit`), so a later push can't slip in. |
| **D-30-3** | **No story branches in the product's repository.** Each task's PR goes straight into `main` after a full test run. Nothing is released before S112, so an unfinished story in `main` reaches nobody, and one test run per task is enough. Stories are accepted on `main`: the acceptance comment names the story's first and last commit, and that range is reviewed as a whole. No release tag before S112. The platform keeps its story branches. |
| **D-30-4** | **All tables are built in P30-02,** also those of later stories, because SP-1 must run with the real roles and policies. Later tasks change them with their own migrations. |
| **D-30-5** | **Issues for later tasks are written when they are close.** SP-1 and the InstaBox findings will change them. The list above is the scope, and nothing leaves it without an entry under "The cut". |
| **D-30-6** | **Who adds a key's row to `encryption_key`: `notify_rekey`,** through `notify key add <id>`. That role already works with the key, only on the operator's host. No running service can add, change or remove a key. A deleted id is kept in a list and refused for ever. Security reviews the grant in P30-02. |
| **D-30-7** | **Commands.** Product: `notify serve`, `work`, `migrate`, `key new`, `key add <id>`, `app create`, `app key new`, `app key revoke --app <id> <key id>`, `rekey [--finish]`, `after-restore`. Platform: `nava-db connect-notifications --url … --app-id …` saves the connection, because `nava-db` is run by an operator and is no running service, as A2-4 asks. `nava-onboard register-notification-tenants` registers the tenants that exist, because `nava-onboard` holds the `manage` key and may list tenants. |
| **D-30-8** | **Alerts go to whoever runs the installation.** The product has a metric for each alert and one log line with a fixed code, and ships a rule file for Prometheus. It never mails its own alerts, because they often mean that mail is down. **For our installation** the rules load into the platform's monitoring, so they reach the two people of [[ADR-027-encrypted-connections-and-outage-alert]] D7, through its mailbox. Who they are is ADR-027's open question O3 (TICK-1814). |
| **D-30-9** | **In S113, the removal step comes before the first handover** (P30-25 before P30-26), as ADR-022-A2 demands. The transaction that writes a notice's outbox row reads the connection row: with it version 2 (the product sends), without it version 1 (the platform sends). `nava-onboard` passes on each suspension and reactivation until the product has the tenant's current state. |
| **D-30-10** | **Epic 19 (TICK-22) is now the platform's side only:** S113 to S115. The product has an epic of its own, TICK-1816. |
| **D-30-11** | **TLS for ordinary mail:** required and verified by default. An operator can switch it off only for a mail server on the same machine: `serve` and `work` refuse to start unless its address is loopback. Then no password may be set, and secrets are never sent. No setting accepts a certificate that can't be verified. |
| **D-30-12** | **Handbook:** each product story gets a short page in this repository's handbook. The install and host guides live in the product's repository. |
| **D-30-13** | **No grooming meeting** (as D-23-14, D-24-11, D-25-9): three reviewers checked the design twice. Fresh readers checked all seven stories and eight first tasks. They found four blockers: three are answered in the texts, and the fourth is S114's missing list of events, which blocks its release. |

### The alerts

| Alert | Means | Task |
|---|---|---|
| `NotifyWorkStopped` | No round of the scheduler for 5 minutes | P30-10 |
| `NotifyMailRefusesUs` | The mail server refuses our connection or sign-in (5xx before `MAIL`), or its certificate can't be verified | P30-10 |
| `NotifyUnknownSends` | More than 1 in 10,000 mails with an unknown result (NR2) | P30-10 |
| `NotifyKeyMissing` | A value under a key that this program doesn't have | P30-10 |
| `NotifyValueDamaged` | A value doesn't open under its own key | P30-10 |
| `NotifySecretLeftOver` | A secret found 15 minutes after its expiry | P30-11 |

The 5 minutes are a guess. All are critical except `NotifyUnknownSends`.

## Confirmed by the Solution Architect

ADR-030-E1 (TICK-1834) puts these answers into the ADR. P30-02 waits for it, because the tasks say that the ADR wins over their text.

| # | Question | Answer |
|---|---|---|
| **C1** | Which role creates an application and its keys? RFC section 4a gives `notify_owner` to `migrate` only | `notify_owner`, through the operator commands `notify app …` on the operator's host only. One log line, ids only, when a key is created or revoked |
| **C2** | A text for all tenants of an application? ADR-030 has only one per tenant | Yes: `PUT /topics/{key}/template`, scope `template`. A tenant's own text wins. **Two tables,** so that a tenant's own texts have the tenant in every key and policy |
| **C3** | What does "two keys valid at once" count? | Two for the same application, set of scopes and tenant limit |
| **C4** | May `notify_rekey` add a key's row and keep the list of retired ids? | Yes, if Security confirms both grants in P30-02's PR |
| **C5** | Where do an entry's link and a topic's readable name come from? | `link` is a reserved value in the person's entry: `https` or relative, else 422 at handover, stored encrypted. The name is plain text in the template, per language, without inserted values |

## Contracts between the tasks

1. **`make check`** (P30-01 builds; every PR uses it): first and last line as in TICK-1824.
2. **Database context** (P30-02 builds; all others use it): which setting each role needs. A missing one is an error.
3. **`internal/seal`** (P30-03 builds; 04, 07, 08, 10, 11, 14, 20 use it): `Seal`, `Open`, `Place`, three kinds of error.
4. **`channel.Adapter`** (P30-09 builds, 10 uses): four results, and `beforeCommit` directly before the message is ended.
5. **`internal/scheduler/queries.sql`** (P30-07 writes, 10 uses): what was measured is what is built.
6. **`api/openapi.yaml`** (P30-04 starts; 08, 14, 19 extend). The platform's client is generated from release 1.0's file.

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| Everything in NotificationSystem | S109 to S112 | nobody |
| `db/migrations`, `db/grants.yaml`, `cmd/nava-db` | S113 | nearly every story |
| `cmd/nava-offboard`, `internal/offboard` | S113 | S64 |
| `cmd/nava-onboard`, `internal/onboard` | S113 | S95 |
| `internal/notify`, `internal/mail`, `internal/outbox` | S113 | S73 |
| `console/src` | S114, S115 | S74, S87, S88, S92 and others |

S110 and S111 may be open together. They share `api/openapi.yaml` and the worker's check before sending; P30-14 changes that check only after P30-10 is merged.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| **Removing the platform's old mail code for notices** (version 1). It stays in S113's release, because an installation may upgrade with old notices waiting. Removing it makes the product mandatory for customer emails | A later release, once no version 1 row is waiting or being retried | Technical Lead |
| Digests, HTML mail | Release 1.0 is out and a host asks | Technical Lead |
| SP-1's part on digests | Before digests are built | Postgres & Data Modeling Specialist |
| Other channels, answers from mail providers | A host asks; a paid vendor is the owner's decision | Solution Architect |
| Keys, mail accounts and turns per application | Before a second company is served (ADR-030 D14) | Technical Lead |
| Finding out by itself that a backup was restored | First restore (NR9) | Technical Lead |

No isolation, encryption, delete or exactly-once work is cut.

## Where each acceptance test is

| Test | Task |
|---|---|
| CI-N1 | P30-21 |
| CI-N2 | P30-01; the inbox component in P30-15 |
| CI-N3 | P30-02 (database), P30-04, 08, 14, 19 (routes) |
| CI-N4 | P30-04 (scopes; the list is built from `api/openapi.yaml`), P30-14 (browser) |
| CI-N5 | P30-08 |
| CI-N6 | P30-09 (adapter), P30-10 (killed worker, leases) |
| CI-N7, N9 | P30-10 |
| CI-N8 | P30-14 |
| CI-N10 | P30-04, 08, 10 |
| CI-N11 | P30-19 |
| CI-N12 | Second release |
| CI-N13 | P30-26; its token part in S114 |
| CI-N14 | P30-09 (mail header), P30-08 (links), P30-15 (component) |
| CI-N15 | P30-19 |
| CI-N16, N17, N21, N22 | P30-11; N17's trigger already in P30-02 |
| CI-N18 | P30-03 |
| CI-N19 | P30-09 (adapter), P30-11 (whole path) |
| CI-N20 | P30-20 |
| CI-A2-1 to A2-7 | P30-25; the product's answers in P30-19 |
| CI-A2-8, A2-9 | P30-19 (product), P30-26 (registration) |

## Carried from TICK-1791

| Point | Where |
|---|---|
| 1 SP-1 before the scheduler, with the owner's go-ahead | D-30-1, TICK-1830 |
| 2 First task: repository, one command, can InstaBox run it | TICK-1824 |
| 3 Merge rule | D-30-2 |
| 4 Who adds a key's row | D-30-6, C4 |
| 5 Command names | D-30-7 |
| 6 Alerts | D-30-8 |
| 7 The platform's side last, removal first | D-30-9, D-30-10 |

## Limits on a stolen `send` key (NR1)

| Limit | Task |
|---|---|
| One log line, ids only, for each changed address | P30-04 |
| The same for each browser token | P30-14 |
| A cap on sends per application; above it 429, and nothing is written | P30-08 |

## Invariants check (ADR-001, and the product's own P1 to P8)

| # | Where it is enforced |
|---|---|
| I1, P1 tenants apart | P30-02: forced row security on every table; `app_id` and `tenant_id` in every key of a tenant's table, a tenant's own texts included |
| I2, P2 tenant from a verified source | P30-04 (from the key's row), P30-14 (from the token), P30-26 (from the outbox row) |
| I3, P7 least privilege | P30-02: one grants file, compared after every migration |
| I4 a write commits with its audit entry | P30-24 (the connection), S115 (texts) |
| I5 no leak by reading | P30-26: recipients are checked before the handover; no field values |
| I6 only the outbox starts work | P30-26 |
| I7, P4 nothing twice | P30-08, P30-10, P30-26 (versions 1 and 2) |
| I8 contracts | `api/openapi.yaml`; the platform uses a pinned copy |
| I9 no loops | The product never calls back in release 1.0 |
| P3 no shared content | P30-08 |
| P5, P8 nothing readable at rest or in logs | P30-03, P30-04, P30-11 |
| P6 no knowledge of a host | P30-01: the word and import checks |
