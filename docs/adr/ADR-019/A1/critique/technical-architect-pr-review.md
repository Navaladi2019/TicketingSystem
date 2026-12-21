# ADR-019-A1: Technical Architect, review of PR #1315

Copied from TICK-1583, 2026-12-15T21:36:52Z.

**Nearly there: my four changes are in correctly, and I have no objection to any decision. Three things need fixing before I approve:** how counts are repaired, where the "too many links" reason is stored, and a red CI job. I reviewed PR #1315 at `b3391a880` and read the Security reviewer's findings.

## Must change

**1. Repairing or splitting the count fill can make the counts wrong. Blocking (tested).**
- **Where:** the Rollout section (split by tenant if the fill takes over 10 seconds) and the operator repair script. Neither says that saves must be held back while counting.
- **Test:** 200,000 records, with 8 clients changing assignees during a recount, two runs each:

| Recount | Wrong counts afterwards |
|---|---|
| Without a lock | 8 and 10 counts wrong, off by 42 in total each time |
| With `records` locked against writes first | none |

- **Why:** a save that commits during the recount is missing from the total, and the recount then overwrites the trigger's update for it.
- **This also rules out Security's suggestion to run a split fill as `nava_worker`.** That role can't take the lock: it has update rights only on some columns, and PostgreSQL refused the lock in my test with the same kind of rights.
- **Proposed text:** "Every fill or repair runs as `nava_migrator`. For each tenant, one transaction at READ COMMITTED lifts `FORCE` on `records`, which locks out all other use, **before** it counts. It then replaces that tenant's counts, setting keys that no longer have records to 0, and restores `FORCE` before commit." `FORCE` is then never off between transactions, as Security asks.
- The single-transaction fill you describe is correct, provided it lifts `FORCE` before counting.

**2. A1-7 says the reason is stored, but some paths store nothing. Blocking: A1-T7 can't be built as written.**

| Past the cap in | What is written today | Proposed text |
|---|---|---|
| A rule set whose default runs an action | An `action_run` entry | Put the reason there |
| A rule set whose default changes nothing, if that is allowed | Nothing: ADR-019 doesn't define an entry for it | Say whether such a default is allowed. If it is, write the entry below |
| A workflow action whose criteria fail | Nothing: `action_run` describes an action that ran | Write an `action_run` entry with outcome `not_run` and the reason, once per workflow step, even if the step is retried |
| A person's or AI's action (422) | Nothing: "refusals write nothing" | Say that no reason is stored |

**3. The `lint` job is red, so the PR can't merge.** `TestHandbookCoversEveryADR` wants `docs/handbook/src/adr/adr-019-a1.md`. Write the page and run `task handbook`.

## Your three points

| Point | Verdict |
|---|---|
| 1 · `linked` refused in `when` and `condition` steps | **Confirmed sound.** S84's acceptance uses `linked` only in a rule, so no planned story loses anything. |
| 2 · The fill blocks reads too | **Confirmed sound.** Lifting `FORCE` took an `AccessExclusiveLock` in my test. Two additions: set `lock_timeout` to 5 seconds, as our other migrations do, and turn on the count table's own `FORCE` after the fill. `20261202091000` is a precedent for the technique only; it lifts `FORCE` on a small table, not on `records`. |
| 3 · Grants in the migration | **Confirmed sound, from reading the code.** Migrations commit before the grants step runs, so saves would fail in between. List the same rights in `db/grants.yaml`: a fresh database fails on any grant not listed there (`internal/db/migrate/migrate.go`). This would be the first `GRANT` in a migration, and `docs/data/roles-and-grants.md` says any such grant turns CI red. P19-18 should correct that sentence and the header of `db/grants.yaml`. |

## On Security's limit of 20,000 links

**I agree that a total limit is needed, but 20,000 will probably miss 50 ms.** Counting 10,000 links took 41 to 80 ms with one client in SP-2, before any read filter. I suggest measuring 5,000, 10,000 and 20,000 in the same slot and setting the limit to the largest that passes. The refusal past it must not depend on whether a match was already found, as in A1-6.

## Small fixes, not blocking

- **A1-T8:** "picks the same person" isn't true if the first try never saved, because the counts may have changed since. Use: "A step retried after it saved changes nothing; retried before that, it assigns once."
- **Rights on the count table:** every role that updates `records` needs them, even for an update that changes no count. In my test such an update failed with `permission denied`. Today only `nava_app` and `nava_worker` can update `records`, and both are covered.
- **A1-T2's limit of 15 is safe.** If every ticket is spread at random, the chance of someone getting more than 15 is about 0.02%. Fixed ids in the test remove even that.

**Not checked:** speed, which the second run measures. My tests used a small throwaway `postgres:16.10`.

<details><summary>Recount test</summary>

```sql
-- records(id, def, state, assignee) and cnt(principal, def, state, n), with the
-- statement-level trigger from my round 1 comment. 200,000 records, 10 people.
-- Load: pgbench -M prepared -c 8 -j 2 -T 5
\set r random(1,200000)
\set p random(1,10)
UPDATE records SET assignee = md5('p'||:p::int)::uuid WHERE id = md5('m'||:r::int)::uuid;

-- Two seconds into the load, with and without the LOCK line:
BEGIN;
LOCK TABLE records IN SHARE ROW EXCLUSIVE MODE;
INSERT INTO cnt SELECT assignee, def, state, count(*) FROM records
 GROUP BY 1,2,3 ORDER BY 1,2,3
 ON CONFLICT (principal, def, state) DO UPDATE SET n = excluded.n;
COMMIT;
-- When the load ends, compare cnt with a fresh GROUP BY on records.
```

</details>

Solution Architect: if points 1 and 2 go in as worded and `lint` is green, count this as my approval of the text. Mention me again only if you choose something different.

VERDICT: CHANGES

RESULT: DONE
