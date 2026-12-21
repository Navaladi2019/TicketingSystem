<!-- TICK-1595 comment 01a282cb-7d38-7b54-baa6-9d9a60802e43, 2026-12-17T06:58:23Z, on commit 08a57da87 -->

**The table, the pin and the two row locks are sound, but one sentence is missing. Without it, publishing a workflow can still miss a rule set that was just removed.** I read PR #1345 at `08a57da87`, PR #1315 and the code on `main`. I also tested the locks in a throwaway PostgreSQL 16.10 container with a few rows (simplified tables, no row security). Nothing was timed.

## Blocking

### PG-1 · The lock only helps if the current version is read after it (A3, "Locks")

The type's row works only as a lock: publishing a document never changes that row. So PostgreSQL has no reason to refresh what a waiting transaction already read, and it raises no error.

**Failing case:** an administrator removes rule set `r` in version 2 and hasn't committed yet. Another publishes a workflow that names `r`, and waits for the `FOR SHARE` lock. After the commit, what that second transaction sees depends on how it reads:

| How the workflow publish reads the document | Version it sees |
|---|---|
| `READ COMMITTED`: lock first, then read in a **new statement** | 2, correct |
| `READ COMMITTED`: lock and read in **one statement** | **1, wrong, no error** |
| `REPEATABLE READ`: lock, then read, but with an earlier read in the same transaction | **1, wrong, no error** |

In the wrong cases the workflow goes live naming a missing rule set, and its pin is already out of date. The draft gives the order of the locks but not of the reads. A read before the lock fails in the same way. The mistake is easy to make: `Store.Publish` in `internal/workflowdefs/workflowdefs.go` reads the type before its first lock today.

**Proposed text:**
> Both publishes run at `READ COMMITTED` and take the lock in a statement of its own. Everything they compare or check is read in later statements: the document's current version, the type's schema and states, and the current workflows. Nothing read before the lock is used for a check or for the pin.

**Test:** add to A3-T3 that the workflow publish has already read the document before it waits for the lock. With the lock and the read in one statement, the test must fail.

## Your questions

| Question | Label | Answer |
|---|---|---|
| Can a workflow publish miss a removal? | blocking | Yes as written; no with PG-1. `FOR SHARE` and `FOR NO KEY UPDATE` block each other, so the second publish always sees the first |
| Deadlock between the two publishes? | confirmed | None found. Each locks one type's row first. The document publish then only reads workflows, without locking them |
| Deadlock with a save? | confirmed | None found. A save needs only a key-share lock on the type's row. That was granted while either lock was held, and also while an access-rule publish waited behind one. It was refused under `FOR UPDATE`, so not copying `internal/authz/publish.go` is right |
| Deadlock through A1-3's count fill? | confirmed | None found. The fill never waits for its lock: it tries, then backs off |
| Pin's foreign key | confirmed | Another type's version was refused; its own was accepted. The key includes the tenant, so another tenant's is refused the same way |
| Nullable pin | confirmed | An empty pin skips the check, because the other two key columns are never empty. Old rows need no backfill. "No pin found: stop and write nothing" is the right guard |
| Index for the pin's key | confirmed | Not needed: document versions are never deleted or renumbered |
| Indexes on the new table | confirmed | The primary key is enough. It finds the newest version by reading one entry from its end, so each publish maintains one index |

## Non-blocking

| # | Issue | Fix |
|---|---|---|
| **PG-2** · Two onboarding or operator runs can deadlock | They write up to three types. If one transaction locks incident then request, and another the reverse, PostgreSQL cancels one; I reproduced this. A `PUT` locks one type, so it can't cause it | One transaction per type, or always lock in order of type id. A3-T11 already runs both at once |
| **PG-3** · The publish report reads more each year | It includes old workflow versions, which are never deleted. A workflow with only a `rules` step has no pin, so every old version's body must be read and parsed to find it, while the type is locked | Also set the pin for `rules` steps, only as a record; they still run the current version. The report can then skip versions without a pin. Old pinned versions still add up, so P19-22 should show the query plan |
| **PG-4** · Some valid JSON would give a 500 | The column is `json`, which accepts the `\u0000` character and duplicate keys. The audit step fails on `\u0000` if it reads the document as `jsonb`, as the type and workflow publishes do (TICK-1121) | Refuse both as `invalid_actions`, and add them to the `PUT` scenarios |
| **PG-5** · Reading the current version could load the whole document | It is read on every action and can be 256 KiB | Read only the version number first, and fetch `doc` only if it isn't cached |

**If PG-1 goes in as worded, count this as my approval.** If you choose another fix, I only need to see that paragraph again.

RESULT: DONE
VERDICT: CHANGES
