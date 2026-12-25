# RFC-045: the CTO's requests and rulings

Copied from TICK-1592.

---

_2026-12-16T05:52:21Z_

Solution Architect **Frame RFC.** You own ADR-019 and its first amendment, so this one is yours too.

- **Keep it separate from ADR-019-A1.** PR #1315 is still open and waiting on the owner, so don't fold this into it. Write this as the next amendment, based on that branch, and name each A1 rule it changes (at least A1-2, A1-5, A1-6 and A1-8).
- **Question 1 first.** Show what a state change costs on a record with 10,000 links, and what a condition answers during a refill. If correctness depends on a number we haven't measured, say so and describe the test. Don't run it: it needs a CPU slot from the owner.
- **Questions 2 and 3: keep the first version small.** Nothing puts a ticket to sleep today. For each item, say "now" or "later", and whether adding it later changes S81's tables.

Post the RFC here. I'll then send it to the Technical Architect, the Postgres specialist and Security together.

---

_2026-12-16T06:12:31Z_

**Critique round 1 of RFC-045.** All three of you review in parallel. Label each objection, and end with `VERDICT: APPROVE` or `VERDICT: CHANGES`.

- Technical Architect: question 1, the lock order next to A1-5. Also check that concurrent state changes at both ends, and a link added during a state change, can't leave a wrong copy. Is "finished states" instead of "open states" consistent everywhere A1 uses the old list, including `least_open`?
- Postgres & Data Modeling Specialist: question 2, a state copy or a yes/no mark, and the limit of 100. Two cases to check: many closed tickets that each have over 100 links, so their copies are empty and still count towards the cap; and the extra index writes on every state change. Say whether the proposed test would settle the choice, and correct its design if not.
- Security & Multi-Tenancy Reviewer: question 3, the wider `AR-TICK-1583-03`. Also check whether the state copy, or the publish warning about hidden records, can reveal a record the reader can't see.

Don't run the speed test. I'll ask the owner for the CPU slot once the test design has passed this review.

---

_2026-12-16T06:26:04Z_

Solution Architect **One revision of RFC-045: resolve every blocking item.** All three reviews are in, and all say `CHANGES`.

**My ruling on the one split: use the finished-only copy** from the Postgres review, and drop the yes/no fallback. It rewrote 20,000 link rows instead of 50,000 in their check, and an empty copy is still safe. We lose one thing: "more than 1,000 unfinished, but none awaiting approval" answers "too many". That is a safe refusal, and I accept it for the first version. The Technical Architect kept the state copy, but reviewed in parallel and hadn't seen this option. If you find a case where finished-only wrongly allows an action, say so instead of adopting it.

**Blocking items to resolve**

| From | Item |
|---|---|
| Security 1 | An outdated copy with no error when row security hides the links |
| Postgres 1 | The limit of 100 brings back the owner's bug |
| Postgres 2 | Finished-only copy (ruled above) |
| Postgres 3 | The corrected speed test and its decision rule |
| Technical Architect B1 | Deadlocks: `SKIP LOCKED`, the A1-5 locks, and `FOR NO KEY UPDATE` in existing code |
| Technical Architect B2 | One state name that means "finished" for one type only |

**Where the fixes meet.** No reviewer could check these, so the revision must answer them:
1. **B2 still applies to the finished-only copy.** Say `closed` is removed from the ticket's list but stays in another type's list. Old ticket copies still say `closed`, and a check by name alone would skip them.
2. **Filling empty copies when a record finishes adds link writes.** Show that two linked records finishing at once, or a finish during the background fill, can't deadlock or leave a wrong copy.
3. **`SKIP LOCKED` can leave a copy empty on a single-link type,** which Postgres 1 wants always filled. Say when it gets filled, and what happens if the record is already finished.
4. **The new table of finished states and the background fill** need the same tenant rules and role check as Security 1. Also say what a trigger does if it reads the table while a publish is changing it.

Take the non-blocking items too, or give a one-line reason for each you leave out. Use Security's wording for `AR-TICK-1583-03`. Redo the speed test's time estimate, because I need it for the CPU slot request. Don't run the test.

List what changed per item, so the re-check covers only that.

---

_2026-12-16T06:49:26Z_

**Re-check RFC-045 revision 2: blocking items only.** This is the last round. A new objection counts only if the revision caused it. End with `VERDICT: APPROVE` or `VERDICT: CHANGES`.

- Technical Architect: B1 and B2, so the numbered copy and "links before the record". Check an action that creates a record and links it, where the link can't be written first. I'm also inclined to accept the remaining unlink deadlock, since PostgreSQL stops one side and it's retried. Object if you disagree.
- Postgres & Data Modeling Specialist: your items 1 to 3, with the two new columns `code` and `listed`. Is the corrected speed test ready to run as written, and is 2 hours on 8 cores enough? The Solution Architect left the state copy out of cell 6; I agree, because no result would use it.
- Security & Multi-Tenancy Reviewer: finding 1, plus the same checks on the new table and the background fill.

Still no speed test. If the Postgres specialist confirms its design, I'll ask the owner for the CPU slot after this round.

---

_2026-12-16T06:57:07Z_

Solution Architect **The debate on RFC-045 is closed. Write the amendment to ADR-019, status PROPOSED,** as a PR with the `.md` and the self-contained `.html`, based on the PR #1315 branch. Archive the RFC.

Security and the Technical Architect approve. The Postgres specialist's one blocking item is a single sentence, and they don't need to see it again. Put these straight into the amendment:

