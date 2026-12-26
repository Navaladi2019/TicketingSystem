---
type: rfc
id: RFC-053
title: "Encrypted internal connections, the workflow-engine outage alert, and which environments we run"
status: REVISED (revision 1, answers critique round 1; ready for the re-check of blocking items)
date: 2026-12-26
author: Solution Architect
issue: TICK-39
proposes: "ADR-027 (Part A: D1 to D8, D16) and ADR-028 (Part B: D9 to D15, D17)"
---

# RFC-053: internal encryption, outage alert, environments

> **Archived with [ADR-028](../../ADR-028-environments-and-where-customer-data-lives.md); the ADR wins where they differ.** Changed there after approval: three rules for the practice mark, and the backup design now has an issue, TICK-1732 (section 10, step 6 says it has none). The first draft and the test files are archived with ADR-027.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. This RFC is checked against ADR-001's I1 to I9 instead (section 7).

**What changes:** traffic to our databases and our login server is encrypted, and each program checks that it has reached the right one. Two people get a message within minutes when our workflow engine stops, or when the program that feeds it stops, while there is most of a day left to fix it. We also fix which copies of the platform exist (development, tests, a rehearsal copy, and the live one) and ban customer data from every copy but the live one.
**Why:** today passwords and ticket contents cross the internal network unencrypted, and someone on that network could pretend to be the login server. If the workflow engine is down for a day, waiting work is thrown away, and nobody would be told. No rule stops someone from copying live data to a test system.
**What you'll see when it's done:** a program pointed at an unencrypted or wrong database refuses to work and says why. Stopping the workflow engine on the rehearsal copy sends an email about five minutes later. A copy of the live database doesn't work with the rehearsal programs.

**Codes used below:**
- **Temporal** = the engine that runs our workflows. **Outbox** = the table where a saved change also books workflow starts and signals. **Relay** (`nava-relay`) = the program that sends outbox rows to Temporal. **Dead** = the relay has given up on a row; nothing sends it later. **`MaxRedeliveryAge`** = the age at which it gives up.
- **Claim** = the relay reserving rows to send. **Attempt** = one claim of a row. **Poll** = one round of claiming and sending. **Due** = a row whose booked time has come. **Sealing** = chaining audit entries so tampering shows (ADR-004). **Date sweep** = the hourly check for due dates (ADR-019).
- **PgBouncer** = the connection pooler between our services and PostgreSQL. **Keycloak** = our login server; its **signing keys** prove that a login is real. **CA** = certificate authority: a key that signs certificates, and the public file that lets a program check them. **`verify-full`** = the PostgreSQL client setting that encrypts, checks the certificate's signer and checks the server's name.
- **Pod** = one full copy of the platform for a group of tenants, not a Kubernetes pod (ADR-021; not built yet). **Shared group** = what all pods share: Keycloak, the directory, the router, mail and monitoring. **Tenant** = one customer.
- **Prometheus** = collects metrics and evaluates alert rules. **Alertmanager** = the Prometheus project's program that sends a firing alert to people. **Remote write** = one Prometheus sending series to another.
- **Compose** = the development setup, `compose.yaml`. **I1 to I9** = the ground rules in ADR-001. **ADR-020** = 512 Temporal shards. **ADR-022** = removing a tenant. **ADR-023** = stored secrets. **TICK-31** = customers' configuration change sets. **TICK-40** = access by our support staff. **O*n*** = owner decision, **U*n*** = unverified assumption, **R*n*** = risk, **CI-*n*** = test. **B, C, N, S** and **P** numbers = review items, answered at the end.

## 1. Summary

- **Part A can be planned and built now.** It needs nothing from Part B, except that the watch over production's own monitoring (D8) needs staging. All of Part A must be done before the first production customer.
- **Connections:** `verify-full` on every database hop, and HTTPS for every call to Keycloak except its health check. Our own offline CA issues the certificates, one per pod. No vendor, no new running service for certificates.
- **Alerts:** email after **about 5 minutes** without Temporal or with a stuck relay. At that moment **at least 22 h 55 min** are left before the first row can be dropped.
- **Environments:** development, CI, one staging, production. **Staging holds invented data only. No copy of production, masked or not.**
- **Every database is labelled** with its environment and pod, Temporal's and Keycloak's included. Programs refuse the wrong label or none.
- **Main trade-offs:** certificates are renewed by hand once a year, per pod. Bugs that show only on real data must be studied in production.
- **For the owner:** hosting, the cost of staging, and the names of two people (section 6). None of these blocks the start of Part A. **This revision assumes that we run PostgreSQL ourselves**; section 4 says what changes if we rent it.

**Conditions for the first production customer:** all of Part A; D11 and D17; staging; one practised restore; TICK-40 decided and built; R5's public entry hop decided.

## 2. What is true today

Read in the code at `2c37d069`.

| Fact | Where |
|---|---|
| All services connect with `sslmode=disable`. PgBouncer and PostgreSQL have no TLS settings, and `pg_hba.conf` accepts unencrypted logins | `compose.yaml`, `deploy/compose/pgbouncer/pgbouncer.ini`, `db/pg_hba.conf` |
| Four programs bypass PgBouncer: `migrate`, `temporal-schema`, `temporal-server`, Keycloak | `compose.yaml` |
| **Services fetch Keycloak's signing keys over plain HTTP.** Security's test shows that someone on that path can forge a login for any tenant | `NAVA_OIDC_FETCH_BASE_URL`, `internal/identity/keycloak/keys.go`, `jwks_onpath_adversarial_test.go` |
| **Nothing issues production certificates, Temporal's included.** The only generator says "Never use them outside a developer machine" | `temporal-server/internal/devcerts` |
| `MaxRedeliveryAge` is **24 hours, confirmed**, counted from the row's `created_at`, not from its first attempt | `internal/relay/relay.go:39`, `backoffSQL`, `claimSQL` |
| A row dies when a send fails at that age, or when it is claimed again at that age after an earlier attempt, **even if Temporal is back**. A row that was never attempted isn't dropped at claim | same |
| Retries are at most 5 minutes apart. Rows can be booked ahead: up to 5 minutes (sealing) and 1 hour (date sweep) | `BackoffMax`; ADR-004; `docs/architecture/date-sweep.md` |
| The relay already reports `nava_dependency_degraded{dependency="temporal"}`, checked every second | `internal/platform/health`, `cmd/nava-relay/main.go` |
| The relay's sending loop has no time limit on a claim, and a failed claim is only logged | `internal/relay/dispatch.go`, `Run` |
| No alert rule covers Temporal or the relay. No Alertmanager exists, so no alert reaches a person | `deploy/compose/prometheus` |
| A dead sealing chain or date sweep can be restarted through the API. **Any other dead row can't be sent again:** no tool exists, and purge deletes it after 30 days | rule files, `00002_platform_tables.sql` |

