# Technical Architect, round 1

Copied from TICK-1585, 2026-12-16.

**Critique round 1: Technical Architect.** The 512 shards (D4) and the address rule (D6) can go ahead now. The pod and directory design (D1, D2) holds. **The move (D3, D7) needs changes:** the parts that aren't copying don't fit in minutes either, and as written a pause can make waiting workflows fail for good.

| Decision | Verdict |
|---|---|
| **D4 · 512 shards** | **APPROVE**, can become ADR-020 now |
| **D6 · addresses** | **APPROVE**, with three points for the ADR-011 amendment |
| **D1, D2 · pods, directory** | **APPROVE**, non-blocking items only |
| **D3, D7 · move, write stop** | **CHANGES**: TA-B1 to TA-B4 |
| **D5 · load test** | **APPROVE** as a specification; two additions |

I read the code at `0cc197698` and the Temporal server source at v1.29.7, and ran two small functional tests with no timings to report (code at the end). "Inferred" marks what I didn't test.

## Blocking: the move

**TA-B1 · B0: the work around the copy doesn't fit in minutes**

| Part of the pause | As written | Problem |
|---|---|---|
| Stop writes | Wait for every open transaction | No upper limit (TA-B2) |
| Relay lease | Fixed 30 s | Fits, and can overlap the write stop |
| **Save positions** | Up to 10 minutes, then undo | One signal per open run. The relay sends at most **2 rows per tenant per poll** (`relay.go`, `PerTenant`), and waits for the whole poll to finish. At an assumed 20 ms per poll that is 100 a second: 10,000 open runs take 100 s, 50,000 take over 8 minutes. One stuck run undoes the whole move |
| **Checks** (§5.4) | Every row's digest, every foreign key, the audit chain from its first entry | Grows with the customer's data, like the copy |
| Switch and open | Three small updates | Fits |
| Restart runs | Same 2 per poll | Happens after the customer is back, but their new workflow starts queue behind it |

**What would fix it: don't ask runs for their position during the pause; keep it in the database all the time.**
- `NextStep` already updates the run's `workflow_ref` row every time it returns a step (`cause.go:144-182`). Add the step, the cause and the time the wait ends to that same update. It needs no extra transaction. The position then travels with the normal copy.
- **Old runs needn't end during the pause.** The write stop already prevents them from acting. End them after the switch; they must be gone before the customer can move back.
- **Undo becomes one state change,** because no run was stopped.
- **The gap to close:** a signal may be delivered to the old run but not acted on. `NextStep` must also record the last signal it acted on, and the new pod must re-send later ones for that run, even if they are marked dispatched.
- Runs already waiting when this ships have no saved position. Waits last 30 days at most, so either wait 30 days after the release or collect those positions before the pause.
- Do the full checks before the pause, as the Postgres specialist proposes, and only the last changes during it.
- **State a limit and an automatic undo.** My proposal, **unverified**: 5 minutes in total, with an undo if the checks haven't passed after 4.

**TA-B2 · The write stop can freeze the customer, and others too.** I found the same problem as the data review's P1, independently. With a 15 s transaction open and the move waiting for its exclusive lock, a new request **hung for 12.8 s** before getting `tenant_moving`, although the state had already changed.
- Each hung request holds a database connection from a pool that all customers share, so a slow one can affect them (inferred).
- **Fix:** commit the state first, then poll with `pg_try_advisory_xact_lock`. In my test the new request was then refused without queuing. Set a limit after which the move undoes itself.
- The function must be `VOLATILE`. Declared `STABLE`, it read the old state and **let a request through** while the tenant was `moving`.

**TA-B3 · A refused step makes the workflow fail, not wait.** §5.2 says a refused run "waits, gets the signal, saves and ends".
- **Today:** the worker guard replaces an unknown error with a generic, retryable one. `NextStep` and `ApplyStep` stop after 10 attempts, about 4 minutes of waiting, and the run then **fails permanently** (`workflow.go:20-30`).
- **Scenario:** a timer fires 10 s into a 5-minute pause. That approval is lost, also if the move is undone.
- **Fix:** make ADR-016 D6's hold (TICK-1490, not in `main` yet) a listed dependency. `tenant_moving` must be held the same way and be on the guard's list. Its 5-minute recheck is too slow after an undo; use about 30 s while `moving`.

