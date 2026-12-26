---
type: adr
id: ADR-027
title: "Encrypted and checked connections to our databases and login server, and an email within minutes when the workflow engine stops"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-39)
issue: TICK-39
rfc: RFC-053 rev 1, Part A (docs/adr/ADR-027/rfc/RFC-053-environments-db-encryption-outage-alert.md; rev 0 in rfc/rev-0/)
supersedes: none
amends: "ADR-020 (production configuration: encrypted database connections); ADR-021 D1 (names each pod's certificate authorities)"
deciders: "Solution Architect (author); Technical Architect (round 1 CHANGES, re-check APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES, re-check APPROVE); Postgres & Data Modeling Specialist (APPROVE); CTO (rulings of round 1, conditions of 2026-12-26)"
---

# ADR-027: encrypted connections and the outage alert

**Status: ACCEPTED, 2026-12-26** by the Solution Architect, after the comprehension check. All three reviewers approved RFC-053 revision 1, with no tenant-isolation gap and no open objection. The CTO's conditions are included below. Nothing is built yet.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead.

**What changes:** traffic to our databases and our login server is encrypted, and each program checks that it has reached the right server. Two people get an email within minutes when our workflow engine (the software that runs automatic steps, such as approvals and reminders) stops, or when the program that hands it work stops.
**Why:** today passwords and ticket contents cross the internal network unencrypted, and someone on that network could pretend to be the login server. If the workflow engine is down for a day, waiting work is thrown away, and nobody would be told.
**What you'll see when it's done:** a program pointed at an unencrypted or wrong database refuses to work and says why. Stopping the workflow engine on a test system sends an email about five minutes later, with most of a day left to fix it.

**Codes used below:**
- **Temporal** = the engine that runs our workflows. **Outbox** = the table where a saved change also books workflow starts and signals. **Relay** (`nava-relay`) = the program that sends those rows to Temporal. A **claim** = the relay reserving rows to send; a **poll** = one round of claiming and sending; an **attempt** = one claim of a row. A row is **due** when its booked time has come. A **dead** row will never be sent. **`MaxRedeliveryAge`** = the age, 24 hours, at which a row dies.
- **Date sweep** = the hourly check for due dates; its rows are booked an hour ahead. **Sealing** = chaining audit entries so that tampering shows.
- **PgBouncer** = the connection pooler between our services and PostgreSQL. **Keycloak** = our login server; its **signing keys** prove that a login is real. **CA** = certificate authority: a key that signs certificates, and the public file that lets a program check them. **`verify-full`** = the PostgreSQL client setting that encrypts, checks who signed the certificate and checks the server's name.
- **Pod** = one full copy of the platform for a group of customers, not a Kubernetes pod (ADR-021; not built, so today there is one). **Shared group** = what all pods share, such as Keycloak and monitoring. **Compose** = the development setup, `compose.yaml`. **Staging** = the rehearsal copy of the platform; it doesn't exist yet.
- **`nava-core`** = our main program, which answers all user requests. **Public entry point** = the server where requests from the internet arrive before they reach `nava-core`; not chosen yet.
- **Prometheus** = collects measurements and checks alert rules. **Alertmanager** = the program that sends its alerts to people. **Remote write** = one Prometheus sending measurements to another.
- **ADR-028** = the record about environments, proposed separately. **I1–I9** = the ground rules in [ADR-001](ADR-001-platform-blueprint.md). **RFC** = the [archived RFC-053](ADR-027/rfc/RFC-053-environments-db-encryption-outage-alert.md). **U1, U2** = measurements still to do. **CI-*n*** = tests in RFC §5. **R*n*** = risks below. **O*n*** = questions to the owner, vknavaladi: **O1** is where production runs, **O2** is whether staging is permanent (both in ADR-028), and the others are below. **CPU slot** = time on the test machine that vknavaladi allots. TICK numbers are explained where they appear.

## Decision

RFC §3, Parts A1 and A2, is the normative detail: the setting for each connection, the `pg_hba.conf` lines, how certificates are replaced, and the alert rules. Where it differs from this page, this page wins. Numbers are the RFC's; those missing here belong to ADR-028.

