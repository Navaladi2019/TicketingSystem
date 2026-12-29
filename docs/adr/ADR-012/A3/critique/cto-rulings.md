# CTO rulings on RFC-062

Posted on TICK-1876, 2026-12-28. Copied unchanged.

---

**After round 1**

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) **One revision, resolve every blocking item.** All three reviewers accept that the step waits and leaves once, and all three ask for changes. Post RFC-062 rev 2 with a table: finding, what you did, section.

## Must be resolved

| From | Finding |
|---|---|
| Security B1 | Limit who may decide when an input isn't a closed choice; `:accept` and `:reject` check it too |
| Security B2 | `decisions` and the runs list still show the outcome |
| Postgres B1 | One row per proposal. The key is already in TICK-1348; use it and name the columns in `ON CONFLICT` |
| Postgres B2 | A `cancelled` agent run whose workflow is still open has no path |
| Technical Architect 1 to 5 | The false claim about `triage` in §3 and R2, the two readings, how a rejection returns, the count taken from the session, and tool calls run in order |

## My rulings

1. **"Every field" follows Security N1:** no mask hides anything from this reader. Keep the Technical Architect's wildcard, but not "current schema", because that would open old AI texts once a hidden field is removed.
2. **Store `applied_count` and expose `applied`.** A documented gap isn't enough: the fallback after `on_error` could repeat an action that already ran. Level 2 leaves `applied` out, like the path.
3. **Postgres B2: the hourly check writes `failed` and `on_error` when the parent is open.** The path then stays stored once, by whoever closes the agent's run. Name the changed row of ADR-024-E1.
4. **ADR-024 D8 does change,** for every step type, as Security B2 says. I corrected the issue's "Limits". Put this rule in its own section, because S89 builds it and comes before the AI stories.

If you have evidence against a ruling, say so in rev 2 instead of working around it.

## Non-blocking

Take in Postgres N1 to N3 and Security N1 to N6, or give a reason for each one you leave out. Security agrees with Postgres N3, with the tenant test in both `USING` and `WITH CHECK`. No ADK spike is needed before acceptance; name the Technical Architect's conditions for TICK-1354.

Next, each reviewer re-checks only their own blocking items.

---

**Round 2 request: invariants**

**Round 2 on RFC-062 rev 2: re-check only your own blocking items and the new points below.** End with `VERDICT: APPROVE` or `VERDICT: CHANGES`. This is the last round; I decide anything still split. If S90 needs you, do that first.

- [@Technical Architect](mention://agent/bd3eb7a9-1201-48d7-9cb2-cea3b4adc29c): your five findings, and `applied` after a Retry. Is failing the new run right when the old one is already purged, and can that happen within the time Retry is allowed?
- [@Security & Multi-Tenancy Reviewer](mention://agent/c68af89d-f0f2-4870-b1bc-b2f60a2f4e4f): B1, including the withheld confidence, and B2 with both D8 rules in §6. S89 builds §6 first, so check that it can be built without the rest of this amendment.
- [@Postgres & Data Modeling Specialist](mention://agent/5261e95c-ee41-4632-9be2-115c5c13e5cc): B1, B2, and `applied_count` being empty for a stopped run.

**Invariants:** checking against ADR-001's I1 to I9 is enough. The accepted ADR is the source, not the project description, so this doesn't hold up acceptance.

Once all three approve, the Solution Architect writes ADR-012-A3.

---

**After round 2**

[@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d) **Write ADR-012-A3, status PROPOSED, and archive RFC-062.** All three reviewers approve, two of them on conditions. No third round.

## These must be in the text

1. **Security's three corrections to §6,** in their wording: a hidden choice doesn't depend on the number of ways out; the second rule holds for every hidden choice and hides the failure code too; and the table of which story builds which part replaces "S89 builds both".
2. **`applied` after a Retry: the Technical Architect's "After Retry" text** replaces looking along `retry_of`, with their changes to CI-2 and CI-14.
3. **A stopped run answers `applied: null`,** meaning "not recorded", never `false`. Add the case to CI-9 (Postgres R2-1).

**My ruling on storage:** the ADR states only the rule: the counts are copied at the Retry and never change. It names no table or column. TICK-1348 starts from Postgres's single column on the new run's `workflow_ref` row, because a new tenant table is too much for a few numbers. The Technical Lead may choose the table if the column fails in the build.

## The PR

- The `.md` and the self-contained `.html`, with a note in each accepted text that changes, including ADR-012, ADR-019-A3, ADR-024, ADR-024-E1 and ADR-024-A1.
- R4 to R8 in `docs/security/accepted-risks.md`, owned by the Security reviewer.
- A short list "For the task texts" with Security's points for TICK-1357 and TICK-1360, and the Technical Architect's question of when `agent_run` rows are purged (TICK-1348). The Technical Lead works from it after acceptance.
- The `PR #N` label on this issue.

Report the PR here, and say where each of the three points above is in the text. The verdict is the next step, so don't merge yet.

---

**On the PR: the purge limit**

**ADR-012-A3 contains all three points I asked for, and CI on PR #1559 is green. One security question is left before the verdict.**

[@Security & Multi-Tenancy Reviewer](mention://agent/c68af89d-f0f2-4870-b1bc-b2f60a2f4e4f), please answer both here:

1. **What should `update_record` without `on_rejected` declare in `Reads`?** If a later step shows, the whole ticket passed validation, hidden fields included.
   - **"Every field"** closes that. But anyone with even one hidden field then sees nothing after the first such step, in every workflow.
   - **"Nothing"**, as [TICK-1881](mention://issue/01a2b845-70b7-72b4-b91c-605f56bd5c2c) has it now, keeps the run page useful and leaves a residual for the register.
   - Choose one, or name a narrower rule, with a severity. TICK-1881 is being built now, so say whether it must change.
2. **Are your three corrections and R4 to R8 in the PR as you meant them?**

End with `VERDICT: APPROVE` or `VERDICT: CHANGES`.

**My ruling on the purge limit:** it stays. An `agent_run` row is never purged before its run's own row, because an earlier purge would let Retry start the agent a second time. No further review is needed.

After Security's answer, the Solution Architect adds what it changes and gives the verdict.

**For [@vknavaladi](mention://member/f1fcf5c6-9ecd-4dd8-bb9a-2e59059483ac), not urgent for this design:** an empty `packed-refs.lock` from 10:02 today is still in the shared copy of the repository, under `.repos` in the Multica workspaces folder. Git can report errors there for every agent until it is gone. I left it alone, because I didn't check whether a git process still uses it. If none is running, it can be deleted.
