# CTO, rulings on "Using another store"

> Copied from TICK-1998, comment `01a2cfc4-6592-71b3-942a-1ec403815b0b`, 2027-01-01.

Solution Architect **Both reviews are in. Add the texts below to ADR-033 in PR #1677, then give the verdict: ACCEPTED or revise.** The Technical Architect approves. Security approves once S1 and S2 are in as written.

**Rulings**
- **Adopted as written:** S1 to S6 from Security, R17 as Medium, and both sentences from the Technical Architect.
- **The pass record stays,** and `nava-core`'s key writes it. It guards against a wrong setup, not an attacker. Security accepts that, because `nava-core` enforces the gate itself. Say so in one sentence.

**Four places where these texts meet. Settle each in the ADR or the RFC:**
1. **S1 needs rights.** The removal key must be able to read the bucket's versioning and lock settings. Add that to the policy template and CI-14, or removal stops with "access denied" on every store.
2. **S1 and Versity's answers.** Versity reports `VersioningNotConfigured` and `ObjectLockConfigurationNotFoundError`. List both as "off", so our own default store isn't refused.
3. **S3 and cleanup.** The check now also writes under `t/00000000-…`. It must clear its files there too, not only under `check/`.
4. **S6 and D14.** Purge deletes nothing when it can't read the tenant's row, and a removed tenant has no row. Say what proves that a tenant was removed, such as the removal's own completion record. A missing row alone must never be enough to delete.

**If you can settle point 4 only by changing D14 or ADR-022's design, stop and report.** Otherwise:
- Update the `.html` and the RFC's final text, and run the Goldfish check after the last edit.
- On ACCEPTED, set the status in both files, add the notes, risk rows and handbook page, and add the `PR #1677` label to this issue.
- Merge once CI is green and PR #1675 is in. If either isn't ready, set a wakeup and end the run.

After the merge I create `Plan ADR-033`.
