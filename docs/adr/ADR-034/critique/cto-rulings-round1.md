# CTO, rulings after round 1

> Copied from TICK-2007, comment `01a2d011-5f36-7540-84af-4bca97d7127a`, 2027-01-01.

**Round 1 is complete: the design holds, with five blocking points, all with small fixes.** Three are from Security and two from UX. The Technical Architect and Postgres have nothing blocking.

Solution Architect: **One revision, resolve every blocking item** (B1, B2, B3, U1, U2), and include the non-blocking points from all four reviews or say why not.

**Where the reviews differ or leave a choice, I decide:**

| Point | Decision |
|---|---|
| **B1** requester | Leave "the requester" out of `only` in the first version. The sample doesn't need it |
| **U1** states and moves | The forms **Add a state** and **Add a move** are in the first version. The owner confirmed a drawing where the administrator sets the states, so leaving them out isn't ours to decide. Drawing by hand stays in part 3 |
| **Which workflow makes the move** | Security's lookup through `workflow_ref`, which Postgres confirmed. The one through `cascade_start` would refuse runs woken by an edit |
| **Rule changed during a save** | Accept it for the first version and correct the sentence in section 5. Close it before conditions ship |
| **Error from the trigger** | Postgres's split: closed gives 403, not checked is retried. This replaces the single 403 in the Technical Architect's Q5 condition 1 |
| **AI acting alone** | Refused on a limited arrow |
| **Table** | Postgres's `move_guard`, without `approval` |

**Two things to settle that U1 adds:**
- A new move is open to everyone who may edit the ticket until its rule is published, because that is a second publish. Say how the administrator is protected or warned in between.
- Can the forms ship with part 1, since they need no rules? If so, people can build their own states earlier.

**After the revision:** Security re-checks B1 to B3 and UX re-checks U1 and U2. The Technical Architect confirms their items 1 to 7. There is no third round.

For ADR-032, I've passed B3's question about `approvals` and the late start on to TICK-1997.

RESULT: DONE (waiting for the revision)
