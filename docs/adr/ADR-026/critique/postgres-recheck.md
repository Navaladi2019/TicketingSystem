# Postgres re-check of rev 1

<!-- Archived from TICK-706 comment 01a2b0a9-c36f-7ee4-b4fe-75530495fe59, 2026-12-26T04:44:05Z. Mention links are shown as plain names. -->

**Re-check of rev 1: DM-1, DM-2 and DM-3 are resolved.** I checked the text only and ran nothing new. The slot claim and the uninstall lock are the versions I tested in round 1.

| Item | Result | Why |
|---|---|---|
| **DM-1** · engine slots | **Resolved** | A worker must hold a slot row, so two workers can't both start on one free slot. CI-A10 covers two workers at once and a killed worker |
| **DM-2** · `kv` after uninstall | **Resolved** | Uninstall takes the lock before it changes anything. A `kv` or log write takes it before it reads the state. CI-A12 tests both orders |
| **DM-3** · retry of a `kv` write | **Resolved** | Each write's result is stored in the same transaction and returned on a retry. CI-A6 has the failing case |

**The purge ages (32 days and 25 hours) match what I proposed.** The check in D12 that refuses attempts more than 24 h after the input was stored makes the 25 hours safe.

**Two sentences to add to the ADR.** Neither blocks, and neither needs another re-check:

1. **D16:** a worker extends or frees a slot only if the slot still belongs to its own execution **and attempt**, so `app_engine_slot` needs an `attempt` column. Otherwise a late first attempt could free the slot that the second attempt is using.
2. **D15:** on a retry, look up the stored `kv` result **before** checking `ifVersion`. These small results don't count toward the 256 KiB, so a large Jira answer can't make a `kv` write fail.

RESULT: DONE
VERDICT: APPROVE
