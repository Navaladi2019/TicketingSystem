---
type: rfc
id: RFC-053
title: "Encrypted database connections, the workflow-engine outage alert, and which environments we run"
status: DRAFT (revision 0, for critique round 1)
date: 2026-12-26
author: Solution Architect
issue: TICK-39
proposes: "ADR-027 (Part A: D1 to D8) and ADR-028 (Part B: D9 to D15)"
---

# RFC-053: database encryption, outage alert, environments

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. This RFC is checked against ADR-001's I1 to I9 instead (section 7).

**What changes:** all traffic to our databases is encrypted, and each program checks that it has reached the right database. Two people get a message within minutes when our workflow engine stops, while there is most of a day left to fix it. We also fix which copies of the platform exist (development, tests, a rehearsal copy, and the live one) and ban customer data from every copy but the live one.
**Why:** today passwords and ticket contents cross the internal network unencrypted. If the workflow engine is down for a day, waiting work is thrown away, and nobody would be told. No rule stops someone from copying live data to a test system.
**What you'll see when it's done:** a program pointed at an unencrypted or wrong database refuses to work and says why. Stopping the workflow engine on the rehearsal copy sends an email about five minutes later. A copy of the live database doesn't work with the rehearsal programs.

**Codes used below:**
- **Temporal** = the engine that runs our workflows. **Outbox** = the table where a saved change also books workflow starts and signals. **Relay** (`nava-relay`) = the program that sends outbox rows to Temporal. **Dead** = the relay has given up on a row; nothing sends it later. **`MaxRedeliveryAge`** = the age at which it gives up.
- **Head** = the oldest unsent row for one workflow; only heads are sent. **Attempt** = one time the relay claimed a row. **Sealing** = chaining audit entries so tampering shows (ADR-004). **Date sweep** = the hourly check for due dates (ADR-019).
- **PgBouncer** = the connection pooler between our services and PostgreSQL. **Keycloak** = our login server. **CA** = certificate authority: a key that signs certificates, and the public file that lets a program check them. **`verify-full`** = the PostgreSQL client setting that encrypts, checks the certificate's signer and checks the server's name.
- **Pod** = one full copy of the platform for a group of tenants, not a Kubernetes pod (ADR-021; not built yet). **Shared group** = what all pods share: Keycloak, the directory, the router, mail and monitoring. **Tenant** = one customer.
- **Prometheus** = collects metrics and evaluates alert rules. **Alertmanager** = the Prometheus project's program that sends a firing alert to people.
- **Compose** = the development setup, `compose.yaml`. **I1 to I9** = the ground rules in ADR-001. **ADR-020** = 512 Temporal shards. **ADR-022** = removing a tenant. **ADR-023** = stored secrets. **TICK-31** = customers' configuration change sets. **TICK-40** = access by our support staff. **O*n*** = owner decision, **U*n*** = unverified assumption, **R*n*** = risk, **CI-*n*** = test.

## 1. Summary

- **Part A can be planned and built now.** It needs nothing from Part B. It must be done before the first production customer.
- **Database connections:** `verify-full` on every hop, Temporal's and Keycloak's included, in every environment. Our own offline CA issues the certificates, one CA per pod. No vendor, no new running service.
- **Alert:** email after **5 minutes** without Temporal, with **at least 22 h 55 min** left before the first row can be dropped. A second alert watches the age of the waiting rows, because the first can't see every kind of outage.
- **Environments:** development, CI, one staging, production. **Staging holds invented data only. No copy of production, masked or not.**
- **Main trade-offs:** certificates are renewed by hand once a year, per pod. Bugs that show only on real data must be studied in production.
- **For the owner:** hosting, the cost of staging, and the names of two people (section 6). None of these blocks the start of Part A.

## 2. What is true today

Read in the code at `b094b13`.

