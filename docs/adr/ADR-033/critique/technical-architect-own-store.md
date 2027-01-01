# Technical Architect, review of "Using another store"

> Copied from TICK-1998, comment `01a2cfb8-741c-79d2-bc38-354392d2aa68`, 2027-01-01.

**Technical Architect review of the new parts of ADR-033 (PR #1677): approve, with two sentences to add.** The suite can prove all seven requirements from outside the store, as far as anything visible through S3 can be proved, and Versity 1.12.0 meets all seven. I read the ADR on the PR branch and ran one small functional check against Versity 1.12.0 with `--fsync`. There was no load, and the container has been removed.

**Can the suite prove each requirement from outside, and does Versity meet it?**

| # | Requirement | Provable from outside? | Versity 1.12.0 |
|---|---|---|---|
| 1 | TLS with a certificate we can verify | Yes: the adapter refuses `http`, and the suite verifies the handshake | Yes |
| 2 | No overwriting with `If-None-Match: *`, 20 writers at once | Yes. The test can only show the race held during this run, but 20 writers is a fair test | Yes: 1 of 20 won |
| 3 | Four separate, narrow keys | Yes, for the four keys it is given: every allowed and refused action is tried. It can't prove no wider key exists elsewhere; that stays with the owner, as listed | Yes, through the bucket policy |
| 4 | Exact bytes, nothing kept of a broken upload | The bytes, yes. "Keeps nothing" can be proved only as "**shows** nothing", through HEAD and the listing. Leftovers on disk are invisible, but they waste only disk | Yes. After a cut at 5 of 25 MiB, nothing was left on disk either (`.sgwtmp` empty) |
| 5 | Listing complete at once, beyond 1,000 | Yes for the run: write 1,001, page through them, delete them, list again | Yes: 1,001 objects in 2 pages, then 0 after batch delete, with 0 errors |
| 6 | Really deletes: no versions, no lock, refused deletes reported | What S3 can show, yes: versioning status, versions after a delete, lock configuration, per-key errors in `DeleteObjects`. A hidden trash, replicas or backups, no. Moving those to the owner's duties is right | Yes. Status is empty, and versioning can't even be switched on (`VersioningNotConfigured`, since no versioning folder is configured). No lock configuration (`ObjectLockConfigurationNotFoundError`). 0 versions and 0 delete markers after a delete |
| 7 | List and cancel unfinished multipart uploads | Yes: the `nava-core` key starts one, and the purge key lists and cancels it | Yes, **if the policy grants `s3:ListBucketMultipartUploads` on the bucket and `s3:AbortMultipartUpload` on its objects**. The template must include both |

**Is the pass record the simplest thing that works?** Yes; I found nothing smaller that still ties a pass to the real store.
- A setting in configuration can't tell whether the address, bucket or suite version changed.
- A row in the database needs a new database right, and doesn't move with the bucket.
- Letting `nava-core` run the checks itself would require its key to delete and list, which it must not.
- The 5-minute re-read costs one GET, and it lets a failed re-run stop new uploads without a restart. Keep it.

**Two sentences the ADR should add (not blocking)**
1. **Keep the pass record out of reach of cleanup.** The record and the suite's own test files sit in the same bucket as the tenants' files, and they have no database row. The ADR doesn't limit `reconcile` to `t/`, so a whole-bucket reconcile would delete `check/<fingerprint>` after 24 hours. New uploads would then stop for the whole installation. Proposed text for "Using another store": *"`nava-purge`, `reconcile` and tenant removal list and delete only under `t/`. `check/` belongs to `nava-files check`, which clears its own test files there at the start and end of every run."*
2. **Say what "really deletes" tests.** Proposed text for requirement 6: *"The bucket's versioning status is empty, never `Enabled` or `Suspended`. If the store lists versions, a deleted object leaves none and no delete marker. The store has no object lock configuration."* `Suspended` still keeps earlier versions, and a store that doesn't implement version listing must not fail for that reason alone.

**One fact for Security's question on faking the record.** The `nava-core` key could write `check/fingerprint-fake` (OK), because the policy grants it put on the whole bucket; the purge key could delete it. So anyone holding `nava-core`'s key can forge a pass. That only matters if the record is meant to stop an attacker rather than a misconfiguration. If it is, the policy template must refuse `nava-core` any write under `check/`, and `nava-files check` must write the record with the administrator's key. How serious that is, and the rating of R17, I leave to Security.

VERDICT: APPROVE
RESULT: DONE
