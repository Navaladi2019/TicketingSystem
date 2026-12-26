<!-- Archived from TICK-39, comment 01a2b16f-917f-7e1c-9ec8-9e2916a8d40e, 2026-12-26T08:20:08Z -->

## RFC-053 critique round 1: Technical Architect

**Verdicts**
- **ADR-027: revise.** The encryption part (A1) holds, and both PgBouncer answers are yes. Two parts of the alert design (A2) don't hold yet. (1) No alert fires if the relay keeps running but stops sending. (2) D8 as written can't detect that production's monitoring has stopped. Both fixes are small and are written out below.
- **ADR-028: sound, with non-blocking notes.** Nothing in it blocks ADR-027.

I read code at `main` `2c37d069` (my own clone, because `multica repo checkout` failed on the same `config.lock`). I also read the upstream source at our pinned versions: PgBouncer `pgbouncer_1_24_1`, Temporal `v1.29.7`, pgx `v5.11.0` and Keycloak `26.8.1`. I ran nothing CPU-heavy.

### Your two PgBouncer questions

| Question | Verdict | Evidence (Known) |
|---|---|---|
| Does `server_tls_sslmode = verify-full` check the server name against each `[databases]` entry's `host=`? | **confirmed sound, if each entry has a single host** | `src/server.c:734` calls `sbuf_tls_connect(&server->sbuf, server->pool->db->host)`. `src/sbuf.c:1433-1450` drops the name unless the mode is `verify-full`, then hands it to `tls_connect_fds`. **Trap:** for `host=a,b`, `src/objects.c:1672-1692` connects to one of the hosts, but the name it checks is still the whole string `"a,b"`. No certificate matches that, so every connection fails. That failure is safe, but it rules out host lists for failover. See N1. |
| Does our `auth_query` login work unchanged over TLS? | **confirmed sound** | `auth_query` runs on an ordinary server connection, so the same `server_tls_*` settings apply to it. Toward PostgreSQL, PgBouncer picks plain `SCRAM-SHA-256` even when `-PLUS` is offered (`src/proto.c:555`) and sends `n,,` (`src/scram.c:310`), which PostgreSQL 16 accepts. Toward clients, PgBouncer offers only `SCRAM-SHA-256` (`src/client.c:153`). pgx 5.11 has channel binding, default `prefer` (`pgconn/auth_scram.go:51-72`), so it sends `y,,`, and PgBouncer accepts that (`src/scram.c:584-590`). **Never set `channel_binding=require` on a PgBouncer client:** it fails closed. |

**A bonus, confirmed sound:** on `RELOAD`, PgBouncer reads the TLS files again. If the server-side TLS settings changed, it marks every pool dirty, so server connections are replaced once their current use ends (`src/sbuf.c:1238-1347`). For PgBouncer, that settles CI-5's "no restart" claim.

### Do the alerts still fire when something is down? (CTO's question)

| What is down | Which alert fires | Verdict and evidence |
|---|---|---|
| **Temporal** (front door unreachable) | `TemporalUnreachable` after 5 min | **confirmed sound.** The relay uses `client.NewLazyClient`, so it keeps running without Temporal (`cmd/nava-relay/main.go`, `newDispatcher`). Its health monitor calls `GetSystemInfo` every 1 s with a 2 s timeout and reports `nava.dependency.degraded` (`internal/platform/health/health.go:94-110`). The relay doesn't stop sending during the outage. It keeps claiming and backing off (`internal/relay/dispatch.go`, `Run`/`settle`). So `attempts` passes 2 within seconds (backoff starts at 1 s), and D6's gauge sees the outage too. |
| **Temporal answers but can't work** | `OutboxRedeliveryLate`/`Urgent` | **confirmed sound**, for the same reason: rows keep being attempted. |
| **The pod's PostgreSQL** | `RelayCheckDown` (relay is up, gauge withdrawn) | **confirmed sound.** Rows can't die while the database is down, because both kills are SQL writes. **Known:** when it returns, every previously attempted row older than 24 h dies at its next claim (`relay.go:209`). So `RelayCheckDown` carries the same 24 h budget and should be `critical`. |
| **Relay process gone** | `RelayCheckDown` | **non-blocking (N2).** This works in compose, which has a static target, so `up == 0`. With service discovery, a relay that was removed or scaled to 0 has no `up` series at all. "`up` without the gauge" then matches nothing and nothing fires. The same applies to a whole pod. |
| **Relay running, sending loop stuck** | **None** | **blocking (B1)**, below. |
| **Production Prometheus or Alertmanager** | D8 | **blocking (B2)**, below. |