## 3. Decisions

### Part A1: encrypted connections (ADR-027)

| # | Decision | What it prevents |
|---|---|---|
| **D1 · every database hop, checked** | Every TCP connection to PostgreSQL uses TLS 1.2 or later with `verify-full`: service to PgBouncer, PgBouncer to PostgreSQL, the four direct clients, **backups and standbys**. The one exception is `db-roles`, which uses the Unix socket and has no network. | Reading passwords, records or a whole base backup on the network. A fake or wrong database server, which plain `require` doesn't detect |
| **D16 · Keycloak over HTTPS** *(new)* | Keycloak serves HTTPS inside the network, with a certificate from `nava-certs`. Every address that a service fetches from Keycloak is `https` and checked against our CA file (`NAVA_KEYCLOAK_CA_FILE`). Only the health address on port 9000 may stay HTTP. | A forged signing key, and so a forged login for any tenant. Theft of the `nava-onboarding` secret, whose account can manage the realm |
| **D2 · our own CA, one per pod** | Each pod has a **server CA**, separate from Temporal's two CAs. The shared group has its own, for Keycloak and its database and later the directory's. Every environment has its own set. A certificate names its server, pod and environment, for example `pg.pod1.prod.internal`. **Each CA is limited to its own pod's names** by a critical name constraint, allows no IP addresses, and signs server certificates only. | A service in one pod accepting another pod's database. Also, Temporal takes identity from the certificate name alone, so its CA must sign nothing else |
| **D3 · how certificates are issued** | A new command, `nava-certs` (Go standard library only), run by an operator. **Keys are created on the server that uses them, and only a signing request leaves it.** The CA's private key never goes on a server: two named people hold it offline, encrypted with a passphrase (AES-256-GCM, key from PBKDF2). Every issued serial number goes into a log. `nava-certs` also issues Temporal's certificates. CA: 5 years. **All other certificates, Temporal's clients included:** 397 days, renewed when 60 are left. | A new service to run and protect. Anyone who takes over a server issuing certificates |
| **D4 · refuse, don't warn** | A service refuses to start if a database setting isn't `verify-full` or a Keycloak address is `http`. PostgreSQL rejects unencrypted TCP logins. `temporal-server` refuses a store without `tls.enabled` and `enableHostVerification`. The only exemption: `NAVA_ENV=dev` **and** a loopback address. **Compose is not exempt**, so CI tests the same path as production. | One forgotten setting that silently falls back to plain text: the client default, `prefer`, does exactly that |

**Settings per hop**

| Hop | Setting |
|---|---|
| Services to PgBouncer | `sslmode=verify-full&sslrootcert=/run/server-tls/ca.pem` in each `NAVA_*DATABASE_URL`. PgBouncer: `client_tls_sslmode = require`, with its certificate and key. Never `channel_binding=require`: PgBouncer 1.24.1 doesn't support it |
| PgBouncer to PostgreSQL | `server_tls_sslmode = verify-full`, `server_tls_ca_file`. **One host per `[databases]` entry**, equal to the name in the certificate. Failover repoints a DNS name; a list `a,b` never matches |
| PostgreSQL | `ssl = on`, with the key outside the data directory, so that a base backup doesn't contain it |
| `temporal-server`, both stores | `tls: {enabled: true, caFile: …, enableHostVerification: true}`. It ignores `serverName` and checks the name in `connectAddr` |
| `temporal-schema` | `SQL_TLS=true`, `SQL_TLS_CA_FILE`; never `SQL_TLS_DISABLE_HOST_VERIFICATION` |
| Keycloak 26.8.1 to its database | In the JDBC address itself: `KC_DB_URL=jdbc:postgresql://…/keycloak?sslmode=verify-full&sslrootcert=…`. The docs don't say how `db-tls-mode` combines with a full address, so CI-3 must prove this form |
| `migrate` | `PGSSLMODE=verify-full`, `PGSSLROOTCERT` |
| Backup client, standby | `sslmode=verify-full` and `sslrootcert`, in the client's environment and in `primary_conninfo`. A backup on the database host itself uses the real name with `hostaddr=127.0.0.1` |
| Services to Keycloak | `NAVA_OIDC_FETCH_BASE_URL` (or the issuer, when unset), `NAVA_KEYCLOAK_URL`, `NAVA_KEYCLOAK_TOKEN_URL` and any later one: `https`. The key adapter also refuses an `http` address by itself |
| Keycloak's own settings | `KC_HTTPS_CERTIFICATE_FILE`, `KC_HTTPS_CERTIFICATE_KEY_FILE`; `KC_HTTP_MANAGEMENT_SCHEME=http`, because port 9000 otherwise switches to HTTPS too. Plain HTTP is off, except in compose, where a developer's browser uses the loopback port |

**`pg_hba.conf`.** The word `all` doesn't match backup logins (physical replication), so they need lines of their own. In this order, each `hostnossl` line for IPv4 and IPv6:

