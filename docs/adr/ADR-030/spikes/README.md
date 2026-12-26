# Spikes behind ADR-030

All were functional, on 2026-12-26, in throwaway containers with simplified tables. **None measured speed.** That is SP-1, which hasn't run. The files keep the RFC's old number, RFC-053, in their text.

| File | Question | Answer |
|---|---|---|
| `solution-architect/rfc055_rev0_digest_and_wall.md` | Does an event get lost when a digest closes? Do application and tenant walls hold? | No event lost in either order; the walls held (PostgreSQL 16.10). The add used an update lock here; the shared lock is in the Postgres file |
| `solution-architect/rfc055_rev1_check.md` | Do the lease rule, the erase rule and three of the six roles hold together? | Yes, in every case run (PostgreSQL 16.10). The Postgres specialist re-ran it with the same results |
| `security/rfc055_round1_wall.sql` | Does the first draft's wall stop another application and another person? | Not in the first draft (B2). Fixed in revision 1 |
| `security/rfc055_recheck_races.md` | What if a delete runs at the same moment as a handover? | Person: holds. **Subject and tenant: a mail is left waiting, unless both sides take a lock.** ADR-030 D12 requires the lock |
| `solution-architect/adr030_secret_content.sql`, `…_output.txt` | Can the role that ends a delivery delete its secret text in the same transaction, without being able to read any? | Yes. The scheduler's role could delete only the text of the delivery it ended; the API's role couldn't read a text back; a rollback kept both rows. The encryption itself wasn't tested |
| `security/adr030_key_change_and_deletes.md` | Can a key change lose or revive a value? Can a secret outlive its delivery? | Yes to both in the first text. No with a key table and foreign keys, a row lock before reading, and a trigger that deletes the secret |
| `security/adr022_a2_option2.md` | Can a removal report "nothing there" while data is or arrives there? | Yes with a plain 404. No with a saved "deleted" marker, also at the same moment |
| `postgres/adr030_lock_order.md` | Can deletes deadlock with sending or with each other? | **Yes, unless** deliveries are locked by id and the scheduler skips locked rows. A lock on the tenant's row lets later handovers overtake a delete; an advisory lock doesn't. Both rules are in ADR-030 |
| `postgres/rfc055_round1_locks.sh`, `rfc055_round1_output.txt` | Do shared locks work for adding to a digest? What does the due index read? | Yes. It reads about 4 pages for every tenant with anything waiting |

**The lapsed-lease search** (667 pages without the change to `due_at`, 154 with it) is in the Postgres specialist's [re-check](../critique/postgres-recheck.md). **The Technical Architect's check of Go's `net/smtp`** is in [round 1](../critique/technical-architect-round1.md).