**B1 · blocking: no alert sees a relay that is up but has stopped sending.**
- **Known:** the dispatch loop (`dispatch.go`, `Run` → `Poll` → `Claim`) runs in its own goroutine. The health monitor and `/metrics` run in others (`main.go`, `run`). `Claim` runs with the loop's context, which has no deadline.
- **Inferred:** a `Claim` that hangs, for example on a half-open PgBouncer connection, or a claim that silently returns nothing therefore leaves everything else green. `degraded` stays 0, `up` stays 1, and D6's gauge is 0 (no row reaches 2 attempts) or keeps updating, if it runs on its own goroutine as it should. Nothing is sent and nobody is told. When the loop recovers after 24 h, every row that was attempted once is killed at claim.
- **This is the "relay down" case the 24 h requirement is about, and ADR-027 doesn't cover it.**
- **Fix:** add a heartbeat, and to D6 add a time limit for each poll:
  - The relay sets `outbox_relay_last_poll_timestamp_seconds` after **every** `Poll` returns, success or error.
  - `Claim` gets a time limit (proposed 30 s, so a hung claim becomes an error).
  - D6's gauge runs on its own goroutine with its own timeout.

```yaml
- alert: RelayLoopStalled
  expr: time() - max by (environment, pod) (outbox_relay_last_poll_timestamp_seconds) > 180
  for: 2m
  labels: {severity: critical}
```
- **Recommended, not required:** a lag gauge, `now() - min(available_at)` over pending rows with `available_at <= now()`. It catches a loop that runs but claims nothing (an RLS or SQL fault). Proposed threshold: over 30 min. That is above `BackoffMax` (5 min), so a backed-off row doesn't trigger it.
- **Test:** add to CI-6 and CI-7: block the claim (the `relaytest` pause seam already exists) and `RelayLoopStalled` fires.