| Fact | Where |
|---|---|
| All services connect with `sslmode=disable`. PgBouncer and PostgreSQL have no TLS settings, and `pg_hba.conf` accepts unencrypted logins | `compose.yaml`, `deploy/compose/pgbouncer/pgbouncer.ini`, `db/pg_hba.conf` |
| Four programs bypass PgBouncer: `migrate`, `temporal-schema`, `temporal-server`, Keycloak | `compose.yaml` |
| **Nothing issues production certificates, Temporal's included.** The only generator says "Never use them outside a developer machine" | `temporal-server/internal/devcerts` |
| `MaxRedeliveryAge` is **24 hours, confirmed**, counted from the row's `created_at`, not from its first attempt | `internal/relay/relay.go:39`, `backoffSQL`, `claimSQL` |
| A row dies when a send fails at that age, or when it is claimed again at that age after an earlier attempt, **even if Temporal is back**. A row that was never attempted isn't dropped at claim | same |
| Retries are at most 5 minutes apart | `relay.go`, `BackoffMax` |
| Rows can be booked ahead: up to 5 minutes (sealing) and 1 hour (date sweep) | `docs/architecture/date-sweep.md`, ADR-004 |
| The relay already reports `nava_dependency_degraded{dependency="temporal"}`, checked every second | `internal/platform/health`, `cmd/nava-relay/main.go` |
| No alert rule covers Temporal or the relay. No Alertmanager exists, so no alert reaches a person | `deploy/compose/prometheus` |
| A dead sealing chain or date sweep can be restarted through the API. **Any other dead row can't be sent again:** no tool exists, and purge deletes it after 30 days | rule files, `00002_platform_tables.sql` |

## 3. Decisions

### Part A1: encrypted database connections (ADR-027)

| # | Decision | What it prevents |
|---|---|---|
| **D1 · every hop, checked** | Every TCP connection to PostgreSQL uses TLS 1.2 or later with `verify-full`: service to PgBouncer, PgBouncer to PostgreSQL, the four direct clients, and any standby or backup connection. The one exception is `db-roles`, which uses the Unix socket and has no network. Settings per hop are below. | Reading passwords and records on the network. A fake or wrong database server, which plain `require` doesn't detect |
| **D2 · our own CA, one per pod** | Each pod has a **database CA**, separate from Temporal's two CAs. The shared group has its own for the Keycloak and directory databases. Every environment has its own set. A certificate names its server, pod and environment, for example `pg.pod1.prod.internal`. | A service in one pod accepting another pod's database. Also, Temporal takes identity from the certificate name alone, so its CA must sign nothing else |
| **D3 · how certificates are issued** | A new command, `nava-certs` (Go standard library only), run by an operator. It creates a CA, issues certificates and lists expiry dates. It also issues Temporal's certificates, which have no production issuer today. **The CA's private key never goes on a server.** It is stored offline with the same two people who hold the ADR-023 keys. CA: 5 years. Server certificate: 397 days, renewed when 60 are left. | A new service to run and protect. Anyone who takes over a server issuing certificates |
| **D4 · refuse, don't warn** | A service refuses to start if a database setting isn't `verify-full`. PostgreSQL rejects unencrypted TCP logins. `temporal-server` refuses a store without `tls.enabled` and `enableHostVerification`. The only exemption: `NAVA_ENV=dev` **and** a loopback address. **Compose is not exempt**, so CI tests the same path as production. | One forgotten setting that silently falls back to plain text: the client default, `prefer`, does exactly that |

**Settings per hop**

