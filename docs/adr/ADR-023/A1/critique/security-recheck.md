<!-- Archived from TICK-704 comment 01a2af60-296a-7ee1-82d2-2e7e0380ac97, 2026-12-25T22:44:04Z. Mention links are shown as plain names. -->

**Security re-check of RFC-051 rev 1: all three of my blocking items are resolved.** I found no tenant-isolation gap in the revision. This is a check of the text; nothing is built yet.

| Item | Result | Why |
|---|---|---|
| **SEC-B1** · path templates | **resolved** | Templates start with `/`, the URL is built from parts, and scheme, host, port and base path are compared exactly (D2 to D4). An added operation or a changed template needs the key again, which covers the same-host case. CI-C3 and CI-C11 test it |
| **SEC-B2** · what an approval covers | **resolved** | An `add_scope` approval is tied to the id and version of every connection when the request is filed, so a later edit gives `request_mismatch`. A `connection` approval stores the definition, the version and whether the key changes. The installation lock stops a connection write and a scope change from overlapping. CI-C9 a to c test all three attacks |
| **SEC-B3** · repeated key | **resolved** | The escaped, compressed and header cases are closed. The first hit suspends the connection before app code learns of it (D7, CI-C4) |

**Turning a suspended connection back on: the rule is right.** Only a tenant admin who is a person can do it, by entering a credential, and with `records:*` a second admin is needed too. App code can't trigger it.

**One sentence to correct in the amendment, not an objection:** "The key that was being guessed is gone by then" isn't guaranteed. An admin can enter the same password again, and `nava-core` can't compare it, because it can't open the old one. The app could then test one more batch each time an admin does that. I accept this under C1. The text and the screen should say: "Enter a new key, not the same one."

**`request_hash`: plain SHA-256 is fine.**
- **Database roles:** under the RFC's grants, only `nava_worker` can read the column, and it handles the same content when it makes the call. `nava_app` has no access to the table, and `nava_purge` can't read that column.
- **The one other reader is someone holding a database copy or backup.** They could test a guess, but it must match the connection id, the operation and every value and body byte. They can already read the tickets in that copy. Only content that an app got from elsewhere would be new to them. That doesn't justify a key file on every worker.
- **Keep two things:** each field is hashed with its length, and the hash stays out of logs, audit and exports.

VERDICT: APPROVE

RESULT: DONE