```text
local     …                               (unchanged)
host      all          pgadmin      …     reject     (unchanged)
hostnossl all          all          …     reject
hostnossl replication  all          …     reject
hostssl   replication  nava_backup  <backup host>   scram-sha-256
host      all          nava_backup  …     reject     (unchanged)
hostssl   all          all          …     scram-sha-256
```

A standby gets its own `hostssl replication` line, with its own role, when one is added.

**The check (D4)** is one function on the parsed `pgx` configuration, fallbacks included, not on the text of the URL. It refuses when TLS is off, when `InsecureSkipVerify` is set or when no server name is set. Every `cmd/*` that opens a connection calls it, including the paths outside `config.databaseURL`: the worker's slot URL and `nava-db`. **PgBouncer and Keycloak can't refuse a weak setting themselves**, so a CI test reads every environment's files in the repo and fails on a weak or missing one, or on a comma in a PgBouncer `host=`.

**Renewing and replacing**
- **Server certificate:** replace the files, then reload PostgreSQL and PgBouncer. Keycloak rereads its files every hour. No service restarts.
- **Server CA:** (1) give every client a file with the old and new CA, and restart them, because `pgx` reads the file once; (2) issue new server certificates and reload; (3) remove the old CA and restart again.
- **Leaked server key:** we keep no revocation list, so replace that CA at once, as above.
- **Leaked Temporal client certificate:** we can't block a single one, and a stolen `nava-worker` certificate reaches every tenant (AR-001). Replace Temporal's client CA at once: new CA, new certificates for all clients, old CA removed, restart. This skips the overlap, so workflows stop for some minutes and then catch up.

**Expiry alert:** warning under 30 days, critical under 7, and an alert when a value is missing.
- **Server certificates:** every hour `nava-purge`, which already reports platform-wide gauges, starts a TLS handshake with each address in `NAVA_TLS_PROBE_ADDRS`: PostgreSQL, PgBouncer, Keycloak and Temporal's front door. It doesn't log in. For PostgreSQL 16 and PgBouncer it first sends PostgreSQL's 8-byte `SSLRequest`.
- **Temporal's other certificates:** each service reports the expiry date of its own, and `temporal-server` those for its internal ports.

**A trap for the implementer:** PostgreSQL refuses a private key file that others can read, and files mounted from Windows look readable to all. In compose, a one-shot container should write the certificates into a named volume with the right owner and mode.

### Part A2: the outage alerts (ADR-027)

| # | Decision | What it prevents |
|---|---|---|
| **D5 · watch four things** | Can the relay reach Temporal? Is its loop running? Is it getting work out? How old is the oldest failing row? | Each check has a blind spot that another covers (table below) |
| **D6 · three gauges, one time limit** | See "What the relay reports". **A claim gets a 10 s limit**, so a hung claim becomes an error. | A relay that looks healthy and sends nothing |
| **D7 · who gets it** | One **Alertmanager** per environment, outside the pods. It emails **two named people** (O3) through a mail account that doesn't depend on the platform. Critical alerts repeat every 4 hours until they clear. **Once a month a test alert goes out and both people reply.** | An alert that nobody sees, or a mail server that accepts mail and loses it |
| **D8 · staging watches production's monitoring** | Production's Prometheus sends three small series to **staging's Prometheus** by remote write. Staging alerts the same two people when they stop for 15 minutes or show a failing Alertmanager. Nothing flows back, and the series carry no customer data. | Monitoring that fails together with production |

**What the relay reports**

| Gauge | Meaning | Notes |
|---|---|---|
| `outbox_relay_last_poll_timestamp_seconds` | When the last poll returned, **with or without an error** | Starts at process start, so a loop that hangs on its first claim shows too |
| `outbox_relay_oldest_due_seconds` | How overdue the oldest due, unsent row is: `now() - min(available_at)` | Uses the existing index `outbox_pending_available`; Postgres measured 1.8 to 2.5 ms |
| `outbox_relay_oldest_retrying_seconds` | Age, from `created_at`, of the oldest unsent row with **2 or more attempts** | A healthy date-sweep row is already an hour old at its first attempt, so attempt 1 doesn't count |

- The two row gauges are read every 60 s by a goroutine of their own, with its own time limit. They are 0 when no row matches and **withdrawn when the read fails**. No tenant label; a log line names the tenant.
- **The claim limit is 10 s, not the proposed 30 s.** The relay must finish sending within 15 s of the start of a poll (half the 30 s lease). A claim that took longer would only return rows that it must put back.
- **New partial index** for the third gauge, confirmed by Postgres (0.03 ms with it, about 200 ms without): `outbox (created_at) WHERE dispatched_at IS NULL AND dead_at IS NULL AND attempts >= 2`. The query writes `attempts >= 2` as a literal, because a parameter can't use the index, and uses `ORDER BY created_at LIMIT 1`. The index gets its own `NO TRANSACTION` migration: `DROP`, then `CREATE INDEX CONCURRENTLY`, like `00005_purge_indexes.sql`.
- **The dead counter is incomplete today.** Rows killed at claim are only logged (`Relay.Claim`). They must count as `outcome="dead"`. The outcomes `dead`, `dispatched` and `already_started` start at 0. A relay restart within 15 s of a kill can lose that count; the 12-hour alert has long fired by then.

**Rules** (new file `deploy/compose/prometheus/rules/relay.yml`, grouped by environment and pod; all critical)

