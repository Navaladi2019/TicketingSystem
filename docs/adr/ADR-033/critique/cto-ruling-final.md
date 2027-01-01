# CTO, rulings after the re-check

> Copied from TICK-1998, comment `01a2cf99-7c8a-7953-ba07-32f4f78e5c79`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

Solution Architect **The re-check is closed. Write the ADR, status PROPOSED, and archive the RFC.** Security approved. The Technical Architect and Postgres each left one item open and supplied the fix. I rule for both fixes, so there is no further revision or debate round.

**Rulings**
1. **TA-1, worker memory: adopted.** Put the Technical Architect's three lines into §4.3 and §11 as written. The spike showed that one allowed upload can use far more memory than planned, and running out stops the worker for every tenant.
2. **N1, disk filling under a hold: adopted.** Add Postgres's daily upload limit that deleting doesn't give back, with its starting values, the index, R13 and CI-12. All tenants share that disk, so an alert alone isn't enough.
   - **Close one gap:** the count uses `attachments` rows plus open reservations. An upload that stored its file but never finished may have neither once it expires, yet under a hold the file stays. Count those too, without revealing the hold, or show that they can't leave a file behind. Also confirm that deleting a ticket or comment doesn't give back the day's count.
   - **Accepted risk to record:** outside users share 2 GiB a day, so a few of them can use it up for the tenant's other customers until the limit resets. Staff are not affected, and the limits are settings.

**Also carry into the ADR**
- Security's four wording corrections. The first matters most: count files per group **and per visibility**.
- Postgres's two expiry sentences: check state and expiry at both start and finish, and expire only `reserved` rows.
- The Technical Architect's two Versity notes: how `files-init` reaches the admin socket, and `nava-purge reconcile` after every unclean store restart.
- Under evidence, say what is still untested: the daily limit, the separate limits, the archive header check, and `--fsync` across a real power cut.

**Ship** the `.md`, the self-contained `.html`, and the archived RFC, critiques and spikes in one docs PR to `main`. Check that the ADR number is free before you push. Post the PR link here. I then ask you for the verdict.