| # | Decision |
|---|---|
| **D1 · every database connection** | Every network connection to PostgreSQL uses TLS 1.2 or later with `verify-full`: services to PgBouncer, PgBouncer to PostgreSQL, the four programs that connect directly (`migrate`, which changes our tables; `temporal-schema`, which changes Temporal's; `temporal-server`; Keycloak), backups and standbys. Only `db-roles`, the script that creates databases and logins, is exempt: it uses a local socket. PostgreSQL rejects unencrypted network logins, backup logins included |
| **D16 · Keycloak** | Keycloak serves HTTPS. Every address that a service fetches from it is `https` and checked against our CA file (`NAVA_KEYCLOAK_CA_FILE`). Only its health address on port 9000 may stay HTTP (`KC_HTTP_MANAGEMENT_SCHEME=http`) |
| **D2 · our own CA per pod** | Each pod has a server CA, apart from Temporal's two (one for the programs that call it, one for traffic between its own parts). The shared group has its own. Each environment has its own set. A CA can sign only server certificates for its own pod's names (a critical name constraint) |
| **D3 · issuing** | A new command, `nava-certs`, run by an operator, also issues Temporal's certificates. Private keys are created on the server that uses them. The CA key is kept offline and encrypted by two named people. Every serial number is logged. A CA lasts 5 years, a certificate 397 days, renewed when 60 are left. Alerts: under 30 days warning, under 7 critical, and when the expiry date can't be read |
| **D4 · refuse, don't warn** | A service doesn't start with a database setting other than `verify-full` or an `http` Keycloak address. Only exemption: `NAVA_ENV=dev` (the setting that marks a developer's machine) **and** a loopback address. Compose isn't exempt, so CI tests what production runs. PgBouncer and Keycloak can't refuse by themselves, so a CI test reads their settings files |
| **D5, D6 · what is watched** | The relay reports three new measurements: when its last poll ended, how late the oldest due row is, and how old the oldest failing row is. A claim is stopped after **10 seconds**. The alerts are below |
| **D7 · who is told** | One Alertmanager per environment emails two named people through a mailbox outside the platform. Critical alerts repeat every 4 hours. A monthly test email needs a reply from both |
| **D8 · who watches the monitoring** | Production's Prometheus sends three small series without customer data to staging's Prometheus, over HTTPS with a user name and password. Staging emails the same two people when they stop for 15 minutes, or when production's Alertmanager is down or can't send. If staging itself stops receiving, production alerts: `StagingNotReceiving`, under "The alerts" |

### The alerts

All of these are critical.

| Alert | Fires when | Time left before work can be lost |
|---|---|---|
| `TemporalUnreachable` | No relay in the pod reaches Temporal for 5 min | At least 22 h 55 min |
| `RelayLoopStalled` | No poll has returned for 3 min, for 2 more min | At least 22 h 55 min |
| `RelayCheckDown` | For 5 min, an expected pod has no relay, or a gauge is missing | At least 22 h 55 min |
| `RelayNotSending` | The oldest due row is over 30 min late **and** nothing was sent in 30 min, for 5 min | At least 22 h 25 min |
| `OutboxRedeliveryLate` | The oldest failing row (2 or more attempts) is over 2 h old, for 5 min | 21 h 55 min |
| `OutboxRedeliveryUrgent` | The same row is over 12 h old | 12 h |
| `OutboxOverdue` | The oldest due row is over 12 h late, even if others go out | At least 11 h |
| `OutboxRowsDead` | A row died of age | **None: work is lost** |

- **How the time is counted.** The code confirms 24 hours, counted from the row's creation. The worst row is a date sweep booked an hour before the outage, so it dies 23 hours into it. This assumes that the relay had no backlog; with one, less time is left, and how much isn't known before U2. Email delivery adds about 2 minutes (estimate).
- **Target:** Temporal is back before the oldest row is 20 hours old, which leaves 4 hours to send the backlog (U2). The runbook `docs/operator/temporal-outage.md` says how.
- **Staging stops receiving** (`StagingNotReceiving`, in production's Prometheus). It watches how far sending lags, because Prometheus retries an unreachable receiver without counting a failure:

```text
(prometheus_remote_storage_highest_timestamp_in_seconds
  - ignoring(remote_name, url) group_right
  prometheus_remote_storage_queue_highest_sent_timestamp_seconds) > 900
```

Read in the source of our pinned version, v3.7.3: if staging answers but **rejects** the data, for example after a password change, the sent time still moves and this alert stays quiet. Staging is then up, and its own alert fires because nothing arrives. The first metric is marked deprecated there, so a Prometheus upgrade must check the name. A rule test (CI-6) covers the expression.

### What holds until ADR-028 is accepted

Everything above can be built and used without ADR-028, except D8, which needs a staging system.

| Topic | Until then |
|---|---|
| Environment and pod names in alerts and certificates | They come from the monitoring settings and from what the operator gives `nava-certs`, not from a database. The names are `dev`, `ci`, `staging` and `production`; the only pod is `pod1` |
| `NAVA_ENV` | May stay unset. **Unset gives no exemption** from D4. In `nava-core`, `dev` also still accepts `http://localhost` origins, as today |
| A program connected to the wrong environment's database | Stopped by the CA and the server name (D2), not by a label in the database. A production copy restored elsewhere isn't detected |
| Staging | **Nothing watches production's own monitoring** (R6). If the owner decides against a permanent staging (O2), D8 needs an outside service, which is a new vendor |
| Backups | D1 encrypts them on the way. Encrypting the files is in ADR-028 and TICK-1732 (the backup design) |

## Open questions and measurements

| # | What | Needed by | Effect |
|---|---|---|---|
| **O3** | vknavaladi: which two people get the emails, and from which mailbox? | Before alerts go live | Without them no alert reaches a person |
| **O5** | vknavaladi: run PostgreSQL ourselves, or rent it? **This record assumes the first** | Before the first customer | If rented, the provider's CA and settings replace ours for PostgreSQL. RFC §4 lists each change |
| **O6** | vknavaladi: who holds the CA keys? Proposed: the two people of TICK-1675 (who holds the master keys) | Before production certificates | D3 can't start in production |
| **Entry hop** | **How is the connection from the public entry point to `nava-core` protected?** It carries every user's token. **The Solution Architect decides it, in an RFC through the Architecture squad**, in TICK-1737, once vknavaladi has said where production runs (O1) | **Before the first customer** | R5 |
| **U1** | Read and create p95 stay at or below 50 ms with encryption, and PgBouncer at or below 70% of one core | A CPU slot | A miss is tuned; encryption stays |
| **U2** | After a day's outage the relay clears the backlog within 4 hours and no row dies. **At the full backlog and tenant count, claim p99 stays at or below 5 s throughout, and no claim reaches the 10 s limit** | A CPU slot | A miss is fixed in the task that measures it. It also confirms `OutboxOverdue`'s 12 hours |

## Consequences

- **All of this is done before the first production customer,** D8 included, so staging or an outside service must exist by then. Encryption (3 tasks) and alerts (1 to 2 tasks) can be built at the same time. The estimates are mine; the Technical Lead plans.
- Someone renews about a dozen certificates a year for each pod, by hand.
- The outbox gets one partial index (0.03 ms with it, about 200 ms without, measured by the Postgres specialist).
- Rows killed at claim now count as dead. Today they are only logged.
- No public API operation is added or changed.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | PgBouncer sees all database traffic unencrypted in its memory | Security & Multi-Tenancy Reviewer | It shares a host with other software |
| R2 | A leaked key works until its CA is replaced; we keep no list of revoked certificates | Solution Architect | More than 5 pods, or one leak |
| R4 | A dead row can't be sent again, except sealing and date sweeps. A dropped approval or workflow start is lost | Technical Lead | `OutboxRowsDead` fires once |
| R5 | Two connections stay unencrypted inside the network: the entry hop, and telemetry | Solution Architect | **Entry hop: decided before the first customer (TICK-1737).** Telemetry: when it crosses hosts |
| R6 | Until staging exists, and at customers' own sites, nothing notices that monitoring has died | Technical Lead | Staging exists; the first customer with its own installation |
| R8 | One key holder alone can issue a certificate. The log shows it only if that person writes it | Security & Multi-Tenancy Reviewer | A third person gets operator access |

## Rejected options

| Option | Why |
|---|---|
| Trust the private network, or a VPN | Any program on it can still listen, and nothing shows which server answered |
| `sslmode=require` | Encrypts, but accepts any server |
| A certificate service (Vault, step-ca) | One more service to run and protect, for about a dozen certificates per pod a year |
| Temporal's CA, or one CA for all pods | The first also grants access to Temporal. With the second, a service would accept another pod's database |
| Alert only on "Temporal answers", or only on age | The first misses an engine that answers but can't work. The second comes up to 2 hours later |
| Alert on any late row | A large import would set it off |
| Keep rows for longer than 24 h | Temporal's workers remember signals for 48 h; a later resend could act twice (I7) |
| Count failed writes to see that staging stopped receiving | Prometheus doesn't count an unreachable receiver as failed |

**Dissent:** none. Evidence: [reviews](ADR-027/critique/) and [test files](ADR-027/spikes/). Security's forged-login test fails on `main` today and must pass after D16.

## Competitive Gate (ADR-008)

The axes are defined in [ADR-008](ADR-008-competitive-gate.md), and the pain points in the [register](competitive/pain-points.md).

**Result:** PASS
1. **Axis moved:** none. Encryption may cost X3 (speed); U1 measures it, and nothing is claimed.
2. **Pain points:** avoids none in the register. Risks repeating: none.
3. **Measured by:** U1 and U2 (both planned).
4. **Parity:** I2 strengthened: a login can no longer be forged by answering for Keycloak. I1 and I3 to I9 unchanged (RFC §7).