| Alert | Fires when | Time left before the first row can die |
|---|---|---|
| `TemporalUnreachable` | Every relay in the pod reports Temporal as failing for **5 min** | **At least 22 h 55 min** |
| `RelayLoopStalled` | No poll has returned for 3 min, for 2 more min | **At least 22 h 55 min** |
| `RelayCheckDown` | For 5 min, an expected pod has no relay, or its relay lacks one of the gauges | **At least 22 h 55 min** |
| `RelayNotSending` | The oldest due row is over **30 min** late **and** nothing was sent in the last 30 min, for 5 min | **At least 22 h 25 min** |
| `OutboxRedeliveryLate` | The oldest failing row is over **2 h** old, for 5 min | **21 h 55 min** |
| `OutboxOverdue` | The oldest due row is over **12 h** late, even if other rows are going out | At least 11 h |
| `OutboxRedeliveryUrgent` | The oldest failing row is over **12 h** old | **12 h** |
| `OutboxRowsDead` | Any row was marked dead for its age | **None. Work is already lost** |

**What fires when something is down**

| What is down | What tells us |
|---|---|
| Temporal doesn't answer | `TemporalUnreachable` |
| Temporal answers but can't work, for example without its database | `OutboxRedeliveryLate` |
| The relay's loop hangs | `RelayLoopStalled` |
| Every claim fails, or claims wrongly find nothing | `RelayNotSending`. The poll time still moves, so `RelayLoopStalled` stays quiet |
| Only some tenants' rows are stuck | `OutboxOverdue`, or `OutboxRedeliveryLate` if they were attempted |
| PostgreSQL | `RelayCheckDown`, because the gauges are withdrawn |
| The relay, or a whole pod, is gone | `RelayCheckDown`. **The list of expected pods comes from the environment's settings, not from discovery**, with one generated rule per pod: a removed relay leaves no series to compare |
| Production's Prometheus or Alertmanager | Staging: `ProductionMonitoringSilent` or `ProductionAlertmanagerFailing` |
| Staging's monitoring | Production's Prometheus alerts when its remote write has failed for 15 min |

**Why a large import doesn't set off an alarm.** An import can queue rows faster than the relay takes them (2 per tenant per poll), so rows run late while the relay works normally. `RelayNotSending` therefore also needs "nothing sent". `OutboxOverdue` waits 12 hours: at an assumed 10 rows a second for one tenant, that is 432,000 rows, more than the 400,000 records of our largest test customer. **The speed isn't measured (U2)**; the drain test also confirms or corrects this threshold. Rows that were never attempted aren't dropped for being late.

**How the time is counted.** The worst row is a date sweep booked 1 hour before the outage starts. It dies at age 24 h, which is **23 h into the outage**. Take away 5 minutes and 22 h 55 min are left. This assumes that the relay had no backlog before; `outbox_relay_oldest_due_seconds` shows if it did. Collecting the metric and sending the email add about 2 minutes (estimate).

```mermaid
flowchart LR
    A["Outage starts"] --> B["+5 min<br/>first email"]
    B --> C["+1 h to +2 h 5 min<br/>second alert"]
    C --> D["row 12 h old<br/>urgent alert"]
    D --> E["row 20 h old<br/>target: Temporal is back"]
    E --> F["row 24 h old<br/>rows start to die"]
```

- **The target is to have Temporal back before the oldest row is 20 h old.** That leaves 4 hours to send the backlog (U2).
- **Why 2 hours, not 1:** at 1 hour, any short Temporal restart could raise the alarm through a sweep row that is already an hour old.
- **Why email is enough:** almost 23 hours remain, so a paid paging service isn't needed for these alerts.
- **The runbook** (`docs/operator/temporal-outage.md`) says how to check Temporal, the relay and the database, what to do when 20 h can't be met, and how to list dead rows by kind and restart sealing and date sweeps. It warns that after a database outage of over 24 h, attempted rows die at the next claim although Temporal is healthy.

**D8 in detail**

| Where | What |
|---|---|
| Production, rules | Records `nava:watchdog` (always 1), `nava:alertmanager_up` and `nava:alertmanager_failed` (`increase(alertmanager_notifications_failed_total[15m])`) |
| Production, `remote_write` | Sends only series named `nava:.*`, labelled `environment="production"`, over HTTPS **with a user name and password**. The review proposed a bearer token, but Prometheus's own server documents only basic authentication and client certificates |
| Staging | Runs with `--web.enable-remote-write-receiver`. `ProductionMonitoringSilent`: `absent_over_time(nava:watchdog{environment="production"}[15m])`. `ProductionAlertmanagerFailing`: the up series is 0 for 10 min or missing for 15, or failed notifications are above 0 |

Alertmanager can't do this alone: it sends alerts that fire and has no rule for one that stopped arriving. Its version is pinned in `docs/pins.md` when it is added.

### Part B: environments (ADR-028)

| # | Decision | What it prevents |
|---|---|---|
| **D9 · four environments** | **Development** (a laptop, compose), **CI** (created per run), **staging** (one, permanent), **production** (the pods and the shared group). Staging runs production's configuration, 512 shards included, on smaller machines. It exists before the first production customer. | Finding production-only faults in production |
| **D10 · data rule** | **Customer data lives only in production.** All others hold data generated by code in the repo. **No production copy leaves production, masked or not.** That covers database and Temporal backups, workflow histories, Keycloak's database, logs, traces, query plans, and PostgreSQL's planner statistics, which contain real values. **It also covers pasting:** no log line, plan or record from production goes into a ticket, a pull request, a chat or an AI agent's prompt. Row counts and sizes may leave. | A tenant's data in a place with weaker access rules, and copies that ADR-022's deletion report would miss |
| **D11 · every database is labelled** | A one-row table records the database's environment and pod. It is in the platform's database, Temporal's two and Keycloak's. Every program that uses the database compares it with its own settings and **refuses a different label or none**. Details below. | A restored production database coming to life in staging. `migrate` changing the wrong database. A service in pod 1 writing to pod 2's database |
| **D17 · encrypted backups** *(new)* | Every backup is encrypted **before it leaves the database host**. The key that opens it exists only inside production and offline with the two key holders. **No document designs backups yet**; that design must follow this rule, and both are needed before the first customer. | A stolen or misplaced backup that anyone with `psql` can read. The label can't stop that |
| **D12 · nothing shared** | Each environment has its own CAs, Keycloak, passwords, ADR-023 keys, backup key and monitoring. No network route joins production to another environment, except D8's one outgoing message. **A test proves it from staging.** CI holds no production login. Staging mail goes only to an allow-list of our own addresses. | One leaked test password opening production. Test mail reaching a customer |
| **D13 · releases** | CI builds an image once. **The same image, by digest,** goes to staging, then to production one pod at a time. It moves on after the acceptance kit passes on staging and 24 hours without a critical alert. The Technical Lead may shorten that for a security fix and records why. Non-secret settings live in the repo per environment, and a change follows the same path. | Shipping something other than what was tested |
| **D14 · customers' configuration** | A customer tries out configuration in a **second tenant of its own inside production**, not in our staging. Promotion copies configuration only, never records, as a versioned file, so the two tenants may be in different pods. The change-set format and rollback are TICK-31's RFC. | Customers depending on our staging, or customer data landing there |
| **D15 · practising a restore** | Restores are practised **inside production's boundary**, on a separate host with production's access rules and no outgoing traffic. **Only PostgreSQL, `nava-db` and the restore and deletion tools may run there.** The copy is marked as a practice copy first, and deleted within 7 days (proposed). | A restored copy sending real emails and webhooks a second time. A backup nobody has tested |

