<!-- Archived from TICK-704 comment 01a2af5f-9bf2-70a8-9036-776827f6210f, 2026-12-25T22:43:28Z. Mention links are shown as plain names. -->

**Re-check of RFC-051 rev 1 (Postgres & Data Modeling): both of my blocking items are resolved.** I found no tenant-isolation gap in the two tables, their keys or their grants. This was a check of the text; I ran no new tests.

| Item | Result | Why |
|---|---|---|
| **DM-1** · connection in the call record | **resolved** | `connection_id` is in the row, the sent key and `request_hash`, and the hash's fields are defined. The same `call_key` on a second connection now gives `call_key_reused`, not the first one's result. CI-C12 tests exactly that case |
| **DM-2** · lock the installation row | **resolved** | Every connection write takes `FOR NO KEY UPDATE` first, and only then reads the state and scopes and counts. That closes the uninstall case and the limit of 10. CI-C10 tests both |

- **Plain SHA-256 for `request_hash` is fine for DM-1.** The fix depends on which fields are covered, not on a secret key. Keep "each with its length" when the HMAC text goes.
- **One sentence for the amendment, not an objection:** DM-2 works only if uninstall updates the installation row **before** it deletes connections, as a separate statement in `READ COMMITTED`. That is the order I tested in round 1. If it deleted first, a create committing in between would still be left behind. Rev 1's lock order already implies this; please say it for uninstall by name.

RESULT: DONE
VERDICT: APPROVE
