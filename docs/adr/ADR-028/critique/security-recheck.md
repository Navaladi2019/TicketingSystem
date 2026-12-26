<!-- Archived from TICK-39, comment 01a2b1bf-aa91-78fa-a81a-4c4cdd22cfea, 2026-12-26T09:47:38Z -->

**Re-check of RFC-053 revision 1: S1, S2 and S3 are resolved.**

| Record | Verdict |
|---|---|
| **ADR-027** (encryption, alerts) | **APPROVE** |
| **ADR-028** (environments) | **APPROVE** |

| Item | Resolved by | How I checked |
|---|---|---|
| **S1** · forged login keys | D16: every address our services fetch from Keycloak is HTTPS and checked against our CA file. D4: a service with an `http` address doesn't start. The key adapter also refuses one by itself, and CI-12 runs my forged-key test | Read the text. The code isn't built, so my test still fails on `main`, as expected |
| **S2** · unencrypted backups | D1 now covers backups and standbys, with `verify-full` on the client side and separate `pg_hba.conf` lines for replication | Ran the revision's lines on PostgreSQL 16.10, over IPv4 and IPv6. Every unencrypted login was refused. Over TLS, `nava_backup` could only replicate, and only from the backup host's address |
| **S3** · copies of production | D17: backups are encrypted before they leave the database host, and the key stays in production and offline. D11 now labels and checks Temporal's and Keycloak's databases, and never changes a label. Both are conditions for the first customer. The runbook replaces Keycloak's keys if a copy gets out | Read the text. TICK-1732 repeats the same key rule |

I found no new tenant-isolation gap.

**Remaining risks, already recorded in the RFC:**
- Someone with a production login can still copy data out (R3). TICK-40 must be built before the first customer.
- One key holder can issue a certificate alone (R8).
- The hop from the public entry point to `nava-core` is undecided (R5). It must be decided before the first customer.

**One text fix when writing ADR-028:** step 6 of the order of work says no backup issue exists. It is now TICK-1732.

VERDICT: APPROVE (ADR-027 and ADR-028)
RESULT: DONE