**D11 in detail**

| Rule | Detail |
|---|---|
| **Table** | `installation (singleton boolean PRIMARY KEY DEFAULT true CHECK (singleton), environment, pod_id)`, with `CHECK` constraints on both values. In `public` in the platform's database, and in its own schema `nava_installation` in the other three |
| **Who writes it** | Only `nava-db`. Each service login gets `SELECT`, and a role added later gets it too. In Temporal's and Keycloak's databases the superuser owns the table, so their own logins can't change it |
| **`migrate`** | Compares **before** its first change. On a database that has never been migrated (no migration history and no tables), it writes the label first, then migrates. **Any other database without a label is refused** |
| **Temporal and Keycloak databases** | `db-roles` writes the label only when it has just created the database itself |
| **Labelling an existing database** | `nava-db label`, run by an operator. It shows the database's name and number of tenants, and the operator must type the environment and pod. **It never changes an existing label** |
| **Services** | The check hangs on `pgconn.Config.AfterConnect`, set in the same function as D4's check, so that it also covers connections without a pool. A wrong or missing label at start ends the program with a clear message. An unreachable database behaves as today |
| **Temporal** | `temporal-server` checks both its databases before `temporal.NewServer`, beside ADR-020's shard check. `setup-schema.sh` checks before it changes anything |
| **Keycloak** | Its start script runs a small checker from `nava-db` before Keycloak starts, because Keycloak updates its tables at start. Its label is `shared` |
| **Settings** | `NAVA_ENV` (`dev`, `ci`, `staging`, `production`) and `NAVA_POD` are required. **Unset means refuse to start.** Compose sets both |
| **Localhost origins** | Today `NAVA_ENV=dev` also makes `nava-core` accept `http://localhost` origins. That moves to a switch of its own, `NAVA_ALLOW_LOCALHOST_ORIGINS`, which is refused outside `dev` and `ci` |
| **Practice copy** | `nava-db restore-drill` adds a second one-row table, `restore_drill`. The label itself isn't changed. **Every service refuses a marked database, whatever its settings.** No command removes the mark |

- **Limits.** The check runs when a client connects. If PgBouncer is repointed, open client connections go on unchecked for up to an hour, and Temporal and Keycloak check only at start. The runbook says to restart all of them after such a change. D2's names stop another pod's server in any case.
- **Deleted tenants on a practice copy.** A backup can hold tenants that were deleted later. `nava-offboard` (ADR-022, TICK-1610, not built) gets a mode for marked copies that deletes database rows only. It runs right after the mark, before anyone reads the copy.
- **A real restore** after a disaster keeps its label, and ADR-022's full deletion is run again.
- **Existing development databases have no label.** Recreate them, or run `nava-db label` once.

**Why not masked copies?** Tenants define their own fields, and people type names and passwords into comments and attachments. We can't prove that a mask found everything. Staging uses generated tenants with realistic sizes and shapes instead.

**How D10 is enforced**

| Way it could happen | What stops it |
|---|---|
| A backup file taken outside production | **D17:** it can't be opened there. This is the main protection |
| A production database running outside production, opened by our programs, Temporal or Keycloak | D11 refuses |
| The same, opened with `psql` | **Nothing technical.** D17 and access rules must stop it earlier |
| A production copy of Keycloak's database got out | Too late to stop: it holds the keys that sign logins. The runbook says to **replace the realm's keys at once** |
| A staging service pointed at production | No route, a different CA, a different password, and D11 |
| Someone exports tables, or pastes data | **Only access rules:** TICK-40 designs and logs that access, and must be in place before the first customer |

### Pods: what each one has

Until pods are built, production is one pod plus the shared group, with the same names, so nothing is renamed later.

| | Each pod | Shared group, one per environment |
|---|---|---|
| Database | Own PostgreSQL for the platform and Temporal | Keycloak's, and later the directory's |
| Server CA | Own, limited to the pod's names | Own, limited to the shared group's names. Pods get its public file, to reach Keycloak and the directory |
| Temporal's two CAs | Own | None |
| Certificates to renew each year | PostgreSQL, PgBouncer, each standby, and Temporal's 8 | Keycloak and its PostgreSQL |
| Label | `production`, `pod1` | `production`, `shared` |
| Alerts | Own series, labelled `pod`. One pod's outage names that pod and leaves the others quiet | One Prometheus and one Alertmanager |