| Hop | Setting |
|---|---|
| Services to PgBouncer | `sslmode=verify-full&sslrootcert=/run/db-tls/ca.pem` in each `NAVA_*DATABASE_URL`. PgBouncer: `client_tls_sslmode = require`, with its certificate and key |
| PgBouncer to PostgreSQL | `server_tls_sslmode = verify-full`, `server_tls_ca_file`. `host=` must be the name in the certificate |
| PostgreSQL | `ssl = on`. In `pg_hba.conf`, the TCP login lines become `hostssl`, and `hostnossl all all … reject` goes above them. The superuser and backup rejects stay as they are |
| `temporal-server`, both stores | `tls: {enabled: true, caFile: …, enableHostVerification: true}`. With `false`, Temporal 1.29.7 uses `require` and doesn't check the name. It ignores `serverName` for PostgreSQL |
| `temporal-schema` | `SQL_TLS=true`, `SQL_TLS_CA_FILE`; never `SQL_TLS_DISABLE_HOST_VERIFICATION` |
| Keycloak 26.8.1 | `KC_DB_TLS_MODE=verify-server`, `KC_DB_TLS_TRUST_STORE_FILE` |
| `migrate` | `PGSSLMODE=verify-full`, `PGSSLROOTCERT` |

**The check (D4)** is one function on the parsed `pgx` configuration, fallbacks included, not on the text of the URL. It refuses when TLS is off, when `InsecureSkipVerify` is set or when no server name is set. Every `cmd/*` that opens a pool calls it, including the paths outside `config.databaseURL`: the worker's slot URL and `nava-db`.

**Renewing**
- **Server certificate:** replace the files, then reload PostgreSQL and PgBouncer. Both use the new files for new connections. No service restarts.
- **CA:** (1) give every client a file with the old and new CA, and restart them, because `pgx` reads the file once; (2) issue new server certificates and reload; (3) remove the old CA and restart again.
- **Leaked server key:** we keep no revocation list, so the CA must be replaced, as above, at once.
- **Expiry alert:** `nava-purge`, which already reports platform-wide gauges, starts a TLS handshake with each address in `NAVA_DB_TLS_PROBE_ADDRS` every hour, without logging in, and reports `db_tls_cert_expires_seconds`. Warning under 30 days, critical under 7, and an alert when the gauge is missing.

**A trap for the implementer:** PostgreSQL refuses a private key file that others can read, and files mounted from Windows look readable to all. In compose, a one-shot container should write the certificates into a named volume with the right owner and mode.

### Part A2: the Temporal outage alert (ADR-027)

| # | Decision | What it prevents |
|---|---|---|
| **D5 · two signals** | Alert on **reachability** (fast) and on the **age of failing rows** (complete). Rules are below. | The reachability check asks only Temporal's front door (`GetSystemInfo`), so it can stay green while Temporal can't reach its database. The age catches that, and also a single row that keeps failing |
| **D6 · a new gauge** | The relay reports `outbox_relay_oldest_retrying_seconds` every 60 s: the age, from `created_at`, of the oldest unsent row with **2 or more attempts**, or 0. It withdraws the gauge when the read fails. No tenant label; the log line names the tenant. | False alarms: a healthy date-sweep row is already an hour old at its first attempt |
| **D7 · who gets it** | One **Alertmanager** per environment, outside the pods. It emails **two named people** (O3) through a mail account that doesn't depend on the platform. Critical alerts repeat every 4 hours until they clear. | An alert that nobody sees |
| **D8 · watch the watcher** | An always-firing alert is sent every few minutes to staging's monitoring, which emails the same people if it stops for 15 minutes. It carries no customer data, and nothing flows back. | Monitoring that fails together with production |

**Rules** (new file `deploy/compose/prometheus/rules/relay.yml`, with tests, grouped by environment and pod)

| Alert | Fires when | Time left before the first row can die |
|---|---|---|
| `TemporalUnreachable`, critical | Every relay in the pod reports Temporal as failing for **5 min** | **At least 22 h 55 min** |
| `OutboxRedeliveryLate`, critical | Oldest failing row is over **2 h** old, for 5 min | **21 h 55 min** |
| `OutboxRedeliveryUrgent`, critical | The same row is over **12 h** old | **12 h** |
| `OutboxRowsDead`, critical | Any row was marked dead for its age | **None. Work is already lost** |
| `RelayCheckDown`, critical | A pod reports no relay metrics for 5 min | Unknown: we are blind |

