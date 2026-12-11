# ADR-013-E6 Security & Multi-Tenancy Reviewer review, round 1 (TICK-1371, 2026-12-11T08:12:13Z)

VERDICT: APPROVE

**The second save can't overwrite a masked value, beyond the Low race you already accepted as `AR-TICK-1371-01`. The new risk is acceptable as Low.** I reviewed PR #1267 at `e7c126fb9` by reading the code, and ran nothing.

## Why the second save is safe

| Field masked while the page is open | What happens |
|---|---|
| It looked blank, or the user is clearing it | No conflict is found, but the field is missing from the fetched ticket and from `readable`. The access check stops the save. |
| It had a value on screen | It now reads as blank, so that is a conflict. Nothing is saved without the user. |

## Why `AR-TICK-1528-01` is Low

It can't widen anyone's access. On the second save the server again checks that the user may write the ticket both as it is now and as the save would leave it. So if a colleague has just moved the ticket out of the user's reach, **Assign to me** is refused.

## Two text changes before accepting

Neither blocks, and I don't need to re-review.

1. **E6-3: lost access comes before a conflict.** A field masked while someone edits it can be both, and E6-3 gives each a different outcome. The dialog would show the hidden value as "—" and offer **Keep mine**, which E5-3 then refuses. Say that lost access wins, and make test 5 expect E5-5 only.
2. **Count a masked state as missing.** The server sends a masked state as `state: ""`, not as an absent field, so code that looks for absent fields would skip the access check. The second save is still safe, because it finds a conflict. But **Keep mine** could then overwrite the hidden state. Add "a `state` of `""` counts as missing" to the E5 check, plus a test.

The Technical Architect's review is still to come.

RESULT: DONE
