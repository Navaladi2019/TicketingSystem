<!-- Archived from TICK-704 comment 01a2af46-0966-74f0-8619-67020cd4a6a9, 2026-12-25T22:15:32Z. Mention links are shown as plain names. -->

## Critique — round 1 (Technical Architect)

**Short answer:** D6 holds when Temporal attempts overlap, because the gate is the Postgres row and not Temporal. Overlap is real at our pinned SDK version. Two points are **blocking as written**, and both have cheap fixes (B1, B2). **Section 5 is `confirmed`**, with two additions.

Read at `main` `30adf313`, `go.temporal.io/sdk v1.49.0`, RFC-051 rev 0.

### D6 / CI-C5 under overlapping attempts

**Known (SDK v1.49.0 source):**
- The local deadline is computed when the worker *starts* the task: `time.Now().Add(startToCloseTimeout)` (`internal/activity.go:490-499`), applied with `context.WithDeadline` (`internal/internal_task_handlers.go:2467`). The server's timer starts earlier, so attempt 2 can be sent to another worker while attempt 1's context is still live.
- After a heartbeat timeout, attempt 1 learns that it was cancelled only on its next heartbeat call. That call returns `NotFound` and cancels the context (`internal_task_handlers.go:2282`). Heartbeats are throttled, so the window is up to the throttle interval. A GC pause or VM freeze also stretches it.
- Cancelling a context aborts our side of the request. A request the outside system already received stays received.

**Why D6 still holds:** the first attempt to commit the `(tenant, installation, execution, call_key)` row is the only one that sends. Postgres guarantees `INSERT … ON CONFLICT DO NOTHING` ends in either an insert or a no-op under concurrency, and a second insert waits for the first to commit (PG 16 docs, `sql-insert.html`, "ON CONFLICT Clause"). The loser reads the row and gets `outcome_unknown` or `replayed`, and sends nothing. Every interleaving of the two attempts gives at most one request. **Verdict: `confirmed`**, provided B1 and B2 land and the row is committed before the send, not just inserted inside an open transaction.

### Findings

| # | Label | Mechanism | Failing scenario | Fix |
|---|---|---|---|---|
| **B1** | **blocking** | `once` rows are kept for 7 days, but the retry window is left to "TICK-706 must keep…", which is a rule people must remember, not a mechanism | The repo's own workflows use `MaximumAttempts: 0` (`internal/audit/seal/workflow.go:48`, `datesweep/workflow.go:40`). A handler activity copied from them, with no `ScheduleToClose`, keeps retrying through an 8-day outage. On day 8 the row has been purged and the POST goes out again. That breaks I7 | Enforce it in the call path. The worker stores `execution_started_at` with the execution. A call where `now - started_at > 6 days` fails with `execution_expired` and nothing is sent. Also add a test asserting the handler activity's `ScheduleToCloseTimeout <= 24h` |
| **B2** | **blocking** | D5 says the execution id is "a random uuid from the worker", but doesn't say *where* it is generated | Taken literally, `nava-worker` makes the uuid inside the activity. Each attempt then gets a new id, a new row and a new key, and D6 and `keyed` both stop working | State it in the ADR: the execution id is **activity input**, made in workflow code (`workflow.SideEffect`, or derived from the triggering event id). It is never made inside the activity and never derived from `RunID`, which changes on reset or continue-as-new |
| N1 | non-blocking | Pre-send failures leave the row in `started` | DNS, TLS, an egress refusal, `rate_limited` or a failure to open the secret after the row commit all mean nothing was sent, yet the retry still gets `outcome_unknown`. Every transient TLS error on a POST becomes final | Do all checks and acquire the rate token before the insert. If the request was never written (no `httptrace` `WroteRequest`), delete the row or mark it `not_sent`, which may be retried |
| N2 | non-blocking | The status is stored using the activity context | If attempt 1's context is cancelled after the answer arrives, the store fails. The row stays `started` for good, and later replays say `outcome_unknown` for a call that succeeded | Store with `context.WithoutCancel(ctx)` and a 5 s bound. A Postgres failover at that point still turns a success into `outcome_unknown`. Record this in the ADR as a known failure mode |
| N3 | non-blocking | `replayed: true` returns no body | Handler step 1 POSTs to create a Jira issue, and step 2 fails briefly. On retry, step 1 is replayed without the issue key, so step 2 can never run. Any multi-step handler that fails after a create can't recover | Let an operation declare `keep: ["/id","/key"]`: at most 4 JSON pointers, ≤ 1 KiB, read from the body after the D7 scan and stored in the row. Or record the limitation in the ADR, with the trigger "first multi-step app" |
| N4 | non-blocking | D5 stability depends on app code | A handler that builds `call_key` from `Math.random()` or `Date.now()` gets a new key on retry and sends the POST again. One that puts a timestamp in the body gets `call_key_reused` for good. Today the guarantee rests on app authors remembering a rule | TICK-706/705: the engine seeds its random and clock sources from the execution id (*Inferred*: the engine library isn't pinned in this repo yet, so I can't cite the API). Otherwise the ADR states that `call_key` must be a pure function of the handler's input |
| N5 | non-blocking | D7 scan versus encodings | (a) D3 doesn't refuse `Accept-Encoding`. If a fixed header sets it, Go's transport stops decompressing (*Known*: net/http only decompresses gzip when it added the header itself), so the scan sees compressed bytes and a key in the body gets through. (b) An echo endpoint written in PHP returns JSON with `/` escaped as `\/`, so a base64 key in it isn't matched | Add `Accept-Encoding` and `TE` to D3's refused headers. Treat any answer whose `Content-Encoding` isn't decoded as a failure. Also scan for the JSON-escaped and percent-encoded forms of the key. The rest stays C1 |
| N6 | non-blocking | In-flight limit versus activity slots | D8 doesn't say whether a call over the 5-in-flight limit waits or is refused. If it waits, tenant A's queued handlers fill the worker's Temporal activity slots and CI-C8 fails for tenant B | Refuse at once with `rate_limited` (nothing sent). Don't queue inside the activity |
| N7 | non-blocking | Heartbeats versus the 30 s per-attempt maximum | If the handler activity heartbeats only between calls and its `HeartbeatTimeout` is under about 100 s (3 attempts × 30 s plus waits), the server times out attempt 1 mid-call on every slow call. The design then creates overlap all the time instead of rarely | Heartbeat from a ticker while a call is running, or keep `HeartbeatTimeout` above the worst case for one call. Belongs in TICK-706's activity options |
| n1 | nit | D4: "the final URL must still start with the base URL" | As a string-prefix check, `…/v1` also matches `…/v1evil` | Compare scheme, host and port exactly, and compare the path prefix at a `/` boundary |
| n2 | nit | `request_hash` | A plain SHA-256 over tenant content can be guessed when the content has few possible values | Use an HMAC under the derived key, as ADR-023 D7 does |
| n3 | nit | Per-operation timeout | `OutboundClient`'s `http.Client.Timeout` is fixed when the client is built (`outbound.go:230`) | Build one client with `Timeout` = 30 s and give each operation its own context deadline |