**How the time is counted.** The worst row is a date sweep booked 1 hour before the outage starts. It dies at age 24 h, which is **23 h into the outage**. Take away 5 minutes and 22 h 55 min are left. Collecting the metric and sending the email add about 2 minutes (estimate).

```mermaid
flowchart LR
    A["Outage starts"] --> B["+5 min<br/>first email"]
    B --> C["+1 h to +2 h 5 min<br/>second alert"]
    C --> D["row 12 h old<br/>urgent alert"]
    D --> E["row 20 h old<br/>target: Temporal is back"]
    E --> F["row 24 h old<br/>rows start to die"]
```

- **The target is to have Temporal back before the oldest row is 20 h old.** That leaves 4 hours to send the backlog. Failed rows retry within 5 minutes, but the relay takes only 2 rows per tenant per poll. At an assumed 10 rows a second for one tenant, 4 hours clears 144,000 rows. **The real speed isn't measured (U2).**
- **Why 2 hours, not 1:** a sweep row is already up to an hour old when it is first tried. At 1 hour, any short Temporal restart could raise the alarm.
- **Why email is enough:** almost 23 hours remain, so a paid paging service isn't needed for this alert.
- **`OutboxRowsDead` needs a code fix.** Rows killed at claim are only logged today (`Relay.Claim`), so the counter misses them. They must count as `outcome="dead"`, and the counter must start at 0.
- **`RelayCheckDown` must compare per pod** (`up` without the gauge). A plain `absent()` stays quiet while any other pod reports.
- **The query** should use a new partial index, `outbox (created_at) WHERE dispatched_at IS NULL AND dead_at IS NULL AND attempts >= 2`. It is almost empty in normal running. The Postgres specialist should confirm it.
- **The runbook** (`docs/operator/temporal-outage.md`) says how to check Temporal and its database, what to do when 20 h can't be met, and how to list dead rows by kind and restart sealing and date sweeps.

### Part B: environments (ADR-028)

| # | Decision | What it prevents |
|---|---|---|
| **D9 · four environments** | **Development** (a laptop, compose), **CI** (created per run), **staging** (one, permanent), **production** (the pods and the shared group). Staging runs production's configuration, 512 shards included, on smaller machines. It exists before the first production customer. | Finding production-only faults in production |
| **D10 · data rule** | **Customer data lives only in production.** All others hold data generated by code in the repo. **No production copy leaves production, masked or not.** That covers database and Temporal backups, workflow histories, Keycloak's database, logs, traces, and PostgreSQL's planner statistics, which contain real values. Row counts and sizes may leave. | A tenant's data in a place with weaker access rules, and copies that ADR-022's deletion report would miss |
| **D11 · the database knows where it belongs** | A one-row table, `installation (environment, pod_id)`, is written once by `nava-db`. Every service compares it with its own settings on **each new connection** and refuses a mismatch. Runtime roles may only read it. `NAVA_ENV` takes `dev`, `ci`, `staging` or `production`; unset still means production. | A restored production database coming to life in staging, or a service in pod 1 writing to pod 2's database |
| **D12 · nothing shared** | Each environment has its own CAs, Keycloak, passwords, ADR-023 keys, backup key and monitoring. No network route joins production to another environment, except D8's one outgoing message. CI holds no production login. Staging mail goes only to an allow-list of our own addresses. | One leaked test password opening production. Test mail reaching a customer |
| **D13 · releases** | CI builds an image once. **The same image, by digest,** goes to staging, then to production one pod at a time. It moves on after the acceptance kit passes on staging and 24 hours without a critical alert. The Technical Lead may shorten that for a security fix and records why. Non-secret settings live in the repo per environment, and a change follows the same path. | Shipping something other than what was tested |
| **D14 · customers' configuration** | A customer tries out configuration in a **second tenant of its own inside production**, not in our staging. Promotion copies configuration only, never records, as a versioned file, so the two tenants may be in different pods. The change-set format and rollback are TICK-31's RFC. | Customers depending on our staging, or customer data landing there |
| **D15 · practising a restore** | Backup restores are practised **inside production's boundary**, on a separate host with production's access rules and no outgoing traffic. **Relay, workers and mail stay off.** The copy is deleted within 7 days (proposed). | A restored copy sending real emails and webhooks a second time. A backup nobody has tested |