- **A move between pods** (ADR-021): the job `nava-move` connects to both databases. It holds both public CA files and uses the matching one for each connection.
- **Staging gets a second pod when pods are built,** to rehearse moves (ADR-021's request).
- **A customer's own installation** is a production environment by itself. That customer runs `nava-certs` and holds its keys. Without a staging of its own, nothing watches its monitoring (R6).

## 4. Options considered

**Who issues the certificates**

| Option | Why not |
|---|---|
| **Our own offline CA** | **Chosen** |
| A certificate service (Vault, step-ca, cert-manager) | One more service that must be up and protected, for about a dozen certificates per pod a year. Revisit at more than 5 pods |
| A public CA | It doesn't sign internal names, and it publishes every name it signs |
| Reuse Temporal's CA | It would mix server certificates with the ones that grant access to Temporal |
| One server CA for all pods | A service would accept another pod's database |

**If we rented PostgreSQL instead (O5), ADR-027 would change like this.** Everything else in Part A stays.

| Part | Change |
|---|---|
| CA for PostgreSQL | The provider's CA file replaces ours on PgBouncer and the direct clients. Its CA also signs other servers, so telling pods apart rests on the server name and D11's label |
| Renewal | The provider renews the server certificate. We still watch expiry, and restart clients when its CA changes |
| `pg_hba.conf` | Usually not ours to edit. The provider's "require TLS" setting replaces it, and CI-2 must pass against it, backup logins included |
| `db-roles` | No Unix socket and usually no superuser, so D1's exception ends, and ADR-001's role setup must be reviewed |
| Backups | The provider makes them. ADR-001 D28's backup role and D17's key rule must be met another way, or the vendor is ruled out |

**Other rejected options**

| Option | Why not |
|---|---|
| Rely on a private network, or a VPN between hosts | Doesn't show which server answered. Any program on the network can still listen |
| `sslmode=require` | Encrypts, but accepts any server |
| A client certificate per database role | PgBouncer ends the connection, so PostgreSQL would never see it. Passwords stay the login |
| Two people needed for each certificate | A split key for about a dozen certificates a year costs more than it protects while two people run everything (R8) |
| Alert only on reachability, or only on age | The first misses a Temporal that answers but can't work. The second comes up to 2 hours later than needed |
| One plain threshold for late rows, for example 30 min | A large import would set it off |
| Raise `MaxRedeliveryAge`, or stop its clock during an outage | Workers remember signals for 48 h, so a row must die well before that or a signal could act twice (I7). Reconsider if `OutboxRowsDead` ever fires |
| Label a practice copy by changing its row | An existing label is never changed, so that no command can turn `production` into something else |
| Staging as a tenant or a flag in production | Can't rehearse an upgrade of the database, Temporal or Keycloak |
| A permanent test environment besides staging | CI already makes a fresh one per run |

## 5. Tests

| # | Test | Catches |
|---|---|---|
| CI-1 | In compose, `pg_stat_ssl` shows TLS for every PostgreSQL session from the network. PgBouncer's `SHOW CLIENTS` shows it for its clients | A hop left out |
| CI-2 | Unencrypted login to PostgreSQL and to PgBouncer: refused, over IPv4 and IPv6. **The same for a `nava_backup` replication login**; with TLS it works | `pg_hba.conf` order; the replication gap |
| CI-3 | A certificate from another CA, a wrong name and an expired one: refused by a service, PgBouncer, `temporal-server`, `temporal-schema`, `migrate`, the backup client and Keycloak. A certificate outside its CA's allowed names: refused | A client that encrypts without checking |
| CI-4 | Each `cmd/*` with `disable`, `prefer`, `require` and `verify-ca`: doesn't start, and the message has no password. The `dev` exemption works only on loopback | A pool that skips the check |
| CI-5 | New certificate and reload: new connections use it, no service restarts. CA replacement with both CAs: no failed request between the restarts | A renewal that causes an outage |
| CI-6 | Rule tests (`promtool`): each alert fires at its threshold and not before. A 10-minute Temporal restart with an hour-old sweep row fires no age alert. **An import that runs 11 h late while rows go out fires nothing.** Failing claims with a moving poll time fire `RelayNotSending`. Two pods, one relay removed: `RelayCheckDown` names it | Wrong thresholds; blind spots |
| CI-7 | Real PostgreSQL: the retry gauge ignores a row's first attempt, counts its second and returns to 0. **A blocked claim ends after 10 s, and a blocked loop lets `RelayLoopStalled` fire.** A row killed at claim raises the dead counter. A failed read withdraws the gauges | False alarms; silent loss |
| CI-8 | On staging, stop Temporal: the email arrives. **With a stand-in for production, stop its Prometheus, then its Alertmanager:** staging's email arrives for each | Rules that work but reach nobody |
| CI-9 | A database marked `production`, programs set to `staging`: every service, `migrate`, `temporal-server`, `setup-schema.sh` and Keycloak's start refuse, **`migrate` before it changes anything**, and the relay sends nothing. The same for `pod1` and `pod2`, for no label, and for a practice copy with matching settings | D11 gaps |
| CI-10 | No runtime role, Temporal's and Keycloak's included, can change the label. `migrate` doesn't label an older database. `nava-db label` refuses an existing label. An unset `NAVA_ENV` or `NAVA_POD` refuses | A copy that gets a new label |
| CI-11 | Staging mail to an address off the list isn't sent | Test mail to a customer |
| CI-12 | Security's `jwks_onpath_adversarial_test.go`: a forged signing key isn't accepted. Each service with an `http` Keycloak address doesn't start | Forged logins |
| CI-13 | Every environment's files in the repo have the strict PgBouncer and Keycloak settings, and one host per PgBouncer entry | Programs that can't refuse for themselves |
| CI-14 | From staging, a connection to production's PostgreSQL, Keycloak and Temporal fails. Run at setup and after each network change | A route nobody noticed |

No operation in the public API is added or changed.

## 6. For the owner, vknavaladi

These involve money, vendors or people. **None blocks the start of Part A's code.** O3 is needed before an alert can reach anyone. O1, O2 and O6 are needed before the first customer.

| # | Decision | My recommendation | Cost |
|---|---|---|---|
| **O1** | Where production runs (vendor and region) | Your choice; nothing here depends on the vendor. | About **$493 a month** for one pod at 50 seats with everything doubled, by our cost model's example prices, not a quote |
| **O2** | Pay for a permanent staging | Yes, before the first customer. It also watches production's monitoring | About **$259 a month** on the same example prices, nothing doubled. A second pod later adds somewhat less than that again |
| **O3** | Which two people get the alerts, and which mail account sends them | You and one other person, using a mailbox outside the platform | None if you have a mailbox |
| **O4** | An outside service that checks our monitoring | No. Staging does it (D8) | None. It becomes a vendor only if you decline O2 |
| **O5** | Run PostgreSQL ourselves, or rent it | Run it. Our rules need control of PostgreSQL's login file and a restricted backup role, which rented databases often don't give. Check per vendor. **This revision assumes that we run it** | Rented costs more; I have no quote |
| **O6** | Who holds the offline certificate and backup keys | The same two people as for the stored-secrets keys (ADR-023, question Q1, still open) | None |

## 7. Invariants

| Invariant | Effect |
|---|---|
| **I1** tenant wall | Holds. The label tables have no tenant data. They join `db/global-tables.yaml` and the allow-list |
| **I2** tenant source | **Stronger:** a login can no longer be forged by answering for Keycloak (D16). The label names an environment and a pod, never a tenant |
| **I3** least privilege | Holds. Runtime roles get `SELECT` on the label tables; `nava_relay` already reads the gauges' columns. No new role |
| **I4, I5, I8, I9** | Not touched |
| **I6** outbox only | Holds. D11's mark and D15 keep practice copies from sending |
| **I7** nothing twice | Holds. `MaxRedeliveryAge` stays at 24 h, below the 48 h window |

**Amends, if accepted:** ADR-020's production configuration (TLS and the label check beside its shard check); ADR-021 D1 (names each pod's CAs); ADR-022 D9 (the deletion mode for practice copies); ADR-007 D13 (the localhost switch). ADR-001 D22's separate Temporal CAs are unchanged.

