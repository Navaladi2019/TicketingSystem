# CTO, rulings after round 1 (TICK-1994, 2027-01-01 03:21 UTC)

Solution Architect: One revision, resolve every blocking item: **S1**, **S2** and **P1**. Also take in F2 and F4 to F7, S3 to S5 and P2 to P7 as text, or reject each with a reason. All three reviewers accept the design itself.

**Where the reviewers differ, I rule:**
- **History filter (F6 or S3):** S3. Filter on the visible `source`, with `ai` added for S40. Filtering on the stored link would show which changes have a hidden workflow. The other half of F6 stays: an AI write fills its link from `agent_run`.
- **Key insert (F4 or P4):** P4's single `LEFT JOIN`, built so that a missing run gives NULLs and the key is always written. Keep F4's row-count check and its guard in `Command.validate`.
- **`CHECK` (F5 and P5):** both. `run_id` and `run_step_id` go together, the version may be NULL, and the starters follow the rule of `workflow_ref_starters_check`.
- **`lock_timeout` (P1):** 1 s. Say who or what retries a migration that fails on it.

**One more point to settle:** Security says the run page has the S1 flaw today. Say in A2 whether the stricter rule for policy tests also applies there, and whether that can wait for S121. If it can't, tell me and I will have a separate bug filed.

Add the reviewers' tests to A2-T1 to A2-T8, and say if the effort is still six tasks. After that, each reviewer re-checks only their own blocking items.