**Why not masked copies?** Tenants define their own fields, and people type names and passwords into comments and attachments. We can't prove that a mask found everything. Staging uses generated tenants with realistic sizes and shapes instead.

**How D10 is enforced**

| Way it could happen | What stops it |
|---|---|
| Whole database or backup restored elsewhere | D11 refuses. D12's backup key isn't there |
| A staging service pointed at production | No route, a different CA, a different password, and D11 |
| Someone exports single tables by hand | **Only access rules:** few people hold production logins, and TICK-40 designs and logs that access. D11 doesn't see it (R3) |

### Pods: what each one has

Until pods are built, production is one pod plus the shared group, with the same names, so nothing is renamed later.

| | Each pod | Shared group, one per environment |
|---|---|---|
| Database | Own PostgreSQL for the platform and Temporal | Keycloak's, and later the directory's |
| Database CA | Own | Own. Pods get its public file, to reach the directory |
| Temporal's two CAs | Own | None |
| Certificates to renew each year | PostgreSQL, PgBouncer, each standby, and Temporal's 8 | PostgreSQL |
| `installation` row | `production`, `pod1` | `production`, `shared` |
| Alerts | Own series, labelled `pod`. One pod's outage names that pod and leaves the others quiet | One Prometheus and one Alertmanager |