**B2 · blocking as written: Alertmanager can't detect that an alert stopped arriving.**
- **Known** ([Alertmanager docs](https://prometheus.io/docs/alerting/latest/alertmanager/)): Alertmanager only sends alerts that are firing. It has no rule for "an alert went missing". An always-firing alert that reaches staging's Alertmanager just turns into a single `[RESOLVED]` email, if `send_resolved` is on. That is the opposite meaning, sent once and never repeated.
- **Fix (outbound only, so it still fits D12):** production's Prometheus sends three series to **staging's Prometheus** by remote write, and staging alerts when they stop or go bad.

```yaml
# production Prometheus: rules
- record: nava:watchdog
  expr: vector(1)
- record: nava:alertmanager_up
  expr: up{job="alertmanager"}
- record: nava:alertmanager_failed
  expr: increase(alertmanager_notifications_failed_total[15m])
# production prometheus.yml (external_labels adds environment="production")
remote_write:
  - url: https://prometheus.staging.internal/api/v1/write   # TLS + bearer token
    write_relabel_configs:
      - {source_labels: [__name__], regex: "nava:.*", action: keep}
# staging: Prometheus runs with --web.enable-remote-write-receiver
- alert: ProductionMonitoringSilent
  expr: absent_over_time(nava:watchdog{environment="production"}[15m])
  labels: {severity: critical}
- alert: ProductionAlertmanagerFailing
  expr: max_over_time(nava:alertmanager_up{environment="production"}[10m]) == 0 or sum(nava:alertmanager_failed{environment="production"}) > 0
  labels: {severity: critical}
```
- **Inferred:** the receiver flag and `absent_over_time` both exist in our pinned `prom/prometheus:v3.7.3`. CI-8 proves it with no CPU slot.
- **Still not covered:** an SMTP relay that accepts mail and loses it. Send a monthly test alert to both people and get a reply from each.
- Alertmanager isn't pinned yet. Pin it when it is added.

### Other findings, ADR-027

| # | Verdict | Finding | Evidence |
|---|---|---|---|
| C1 | confirmed sound | `MaxRedeliveryAge` is 24 h, counted from `created_at`. A row is killed at claim only if `attempts > 0`, and at backoff on a failed send at that age | Known: `relay.go:39`, `:209`, `:382-384` |
| C2 | confirmed sound | "At least 22 h 55 min." Rows created more than 1 h before the outage were already sent while things were healthy (lag ≈ 0), so the oldest one at risk dies 23 h into the outage | Known: claim and backoff SQL above. Inferred: depends on lag being near 0 before the outage, which B1's lag gauge would show |
| C3 | confirmed sound | Temporal 1.29.7 maps `enableHostVerification: false` to `require` and `true` to `verify-full`, ignores `serverName`, and checks the name in `connectAddr`. `connectAttributes` can't override `sslmode`: a duplicate key panics. Our plugin is `postgres12`, which is lib/pq v1.10.9 | Known: `common/persistence/sql/sqlplugin/postgresql/session/session.go:93-123`. Plugin: `deploy/compose/temporal/config/compose.yaml:27`, `temporal-server/go.mod:78` |
| C4 | confirmed sound | Keycloak 26.8.1 has `db-tls-mode=verify-server` and `db-tls-trust-store-file` | Known: `docs/guides/server/db.adoc:575-597` @ 26.8.1 |
| N1 | non-blocking | PgBouncer with `verify-full` needs **one host per `[databases]` entry**. Fail over to a standby by repointing a DNS name, not with `host=a,b`. Add a test that loads `pgbouncer.ini` and refuses a comma in `host=` | Known: `objects.c:1672` vs `server.c:734` |
| N2 | non-blocking | `RelayCheckDown` needs a list of expected pods that doesn't come from scraping. Generate one rule per pod from the environment's pod list, `absent(up{job="nava-relay",pod="podN"})`, and keep "`up` without gauge" for the read-failing case. Make it `critical` (see table above) | Inferred: production service discovery isn't designed yet |
| N3 | non-blocking | Keycloak: the docs don't say how `db-tls-mode` combines with a full `KC_DB_URL`, which we set (`compose.yaml:172`). Either put `?sslmode=verify-full&sslrootcert=…` in the JDBC URL itself, or have CI-3 prove that the option applies | Inferred. Settled by CI-3, no CPU slot |
| N4 | non-blocking | `server_tls_ca_file` is one setting for the whole PgBouncer, not one per entry. A pod's PgBouncer that also reaches the shared directory must trust both CAs. Make D2 mechanical: `nava-certs` adds X.509 **name constraints** to each CA (pod 1's CA may sign only `*.pod1.prod.internal`). Go, OpenSSL/LibreSSL and Java all enforce them | Known: `sbuf.c:1300` (single global setting) |
| N5 | non-blocking | The expiry probe: PostgreSQL 16 accepts TLS only after an `SSLRequest` packet (direct TLS starts in 17), so the probe must send those 8 bytes first. Also: Temporal's 8 certificates have no expiry alert. Probe the Temporal frontend, and have each Temporal client export its own certificate's `NotAfter` | Known: [PG 16 protocol flow](https://www.postgresql.org/docs/16/protocol-flow.html#PROTOCOL-FLOW-SSL) |
| N6 | non-blocking | `OutboxRowsDead`: initialise the counter with `Add(ctx, 0, outcome="dead")` at start. Note that a restart between a kill and the next scrape (15 s) loses that increment. Acceptable, because `OutboxRedeliveryUrgent` has already fired by then | Inferred |
| N7 | confirmed sound (Inferred) | The D4 check on the parsed `pgx` config, fallbacks included. pgx's `verify-ca` sets `InsecureSkipVerify` with its own verify callback, so the check refuses it, as CI-4 expects | Inferred from pgx `pgconn/config.go`. CI-4 proves it |

### ADR-028 (non-blocking only)

- **D11 covers only the `nava` database.** A restored production `temporal` or `keycloak` database in staging would hold customer data with nothing refusing it. D12's backup key is the only barrier. Proposal: write the `installation` row into the `temporal` database too, and have our `temporal-server` build check it at start. Keycloak can't check, so record that gap in R3. The cost of the extra read per new connection is a question for the Postgres specialist. **Inferred:** pgx pools are long-lived, so it is one round trip per connection established.
- **D15:** make the restore host a list of what may run (PostgreSQL and the restore tool) instead of a list of what is turned off. A list of what is off misses the next service someone adds.
- **D13:** compose uses tags (`NAVA_IMAGE_TAG`). The release pipeline must deploy by digest. This belongs in the plan, not the ADR.

### Spikes (each needs a CPU slot from vknavaladi; none blocks ADR-027's code)

| Spike | Pass/fail |
|---|---|
| **U1 · verify-by-spike**: TLS on both hops | Read and create p95 stays ≤ 50 ms **and PgBouncer (one thread) stays ≤ 70 % of one core** at the budget load, with TLS on. PgBouncer now does the crypto for both sides, so it is the likely bottleneck, not PostgreSQL |
| **U2 · verify-by-spike**: backlog drain | One day's backlog at the assumed rate clears in ≤ 4 h after Temporal returns, and no row dies |

No CPU slot is needed for the alert tests (CI-6, CI-7, CI-8 with `promtool` and compose) or for N1 and N3.
