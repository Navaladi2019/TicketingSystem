---
type: plan
id: PLAN-027
title: Implementing ADR-027 (encrypted connections, and an email when the workflow engine stops)
adr: "[[ADR-027-encrypted-connections-and-outage-alert]] (ACCEPTED 2026-12-26, TICK-39; PR #1491)"
issue: TICK-1742
status: APPROVED (2026-12-26, PLAN VERDICT by the Solution Architect on TICK-1742, four edits folded in)
date: 2026-12-26
owner: Technical Lead
---

# PLAN-027: encrypted connections and the outage alert

## Summary

**Decided: two stories. The alerts and the certificate tool start now; the encryption follows once S85 is in `main`.**

| Story | Issue | What people get | Starts |
|---|---|---|---|
| **S103** | TICK-1801 | Two people get an email about five minutes after Temporal or the relay stops, with a runbook | On approval |
| **S104** | TICK-1802 | Every connection to our databases and to Keycloak is encrypted and checked. A program with a weak setting doesn't start | P27-04 on approval, the rest after S85 (TICK-1661), or before it (D-27-4) |

**All of it is done before the first customer,** the two load tests and the go-live gate included. D8 (staging watches production's monitoring) is in PLAN-028's story S107 (TICK-1793), because it needs staging.

**The one risk that matters most: until P27-07 is merged, someone on our internal network can forge a login for any tenant.** Security's test shows it on today's code. No customer is live, so it waits its turn, but nothing in S104 may be cut to go faster.

**Second risk: the backlog test may fail at first.** The relay takes 2 rows per tenant in each poll. A tenant with 216,000 waiting rows then needs at least 7.5 full polls a second to be done in 4 hours. P27-11 does this sum, and tries fixes on small data, before it asks for a CPU slot.

```mermaid
flowchart LR
  subgraph S103["S103 alerts"]
    A1["P27-01<br/>relay gauges,<br/>claim limit"] --> A2["P27-02<br/>rules, emails,<br/>runbook, kit"]
    A2 --> A3["P27-03<br/>handbook"]
  end
  subgraph S104["S104 encryption"]
    B4["P27-04<br/>nava-certs"] --> B5["P27-05<br/>databases<br/>encrypted"]
    B5 --> B6["P27-06<br/>refuse weak<br/>settings"]
    B5 --> B7["P27-07<br/>Keycloak<br/>HTTPS"]
    B7 --> B8["P27-08<br/>expiry alert,<br/>runbook"]
    B6 --> B9["P27-09, 10<br/>kit, handbook"]
    B8 --> B9
  end
  S85["S85"]:::ext --> B5
  A2 --> B5
  A1 -.-> L1["P27-11<br/>backlog test"]
  B9 -.-> L2["P27-13<br/>cost of TLS"]
  A3 --> G["P27-12<br/>go-live gate"]
  B9 --> G
  B9 --> S106["S106 labels<br/>PLAN-028"]:::ext
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

## Tasks

| Task | Issue | Role | What | Depends on |
|---|---|---|---|---|
| P27-01 | TICK-1803 | `core-dev` | Three gauges, 10 s claim limit, dead rows counted, the outbox index (D5, D6; CI-7) | — |
| P27-02 | TICK-1804 | `qa` | Eight alerts, Alertmanager, monthly test, runbook, kit (D7; CI-6) | P27-01 |
| P27-03 | TICK-1805 | Technical Lead | Handbook | P27-01, 02 |
| P27-04 | TICK-1806 | `core-dev` | `nava-certs` (D2, D3; CI-3 in part) | — |
| P27-05 | TICK-1807 | `postgres-dev` | TLS on every database connection, `pg_hba.conf`, backups (D1; CI-1 to CI-3) | P27-04, P27-02, S85 |
| P27-06 | TICK-1808 | `core-dev` | One function builds every connection and refuses weak settings; Temporal's store check (D4; CI-4, CI-13) | P27-05 |
| P27-07 | TICK-1809 | `core-dev` | Keycloak over HTTPS, from Security's failing test (D16, D4; CI-12, CI-13) | P27-05 |
| P27-08 | TICK-1810 | `core-dev` | Expiry alert, renewal and replacement runbook (D3; CI-5) | P27-05, 07, P27-02 |
| P27-09 | TICK-1811 | `qa` | Kit, with certificates issued as in production | P27-05 to 08 |
| P27-10 | TICK-1812 | Technical Lead | Handbook | all of S104 |
| P27-11 | TICK-1813 | `core-dev`, `Performance pending` | U2: a day's backlog within 4 hours | P27-01; a CPU slot |
| P27-12 | TICK-1814 | Technical Lead | Go-live gate: names, mailbox, production certificates | S103, S104; O1, O3, O5, O6 |
| P27-13 | TICK-1815 | `qa`, `Performance pending` | U1: what encryption costs | S104; a CPU slot |

**Critical path:** S85, P27-05, P27-07, P27-08, P27-09, P27-10, then S106. P27-05 is the least certain: it changes seven kinds of client at once. **Estimate (a guess, from tasks of similar shape):** one or two runs per task, plus reviews. The ADR guessed 3 tasks for encryption. This plan has 5, because three different reviews are needed and because the refusal and the expiry alert can each be merged alone.

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-27-1** | **Alerts and encryption are separate stories.** An operator can try each alone, and the alerts needn't wait for S85. |
| **D-27-2** | **S103 has no story branch.** Its two build tasks go into `main` one after the other, as standalone PRs. They change `internal/relay` and `compose.yaml`, which S36, S72 and S85 change too. By the branching rules, one story's part of a shared file then goes into `main` first. |
| **D-27-3** | **P27-04 goes into `main` now,** as P23-01 did. It is only new files, and a mistake in it is the hardest to repair once certificates are issued. |
| **D-27-4** | **S104 starts when S85 is merged,** and its branch is never open together with that of a story that changes `compose.yaml`, `internal/platform/config`, the start code in `cmd/` or `internal/identity/keycloak`. S85 goes first because other stories wait for it. S104 then goes before S95, S100 and S106. If S73 is open at that moment, it finishes first. **Limit, from the Solution Architect:** if S85's branch isn't open when P27-02 and P27-04 are both merged, S104 goes first. P27-07 is merged before any system with real customer data starts, a pilot included. |
| **D-27-5** | **Warnings are emailed too,** to the same two people, and repeat every 24 hours instead of 4. The ADR speaks only of critical alerts, but a certificate with 30 days left is a warning that a person must see. |
| **D-27-6** | **`RelayCheckDown` is written by hand for `pod1`,** and a test fails if a pod has no such rule. RFC-053 has the rules generated for each pod. *Trigger to generate them:* the second pod. |
| **D-27-7** | **`devcerts` keeps making Temporal's certificates for developers and tests.** `nava-certs` makes those for our servers, and all of them outside development. S104's kit runs the whole stack once with certificates from `nava-certs` only. |
| **D-27-8** | **No grooming meeting** (as D-25-9): three reviewers checked the design twice. Fresh readers checked both stories (no blocker) and the three tasks that can start first (ten blockers, all answered in the texts). P27-05 to P27-09 get that check just before S104 starts. |

## Contracts between the tasks

| # | Contract | Written in | Used by |
|---|---|---|---|
| **C1** | The relay's metric names and values | TICK-1803 | P27-02, P27-11 |
| **C2** | Server names `<server>.<pod>.<environment>.internal`, file names, commands of `nava-certs` | TICK-1806 | P27-05, 07, 08, 09 |
| **C3** | `internal/platform/pgconfig`: `Policy`, `ParsePool`, `ParseConn`, `Check`. And `internal/platform/loopback`: `Is(host)`, shared by P27-06 and P27-07 | TICK-1808 | **S106** (P28-02, TICK-1796) adds the label check there, so the two never change it at the same time |

## Confirmed by the Solution Architect

| # | Question | Answer |
|---|---|---|
| **Q1** | Names in certificates: RFC-053 has `pg.pod1.prod.internal`, the ADR calls the environment `production` | Yes, the ADR's word: `pg.pod1.production.internal` |
| **Q2** | U2 says "a day's outage" and "the full backlog and tenant count" without numbers | 432,000 rows (the RFC's own figure for a large import) over 200 tenants, half in one tenant (the shape of the Postgres specialist's test). This is the proven limit; more needs a new run. Most rows were tried before, as after a real outage |
| **Q3** | D-27-4: the forged-login gap stays open until S85 is merged | Accepted as an order of work, with the limit in D-27-4. The risk itself isn't accepted |
| **Q4** | D4 exempts "a loopback address" in development | `localhost`, `127.0.0.0/8` and `::1`, only with `NAVA_ENV=dev`. The configured host is compared, not looked up in DNS |
| **Q5** | D-27-5 and D-27-6 | Yes to both; no amendment needed |

## Files, and who else changes them

| Files | This plan | Also |
|---|---|---|
| `internal/relay`, `cmd/nava-relay` | P27-01 | S36 (tests) |
| `db/migrations` (one new index) | P27-01 | most stories |
| `deploy/compose/prometheus`, `alertmanager` (new) | P27-02, P27-08 | none open |
| `compose.yaml` | P27-02 (new service), S104 | S72 (TICK-1726, PR 1), S85, S73, S106 |
| `cmd/nava-certs`, `internal/certs`, `internal/platform/pgconfig` (new) | S104 | S106 later |
| `internal/platform/config`, start code in `cmd/` | S104 | S72, S73, S85, S95, S106 |
| `internal/identity/keycloak` | S104 | S95, S100 |
| `db/pg_hba.conf`, `pgbouncer.ini`, `temporal-server` | S104 | S106 |

## If PostgreSQL is rented (O5)

P27-05, P27-08, P27-09 and P27-12 change, as RFC-053 §4 lists. P27-04, P27-06, P27-07 and S103 don't. Work doesn't wait for the answer; an answer before P27-05 starts avoids rework.

## Upgrade

1. **S103:** migration first (an index, built without blocking writes), then `nava-relay`, then the monitoring settings.
2. **S104:** certificates, then PostgreSQL and PgBouncer accept TLS, then the clients use it, then `pg_hba.conf` refuses the rest. In compose this is one restart. An older program can't connect after the last step. No live system exists, so no mixed fleet needs support.

## The cut

| Left out | Trigger to revisit | Owner |
|---|---|---|
| Generated rules for each pod (D-27-6) | The second pod | Technical Lead |
| Encrypted telemetry (R5) | It crosses hosts | Solution Architect |
| Sending a dead row again (R4) | `OutboxRowsDead` fires once | Technical Lead |

The entry hop is TICK-1737; backups are TICK-1732. **No isolation work is cut.**

## Carried from TICK-1742

| Condition | Where |
|---|---|
| Two parts that can be built at the same time | S103 beside P27-04; the rest of S104 waits for S85's files, not for S103's design |
| Keycloak over HTTPS, starting from the forged-key test | P27-07 |
| Encrypted backup and standby logins | P27-05. No standby exists; its line comes with the first one, as the RFC says |
| Fit with PLAN-028's label check | C3; S106 waits for S104 |
| U1 and U2 each need a CPU slot, and hold up no code | P27-13, P27-11 |
| Reviews by Security and by the Postgres specialist | Security: all of S104. Postgres: P27-01 (index), P27-05 (`pg_hba.conf`) |
| Runbooks | P27-02 (`temporal-outage.md`), P27-08 (`certificates.md`) |
| O3, O5, O6 with the owner | P27-12 |

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P27-01: no tenant in a metric. P27-05, 07: nobody on the network reads tenant data |
| I2 tenant from a verified source | **P27-07:** signing keys only from the real Keycloak |
| I3 least privilege | P27-05: the backup login only over TLS, from the backup host. P27-04: a CA signs only its own pod's names |
| I7 nothing twice | P27-01: a stopped claim sends nothing, and its rows come back after their lease |
| I4 to I6, I8, I9 | Not touched. No API operation changes |