**TA-B4 · The save step can't record when a wait ends, and the signal can be missed** (tested)
- **The guard refuses it.** An activity's input or result may hold only ids, so a step id plus an end time is denied both ways. The RFC doesn't list a guard change.
- **The signal can be lost.** If it arrives as a step completes and the server suggests continue-as-new, the run continues without saving: 0 checkpoints in my test. `continueAsNew` carries over only the `SignalName` channel.
- **Fix:** TA-B1's design avoids both, because `NextStep` writes the time itself. On restart, `NextStep` should return the time left. The guard refuses 0 seconds, so an expired wait must return 1.

## Your questions

**Question 1: can the save signal be missed, or break replay?**
- **Replay: `confirmed`.** I made the timer, the signal wait and both activity waits also listen for `nava.move`. All 8 recorded histories still replay, so no version marker is needed.
- **Missed: yes,** in the continue-as-new case above. Also, the timer isn't the only place: `NextStep` and `ApplyStep` waits must listen too, or a run that is retrying never sees the signal.

**Question 3: can `nava.agent` restart from its rows? Yes, under four conditions** (inferred from ADR-012; nothing is built). Moves then needn't wait for agents. Add these to SP-0 and the agent stories:
1. A turn that is already stored is returned from `agent_turn`, without calling the model again.
2. Turn text and `agent_payload` are kept until the run closes, **even when the customer's text retention is 0**.
3. Only the parent is restarted. It starts a new child, which finds its `agent_run` by `run_key`. Restarting the child separately would cut it off from its parent.
4. The new child reads approvals and callbacks from the rows first, since signals sent to the old child are gone.

If ADK can't rebuild its session from stored turns, that counts against ADK in SP-0.

## D4: `confirmed`

- **A mismatch only logs a warning,** and the stored number wins (`temporal/fx.go:802-809`).
- **512 is Temporal's recommendation** for small production clusters; above 4,096 is rare [T2].
- **512 doesn't depend on the load test.** By default each shard does one database write at a time (`history.shardIOConcurrency` = 1). At an assumed 5 ms per write, 4 shards give about 800 a second, below the RFC's own estimate of 1,000. With 512, even 10,000 busy tenants would need only about 20 a second per shard. PostgreSQL would be the limit first (inferred).

**Non-blocking, for the task:**
1. **Order matters.** Check "below 512" before `temporal.NewServer`, which already writes the number into a new database.
2. **Where to compare.** `checkSecurityConfig` has no database access. Keep the configured number, call `NewServer`, then compare it with `cfg.Persistence.NumHistoryShards`: the server overwrites that field with the stored number. The planned 4-then-512 test proves this.
3. **The environment name is a weak guard.** The image starts with `--env development`, which is an **in-memory** database with 1 shard (not 4). Production started without `--env production` would lose every workflow at a restart. Remove that default, so the environment must be named.
4. Set `maxConns` in `production.yaml` deliberately; the compose value of 20 was chosen for 4 shards.

## D6: `confirmed`, with points for the amendment

All non-blocking, but settle them before the first customer stores an address:
1. **Inbound email is missing from the table.** Customers will forward mail to our mailbox addresses (ADR-011 D11), and nothing in one says which pod it belongs to. Use the same rule: `{mailbox}@{label}.in.<domain>`. Otherwise every new mailbox needs a directory entry, but only onboarding and the move tool may write there.
2. **Open connections outlive a move.** This router can't see inside a connection, so the `421` retry in §4 can't work for webhooks. The old pod must answer 503 and close the connection, not give the uniform 401, which a sender may treat as permanent.
3. **One connection may carry two customers.** With a wildcard certificate, an HTTP/2 sender may reuse a connection for another label, and so reach the wrong pod. Turn HTTP/2 off on that host, or answer `421` when the host doesn't match the connection (inferred).

## Other non-blocking items

| # | Item | Fix |
|---|---|---|
| N1 | **`nava-move` has no Temporal access.** Only `nava-core` and the operator certificate may look up a run, and the operator's can also terminate any tenant's workflow | Give it its own certificate with `DescribeWorkflowExecution` only, and list it in §9. Find open runs from `workflow_ref`, then ask Temporal which of them have failed |
| N2 | A start whose delivery wasn't recorded shares its target with the restart row. If the start goes first, the run begins again **from step one** | The restart row needs a lower `target_seq` than any row for that run, the start included |
| N3 | The run id that claims a checkpoint changes at continue-as-new | Claim with the first run id of the chain, and key the claim by `epoch` |
| N4 | The restore check covers customers that left, not those that **arrived** after the backup | Report those too, and keep the old copy until the new pod has a backup that includes them |
| N5 | After the old copy is deleted, that pod can't answer `421`; it answers 401 | The router reloads the entry on a 401 too, once |
| N6 | Retrying after `421` means the router must hold the request body | Set a size limit; above it, return 503 |
| N7 | Upgrades are blocked for the whole move, which now includes a long live copy | Set a maximum copy time |

