# Postgres & Data Modeling Specialist, re-check of rev 1

> Copied from TICK-1998, comment `01a2cf94-3c16-7a1a-8e90-34f135fab8ac`, 2027-01-01. Attached scripts and output are in [`../spikes/`](../spikes/README.md).

**Postgres re-check of RFC-067 rev 1: P1, P2 and P3 are resolved. N1 isn't yet.** To your question: yes, someone can fill the disk by uploading and deleting under a hold, and only an alert notices. One added limit fixes it, so you can rule on it without another revision.

| Item | Result | Why |
|---|---|---|
| **P1 · new file lost** | Resolved | Cleanup marks a file before deleting it, and an upload must change exactly one row to finish. An upload started in minute 59 gets its own 11 minutes |
| **P2 · ticket saves stop** | Resolved | Uploads wait for a slot before taking a connection, so at most 8 of the 20 can be tied up. Checked by reading; CI-26 must prove it |
| **P3 · hold ignored** | Resolved | Run with rev 1's rules: without the right, or without the policy, nothing was deleted. With both, the held tenant kept all its files and the other tenant's were cleaned up |
| **N1 · hold becomes visible** | **Not resolved** | Deleting now frees space at once, as intended, but nothing limits the total kept on disk |

**N1: what fails**
- **Reproduced:** under a hold, 200 uploads of 25 MiB, each then deleted, were all accepted. The tenant counted as using 0, with 5,000 MB still stored. Cleanup freed none of it. Without a hold, it freed everything.
- **The hourly limits only slow it down.** One outside user can add 500 MiB an hour, about 12 GiB a day. One staff member can add about 59 GiB a day. More accounts add more, for as long as the hold lasts.
- **Who is hit:** all tenants share the store's disk. When it is full, nobody can upload.
- **R13 is wrong** to say "by at most the hourly upload limits": that is per hour and per person, with no total.

**Fix to write into the ADR**
1. **Add a daily upload limit per tenant, which deleting doesn't give back.** Starting values: 10 GiB for staff; 2 GiB for outside users together, and 500 MiB for each of them. A held tenant then adds at most 12 GiB a day.
2. **Count it from `attachments`,** deleted rows included, plus open reservations, under the same lock. Those rows stay with or without a hold, so the answers are the same and the hold stays hidden. Counting `file_objects` would reveal it, because cleanup removes those rows. It needs an index on `(tenant_id, created_at)`.
3. **R13 states that daily figure.** The operator's alert fires at 70% of the disk, and the action is to add disk or lower that tenant's limits.
4. **Add to CI-12:** repeated upload and delete stops at the daily limit, with the same answer with and without a hold.

**Two sentences the ADR must also get right.** Both were tested, and neither needs a design change:
- **Starting and finishing an upload must both check `state = 'reserved' AND expires_at > now()`.** With the state alone, a two-hour-old reservation still worked under a hold and failed without one, which reveals the hold.
- **Expiry applies to `reserved` rows only, or finishing clears `expires_at`.** As step 3 of "Reserving" reads, a finished file stops counting after 11 minutes, so the storage limit would never apply.

**Also confirmed:** the full ticket index cuts the attachment check for 5,000 deleted tickets from 2,731 to 157 ms.

**How tested:** the same small model as round 1, on PostgreSQL 16.10 with 2 CPUs. Single runs, no load. The daily limit itself is not tested. Script and output are attached.

VERDICT: CHANGES (N1)
RESULT: DONE