- **A move between pods** (ADR-021): the job `nava-move` connects to both databases. It holds both public CA files and uses the matching one for each connection.
- **Staging gets a second pod when pods are built,** to rehearse moves (ADR-021's request).
- **A customer's own installation** is a production environment by itself. That customer runs `nava-certs` and holds its keys.

## 4. Options considered

**Who issues the certificates**

| Option | Why not |
|---|---|
| **Our own offline CA** | **Chosen** |
| A certificate service (Vault, step-ca, cert-manager) | One more service that must be up and protected, for about a dozen certificates per pod a year. Revisit at more than 5 pods |
| A public CA | It doesn't sign internal names, and it publishes every name it signs |
| The hosting provider's CA | Only if we rent PostgreSQL (O5). The design still works: the client gets the provider's CA file |
| Reuse Temporal's CA | It would mix database certificates with the ones that grant access to Temporal |
| One database CA for all pods | A service would accept another pod's database |

**Other rejected options**

| Option | Why not |
|---|---|
| Rely on a private network, or a VPN between hosts | Doesn't show which server answered. Any program on the network can still listen |
| `sslmode=require` | Encrypts, but accepts any server |
| A client certificate per database role | PgBouncer ends the connection, so PostgreSQL would never see it. Passwords stay the login |
| Alert only on reachability | Misses a Temporal that answers but can't work |
| Alert only on age | Up to 2 hours later than needed |
| Raise `MaxRedeliveryAge` | Workers remember signals for 48 h, so a row must die well before that or a signal could act twice (I7). It buys hours, and nobody would know |
| Stop the clock while Temporal is down | Same limit, and more state in the relay. Reconsider if `OutboxRowsDead` ever fires |
| Staging as a tenant or a flag in production | Can't rehearse an upgrade of the database, Temporal or Keycloak |
| A permanent test environment besides staging | CI already makes a fresh one per run |

## 5. Tests

| # | Test | Catches |
|---|---|---|
| CI-1 | In compose, `pg_stat_ssl` shows TLS for every PostgreSQL session from the network. PgBouncer's `SHOW CLIENTS` shows it for its clients | A hop left out |
| CI-2 | Unencrypted login to PostgreSQL and to PgBouncer: refused | `pg_hba.conf` order; `client_tls_sslmode` |
| CI-3 | A certificate from another CA, a wrong name and an expired one: refused by a service, PgBouncer, `temporal-server`, `temporal-schema`, `migrate` and Keycloak | A client that encrypts without checking |
| CI-4 | Each `cmd/*` with `disable`, `prefer`, `require` and `verify-ca`: doesn't start, and the message has no password. The `dev` exemption works only on loopback | A pool that skips the check |
| CI-5 | New certificate and reload: new connections use it, no service restarts. CA replacement with both CAs: no failed request between the restarts | A renewal that causes an outage |
| CI-6 | Rule tests: each alert fires at its threshold and not before. A 10-minute Temporal restart with an hour-old sweep row fires no age alert. Two pods, one silent: `RelayCheckDown` names it | Wrong thresholds; `absent()` |
| CI-7 | Real PostgreSQL: the gauge ignores a row's first attempt, counts its second and returns to 0. A row killed at claim raises the dead counter | False alarms; silent loss |
| CI-8 | On staging, stop Temporal: the email arrives. Stop Alertmanager: staging's email arrives | Rules that work but reach nobody |
| CI-9 | A database marked `production`, services set to `staging`: every service refuses, and the relay sends nothing. The same for `pod1` and `pod2` | D11 gaps |
| CI-10 | No runtime role can change `installation` | A service relabelling its database |
| CI-11 | Staging mail to an address off the list isn't sent | Test mail to a customer |

No operation in the public API is added or changed.

## 6. For the owner, vknavaladi

These involve money, vendors or people. **None blocks the start of Part A's code.** O3 is needed before the alert can reach anyone. O1 and O2 are needed before the first customer.

| # | Decision | My recommendation | Cost |
|---|---|---|---|
| **O1** | Where production runs (vendor and region) | Your choice; nothing here depends on the vendor. | About **$493 a month** for one pod at 50 seats with everything doubled, by our cost model's example prices, not a quote |
| **O2** | Pay for a permanent staging | Yes, before the first customer | About **$259 a month** on the same example prices, nothing doubled. A second pod later adds somewhat less than that again |
| **O3** | Which two people get the alerts, and which mail account sends them | You and one other person, using a mailbox outside the platform | None if you have a mailbox |
| **O4** | An outside service that checks our monitoring | No. Staging does it (D8) | None. It becomes a vendor only if you decline O2 |
| **O5** | Run PostgreSQL ourselves, or rent it | Run it. Our rules need control of PostgreSQL's login file and a restricted backup role, which rented databases often don't give. Check per vendor | Rented costs more; I have no quote |
| **O6** | Who holds the offline certificate keys | The same two people as for the stored-secrets keys (ADR-023, question Q1, still open) | None |

## 7. Invariants

| Invariant | Effect |
|---|---|
| **I1** tenant wall | Holds. `installation` has no tenant data. It joins `db/global-tables.yaml` and the allow-list |
| **I2** tenant source | Holds. `installation` names an environment and a pod, never a tenant |
| **I3** least privilege | Holds. Runtime roles get `SELECT` on one table; `nava_relay` already reads the gauge's columns. No new role |
| **I4, I5, I8, I9** | Not touched |
| **I6** outbox only | Holds. D15 keeps restored copies from sending |
| **I7** nothing twice | Holds. `MaxRedeliveryAge` stays at 24 h, below the 48 h window |

**Amends, if accepted:** ADR-020's production configuration (TLS in both stores, and a start-up check); ADR-021 D1 (names each pod's CAs). ADR-001 D22's separate Temporal CAs are unchanged.

## 8. Risks

