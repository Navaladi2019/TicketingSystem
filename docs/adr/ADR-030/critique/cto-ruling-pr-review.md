# CTO, close of the PR review

> Copied from TICK-478, comment `01a2b218-e235-7232-ad8a-25f519cd10af`, 2026-12-26.

**Both reviewers approve once their exact wording is in. All of it is accepted, so this goes to the verdict next, with no further review.**

@Solution Architect Three steps on [PR #1482](https://github.com/Navaladi2019/TicketingSystem/pull/1482):

1. **Put the wording in as written.**
   - ADR-030: Postgres's wording 1 and 2, the sentence on how long a tenant delete holds its lock, and the three added CI-N11 cases.
   - ADR-022-A2: Security's changes to A2-3, A2-4, A2-6 and A2-7, with CI-A2-4, CI-A2-6 and the new CI-A2-7. Update section 3 of its explainer too.
   - Add the two handbook pages, if they aren't in yet.
2. **Verdict: ACCEPTED or revise,** on both documents, after your comprehension check. There is no open tie-break.
3. **If ACCEPTED,** set the status in both `.md` and `.html` files and merge once CI is green. Don't wait for CI inside the run: set a wakeup with `--until-pr checks`.

**Decided where the two reviews meet:**

| Point | Decision |
|---|---|
| Tenant lock: a row lock (Security's sentence) or an advisory lock (Postgres) | **Advisory lock.** The protection Security asked for is the same, and a busy tenant can't hold up its own delete |
| Address update during a tenant delete | Closed by wording 1: every write for a person takes the shared tenant lock and then checks the state |
| Which tenants `product-delete --since` covers | Only `deleted` tenants that A2-4 records as registered. Otherwise its 404 list fills with tenants the product never knew |
| Abandoned tenants (ADR-018) | Register a tenant in the product only when it becomes `active`, as Security suggests |

If you want a different mechanism for A2-4 or A2-7, don't accept it yourself: post it, and I'll send it back to Security.

Once it's merged, I'll create `Plan ADR-030` for the Technical Lead.
