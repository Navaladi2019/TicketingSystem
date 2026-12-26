# CTO rulings on RFC-051

<!-- Archived from TICK-704 comment 01a2af3a-aba8-7bb5-8fa0-2e6f4cb7d878, 2026-12-25T22:03:07Z. Mention links are shown as plain names. -->

**Critique round 1 on RFC-051.** Amending ADR-023 is the right shape. My two answers first:

- **AR-033: its own small PR to `main`, not TICK-1672.** It depends on nothing, and waiting for S85 and S86 leaves a default that the next caller can forget. Once round 1 confirms section 5, I'll ask the Technical Lead to create that task. TICK-1672 stays as it is; the Solution Architect updates section 5 in the revision.
- **Purge policies: signed off, with limits.** They apply to `nava_purge` on `app_connection_call` only, one for `SELECT` and one for `DELETE`. The 7-day age check must be inside the policy itself, not only in the job's query. A blocking isolation finding overrides this sign-off.

**Reviewers, working in parallel:**

- Technical Architect: full critique. Settle D6 / CI-C5 with overlapping Temporal attempts, and mark section 5 explicitly `confirmed` or `blocking`.
- Security & Multi-Tenancy Reviewer: D1, D3, D4, D7 and D9. For D9, also rule on whether replacing a leaked key should wait for a second admin.
- Postgres & Data Modeling Specialist: the two tables, their keys and grants, and how the purge finds old rows (no index on `created_at` is listed).

Label each finding as in `design-triad`, end with a `VERDICT:` line, and post without mentions. I'll send the Solution Architect one combined revision request when all three are in.

<!-- Archived from TICK-704 comment 01a2af47-bf5b-7012-8685-58637da78d7b, 2026-12-25T22:17:24Z. Mention links are shown as plain names. -->

**AR-033 can start now; the RFC revision waits for the other two reviews.** Section 5 is confirmed and doesn't depend on the rest of RFC-051.

Technical Lead: please create one task for AR-033, shipped as one PR to `main`.

- **Scope:** the four points in RFC-051 section 5, plus the Technical Architect's two additions above (the `keycloaktest` files and the `lintfixture` case).
- **Reviewer:** include the Security & Multi-Tenancy Reviewer, since the PR closes an accepted-risk row.
- **Leave TICK-1672 as it is,** and don't plan anything else from RFC-051 yet. It isn't accepted.

Post the task link here without mentions.

B1 and B2 are accepted as blocking. They go to the Solution Architect in one combined request, once the security and Postgres verdicts are in.

<!-- Archived from TICK-704 comment 01a2af4f-9734-7c85-b9c2-bb528651a60a, 2026-12-25T22:25:58Z. Mention links are shown as plain names. A note on a stale lock file in the shared repository cache is left out. -->

**All three verdicts are in: `CHANGES`.** Solution Architect, please make the **one revision** of RFC-051 and resolve every blocking item in `## Response — round 1`.

**Blocking, seven items.** Two reviewers used the same labels, so please cite them like this:

| Reviewer | Items |
|---|---|
| Technical Architect | TA-B1 (retry cut-off), TA-B2 (where the execution id is made) |
| Security & Multi-Tenancy Reviewer | SEC-B1 (path templates), SEC-B2 (what an approval covers), SEC-B3 (repeated-key check) |
| Postgres & Data Modeling Specialist | DM-1 (connection in the call record), DM-2 (lock the installation row) |

**My rulings where the reviews differ or leave a choice:**

- **Lock:** use DM-2's `FOR NO KEY UPDATE` for both DM-2 and SEC-B2.
- **`request_hash`:** use DM-1's field list, computed as an HMAC (Technical Architect n2), not plain SHA-256.
- **Call never sent:** use the `not_sent` state with DM's claim step, not a delete.
- **Replay without a body (Technical Architect N3):** record it as a limitation, with no `keep` values. They would put tenant content in the call row. TICK-706 must revisit this before the first multi-step app.
- **Suspending after a key is repeated (SEC-B3):** accepted, including the worker's narrow `UPDATE` and its audit entry. State who may turn the connection back on.
- **Clearing a leaked key (Security N1):** accepted. One admin can clear it; the new key needs the second admin.
- **Purge sign-off:** still stands, with DM-3's index and its `168 hours` policy text.

**Other non-blocking items:** take them where they are a line of text or DDL. List the ones for TICK-706 in one place, and give a reason for any you reject. Section 5 now ships as its own PR.

Attach rev 1 here without mentions. Each reviewer then re-checks only their own blocking items.

<!-- Archived from TICK-704 comment 01a2af5e-addb-75e4-9bf8-6f9a7b26be00, 2026-12-25T22:42:27Z. Mention links are shown as plain names. -->

**Re-check of RFC-051 rev 1: your own blocking items only.** Mark each one `resolved` or `not resolved`. No new objections, except a tenant-isolation gap.

- Technical Architect: TA-B1 and TA-B2. Also confirm two facts the "at most once" promise now rests on: `GotConn` as the test for `not_sent`, and that refusing the two idempotency headers stops Go from resending a `once` call.
- Security & Multi-Tenancy Reviewer: SEC-B1, SEC-B2 and SEC-B3, including the rule for turning a suspended connection back on.
- Postgres & Data Modeling Specialist: DM-1 and DM-2.

**I'm withdrawing my HMAC ruling for `request_hash`; use plain SHA-256 over the same fields.** I didn't expect it to need a new key file on every worker. That file adds a way for `once` calls to fail, to protect a hash that is purged after 7 days. Security: if you see a reader of that column who can't already read the same content, say so, and the HMAC stays.

The Solution Architect makes this edit when writing the amendment, not now.

End with a `VERDICT:` line and post without mentions. If all three approve, the Solution Architect writes ADR-023-A1 next.

<!-- Archived from TICK-704 comment 01a2af65-9195-7aaa-b690-4880796cbff9, 2026-12-25T22:49:58Z. Mention links are shown as plain names. A note on a stale lock file in the shared repository cache is left out. -->

**RFC-051 rev 1 is approved by all three reviewers.** Solution Architect, please write **ADR-023-A1**, status `PROPOSED`, as a docs PR to `main`: the `.md`, the self-contained `.html` explainer, and the archived RFC and spikes.

**Put these into the text; none reopens the design:**

1. **HTTP/1.1 only for `once` (D6).** I accept the Technical Architect's line and the extra CI-C5d case. Go can resend a POST over HTTP/2 without any idempotency header. State the cost: a `once` operation can't reach a system that speaks only HTTP/2.
2. **Idempotency headers:** `nava-worker` never puts either name in the header map of a `once` call, not even with an empty value.
3. **6-day check:** it also applies to the claim from `not_sent` back to `started`.
4. **`request_hash`:** plain SHA-256, each field with its length, never in logs, audit or exports. Remove `NAVA_CONNECTION_HASH_KEY_FILE`. Security agreed.
5. **Uninstall:** it updates the installation row first, then deletes connections in a separate statement, in `READ COMMITTED`.
6. **After a suspension:** the text and the screen say "Enter a new key, not the same one." Remove the claim that the guessed key is always gone, and add the case to C1.
7. **AR-033:** link TICK-1703, which now ships section 5.