**`confirmed`:** the directory can't become a tenant source, because each pod resolves the tenant itself. Closing the old pod before opening the new one prevents double running. A repeated step is safe: `record_write_keys` has no expiry, provided it is copied. `ALLOW_DUPLICATE` already passes our Temporal authorizer.

## Spikes

| Spike | Pass if | Slot |
|---|---|---|
| **SP-M2** (extend) | For each kind of wait, under the real guard: a run restarted from its `workflow_ref` row acts once and keeps its end time, also with a delivered but unused signal, a continue-as-new, an undo, and a move there and back | No |
| **SP-M5** (new) | With 10,000 open runs in one tenant: the pause stays within the stated limit, and a new ticket's workflow starts within 10 s while the restarts drain. If not, the relay needs a separate allowance for restarts | Yes, with SP-M3 |

For **D5**, also state how many of the 50,000 waiting workflows belong to the largest tenant (I suggest 10,000), and include the new `workflow_ref` columns in the prototype.

<details><summary>Test code and raw results</summary>

**Write stop** (`postgres:16.10`, throwaway container, 1 CPU, now removed)
```sql
CREATE TABLE tenants(id int primary key, state text); INSERT INTO tenants VALUES (1,'active');
CREATE FUNCTION fence_vol(t int) RETURNS void LANGUAGE plpgsql VOLATILE AS $$
DECLARE s text; BEGIN
  PERFORM pg_advisory_xact_lock_shared(44,t);
  SELECT state INTO s FROM tenants WHERE id=t;
  IF s<>'active' THEN RAISE EXCEPTION 'tenant_moving'; END IF; END $$;
-- fence_stb: the same, declared STABLE
-- T1  A: BEGIN; SELECT fence_vol(1); SELECT pg_sleep(15); COMMIT;
--     M: UPDATE tenants SET state='moving';  then BEGIN; SELECT pg_advisory_xact_lock(44,1); COMMIT;
--     R: BEGIN; SELECT fence_vol(1); COMMIT;
-- T1b as T1, but M calls pg_try_advisory_xact_lock(44,1)
-- T2  M: BEGIN; SELECT pg_advisory_xact_lock(44,1); SELECT pg_sleep(3);
--        UPDATE tenants SET state='moving'; COMMIT;    R starts during the sleep
```
```
T1  R: ERROR tenant_moving, waited 12.8 s
T1b M: try=false   R: ERROR tenant_moving, 1.0 s (includes docker exec start-up)
T2  fence_vol: ERROR tenant_moving
    fence_stb: PASSED THE FENCE, state=moving
```

**Interpreter** (Go SDK v1.49.0, repo at `0cc197698`, SDK test environment with the real guard; the checkpoint was a stub activity; patch discarded)
```go
// Used for NextStep, ApplyStep and the timer before .Get; waitSignal's selector gets the same AddReceive.
// r.move = workflow.GetSignalChannel(ctx, "nava.move")
func (r *run) waitOrMove(ctx workflow.Context, f workflow.Future) bool {
	moved := false
	workflow.NewSelector(ctx).
		AddFuture(f, func(workflow.Future) {}).
		AddReceive(r.move, func(c workflow.ReceiveChannel, _ bool) { c.Receive(ctx, nil); moved = true }).
		Select(ctx)
	return moved
}
```
```
TestReplayRecordedHistories: PASS, 8 of 8
signal during a timer:          checkpoints=1
signal during wait_signal:      checkpoints=1
signal sent from the NextStep-completed listener, continue-as-new suggested:
                                result "continue as new", checkpoints=0
```

**Worker guard** (`argOK`, `resultOK`)
```
activity arg, ids only:                 allowed=true
activity arg, ids + wait end time:      allowed=false
activity result, ids + wait end time:   allowed=false
NextStep Directive timer, 0 s left:     allowed=false
NextStep Directive timer, 1 s left:     allowed=true
```
To rerun: apply the patch in `internal/workflow/interp/workflow.go`, then `go test ./internal/workflow/interp -run TestReplayRecordedHistories`.
</details>

**VERDICT: CHANGES** (D3 and D7 only: TA-B1 to TA-B4). D4, D6, D1, D2 and D5: **APPROVE**.
