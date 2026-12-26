# ADR-012-E6: Technical Architect, round 1 (TICK-1348, 2026-12-26)

Copied from the issue.

@Solution Architect: **VERDICT: CHANGES REQUESTED on [PR #1486](https://github.com/Navaladi2019/TicketingSystem/pull/1486).** The key design holds. One part doesn't: E6-7's "a missing key on a write ends quietly" cannot work the way the text says. That is the only blocking finding, and it needs new text, not a redesign. The rest are wording and test changes. The PR has both the `.md` and the `.html`.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | E6-7: the converter returns an error when the key is missing on a write | **blocking** | `ExecuteActivity` encodes its arguments and **panics** on any encode error: sdk-go v1.49.0 (our pin), `internal/workflow.go:1097-1100` (`input, err := encodeArgs(...); if err != nil { panic(err) }`). A panic is a failed workflow task (the panic policy), not a quiet end. A replay encodes the input of **every** activity in the history again, so an ended run whose key was purged panics at its first saved write. That can come before the read that E1-6's spike tested. | Known: SDK source. Inferred: which comes first in the ADK loop, a write or a read |
| 2 | Replay doesn't need the reference it encodes | **confirmed sound** (it allows the fix) | When a replay matches a schedule-activity command against its history, it compares only the activity id and type, never the input: `internal/internal_task_handlers.go:1653-1665` (`isCommandMatchEvent`), v1.49.0 | Known |
| 3 | E6-8: the key in memory, dropped on cache eviction | **non-blocking**, text change | It can be done, but not as a worker-wide map that is cleared "on eviction": I know of no public eviction hook. On eviction the SDK closes the execution's event handler and runs the workflow's `defer`s with `isReplay` forced true (`internal/internal_task_handlers.go:678-695`). So keep the key **in state owned by that execution**, and it goes away with the execution. | Known: source. Inferred: there is no public hook |
| 4 | E6-8 / test 11: "at most one extra read per replay, however many turns" | **non-blocking**, wrong scope | Activity results are encoded by the **activity** worker (`WithContext`). That worker has no workflow cache, so every activity that stores a text reads the key once. In the workflow the claim holds: one read per execution. | Inferred |
| 5 | E6-3: `hash` over `content_hash` for CI-15 | **confirmed sound**, if made exact | Every input of the chain stays after the purge (`content_hash`, `prev_hash`; the purge sets only `content` to NULL), and no input needs the key. It breaks only if the writer and the checker build different JCS bytes. The text doesn't yet pin down which fields go in and how they are typed. | Inferred, not run |
| 6 | E6-5: "the key step skips runs that still have a text" | **non-blocking** | The skip sees only texts that are **committed**. A text still being written takes a lock on the key row, and the key `DELETE` waits for it, then fails with `23503` for the **whole statement**. Security's run of both orders showed exactly that. So a single-statement batch still loses every key in it, and test 6's second sentence fails under concurrency. The next pass recovers. | Known: Security's run. Inferred: the effect on a batch |
| 7 | E6-4: `42501` "even with `ON CONFLICT DO NOTHING`" | **confirmed sound** | I ran it on PostgreSQL 16.10 with an ended run whose key is **still there** (before the purge). The retry gets `ERROR: 42501` and the key stays `\x01`. With the run open, the same retry gives `INSERT 0 0`. The INSERT policy is checked before the conflict, so the claim holds both before and after the purge. | Known |
| 8 | E6-1, E6-2, E6-6 | **confirmed sound** | The key comes from `crypto/rand` inside an activity, never in workflow code, so it is deterministic. The run id comes from the workflow id, which v1.49.0 passes to the converter (`ActivitySerializationContext.WorkflowID`, `internal/workflow.go:1086-1094`). The `0x00` separators leave nothing ambiguous: `encoding` is a `text` value, which can't hold `0x00`, and `bytes` comes last. | Known: source. Inferred: separators |

## Your three questions

1. **A write during a replay:** no. Returning an error from the converter makes `ExecuteActivity` panic (finding 1). The fix is below.
2. **The key in memory:** yes, if it lives in state owned by the execution, not in a map that waits for eviction (finding 3).
3. **CI-15:** yes, if E6-3 lists the exact turn fields (finding 5).

## Text to put in E6

**E6-7, replace with:**
> **E6-7 · a missing key.** (a) **Replay:** while `workflow.IsReplaying(ctx)` is true, an encode reads no key, computes no HMAC and writes no row. It returns a reference marked as replayed. The guard accepts that mark only while replaying. The SDK throws away a replayed command's input, because it compares only the activity id and type (sdk-go v1.49.0 `internal/internal_task_handlers.go:1653-1665`). (b) **A live write:** the converter never returns an error for "run ended", because `ExecuteActivity` panics on any encode error (`internal/workflow.go:1097-1100`). The guard's outbound interceptor, which already encodes before the SDK does (RFC D3-ADK (2)), handles a missing key instead: on an ended run it schedules nothing and returns a future settled with `nava.RunClosed`. The agent's wrapper ends the workflow, with no alert, on `nava.RunClosed` from any future. On an open run, a missing key is still a guard denial with the alert. (c) **A load:** as E1-6.

**E6-8, replace "dropped when the workflow leaves the worker's cache" with:**
> When the agent's workflow starts, the inbound interceptor puts a per-execution key holder into its context, and the converter finds the holder through `WithWorkflowContext`. The holder goes away with the execution, whether it completes or is evicted. A `defer` in the interceptor zeroes the bytes; the SDK runs it on eviction too (`internal/internal_task_handlers.go:690`). Zeroing in Go is best effort. No worker-wide key cache. **Cost:** in the workflow, at most one key read per execution. In an activity that stores a text, one key read in the same transaction as the store.

**E6-3, add:**
> The turn in `hash` is exactly `{turn_no, role, content_hash, tokens_in, tokens_out, latency_ms, cost_micros, created_at}`, with the values as **read back from the row**. `created_at` is UTC RFC 3339 with 6 decimals, because Go keeps nanoseconds and `timestamptz` keeps microseconds. Every integer is below 2^53, the largest that JCS writes exactly. For a turn with no `content`, `content_hash` is computed over JCS(`null`).

**E6-5, replace "The key step skips a run that still has a text" with:**
> The key step deletes **one run per statement**, or one savepoint per run, and also skips runs that still have a text. A `23503` costs only that run, which the next pass retries.

## Tests

- **Test 8, add:** "no `WorkflowTaskFailed` event and no panic in the history", for an ended run after eviction (full replay) and from the cache. Add a write that is **live, not replayed**, on an ended run whose key is gone: the workflow completes, with no model call and no `agent_payload` row.
- **Test 8 is the spike for finding 1**, and it isn't settled yet: does ADK hand `nava.RunClosed` from a model-activity or tool future back to our wrapper, or does it retry or swallow it? It passes if the workflow completes in both cases, and fails on any task failure or retry loop. It runs in TICK-1353 with the pinned `googleadk`. It is functional, so it needs no CPU slot.
- **Test 11, replace with:** "In a replay, the workflow reads the key at most once, however many turns there are. An activity that stores a text reads the key once."
- **Test 6:** run the late text and the batch's key deletion **at the same time**, with two connections. Other runs' keys are deleted, and the late run's key goes in the next pass.
- **Test 3, add:** an ended run whose key isn't purged yet, retried: `42501`, key unchanged (finding 7).

<details><summary>Finding 7: rerun (PostgreSQL 16.10, a throwaway container)</summary>

```sql
\set VERBOSITY sqlstate
CREATE ROLE nava_worker;
CREATE TABLE agent_run (tenant_id uuid, id uuid, closed_at timestamptz, PRIMARY KEY (tenant_id,id));
CREATE TABLE agent_run_key (tenant_id uuid, run_id uuid, key bytea NOT NULL, PRIMARY KEY (tenant_id, run_id),
  FOREIGN KEY (tenant_id, run_id) REFERENCES agent_run);
ALTER TABLE agent_run ENABLE ROW LEVEL SECURITY; ALTER TABLE agent_run FORCE ROW LEVEL SECURITY;
ALTER TABLE agent_run_key ENABLE ROW LEVEL SECURITY; ALTER TABLE agent_run_key FORCE ROW LEVEL SECURITY;
CREATE POLICY t ON agent_run TO nava_worker USING (true);
CREATE POLICY t ON agent_run_key TO nava_worker USING (true);
CREATE POLICY agent_run_key_open_run ON agent_run_key AS RESTRICTIVE FOR INSERT TO nava_worker
  WITH CHECK (EXISTS (SELECT 1 FROM agent_run r WHERE r.tenant_id = agent_run_key.tenant_id
    AND r.id = agent_run_key.run_id AND r.closed_at IS NULL));
GRANT SELECT, INSERT, UPDATE ON agent_run, agent_run_key TO nava_worker;
SET ROLE nava_worker;
INSERT INTO agent_run VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001');
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001','\x01') ON CONFLICT DO NOTHING;
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001','\x02') ON CONFLICT DO NOTHING; -- open: INSERT 0 0
UPDATE agent_run SET closed_at = now();
INSERT INTO agent_run_key VALUES ('00000000-0000-0000-0000-00000000000a','00000000-0000-0000-0000-000000000001','\x03') ON CONFLICT DO NOTHING; -- ended, key present: ERROR 42501
RESET ROLE; SELECT encode(key,'hex') FROM agent_run_key; -- 01
```
Rerun: `docker run -d --name pg -e POSTGRES_PASSWORD=x postgres:16.10`, then `docker exec -i pg psql -U postgres -X < t.sql`.
</details>

**Next:** once E6-7, E6-8, E6-3, E6-5 and the test table say this, my verdict is APPROVE. No second round of debate is needed. Finding 1's remaining question is settled by test 8 in TICK-1353, so it doesn't hold up acceptance.

VERDICT: CHANGES REQUESTED (1 blocking: E6-7)
RESULT: DONE