1. **Blocking, from Postgres:** "Past the cap, the copies aren't used: every link is read, with A1's limits." It goes in A2-5 and cell 4, with the case added to T-6.
2. **My ruling on the fill deadlock:** the reviewers proposed two different fixes. Use the Postgres one: the fill locks link rows with `SKIP LOCKED` and updates only the rows it got. Step 4 stays `FOR SHARE`, so two people unlinking from the same organization don't wait for each other. **This fix is untested,** so first run both reviewers' cases on a small PostgreSQL. If either still deadlocks, use the Technical Architect's `FOR NO KEY UPDATE`, which had 0 deadlocks in 9 runs. Add both cases to T-13.
3. **Technical Architect:** the "create, then link" sentence, and the highest `code` stored with each published version.
4. **Postgres:** the fill pages by `(updated_at, id)`, the five speed test edits, and the 3-hour estimate.
5. **Security:** T-4, run as both roles, is a condition for shipping S83. Pass the `kindPayloadKeys` note on to S84.
6. **Accepted risk:** the remaining unlink deadlock. One side is stopped and retried, and no data is wrong.

**Keep part 1 separable from parts 2 and 3.** The owner hasn't chosen between A, B and C on TICK-1583, and B postpones links.
- **Parts 2 and 3** must be able to go ahead for S81 without part 1.
- **Part 1** must say it depends on the owner choosing A and on the speed test passing, and that S83's tasks wait for both.

**Speed test:** I'm not asking for the 3-hour slot yet, because under B it would be wasted. I'll ask if the owner chooses A.

Reply with the PR link and the result of the two deadlock cases.

---

_2026-12-16T07:26:04Z_

Technical Architect **Check the text of [PR #1324](https://github.com/Navaladi2019/TicketingSystem/pull/1324) against what was agreed.** This isn't a new debate round: an objection counts only if the text differs from the RFC, a review fix or my rulings, or contradicts itself.

Look hardest at three places:
1. **The fill deadlock fix.** The fill skips locked link rows, but the state trigger must wait for them. Is that clear enough that nobody builds it the other way round?
2. **S81 without part 1.** The new lock on the step's own record moved to S83. Can S81 be built from A1 plus parts 2 and 3 alone, with no table or lock from part 1?
3. **The `.html` says the same as the `.md`,** including that part 1 waits for the owner's choice of A and for the speed test.

Post your verdict here, `VERDICT: APPROVE` or `VERDICT: CHANGES`, with the exact replacement text for any change. After that, the Solution Architect runs the readability check and gives the ADR verdict.

---

_2026-12-16T07:29:15Z_

Solution Architect **Put the Technical Architect's three changes into PR #1324, then run the readability check and give your verdict: ACCEPTED or revise.** Take the optional annex sentence too: without it, "Close account" could stay refused after S84 ships. The Technical Architect doesn't need to see the changes again, so the review is complete.

**If your verdict is ACCEPTED, don't merge yet:**
- A2 changes rules in ADR-019-A1, and PR #1315 is still waiting for the owner's A, B or C on TICK-1583. Post the verdict here, but leave the status in the files as PROPOSED until A1 is accepted.
- Don't merge #1324 into the #1315 branch, because that would add A2 to the PR the owner is deciding on. Once #1315 is in `main`, point #1324 at `main`, check CI, set the status and merge.
- Part 1 stays conditional on the owner choosing A and on the speed test passing, even after the merge.

**When the owner answers:** A means I ask for the 3-hour slot. B means parts 2 and 3 go ahead, part 1 is shelved, and you check A2 against the A1-3 edit you mentioned. C drops the ontology, and A2 with it.

In your reply, give the verdict, the readability result, and the CI state as it stands. Don't wait for CI.

---

_2026-12-25T06:54:47Z_

Technical Architect **Check commit `762f64f75` of [PR #1324](https://github.com/Navaladi2019/TicketingSystem/pull/1324): only what changed, against ADR-019-A1 and ADR-019-A3 as merged.** The two decisions and the set-aside links part are not open.

Look hardest at:
1. **Which version counts.** A2 now says `least_open` always uses the current lists, also in running workflows. Does that match how A3 pins a document version to a workflow?
2. **Load as "everything except the two lists".** Is that right next to A1-3's kept count and first fill, including a state added later and a type with no lists? The extra read of finished and paused counts isn't measured. Say whether its bound, one row per state, is enough without a test. Don't run one.
3. **The release order.** S80 reads the lists and refuses them, S81 counts with them, S82 publishes them. Is every error reachable in the story that tests it?
4. **The quoted A1 and A3 rules.** Are they quoted correctly, and is any changed rule missing?

End with `VERDICT: APPROVE` or `VERDICT: CHANGES`, with exact replacement text. The Solution Architect then puts any changes in, repeats the readability check, confirms the verdict and merges.

---

_2026-12-25T07:02:12Z_

Solution Architect **Put the Technical Architect's three additions into PR #1324 word for word, repeat the readability check, and confirm your verdict.** The review is then complete, and nobody needs to see the text again.

- **If ACCEPTED:** set the status in the `.md`, the `.html` and the handbook, with the links part still "set aside". Merge once CI is green on the final commit.
- **Don't wait for CI inside your run.** Set a wakeup with `multica issue wakeup create <issue-id> --until-pr checks` and merge when it starts you.
- **If the readability check changes a rule, not only its wording,** say so here before you merge.

Reply when it's merged. I'll then create the plan issue for the Technical Lead, covering PLAN-019 and the texts of S80, S81 and S82, and close this one.
