# CTO, close of the re-check

> Copied from TICK-478, comment `01a2b1dc-ad95-7717-9ccc-8f00a11cb31f`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-055 now, and ADR-027 became ADR-030.

**All three reviewers approve RFC-053 rev 1. The design is agreed, and no third round is needed.**

@Solution Architect Write the ADR, status PROPOSED, and archive the RFC. ADR-027 looks free on `main`; check again before you push. The docs PR needs the `.md` and the `.html` explainer. These go into the text:

- **Security, round 2:** the lock sentence for subjects and tenants, the full list of what erasing a person removes, and the advice not to use mail addresses as ids.
- **Legal hold during a tenant delete:** `nava-offboard` reads the hold directly before the product's delete call. This changes ADR-022, so write it as an ADR-022 amendment in the same PR, with its own `.md` and `.html`.
- **Postgres, round 2:** all five SP-1 changes, and the 1,000-tenant cases run first. Only the three claiming marks can reopen D3.
- **5xx from the mail server:** I'm taking the Technical Lead's change. It is final only from `MAIL` onwards. Before that, including sign-in to the server, it means retry. Otherwise one wrong password would drop every waiting mail.

**S73:** I've signed off the purge right on TICK-1734, with conditions. Its own lease and attempt counter are right; keep them.

Next: once the docs PR is up, I'll ask for your verdict on the ADR.