## 8. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| R1 | PgBouncer sees all database traffic unencrypted in its memory | Security & Multi-Tenancy Reviewer | It shares a host with other software |
| R2 | A leaked key works until its CA is replaced | Solution Architect | More than 5 pods, or one leak |
| R3 | Someone with a production login can still copy tables out, or read a copy with `psql` | Security & Multi-Tenancy Reviewer | **TICK-40 must be decided and built before the first customer** |
| R4 | Dead rows other than sealing and date sweeps can't be sent again. A dropped approval or workflow start is lost | Technical Lead | `OutboxRowsDead` fires once |
| R5 | **Two hops stay unencrypted inside the network:** from the public entry point to `nava-core`, which carries every user's token, and telemetry and metrics | Solution Architect | **The entry hop is decided before the first customer.** Telemetry: when it crosses hosts |
| R6 | Until staging exists, and at customers' own sites, nothing notices that monitoring has died | Technical Lead | Staging exists; the first on-premise customer |
| R7 | Faults that need real data are harder to reproduce | Technical Lead | Two such bugs in a quarter |
| R8 | Either key holder can issue a certificate alone. The log of serial numbers shows it only if that person writes it | Security & Multi-Tenancy Reviewer | A third person gets operator access |

## 9. Unverified

| # | Assumption | How to settle it | CPU slot? |
|---|---|---|---|
| U1 | TLS on both hops keeps read and create p95 at or below 50 ms, **and PgBouncer, which has one thread, at or below 70% of one core** | Timed run with TLS on and off, at the budget load | **Yes** |
| U2 | The relay clears a day's backlog in 4 hours and no row dies. Its speed also confirms `OutboxOverdue`'s 12 hours | Fill the outbox, then start Temporal | **Yes** |
| U3 | Every client refuses a wrong name in our pinned versions. The Technical Architect confirmed PgBouncer and Temporal in their source; nobody ran it | CI-3 | No |
| U4 | **Settled:** the new index makes the gauge cheap | Postgres's test, 150,000 failing rows | No |
| U5 | One person can belong to a customer's live and trial tenants. ADR-001 D26 requires a sign-in that names exactly one organization | TICK-31's RFC | No |
| U6 | Temporal's and Keycloak's own schema tools ignore the extra schema `nava_installation` | CI-9 | No |

U1 doesn't change the decision: production needs encryption either way. A miss would be tuned in the task that measures it.

## 10. Order of work

| Step | What | Depends on | Estimate |
|---|---|---|---|
| 1 | D1 to D4: `nava-certs`, database encryption, expiry alert | Nothing | 2 tasks |
| 2 | D16: Keycloak over HTTPS, starting from Security's failing test | `nava-certs` from step 1 | 1 task |
| 3 | D5 to D7: gauges, claim limit, rules, Alertmanager, runbook | Nothing; O3 to go live | 1 to 2 tasks |
| 4 | D11: labels, checks, practice mark | ADR-028; best after step 1, because both use the same function | 1 to 2 tasks |
| 5 | D8, D9, D12, D13: staging, watching production, releases by digest | O1, O2 | After hosting is chosen |
| 6 | D17: backup design | Its own RFC; **no issue exists yet** | Before the first customer |
| 7 | D15: first practised restore | Steps 4 and 6 | Before the first customer |

Steps 1 and 3 can run at the same time. The estimates are mine; the Technical Lead owns the plan.

## Response — round 1

The critiques are the comments of 2026-12-26 on TICK-39 by the Technical Architect, the Postgres & Data Modeling Specialist and the Security & Multi-Tenancy Reviewer, with the CTO's rulings. They go into the archive with the decision records.

### Blocking items

