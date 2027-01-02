---
type: plan
id: PLAN-017
title: Implementing ADR-017 (outside users raise and follow tickets)
adr: "[[ADR-017-outside-users]] (ACCEPTED 2026-12-10, TICK-176; PR #1238), with errata E1 (ACCEPTED, PR #1244) and E2 (TICK-1517)"
issue: TICK-1501
status: APPROVED (2026-12-11, PLAN VERDICT by the Solution Architect on TICK-1501)
date: 2026-12-11
owner: Technical Lead
---

# PLAN-017: ADR-017 outside users, release 1

## Summary

**What ships:** seven stories under TICK-1502, one after another.

| Story | What people can try | ADR-017 |
|---|---|---|
| **S68** (TICK-1503) | Nothing visible: group sync ignores outside users | D2 |
| **S69** (TICK-1504) | Nothing visible: an outside user could only ever see their own tickets | D1, D8, D9, D16, D17 |
| **S70** (TICK-1505) | A customer signs in with an emailed code and raises a ticket | D3 to D7, D10, D13 to D15 (codes), D18 |
| **S71** (TICK-1506) | A customer signs in through their own company | D11 |
| **S72** (TICK-1507) | A guest raises one ticket with a secret code | D12 |
| **S73** (TICK-1508) | A customer is emailed when their ticket changes | D15 (notices) |
| **S74** (TICK-1509) | An administrator manages it on a screen | D14 (screen) |

**The first outside user can exist in S70, and not before.** Until then no database role may insert one, and a test proves it (P17-03). After the first one there is no rollback: switch outside access off and fix forward.

**The one risk that matters most:** the floor (P17-04). It changes the access planner that every staff request uses, and a mistake shows one customer another's tickets. So staff SQL must stay byte-identical, the two ADR mutants must fail, and Security reviews it.

```mermaid
flowchart LR
  S68["S68<br/>group sync"] --> S69["S69<br/>own tickets only"]
  P16["S59, S53, S63, S67<br/>merged"] --> S69
  P16 --> S65["S65<br/>operator web"]
  S69 --> S70["S70<br/>portal + emailed code<br/>FIRST OUTSIDE USER"]
  S65 --> S70
  E1["errata E1, E2"] --> S70
  E1 --> T5["P17-05 in S69"]
  S70 --> S71["S71<br/>company sign-in"] --> S72["S72<br/>guests"] --> S73["S73<br/>notices"] --> S74["S74<br/>admin screen"]
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Agent-days (guesses). S69 starts when S67 is merged
  section Now
  S68 :a, 2026-01-01, 3d
  section After S67
  S69 :b, 2026-01-08, 8d
  S70 :c, after b, 14d
  S71 :d, after c, 6d
  S72 :e, after d, 6d
  S73 :f, after e, 4d
  S74 :g, after f, 4d
```

**Estimates:** S68 2 to 3 days, S69 6 to 9, S70 11 to 16, S71 5 to 7, S72 5 to 7, S73 3 to 4, S74 3 to 5, counting one review round per task. All are guesses; S70 is the widest. No CPU slot and no design spike.

**When customers can sign in:** the stories ahead of S69 (S59, S53, S63, S67) come first, so S70 is about 20 to 25 days after S67 is done.

## Tasks

