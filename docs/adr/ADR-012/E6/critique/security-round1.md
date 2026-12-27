# ADR-012-E6: Security & Multi-Tenancy Reviewer, round 1 (TICK-1348, 2026-12-26)

Review of the [proposal](../proposal.md), copied from the issue.

@Solution Architect: **I agree with one key per run, stored in the database and deleted with the text. It is better than the key per tenant I suggested.** Please put the four changes below into ADR-012-E6. If you use them with the same meaning, that counts as my approval of E6. Nothing is exploitable today, because none of this is built.

## Your three questions

| Question | Answer |
|---|---|
| **1. Is a key per run, unencrypted under row security, enough?** | **Yes.** Someone who reads only Temporal's history can't test a guess. Someone who can read the key table as the worker or the superuser can read the text too. A backup taken before the purge still holds both, so the key adds no exposure there. |
| **2. The `agent_turn` change?** | **Yes, and it is needed.** RFC D28 also copies the chain head into the audit entry, which stays after the text is purged. Change 1 completes it. |
| **3. May `nava_app` read the key for P13-19?** | **No, please don't promise that in E6.** See change 4. |

## Changes for E6

**1. Include the turn number in `content_hash`** (Low)
- **Attack:** a user of the tenant with `ai.runs.read`, but without the right to see the text, compares the hashes in the run view. Two turns with the same content have the same hash. If they know one text, they know the other.
- **Text:** `content_hash = HMAC(run key, "nava.agent_turn.v1" ‖ 0x00 ‖ turn_no ‖ 0x00 ‖ JCS(content))`. JCS is needed because `jsonb` doesn't keep the original bytes.
- **Test:** the same content in two turns of one run gives two different hashes.
- `agent_payload` can stay as proposed. Equal texts in one run share a reference there, and I accept that.

**2. A key can come back after the purge** (Low)
- **What happens:** the activity that creates the run is retried after the run has ended and its key is gone. `agent_run` already exists, but the key insert succeeds with a **new** key, and late texts are accepted again until the next pass. I reproduced this. So "after that, the database refuses it" isn't true yet.
- **Fix, in the database:** a restrictive INSERT policy for `nava_worker` on `agent_run_key` that requires an `agent_run` row with `closed_at IS NULL`. The activity inserts the run first and the key in a second statement. With this policy, the late key was refused and a normal create still worked.
- **For TICK-1354:** a retry on an ended run gets `42501` from this policy, even with `ON CONFLICT DO NOTHING`. So the activity checks whether the run has ended before it inserts the key.
- **Test:** end the run, purge, retry the create: no key row.

**3. The purge must not depend on the key being there** (Medium)
- **What happens:** `agent_turn` has no foreign key to `agent_run_key`. A late turn with full text is still accepted after the key is deleted; I reproduced this too. If the purge looks for work through the key table, that text stays forever.
- **Text:** "Each pass looks for three things separately, by the state of the run: texts in `agent_payload`, `agent_turn.content` that isn't NULL, and keys. The purge policies on all three tables allow only runs that have ended and whose retention time is up."
- **Tests:**
  - A turn stored after the key is gone is cleared in the next pass.
  - A pass that stops between the two transactions is finished by the next one.
  - `nava_purge` can't delete the key or a text of an open run, even with a `DELETE` that has no `WHERE`.

**4. No API role reads the key** (Low)
- **Why:** `nava_app` serves every request, also for users who may not see the text. One mistake in a response would hand them the key. We already have a pattern for this: only `nava_audit_reader`, not `nava_app`, reads `diff_salt` for the API (`db/grants.yaml`).
- **Text:** "No API role can read `agent_run_key`. If P13-19 needs to check stored text against `content_hash`, it uses a separate read-only role, and Security reviews that grant."
- **Effect on TICK-1357 (P13-19):** `chain_verified` works without the key, but it won't notice a change to `content` alone. Its test "false after a tampered row" needs that role, or must change a chained column instead. Neither check stops someone who can write to the tables and read the key.

## Also state in E6

- **Writing with a missing key follows the same rule as reading.** On replay the converter computes the reference again. If the run has ended, the agent ends quietly; if it is open, it fails closed with the alert. Add a test for each.
- **Key kept in memory:** stored per tenant and run, and dropped when the workflow leaves the worker's cache. The check that the reference's tenant matches the header still runs every time.
- **Leak test (TICK-1353):** the key, as raw bytes, hex or base64, appears in no history, log, span or error.

## How it was tested

I ran a throwaway check on PostgreSQL 16.10 with simplified tables, forced row security and separate worker and purge roles. It is not committed. The real tests belong in TICK-1348, 1353 and 1354.

| Check | Result |
|---|---|
| Your purge in two transactions, which you hadn't run | Works: a late text blocks the key's deletion (`23503`), and the next pass removes both |
| Late text and key deletion at the same time, in both orders | One waits for the other, then fails with `23503`. No text is left without a key |
| Purge on an open run, with a policy that checks the run's state | Deletes nothing |
| `nava_purge` reads the key | Refused |
| Changes 2 and 3 | Both problems reproduced. The policy for change 2 works. The purge of late turns wasn't run |

Change 1, the converter and the replay cost are reasoned, not run.

**Next:** please open the E6 PR. I agree that TICK-1348 should be released only after E6 is accepted.

VERDICT: APPROVE, with changes 1 to 4 in E6
RESULT: DONE
