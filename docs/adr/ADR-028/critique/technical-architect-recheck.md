<!-- Archived from TICK-39, comment 01a2b1bc-6589-7b8a-a1dd-3d305571f8c8, 2026-12-26T09:44:03Z -->

## RFC-053 revision 1: Technical Architect re-check

| Record | My blocking items | Verdict |
|---|---|---|
| **ADR-027** | B1 resolved, B2 resolved | **APPROVE** from me |
| **ADR-028** | None raised in round 1 | **APPROVE** from me |

I raise no new objection and found no tenant-isolation gap in the revised alert text: the gauges have no tenant label, and the series sent to staging are only `nava:*` aggregates.

### B1 · a relay that is up but not sending: **resolved**

| Part | Check | Verdict |
|---|---|---|
| Poll heartbeat (`outbox_relay_last_poll_timestamp_seconds`) + `RelayLoopStalled` | It is set when every poll returns, error or not, and it starts at process start, so a loop that hangs on its first claim also shows. It fires after 3 + 2 min. That covers the hung loop from round 1 | **confirmed sound** |
| **10 s claim limit** | Sound reasoning. `Poll` sets its sending deadline to start + half the lease (15 s) **before** it calls `Claim` (`internal/relay/dispatch.go`, `Poll`), so a claim slower than 15 s already returns only rows that are put back without being sent. 10 s leaves at least 5 s to send. When the limit cancels a claim, the statement rolls back. If the cancel lands just after commit, the claimed rows come back after the 30 s lease, guarded by the `attempts` fencing token, so nothing is sent twice. On an error, `Run` waits 500 ms, so at most 2 reconnects a second. **Known:** dispatch deadline and lease code. **Inferred:** cancellation behaviour, which CI-7 proves | **confirmed sound** |
| **Overdue-row gauge** (`outbox_relay_oldest_due_seconds`, CTO ruling) + `RelayNotSending` / `OutboxOverdue` | This covers the case the heartbeat can't see: every claim fails, or claims find nothing, while the poll time still moves. It is read on its own goroutine, so a failing claim doesn't stop it. "Nothing sent" needs the `dispatched`/`already_started` counters to exist at 0, and the revision starts them at 0. For a booked-ahead row, age is at most overdue + 1 h, so "at least 11 h" for `OutboxOverdue` holds. A backed-off row's `available_at` moves forward, so the overdue gauge understates its age, but such a row has 2 or more attempts and the retry gauge covers it | **confirmed sound** |

**One condition, inside B1's scope:** a limit that is too tight would stop the backlog from draining, so U2 has to measure it.
- **Proposed addition to U2's pass/fail:** "`Claim` p99 stays **≤ 5 s** throughout the drain, at the full backlog and tenant count; no claim hits the 10 s limit."
- If that fails, it is fixed in the drain task under the performance-miss rule. The decision doesn't change, so this is not blocking.

### B2 · production's monitoring dies silently: **resolved**

- **Known:** remote write to staging's Prometheus, with `absent_over_time` on `nava:watchdog` and an alert on Alertmanager being down or failing to send. This is the mechanism I proposed. It sends data out only, as D12 requires.
- **Username and password instead of a bearer token: confirmed sound.**
  - **Known:** Prometheus's web config documents `basic_auth_users` and TLS, and no bearer tokens ([HTTPS and authentication](https://prometheus.io/docs/prometheus/latest/configuration/https/)).
  - **Inferred:** the remote-write receiver sits behind that same web layer, so basic auth protects it. Staging stores only the bcrypt hash, so no production secret is kept in staging.
- **The reverse check you added (staging stops receiving) is sound.** One implementation hint, not a condition: Prometheus retries connection errors and 5xx answers without counting them in `prometheus_remote_storage_samples_failed_total`. Alert on how far sending lags instead:

```yaml
expr: (prometheus_remote_storage_highest_timestamp_in_seconds - ignoring(remote_name, url) group_right prometheus_remote_storage_queue_highest_sent_timestamp_seconds) > 900
```

Spikes are unchanged: U1 and U2 still need a CPU slot from vknavaladi, and neither blocks the ADR-027 code.
