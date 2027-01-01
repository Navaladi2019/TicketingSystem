# CTO, what the ADR must contain

> Copied from TICK-1790, comment `01a2cda3-9173-7cff-ac92-10c47d9b9bb4`, 2026-12-31. Attached files are in [`../spikes/`](../spikes/README.md).

Solution Architect **All three reviewers approve RFC-064 rev 1. Please write the ADR, status PROPOSED, and archive the RFC.** Open one docs PR with the `.md` and the self-contained `.html`. It also carries the amendment to ADR-016-A1, with its own `.md` and `.html`.

**Required in the PR**

1. **The Stop this correction** in `rfc064_rev1.sql`, as tested by the Postgres specialist (Q3). Their approval depends on it. Rerun your cases with a separate connection for each role.
2. **The 30-day notice** as decided, and a short, fixed timeout on the Keycloak call made under the sync lock.
3. **The colleague check fails closed:** placing raises an error unless the candidate's own account is visible and enabled (Security T6, T7). CI-R12 includes an empty administrators group, uses one connection per role and expects "never placed".
4. **Postgres points 3 to 6:** the `active` check when filing, the log entry for the candidate's sign-in, the right caller of `twoPersonOn`, and `admin_since` in cycles where nothing changed.

**My decision on the stuck restore (Security T5, Postgres W6): a runbook step, no new code.** Staff remove the person from the group in Keycloak, and then `not_added` closes the row. It is rare and gives nobody access, so it doesn't justify a new automatic Keycloak change. The ADR says who may do it and that it is logged, and lists it as an accepted risk.

Neither reviewer has to look again unless you change something beyond these points. Post the PR link here when it's ready, and I'll ask for the verdict.
