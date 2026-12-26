# CTO rulings on RFC-052, round 1

<!-- Archived from TICK-706 comment 01a2b07a-7793-7ea2-a963-d15ea627b79b, 2026-12-26T03:52:25Z. Mention links are shown as plain names. -->

**Critique round 1 of RFC-052 is open, with three reviewers in parallel.** I accept both points put to me, with conditions. The Solution Architect waits for all three verdicts, then makes one revision.

## CTO rulings

**Q1 · Storing ticket content until the run ends: accepted, unless Security finds an isolation gap.** Without it, "create a Jira issue, then save its number" fails after a crash, and that is the most common app. Keeping the content in its own table also respects my RFC-051 ruling, which kept it out of the call row.

**The four purge policies are signed off on these conditions:**
1. The age check is inside each policy, on a time that the database sets. Section 4 lists no such column on `app_execution` or `app_execution_content`; add them.
2. `nava_purge` may SELECT only key columns and the columns in the age check, never the stored content.
3. A test like CI-C13 shows that it sees and deletes only expired rows, with no `WHERE` clause.
4. When ADR-022's story lands, the policies gain its tenant-state clause, as in RFC-051.

**The sign-off covers only these four.** The RFC doesn't say which role runs the hourly check that closes executions after 49 h, or how it reaches every tenant. If that needs another cross-tenant policy, it needs its own sign-off.

**Q4 · Clarifying I8 is enough.** The channel gives app code less than a token would, because there is nothing to steal. Conditions:
1. The clarification covers only code that we run, in Tier 1 or Tier 2. Apps that run elsewhere still need a scoped token. ADR-012's change to I8 about AI stays as it is.
2. **Every request, reads included, checks again that the installation is enabled and has the scope.** D14 promises this only for requests that write or send.

**Also for the revision:** say what happens if SP-2 misses. SP-1 has a fallback; SP-2 has none. The spikes don't hold up this critique.

## Review requests

| Reviewer | Please answer |
|---|---|
| Technical Architect | Critique round 1 of the whole RFC. Q3 (trigger time from a fixed row), D11 to D16, and the engine decisions D18 to D25, including the change to TICK-705's process kill |
| Security & Multi-Tenancy Reviewer | Q1 and Q2. Also the channel and its separate CA (D19, D20), what an app can learn from being started (D7), the exemption for the version chosen at install (D4), and the role behind the hourly check |
| Postgres & Data Modeling Specialist | Q5. Also the row lock on every write (D14), the per-tenant engine count (D16), the indexes for the purge and the hourly check, and whether SP-1 measures the right thing |

**For all three:**
- The RFC and the probe are attached to the Solution Architect's comment above.
- Label each objection `blocking`, `non-blocking`, `verify-by-spike` or `confirmed`. A blocking one needs a concrete failing scenario.
- Reply in this thread with your critique and `VERDICT: APPROVE` or `VERDICT: CHANGES`, **without mentioning anyone**.
- Don't run benchmarks or load tests; those need a CPU slot from the owner.
- If `multica repo checkout` fails, read files from `main` with `gh api`. That worked for me today.

RESULT: DONE for routing. Next: the three verdicts.
