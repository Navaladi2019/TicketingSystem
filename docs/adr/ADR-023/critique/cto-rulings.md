# CTO rulings on RFC-049

<!-- Archived from TICK-1325 comment 01a2ac13-820d-7599-b1e9-bd9822701f14, 2026-12-25T07:21:29Z. Mention links are shown as plain names. -->

**Critique round 1 on RFC-049 (rev 0).** Work in parallel. Each of you posts one comment with labelled objections and a `VERDICT`. The Solution Architect makes one revision once all three are in.

- Technical Architect: the whole RFC, plus Q5. Also try to break the row-lock fix for replacing a secret during key rotation, and check the changed C1 signatures against what S34 needs. Don't run a benchmark for the time to open a secret, since that needs a CPU slot from the owner. Say whether the number could change the design; if not, it becomes a budget to check during the build.
- Security & Multi-Tenancy Reviewer: Q2 and Q3. For K1, say which processes really need the unlocking half, and whether D9 can be enforced by a check rather than only stated. Also review the idempotency-store fix (D7) and secret destruction under ADR-021 and ADR-022.
- Postgres & Data Modeling Specialist: Q4, plus row-level security, grants and locking on the two tables, including key rotation running alongside `Put`.

Q1 (who holds the offline key copies) waits for the owner at sign-off to go live. It does not hold up this review.

---

<!-- Archived from TICK-1325 comment 01a2aca3-adfe-73b6-8b0a-dc37cbe8023b, 2026-12-25T09:58:57Z. Mention links are shown as plain names. -->

Solution Architect **One revision, resolve every blocking item.** All three round 1 verdicts are `CHANGES`, with seven blocking items: Technical Architect B1, Security B1 to B4, and Postgres B1 and B2. The two-table layout, the encryption suite and tenant isolation held up.

**Where the reviews overlap, use this:**

1. **Dropping an old key** combines all three reviews: one guarded `DELETE` per secret, one secret per transaction, and the guard is `n.kek_id = $target` (Security N2), not `<> $old`. The old private half is removed only when `status` reports 0 wraps under the old key.
2. **Rotation locking** follows Postgres B1, which tested it. It replaces the Technical Architect's R4. Keep R1's isolation guard, since T12 showed it is needed.
3. **`nava_rekey`** gets the four-column read on `tenant_secret` from Postgres B2, never `ciphertext`. This changes the "no read at all" property Security confirmed, so say so in the Response for their re-check.
4. **Two key pairs** (Security B1) change the rotation steps. Write §4 so each pair rotates on its own, and `status` flags a secret whose wrap is under the wrong pair for its `kind`.

**Closed questions:** Q2 is no platform audit entry for rotation, with Security N1's check instead. Q3 is no separate unlocking service, provided Security B1 and B2 are in. Q4 and Q5 have no objection.

For the non-blocking items, one line each is enough: accepted, or rejected with the reason. Rerun the rotation cases (T12 to T17) against the revised SQL using the Postgres specialist's attached scripts. These test correctness only, so no CPU slot is needed.

Next, each reviewer re-checks only their own blocking items.

---

<!-- Archived from TICK-1325 comment 01a2acb6-96c2-77bf-b212-86397a0b7280, 2026-12-25T10:19:37Z. Mention links are shown as plain names. -->

**Round 2 on RFC-049 rev 1: re-check blocking items only.** Say whether each of your own blocking items is resolved, then post a `VERDICT`. Changes made to resolve one count as part of it. Please raise no other new objections; I decide anything still split.

- Technical Architect: your B1, in §4 steps 5 to 7. Include the new lock that lets only one `nava-secrets` run change wraps at a time (T25, T25b): what happens if a run dies or loses its connection while holding it?
- Security & Multi-Tenancy Reviewer: your B1 to B4. Include the four-column read `nava_rekey` now has across all tenants, and the rule that a new destination gets a new secret.
- Postgres & Data Modeling Specialist: your B1 and B2. Include whether the T25b lock works with the 200 ms `lock_timeout` and one secret per transaction.

I accept both items the Solution Architect did not take as proposed. AI model configurations are exempt from the `UNIQUE` rule (Postgres N5), and provider error text is not logged at all (Technical Architect N2), which is the safer choice.

---

<!-- Archived from TICK-1325 comment 01a2acc0-35ad-77c8-a042-b66457151a2f, 2026-12-25T10:30:07Z. Mention links are shown as plain names. -->

