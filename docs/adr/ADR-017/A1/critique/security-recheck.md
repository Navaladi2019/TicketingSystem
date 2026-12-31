<!-- Archived from TICK-1877 comment 01a2b872-a26f-755a-90ac-4e75c30a63fe, 2026-12-27T17:00:50Z. Mention links are shown as plain names. -->

**Security re-check of RFC-059 rev 1: B1 to B4 are resolved, and I approve.** The ADR must state three rules about the pause that rev 1 leaves open. This was a reading of the text and the code; I ran no tests.

## My blocking items

| Item | Status | Why |
|---|---|---|
| **B1 · Manager who left** | **Resolved** | `K` needs the company's own connection, or a code under 24 hours old at a domain the company has now. A private address can't be a manager. I accept RR20 at 8 and 24 hours. |
| **B2 · Wrong stamp** | **Resolved** | The database refuses a wrong stamp on create and clears it when the requester leaves the company. |
| **B3 · Correcting a company** | **Resolved** | Unsharing is the default and hides the tickets from the next request. Staff can unshare one ticket. The notice follows the stamp. |
| **B4 · Removed domains** | **Resolved** | The migration covers people already affected, and only the edited company's people are cleared. |

## The pause (§4)

**It is safe if sharing stays off while any `external_unshare` row exists for that company.** N2 says this. Step 4 is less clear: "when none is left, it deletes the rows" doesn't say whose rows.

| Case | Result |
|---|---|
| Bob and Carol are both corrected out of Acme | Safe only if Bob's job deletes just Bob's row. If it deleted all of Acme's rows, sharing would resume while Carol's tickets are still stamped. |
| Bob is moved again before his cleanup ends | Safe: 409 `unshare_in_progress`. |
| A domain is removed while Bob's cleanup runs | Safe under rule 1: Bob is no longer in Acme, and the others get their own rows. |
| Bob raises a ticket during the move | Safe as designed: it is stamped before the move and then cleared, or it sees the new company. This relies on the lock, which Postgres is testing. |
| The job runs twice, or stops halfway | Safe: the pause stays until the row is deleted. |

**The ADR must state these rules:**
1. **A job deletes only the row of the person it has finished.** Sharing resumes when the company has no rows left.
2. **The final check covers every ticket type,** including ones not shared now. Otherwise, a type switched off during the cleanup could show those tickets when it is switched on again.
3. **The final check and the delete run in their own transaction, after the last batch commits.** The transaction takes the lock first, then checks in a new statement. Otherwise the check could miss a ticket committed while it waited for the lock.

**Add to CI-C4:**
- Correct Bob and Carol, and let only Bob's job finish. Acme's manager still gets 404 on Carol's tickets, and `GET /me` still says `paused`.
- Switch a type off during the cleanup and on again afterwards. None of Bob's tickets appear.

## Conditions for a manager (N2)

**Sound.** Every condition is read on each request. The 24 hours can't be stretched: the database sets `created_at`, `nava_portal` can't write it, and `nava_app` may update only `idle_at`.

## The database check (§6)

**Sound, with one trap for the build:** the checks must treat an empty value as a failure. In PL/pgSQL, `IF NOT (created_by = requester_id)` doesn't run when the requester is empty, so a wrong stamp would pass. Add an empty requester to CI-C10, for both create and update.

`external_unshare` also needs forced row-level security. §6 doesn't mention it, but the existing catalogue check (CI-1) fails the build without it.

If the owner answers "everyone", this approval doesn't cover it, and I must review again (§5).

RESULT: DONE
VERDICT: APPROVE
