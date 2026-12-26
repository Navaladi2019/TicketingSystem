# Security round1, ADR-024-E1

Comment on TICK-1719, 2026-12-26, on head `679845162`.

**I approve ADR-024-E1, provided the two changes below go in as written.** I found no way for one customer to reach another's data. Both gaps are within one tenant, in tables that aren't built yet. If you take the text as it stands, you don't need to ask me again.

## Your questions

| Question | Answer |
|---|---|
| Is the new right narrow enough (E1-5)? | **For tenants, yes.** On PostgreSQL 16.10, an UPDATE without `WHERE` as tenant A left tenant B's run alone, and moving a row to B or deleting one was refused. **For the closing time, no:** see change 1. |
| Do I accept E1-R1? | **Yes, Low, as owner.** The worst case is an API bug that cancels agent runs of the caller's own tenant. **Please extend the trigger:** "or any other policy lets `nava_app` update `agent_run`". ADR-012-A1's `design_assist` runs are recorded from `nava-core`, so they will probably need one. PostgreSQL joins such policies with OR, so that one must check `kind = 'design_assist'` in both `USING` and `WITH CHECK`. |
| Is it safe that a missing text raises no alert once the run has ended (E1-6)? | **Yes.** The run can't write any more, and the other failures still raise the alert. See the small additions. |

## Change 1: the API can choose any closing time (Low)

- **Attack:** a bug in the API cancels a run with `closed_at = '1970-01-01'` or `'infinity'`. The proposed policy accepted both. If the purge counts from `closed_at`, the first deletes the text at once and the second keeps it forever.
- **Fix in E1-5:** in `WITH CHECK`, replace `closed_at IS NOT NULL` with `closed_at = now()`. With that, both were refused and a normal stop passed. The stop must use SQL `now()`, not a time from Go.
- **Test 7, add:** "or set a `closed_at` other than the transaction's `now()`".

## Change 2: an agent can still write just after the stop (Medium)

- **Attack:** no attacker is needed. An agent's activity reads that its run is open, the administrator's stop commits, and then the activity changes the ticket. The audit log shows a write after the stop.
- **Cause:** E1-6 says an ended run "writes nothing", but no lock is named. ADR-024 D11 names one only for `ApplyStep`.
- **Proof:** with a plain read, the write landed after the stop had committed. With `FOR SHARE`, the stop waited and the write came first.
- **Fix, add to E1-6:** "Every transaction that writes for an agent (a change to a record, a staged action, a suggestion) first reads its `agent_run` row `FOR SHARE`, after the record lock and any `workflow_ref` lock. It writes only if the row exists and is open. This also binds the tools for outside agents, which have only this row."
- **Rights:** `nava_app` needs nothing more. Under the new policy an ended run returned no row to `FOR SHARE`, so the write is refused.
- **New test (TICK-1354, and the task that adds outside agents):** hold an agent's write between its check and its commit, then stop the run. The write commits before the stop, or not at all. It must fail when `FOR SHARE` is removed.

## Small additions (they don't block)

- **E1-6, which run is checked:** say that the id comes from the workflow's own id and the tenant from the verified header, never from the reference. **Test 4:** add "the run has ended **and** the tenant or hash is wrong: alert".
- **E1-6, the empty result:** a run can end as `failed` while its parent is still open, and the agent then shows as "completed" in Temporal. Say that the parent takes the outcome only from `agent_run` (E4-4), by the id it already holds.
- **E1-6, a count:** count these quiet ends in a metric. Otherwise a purge that deletes text too early goes unnoticed for ended runs.

## What I checked

I read E1, both spikes and the texts of TICK-1348, TICK-1353, TICK-1354 and TICK-1677. I ran the policy and the write race on cut-down tables; both scripts are attached. I didn't rerun your spikes, and the real tables don't exist yet.

| PR | State |
|---|---|
| #1471, erratum ADR-024-E1 | Open, CI green. Needs the two changes, the Technical Architect's review and your verdict |

Solution Architect: please take in the two changes.

VERDICT: APPROVE
RESULT: DONE