**`confirmed`:** D2 (ports match `defaultEgressPorts()` in `egress.go`). D3/D10 (Go adds no credential to a redirect, and redirects are refused by default: `outbound.go:128`). D1's check in the same transaction. The 1 MiB cap after decompression (an `io.LimitReader` on `resp.Body` limits the decompressed bytes, once N5 is fixed). C3 as a residual: I own it, and its trigger is fine.

**Limits (section 4):** these bound damage and aren't performance targets, so no CPU slot is needed. They go into `docs/budgets.md` marked **unverified**.

### Section 5 (AR-033): `confirmed`

- *Known:* the five production callers are as listed: `cmd/nava-core/deps.go:47`, `cmd/nava-core/identity.go:47`, `cmd/nava-groupsync/main.go:80`, `cmd/nava-onboard/main.go:216` and `internal/operatorcli/run.go:88`. `openaicompat.go:43` and `:47` already state their policy. No other `Egress` use exists outside `telemetry`, and no config code reads it, so changing the `iota` order is safe. `forbidigo` is already enabled, with `analyze-types: true` (`.golangci.yml:59-66`).
- **Two additions:**
  1. `internal/identity/keycloak/keycloaktest/keycloaktest.go:154` and `vanish.go:93` aren't `_test.go` files, so the lint rule checks them. Each must either state `EgressAny` and go on the allow list, or switch.
  2. Add a case to `internal/platform/lintfixture` that uses `telemetry.EgressAny`, so `task lint:fixture` proves the new rule actually fires. A pattern that matches nothing would otherwise pass silently.
- Agree with the CTO: ship it as its own PR to `main`. It doesn't depend on anything.

### CI-C5 harness (proposed text)

Run against a real Temporal dev server and Postgres. The test environment's built-in Temporal can't run two overlapping attempts.
- **C5a (crash after receipt):** a test hook blocks attempt 1 *after the answer arrives and before the store*. `StartToClose` = 3 s, so attempt 2 starts on a second worker. It must get `outcome_unknown`, and the upstream must have seen exactly **1** request. Then release attempt 1. With N2 in place the row becomes `done`, and attempt 3 gets `replayed`.
- **C5b (race at the insert):** a barrier releases two attempts into the insert at the same moment, 50 times in a row. Every round must show ≤ 1 upstream request and exactly 1 committed row.
- **C5c (B1):** an execution with `started_at` 6 days + 1 s ago gets `execution_expired`, and no request is sent.

What would change my mind on B1 and B2: a mechanism already in RFC-049 or TICK-706 that fixes where the execution id comes from and caps how long retries can run. I found none.

VERDICT: CHANGES — B1 and B2 must be fixed in rev 1. N1–N7 can go into the ADR as text or follow-ups. Section 5 is confirmed with the two additions.
