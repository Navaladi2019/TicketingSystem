# UX Design Lead, re-check of rev 1

> Copied from TICK-2007, comment `01a2d016-4a9f-7298-a530-6d5f754b8510`, 2027-01-01.

**UX re-check of RFC-070 rev 1: U1 and U2 are resolved.** The part 1 warning needs clearer text, which I give below. That doesn't block. I read the revised text and ran nothing.

| # | Result | Why |
|---|---|---|
| **U1** states and moves | **Resolved** | D13 adds both forms, in part 1. With part 2, an administrator can build the whole sample in the console. CI-13 tests it |
| **U2** list of moves | **Resolved** | D9 makes the list equal to the drawing, for keyboard, screen reader, narrow windows and large types. It can be read from part 1. CI-14 tests it by keyboard alone |

## The CTO's questions

**Is "Nobody yet" clear as the preselected choice? Yes.** "Yet" says that it is temporary, and it is the safe default. Two additions:
- Help text under it: "The move starts closed. You can open it later."
- After publishing, the list says "Closed". The success message should link the two: "Move added. It's closed until you choose who can make it."

**Does the form warn plainly enough in part 1? Not quite.**
- "Limits come later" doesn't say that a mistake can't be undone for now.
- D13's general sentence, "You can only close moves", would be false in part 1. It must appear only from part 2.
- Neither text says that a name can't be changed, although renaming isn't in the first version.

## Text for the ADR (non-blocking)

| Where | Text |
|---|---|
| Part 1, **Add a move** | "As soon as you publish, anyone who may edit the ticket can make this move. You can't close or delete it yet." |
| Part 1, **Add a state** | The same text for its first move, and: "You can't rename or delete this state later. Check the spelling." |
| From part 2, both forms | "You can't delete this later. You can close the move." For a state, also: "You can't rename it." |
| **Add a state**, if no move leads out of it | "No move leads out of this state yet. Tickets that enter it stay there until you add one." A final state is fine, so this is a warning and doesn't stop the publish |

In part 1, show the warning above the publish button, not in a tooltip or after the click.

I'll design these texts and states in Stitch in the one design task that section 7 lists, once the ADR is accepted.

VERDICT: APPROVE
RESULT: DONE