| # | Risk | Owner | Look again when |
|---|---|---|---|
| R1 | PgBouncer sees all database traffic unencrypted in its memory | Security & Multi-Tenancy Reviewer | It shares a host with other software |
| R2 | A leaked server key works until the CA is replaced | Solution Architect | More than 5 pods, or one leak |
| R3 | Someone with a production login can still copy tables out | Security & Multi-Tenancy Reviewer | TICK-40 is designed; needed before the first customer |
| R4 | Dead rows other than sealing and date sweeps can't be sent again. A dropped approval or workflow start is lost | Technical Lead | `OutboxRowsDead` fires once |
| R5 | **Keycloak, telemetry and metrics still use plain HTTP inside the network.** This RFC covers databases only. Once pods share Keycloak, logins cross hosts | Solution Architect | Before the first production customer |
| R6 | Until staging exists, nothing notices that production's monitoring has died | Technical Lead | Staging exists |
| R7 | Faults that need real data are harder to reproduce | Technical Lead | Two such bugs in a quarter |

## 9. Unverified

| # | Assumption | How to settle it | CPU slot? |
|---|---|---|---|
| U1 | TLS on both hops keeps the 50 ms read and create budgets. Connections are pooled, so I expect a small effect | Timed run with TLS on and off | **Yes** |
| U2 | The relay clears a day's backlog in 4 hours | Fill the outbox, then start Temporal | **Yes** |
| U3 | Every client refuses a wrong name in our pinned versions. The settings come from vendor documentation and Temporal's 1.29.7 source; I ran nothing | CI-3 | No |
| U4 | The new index makes the gauge cheap during a long outage | `EXPLAIN` on a small table first | Only at full scale |
| U5 | One person can belong to a customer's live and trial tenants. ADR-001 D26 requires a sign-in that names exactly one organization | TICK-31's RFC | No |

U1 doesn't change the decision: production needs encryption either way. A miss would be tuned in the task that measures it.

## 10. Order of work

| Step | What | Depends on | Estimate |
|---|---|---|---|
| 1 | D1 to D4: encryption, `nava-certs`, expiry alert | Nothing | 2 tasks |
| 2 | D5 to D8: gauge, rules, Alertmanager, runbook | Nothing; O3 to go live; D8 needs staging | 1 to 2 tasks |
| 3 | D11: `installation` row | ADR-028 | 1 task |
| 4 | D9, D12, D13: staging and releases | O1, O2 | After hosting is chosen |
| 5 | D15: first practised restore | Backups, which no document designs yet | Before the first customer |

Steps 1 and 2 can run at the same time. The estimates are mine; the Technical Lead owns the plan.

## 11. Questions for reviewers

1. **Technical Architect:** does PgBouncer 1.24.1 apply `verify-full` with the `host=` name of each `[databases]` entry, and does our `auth_query` login work unchanged over TLS?
2. **Security & Multi-Tenancy Reviewer:** is R5 acceptable as a separate decision, or must Keycloak's traffic be in Part A? Is access control alone enough for R3 until TICK-40?
3. **Postgres & Data Modeling Specialist:** is the partial index right for D6? Is one extra read per new connection acceptable for D11 behind PgBouncer?

## Sources

Read 2026-12-26: [PgBouncer configuration](https://www.pgbouncer.org/config.html); PostgreSQL 16 [server TLS](https://www.postgresql.org/docs/16/ssl-tcp.html), [client TLS](https://www.postgresql.org/docs/16/libpq-ssl.html) and [pg_hba.conf](https://www.postgresql.org/docs/16/auth-pg-hba-conf.html); Temporal v1.29.7 `common/persistence/sql/sqlplugin/postgresql/session/session.go`, `common/auth/tls.go`, `tools/sql/main.go`; [pgx `pgconn/config.go`](https://github.com/jackc/pgx/blob/master/pgconn/config.go); Keycloak 26.8.1 `docs/guides/server/db.adoc`; [Prometheus alerting practices](https://prometheus.io/docs/practices/alerting/). Costs: `docs/quality/cost-model-x4.md`.
