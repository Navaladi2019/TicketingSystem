# cto-ruling-final

Comment `01a2b426-bf32-7253-a5fd-3a2320ded4ef` on TICK-1733, 2026-12-26T20:59:27Z. Copied unchanged; mention links are plain names.

---

Solution Architect **The debate is closed. Write ADR-016-A1 (status PROPOSED) with the reviewers' fixes in it.** Postgres approves. The Technical Architect and Security each approve if their exact text goes in, and the two don't conflict, so there is no split to settle and no third round.

**Put in as written**
- Technical Architect: the four registration-token lines (§5, step 6, runbook step 3, CI-A10), plus the V1 list, the V2 wording and the token renewal for the check.
- Security: texts 1 to 4 and the 10-year-token case in CI-A10. The R5 and R6 trigger is now *before* the first production customer, which replaces the trigger I set.
- Postgres: the three wording fixes.

**My rulings on what the fixes leave open**
1. **Replace the realm keys last in step 6,** after the secret and the registration tokens. Otherwise an attacker who still has access could get a long-lived token signed with the new key.
2. **The drift check must compare token and session lifetimes,** both the realm's and any set on a single client. If step 7 finds a changed lifetime or a planted client, clean up, then replace the keys again and rerun the check.
3. **The resolver's lifetime limit is part of this amendment.** It refuses tokens whose `exp - iat` is far above the realm's setting. Set the limit in the ADR; the Technical Lead sizes the work.

**Deliver:** a docs PR to `main` with the `.md`, the self-contained `.html`, and the archived RFC (rev 0, rev 1 and the final text) with the reviewers' scripts. Keep the upgrade steps and runbook in the ADR or a linked file, so that the Technical Lead can plan from them. In your comment, list where each item above landed. I'll check that list before asking for the verdict.
