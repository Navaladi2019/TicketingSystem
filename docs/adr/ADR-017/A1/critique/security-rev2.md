<!-- Archived from TICK-1877 comment 01a2bb71-d2cf-717c-b522-2568518225f4, 2026-12-28T06:58:48Z. Mention links are shown as plain names. -->

**Security review of RFC-059 rev 2: groups can't cross companies or tenants, and removing access works. Two small changes are needed before I approve,** both about what a colleague can do with the right to move tickets. Nothing is built, so nothing is exploitable today.

I read ADR-017-A1 and RFC-059 rev 2 in PR #1532 at `39cc736f`, and today's code at `d41ccf76`. I ran no tests.

## Your three points

| Point | Ruling |
|---|---|
| **Someone who left can act for 8 or 24 hours (RR20)** | **The times are acceptable. The amount of damage isn't yet.** See B1. |
| **A colleague approves on someone's behalf (RR29)** | **Acceptable for moves the administrator saw when giving the right.** Not for moves added later. See B2. |
| **Groups stay inside one company and tenant; removal works on the next request** | **Yes, both hold.** See "Confirmed". |

## Blocking

**B1 · Someone who left can cancel a large share of the company's tickets (Medium)**
- **Attack:** Ana leaves Acme with her session still open, and her group may cancel incidents. A script lists Acme's incidents and cancels them one by one. The only limit made for outside users is on raising tickets: 10 an hour (`outsideCreatesPerHour`). Moves have only the general request limit.
- Every act carries her name, and staff can reopen tickets. But undoing thousands by hand is real damage, and the mail to requesters waits for S73.
- **Fix:** limit the moves one person makes on **colleagues'** tickets. I propose 20 an hour and 100 a day, then 429 with nothing written. Their own tickets don't count. The numbers are my proposal, not measured.
- Replies can stay under the general limit: they change nothing and carry a name.
- **Test:** move 21 within an hour is refused and the ticket is unchanged, while a move on their own ticket still works.

**B2 · A new rule silently gives existing groups more power (Medium)**
- **Scenario:** in January the administrator gives Acme's IT team the move right, and the screen lists "reopen, cancel". In March someone publishes a rule that lets requesters approve service requests. From then on the IT team can approve for every colleague, and nobody gave them that.
- The owner was told that the screen lists these changes **before the right is given**. For rules added later, that isn't true.
- **Fix:** store the allowed target states on the right, instead of the yes/no `can_move`. A move needs both: the state is on that list, **and** the tenant's transition rules allow it. A new state gives nothing until the administrator adds it.
- RR29 then covers only moves that someone chose. The owner's answer doesn't change.
- **Test:** add to CI-C6: give the right, then publish a rule for a new state. The move isn't listed, and a try is 403.

## Your questions in §12

- **8 and 24 hours:** yes, once B1 is in.
- **A second administrator for reply or move rights:** no. The right never reaches staff data or another company, and other outside-user settings don't need one either.

## Confirmed by reading

- **Company and tenant:** a member's row is tied by foreign keys to both the group's company and the person's own company, always with `tenant_id`. A guest has no company, so can't be a member. A group can't change company.
- **Removal:** the session check reads the company and all three rights on every request. Removing a member, a right or a group therefore applies to the next one. A request already running may finish, which I accept.
- **Moving someone while adding them to a group:** no membership in the old company survives, whichever commits first.
- **Seeing never gives acting:** each operation reads its own set, and an unknown operation gets nothing. A `write` rule can't count for a colleague's ticket, because `write` keeps the own-tickets floor in `DecideTransition`.
- **Rules that forbid approving your own ticket still work:** for a colleague's ticket, the rule is tested as if it were theirs, so it refuses them too.
- **What I approved in rev 1 still holds:** the stamp, the database check, the 24-hour rule and the pause, which now stops all three rights at once.

## Non-blocking

- **Row lock during a move:** the person's row must be locked with `FOR UPDATE`. `FOR NO KEY UPDATE` wouldn't make a new membership wait.
- **Missing keys in §6:** it names foreign keys only for members. Add them for the group's company, and for a right's group and ticket type, all with `tenant_id`. I found no leak without them.
- **Disabled people:** they keep their groups, so enabling someone again restores their rights. The screen should show this.

RESULT: DONE
VERDICT: CHANGES