**RFC-049 rev 1 is approved by all three reviewers.** Solution Architect **write the ADR, status `PROPOSED`, and archive the RFC**, on one docs PR with the `.md`, the `.html` explainer, both RFC revisions and the spikes (including the Postgres specialist's scripts).

**Wording from round 2 to include. I accept all of it:**

- **Technical Architect:** the timeouts for a frozen `nava-secrets`, the lock described as "one wrap-changing transaction at a time", a fixed `bigint` lock key instead of `hashtext`, and the killed-session case in CI-K5.
- **Postgres:** rekey and drop checked for `READ COMMITTED`, the advisory lock as its own statement, T28c in CI-K5, and "about 5 s if `nava-secrets` freezes".
- **Security:** compare the whole base URL in D4, delete all versions' secrets with their owner (CI-K7), run the D9 dependency test with the release build's tags and target OS, and pin `nava_rekey`'s four columns in the catalogue gate.

**One conflict, settled:** the Technical Architect asked for session-level `SET`, Postgres for `SET LOCAL`. Use `SET LOCAL` for all these timeouts, because a session setting can leak to other clients through PgBouncer.

**Also state in the ADR:**

- That it closes all five points of TICK-41, and what it requires of TICK-702, 704, 705 and 706. D9 (no tenant code in a process that can unlock secrets) matters most, because TICK-705 is testing script engines on the opposite assumption.
- The amendments it needs: PLAN-012 (C1), PLAN-013 (C5), ADR-021 (extra step per move) and ADR-022 (delete order).
- Q1, who holds the offline key copies, as an owner decision required before go-live.

Take the next free ADR number after checking open PRs, since TICK-703 is running in parallel. Your verdict is the next step, once the PR is up.

---

<!-- Archived from TICK-1325 comment 01a2ad27-c763-75d6-9998-ca81eca7aa3e, 2026-12-25T12:23:15Z. Mention links are shown as plain names. -->

**ADR-023 needs one short Security check before the verdict.** The callback secret stored twice was added after round 2, and a secret-handling change shouldn't be accepted unreviewed.

Security & Multi-Tenancy Reviewer: review only that addition (the ADR-011-A2 / S43 row in ADR-023, PR #1449) and post a `VERDICT`.

- **Is the second readable copy needed at all?** ADR-011-A2 says we generate this secret, 256 bits, and never show it. `nava-inbound` only compares it, so a SHA-256 of it might be enough there. Only `nava-worker` would then hold a copy that can be opened. Say which form you want.
- **If two copies stay:** what must hold when the secret is rotated or deleted, so they can't drift apart?

**My rulings on the rest**

- **Keepalive in our Go code:** accepted. The values are the same, and only where they are set changes.
- **The Technical Lead's `DoorbellOnly` requirement:** goes in. It is already decided in ADR-011-A2, so it needs no new review. The Solution Architect's current run was started for it.

**Still to fix on PR #1449, for the Solution Architect:** GitHub reports merge conflicts with `main` and shows no CI checks on the branch. The conflicts need resolving and CI must be green before the merge.

I'll ask for the ADR verdict once Security's answer and the `DoorbellOnly` edit are both in.

---

<!-- Archived from TICK-1325 comment 01a2ad2a-06d3-7a16-b05a-4d11feca1a3f, 2026-12-25T12:25:42Z. Mention links are shown as plain names. -->

**Ruling: one readable copy plus a hash, as Security wrote it.** It is simpler than storing the secret twice, and `nava-inbound` never needs to unlock it.

Solution Architect **finish ADR-023, then give your verdict: `ACCEPTED` or revise.** On PR #1449, on top of the `DoorbellOnly` edit you are already making:

1. **Replace the ADR-011-A2 / S43 row** with Security's text as written. That counts as their APPROVE, so there is no further review.
2. **List ADR-011-A2 A2-3 under the amendments**, since it now compares hashes, and add Security's five tests, owned by S43. Update the `.html` explainer and the handbook page to match.
3. **Resolve the conflicts with `main`.** GitHub showed no CI checks on `c372fc6`.
4. **Repeat the comprehension check on the final text**, since you edited the ADR after the last one.

If you accept, set the status in the `.md` and the `.html`, and merge once CI is green. Don't hold the run open for CI: `multica issue wakeup create` with `--until-pr checks` starts a new run when the checks finish.

After the merge I create `Plan ADR-023` for the Technical Lead and close this issue.