| Item | Answer | What changed |
|---|---|---|
| **B1** · no alert sees a relay that is up but has stopped sending | **Accepted** | D6: poll heartbeat, claim limit, gauges on their own goroutine. `RelayLoopStalled` as proposed. CI-6, CI-7. **One difference:** the claim limit is 10 s instead of 30 s, because the relay must finish sending within 15 s of the start of a poll |
| **CTO ruling** · the overdue-row gauge is required | **Accepted** | `outbox_relay_oldest_due_seconds`, with two thresholds: 30 min **if nothing is being sent**, and 12 h in any case. A working import sets off neither, up to 432,000 rows at the assumed speed |
| **B2** · Alertmanager can't see that an alert stopped arriving | **Accepted** | D8 now uses remote write to staging's Prometheus, with both proposed alerts. **One difference:** a user name and password instead of a bearer token, which Prometheus's server doesn't document. Added: production notices when staging stops receiving |
| **S1** · Keycloak's keys are fetched over plain HTTP | **Accepted** | D16, D4, CI-12, step 2. Also `KC_HTTP_MANAGEMENT_SCHEME=http`, without which the health check would break |
| **S2** · backups can still travel unencrypted | **Accepted** | D1, the settings table, the `pg_hba.conf` lines, CI-2 |
| **S3** · the environment check misses the most sensitive copies | **Accepted** | D17 (backup encryption and its key). D11 covers Temporal's and Keycloak's databases. An existing label never changes. A deadline: before the first customer. Replacing the realm keys is in the runbook. The D10 table now says what D11 doesn't stop |
| **D11-1** · `migrate` isn't covered, and nothing says when the label may be written | **Accepted, in the CTO's stricter form** | D11 rows "`migrate`" and "Labelling an existing database"; CI-9, CI-10 |
| **D11-2** · "unset means production" defeats the check | **Accepted** | Unset refuses to start. Compose sets both values. Localhost origins get their own switch |

### Non-blocking items

| Item | Answer |
|---|---|
| **N1** one host per PgBouncer entry | Added: settings table, CI-13 |
| **N2** expected pods from a list; critical | Added: "What fires when something is down" |
| **N3** Keycloak's database TLS | Added: the settings go into the JDBC address; CI-3 proves it |
| **N4, S6** name constraints, server certificates only | Added: D2, CI-3 |
| **N5, S4** `SSLRequest`; lifetime, leak steps and expiry of Temporal's certificates | Added: D3, "Renewing and replacing", expiry alert |
| **N6** dead counter starts at 0 | Added, with the known small loss at a restart |
| **S5** keys made on the server, passphrase, log of serials | Added: D3. Issuing alone stays possible (R8) |
| **S7** CI checks PgBouncer's and Keycloak's settings | Added: CI-13 |
| **S8** server key outside the data directory | Added: settings table |
| **S9, P-028-5** a label for practice copies; deletions run again | Added: D11 "Practice copy", D15. It is a mark beside the label, because an existing label never changes. Deletion covers database rows only, because Temporal and Keycloak don't run on the practice host |
| **S10** test that there is no route | Added: D12, CI-14 |
| **S11** tickets, pull requests, agent prompts | Added: D10 |
| **S12** public entry point to `nava-core` | Added: R5, with a deadline |
| **Technical Architect on D15** list what may run | Added: D15 |
| **Technical Architect on D13** deploy by digest | Kept in D13; the pipeline change belongs in the plan |
| **Technical Architect on D7** monthly test alert | Added: D7 |
| **P-027-1, 2** literal `attempts >= 2`; own migration | Added: D6 |
| **P-027-3** gauge for a relay that has stopped claiming | Added: see the CTO ruling above |
| **P-027-4** `hostssl` for `nava_backup` | Added: same as S2 |
| **P-028-1, 2, 3** `AfterConnect` on the connection; exit at start; restart after repointing PgBouncer | Added: D11 |
| **P-028-4** leave out the `shared` label until something reads it | **Not taken:** Keycloak's start script now reads it, by the CTO's ruling |
| **P-028-6** table shape, grants, global-tables list | Added: D11 |
| **Security on R3** TICK-40 before the first customer | Added: section 1 conditions, R3 |

**Left out:** nothing else. **Rejected:** no blocking item.

## Changelog

- **Revision 1 (2026-12-26):** answers critique round 1. New: D16, D17, CI-12 to CI-14, R8, U6, the rented-PostgreSQL table, the "What fires when something is down" table. Changed: D1 to D8, D10 to D12, D15. "Database CA" is now "server CA", because it also signs Keycloak's certificate.
- **Revision 0 (2026-12-26):** first draft, attached to the earlier comment on TICK-39.

## Sources

Read 2026-12-26: [PgBouncer configuration](https://www.pgbouncer.org/config.html); PostgreSQL 16 [server TLS](https://www.postgresql.org/docs/16/ssl-tcp.html), [client TLS](https://www.postgresql.org/docs/16/libpq-ssl.html) and [pg_hba.conf](https://www.postgresql.org/docs/16/auth-pg-hba-conf.html); Temporal v1.29.7 `common/persistence/sql/sqlplugin/postgresql/session/session.go`, `common/auth/tls.go`, `tools/sql/main.go`; [pgx `pgconn/config.go`](https://github.com/jackc/pgx/blob/master/pgconn/config.go); Keycloak 26.8.1 `docs/guides/server/` `db.adoc`, `enabletls.adoc`, `management-interface.adoc`; Prometheus [web server security](https://prometheus.io/docs/prometheus/latest/configuration/https/), [command line](https://prometheus.io/docs/prometheus/latest/command-line/prometheus/), [configuration](https://prometheus.io/docs/prometheus/latest/configuration/configuration/) and [alerting practices](https://prometheus.io/docs/practices/alerting/). Costs: `docs/quality/cost-model-x4.md`. PgBouncer 1.24.1, Temporal and pgx source findings marked in the critique are the Technical Architect's.
