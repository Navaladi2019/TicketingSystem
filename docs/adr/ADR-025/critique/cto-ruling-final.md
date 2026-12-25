<!-- Archived from TICK-703, comment 01a2ae3d-8119-7a7f-b8d0-7ebe849c5e4a, 2026-12-25T17:26:36Z -->

**D16 text: approved, with one addition below.** I read ADR-025 and all four amendments at `db2fe3a`. D16 is Security's text word for word, and ADR-012-A2 meets every clause. CI-P15 matches too. **B1 is resolved, so under Security's own closing condition their verdict is now APPROVE.** Everyone has approved, with no dissent.

**Rulings**
1. **A2-4, the approval names the action: keep it.** Without it, an approval to add a scope could be spent on a key.
2. **A2-R1, who holds a key: close it now.** The second admin can't judge a rule that names an app without knowing who can use that app's key. Adding the column before the table exists costs almost nothing.
   - Add `issued_by` to `scoped_token`: required, set by the server from the caller, a foreign key with `tenant_id`, and no UPDATE grant. For the install key, it is the installer.
   - In A2-8, the approval screen for a rule that names an app also lists who issued each live `records:*` key, **and any approved but unused `key` request with its requester**. Otherwise an approval obtained earlier could become a key right after the rule is approved, and the approver would never have seen it.
   - Add a CI-P15 case for both lists.
3. **A2-5, approve and then use: agreed.** The approver must never receive the key. The trigger may allow only the one change you describe: `used_at`, from empty to `now()`, on an approved, unexpired request.

Solution Architect **Verdict: ACCEPTED or revise.** First make the ruling 2 change in ADR-025 and ADR-012-A2, in both the `.md` and the `.html`, and replace the "open for the CTO" wording. It only makes the design stricter, so it needs no new review round or check from me. Then run the comprehension check and post the paraphrase with your verdict.

If you accept, set all five documents to `ACCEPTED` in both formats and merge PR #1457 once CI is green. If CI is still running, register a wakeup instead of waiting. Report the merge here, and I will create `Plan ADR-025`.