| Task | Issue | Role | What | Tests | Depends on |
|---|---|---|---|---|---|
| **S68** | | | | | |
| P17-01 | TICK-1510 | `postgres-dev` | Split group sync's policies, pin them, kit | CI-X5 | none |
| P17-02 | TICK-1511 | Technical Lead | Handbook | | P17-01; S50 merged |
| **S69** | | | | | |
| P17-03 | TICK-1512 | `postgres-dev` | Kind `external`; settings table | CI-X5 again | S68 |
| P17-04 | TICK-1513 | `core-dev` | Kind on every caller; the floor | CI-X2, CI-X3 | P17-03 |
| P17-05 | TICK-1514 | `core-dev` | The two gates: operations and fields | CI-X4, CI-X19 | P17-04, **E1** |
| P17-06 | TICK-1515 | `backend-dev` | Client id `nava-portal`; no exposed type with a writable unique field or no requester | CI-X13, CI-X15 (parts) | P17-04 |
| P17-07 | TICK-1516 | Technical Lead | Handbook | | P17-03 to P17-06 |
| **S70** | TICK-1505 | | | | |
| P17-08 | TICK-1534 | `postgres-dev` | Portal tables, role `nava_portal`, annex policies, `portal_address_lookup`, purge | CI-X2 (an identity can't point at staff), CI-X10 | S69, S65, E1, E2 |
| P17-09 | TICK-1535 | `core-dev` | Session check in `nava-core`: cookie, address, `Origin`, 404s | CI-X1, X9, X14, X15 | P17-08 |
| P17-10 | TICK-1536 | `backend-dev` | `nava-portal`: config, code, verify, logout; mail; limits; the dev proxy and mail catcher | CI-X6, X7, X16, X17 | P17-08 |
| P17-11 | TICK-1537 | `backend-dev` | Settings, customers, invitations, people, consent, who is told about new registrations; `/portal-addresses` | CI-X13, X20 | P17-08 |
| (design) | TICK-1631 | UX Design Lead | Stitch screens of the support page. Its title says P17-14, a number S71 already had | | none |
| P17-12 | TICK-1538 | `frontend-dev` | Support page; S70 kit | | P17-09 to P17-11, TICK-1631 |
| P17-13 | TICK-1539 | Technical Lead | Handbook | | P17-08 to P17-12 |
| **S71** | TICK-1506 | | | | |
| P17-25 (design) | TICK-1635 | UX Design Lead | Stitch screens of company sign-in | | none |
| P17-26 (erratum) | TICK-1636 | Solution Architect | ADR-017-E3: consent, typed address, return path | | none |
| P17-14a | TICK-1639 | `core-dev` | Connections: tables, `/external-connections`, the switches that end sessions | company sign-in part of X9; X20 | S70, E3 |
| P17-14b | TICK-1640 | `core-dev` | The sign-in itself, in `nava-portal` | CI-X8, X12, X22, X24 to X28; company sign-in parts of X6, X9, X20 | P17-14a |
| P17-15 | TICK-1641 | `frontend-dev` | Page and kit | browser parts of X20, X24, X26, X27 | P17-14b, TICK-1635 |
| P17-16 | TICK-1642 | Technical Lead | Handbook, and two test gaps from Security's review of P17-15 | | P17-14a, P17-14b, P17-15 |
| **S72** | TICK-1507 | | | | |
| P17-27 (design) | TICK-1637 | UX Design Lead | Stitch screens of guest tickets; led to erratum E4 | | none |
| P17-17a | TICK-1723 | `core-dev` | Guest codes, and finding the ticket a code opens: two packages, straight into `main` | CI-X23 (part) | none |
| P17-17b | TICK-1724 | `core-dev` | A guest sees only the ticket they raised | CI-X29 | S71 |
| P17-17c | TICK-1725 | `backend-dev` | Start, raise one ticket, come back with the code | CI-X11 (lookup), X18 (create), X23; guest part of X9 | S71, P17-17a |
| P17-17d | TICK-1726 | `backend-dev` | Replace, cancel and claim a code; switch guests on | CI-X11, X18, X19, X22, X23 | P17-17b, P17-17c |
| P17-18a | TICK-1727 | `frontend-dev` | Support page | | P17-17c, P17-17d, TICK-1637 |
| P17-18b | TICK-1728 | `frontend-dev` | Console dialog, and the kit | | P17-17d, P17-18a |
| P17-19 | TICK-1729 | Technical Lead | Handbook | | all of them |
| **S73** | *written when S72 starts* | | | | |
| P17-20 | | `backend-dev` | Ticket, approval and new-registration mail through the outbox; kit | | S72 |
| P17-21 | | Technical Lead | Handbook | | P17-20 |
| **S74** | *written when S73 starts* | | | | |
| P17-22 | | `frontend-dev` | Console screen; kit | | S73 |
| P17-23 | | Technical Lead | Handbook | | P17-22 |

The Security & Multi-Tenancy Reviewer reviews every PR but the handbook's; the Postgres & Data Modeling Specialist writes or reviews every migration.

**P17-14 was split in two** (2026-12-25): erratum E3 and S70's leftovers made it too big for one PR. P17-14a holds the tables, the operator's routes and the session check; P17-14b holds everything that talks to a company ([decision](decisions/2026-12-25-s71-p17-14-split.md)).

**P17-17 became four tasks and P17-18 two** (2026-12-26): erratum E4 added a change to the access rules, a migration, and new rules for claiming and replacing a code, and the 33 screen states are in two apps ([decision](decisions/2026-12-26-s72-task-split.md)).

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-17-1** | **S68 goes first, alone.** It can start on approval. Its last merge waits for S50, because deployed databases must apply S50's migrations first. |
| **D-17-2** | **Order on the board: PLAN-016's queue is unchanged (S59, S53, S63, S67), then S69, with S65 beside it, then S70.** S69 and S70 share files with all of them, and stories may not. Putting S69 earlier gains nothing: S70 needs S67 anyway, since both change operator sign-in and what a suspended tenant's callers are told, and that would be built twice. If vknavaladi wants outside users before operator tools, S69 can go before S63 and S67; S70 then redoes part of its operator sign-in later. |
| **D-17-3** | **S70 to S74's tasks are named here, and written just before each story starts.** They rest on E1 and E2, which are not merged, and on code that earlier stories will change. S70's are written when both merge. |
| **D-17-4** | **The outside-access settings table ships in S69**, though D14 is S70's. D9 and D17 read it. Nothing can write it until S70. |
| **D-17-5** | **`nava_portal` gets 5 server connections.** S63 takes the budget to 240 of 247, so 5 fit and leave 2. P17-08 updates `docs/budgets.md`. |
| **D-17-6** | **The dev proxy and mail catcher are small Go programs in `tools/`**, not new products, so they need no new dependency. Operators bring their own proxy and SMTP server. |
| **D-17-7** | **No grooming meeting** (precedent D-16-7): the ADR had two review rounds. The Goldfish checks ran on S68 and P17-01; the rest run before their story is released. |

## Questions, answered by the Solution Architect (TICK-1501, 2026-12-11)

Erratum E2 (TICK-1517) records the answers; Q1 also needs the CTO's sign-off, Q2 Security's agreement.

| # | Question | Answer | Needed before |
|---|---|---|---|
| **Q1** | RFC-039 §3 says expired codes, sign-in states, bot proofs and sessions are purged, but not by whom. `nava_purge` works across tenants, so it would need allow-listed policies on all four tables, and **the CTO has signed off only `portal_address_lookup`**. E1-3's "unused guests are retired after an hour" has no owner either. | Yes, `nava_purge`, with allow-listed pairs: `expires_at < now()` on three tables, but `created_at < now() - interval '1 day'` on `external_challenge`, whose rows count the 10-a-day limit. An unused guest needs no job: the session check and lookup refuse it once it is an hour old. | P17-08 |
| **Q2** | Every tenant table must be listed as audited or exempt, and every role that writes an audited table must insert into the audit log. `nava_portal` writes `external_identity` and `external_invitation`, but D4 gives it no audit grant. | Yes: tables `nava_portal` writes are exempt, and the admin routes write their own audit entries for approve, disable, claim and invite, each with a test. | P17-08 |
| **Q3** | ADR-017 says an administrator "switches outside access on", and E1 mentions "the settings screen", but no decision lists a screen. | Yes, in release 1, as S74, last. Until then administrators use the API. | S74 |

## Files shared with other stories

| Files | Ours | Also changed by |
|---|---|---|
| `db/migrations/*`, `internal/db/**` | S68, S69, S70 to S73 | S50, S59, S53, S63 |
| `db/grants.yaml`, `db/audited-tables.yaml` | S69 onwards | S50, S59, S53, S63 |
| `internal/groupsync/**` | S68 | S53 (P13A1-03 adds `group_members.added_at`) |
| `internal/authz/**`, entity-type publishing | S69 | S50, S59, S53 |
| `internal/identity/**`, `internal/platform/{auth,clientgate,config}/**` | S69, S70 | S67 |
| `internal/server/**`, `api/**`, `sdk/ts/**` | S69 onwards | S50, S59, S53, S63, S67 |
| `internal/workflow/**` | S69 | S63 |
| `compose.yaml`, `deploy/compose/**`, `cmd/nava-onboard/**`, `.github/workflows/ci.yml`, `package-lock.json` | S70 onwards | S67, S65 |
| `console/src/**` | S70 (shared screens), S74 | S48, S49, S60, S61, S55, S56, S67 |

S69 shares only generated handbook pages with S65, so the two can run together. Any other story that starts first (S34 and S36 also touch the database files) goes first; the later one waits.

## Upgrade, for an installation that already has tenants

1. Deploy S68 everywhere.
2. Deploy S69 to every server and worker. An older one does not know the new kind of person.
3. Set up an SMTP server, a wildcard address and certificate, and a proxy that overwrites client address headers.
4. Deploy S70. Nothing is reachable until an operator adds a portal address **and** that tenant's administrator switches outside access on.

## The cut

Nothing from release 1 is cut. Out, as the ADR says: hand-over from a host application, embedded widget, SAML, custom domains, text messages. Trigger: vknavaladi asks for one for the first customer.

**Between S70 and S73**, someone approved by an administrator gets no mail saying so.

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P17-01, P17-03, P17-08: two-tenant tests with each policy; CI-X1 and CI-X6 |
| I2 tenant from a verified source | P17-08 and P17-09: the session row gives the tenant; the address can only refuse |
| I3 least privilege | P17-08: CI-X10, `nava_portal` cannot read tickets |
| I5 access rules in the query | P17-04: CI-X3 and both mutants |
| I6 replay | P17-04: a workflow's own access does not change; recorded histories replay |
| I7 nothing twice | P17-05, P17-17, P17-20: replays write or send once |
