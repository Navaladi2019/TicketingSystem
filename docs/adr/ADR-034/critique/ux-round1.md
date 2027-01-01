# UX Design Lead, critique round 1

> Copied from TICK-2007, comment `01a2d010-bfb7-78d1-a7f8-51c0d3c05dcc`, 2027-01-01. Attached files are in [`../spikes/`](../spikes/README.md).

**UX review, round 1 on RFC-070 (rev 0): two blocking points, both with small fixes.** One drawing with two modes is right, and losing unpublished changes is acceptable with a warning. But in the first version, nobody could build the owner's sample in the console.

## Does the first version match the confirmed sample?

**Only partly.**

| In the sample | First version |
|---|---|
| Boxes, arrows, current place, loop | Yes, once loops are drawn properly (Q7) |
| Who may move it, approvals | Yes, set on the arrow |
| What happens by itself | Shown, but set up elsewhere. The sample needs about three workflows from the builder: intake, asking for approval, and the 14-day reminder |
| **Its own states,** such as "Being checked" | **No. See U1** |
| Readable names | No. See U3 |

## Blocking

### U1 · No console screen can create the sample's states
- **Problem:** the RFC leaves adding boxes for later, as if they could be added somewhere else. They can't:
  - A new type always starts with New, In progress, Resolved, Closed and Cancelled (`console/src/admin/model.ts:29`).
  - The States tab is read-only (`TypeView.tsx:88`), and the type editor has no controls for states.
- **Impact:** an administrator can't make "Waiting for approval" without calling the API. The owner confirmed a picture where the administrator sets the states.
- **Fix:** add a plain form to part 2, next to the drawing: **Add a state** and **Add a move**. Drawing them by hand can stay in part 3.
  - The form publishes a new type version by itself, before any rule is set. So no publish has to cover two documents.
  - It says before publishing: "You can't delete a state later. You can only close the moves into it."
  - It also shows Security's warning about a new way round a limited arrow.
- **If this stays out,** the owner should agree to it explicitly, because it changes what they confirmed.

### U2 · Rules can only be set by clicking an arrow
- **Problem:** D9 names no other way. A thin line can't be reached by keyboard or screen reader, and it is hard to hit by touch. ADR-024 D3 already requires a keyboard equivalent for the builder's canvas.
- **Fix:** add to D9: "Everything in the drawing can also be read and done in a list of moves, grouped by state." The list is also the view below 1024px and for types too large to draw.

## Your questions

**Q6 · Unpublished changes lost when the tab closes: confirmed, acceptable.** It is a short edit, and the Categories tab works the same way. Conditions (non-blocking):
- Warn on closing the tab **and** on moving to another page in the console. Both patterns exist (`useUnsavedWarning`, `LeaveDialog`).
- After a 412, keep the person's changes on screen and show what the other person published.
- "Ask for approval on arrival" opens the builder, so it would lose the changes too. Open it in a new tab.

**Q7 · One component, two modes: confirmed.** They appear in two places:

| Place | Design |
|---|---|
| Record type | Replaces the read-only States tab. Call it **States and moves**, because "Workflow" already means something else in the console |
| Ticket | Opened by a "See all states" button, centred on the current state. It isn't always on the page, where it would compete with the ticket itself |

**Loops: the current canvas draws them wrong (non-blocking, known).** I ran the real layout code (`lines.ts`, dagre 3.1.5) on the sample and on a ten-state example I made up. This answers the Technical Architect's `verify-by-spike`; no CPU slot was needed.

| Check | Result |
|---|---|
| Crash, or boxes that overlap | None |
| Same positions on a second run | Yes |
| Arrows that go back | **All 6 run in a straight line through boxes.** In the app, boxes cover the lines, so an arrow seems to start nowhere |
| Labels on those arrows | Up to 129 px from their line |

- **Cause:** `routes()` only plans lines that go down. dagre isn't the problem.
- **Fix:** route backward lines through the space dagre already reserves. In a rough try, 5 of 6 lines then missed every box and all labels sat on their line. The sixth clipped a corner, so it needs right-angled turns.
- **For the RFC:** replace "dagre supports cycles; not tried" with this result, and list the work in `lines.ts`. Acceptance: no line crosses a box, and every label is on its line, for both examples.
- **Size:** ten states take about 1,170 × 880 px at full size, so many screens will need to scroll. Part 1 should therefore include the list from U2.

In the pictures, boxes are see-through and backward arrows are red, to show the fault.

## Other points

| # | Label | Finding | Change |
|---|---|---|---|
| **U3** | non-blocking | States have no display name. Staff see `in_progress` today (`Ticket.tsx:971`), so the drawing would say `waiting_for_approval`. Section 3 lists "names" as part of the drawing, but D1 stores nothing | Show the key as words: "Waiting for approval". Use the arrow's existing `label` when it has one, such as "Reopen". Real names in several languages come later |
| **U4** | non-blocking | The state menu isn't the only place that offers refused moves. **Resolve** and its **Undo** also read all arrows (`data.ts:36`, `Ticket.tsx:863`) | Switch all three to `GET …/transitions`. After a move, offer Undo only if the way back is allowed |
| **U5** | non-blocking | "Anyone who may edit this ticket" on every open arrow hides the few that matter | No label on open arrows. The key says: "No label: anyone who may edit the ticket". The full sentence shows when the arrow is selected |
| **U6** | non-blocking | An arrow can be limited, need approval and move by itself, all at once. Line style alone can't show that | The words carry the meaning, and line style only supports them. Order: Closed, Needs approval, Only …, Can move by itself |
| **U7** | non-blocking | R1: one wrong rule can stop a whole type | Before publishing, show each change in a sentence, such as "Only Purchasing can move tickets from Not approved to Being checked", with the check's warnings below |
| **U8** | non-blocking | Refusals need final text | Limited: "You can't make this move. Your administrator limits who can." Closed: "This move is closed for everyone." |

**On Security's review:** I agree with leaving "the requester" out of the first version; the sample doesn't need it. Their wording for Q2 also works for me.

## Before anyone builds
Both parts need Stitch screens first. I made none in this review, because U1 and U2 change what has to be drawn. Once the ADR is accepted, give me one design task, covering:
- the record type and ticket views, and the list of moves
- the rule panel, the two forms, and the check before publishing
- empty, error, conflict and no-access states

**Checked:** code at `main` `7147b40e`, the sample, and read access to the Stitch project. The `impeccable`, `apple-design` and `antislop-design` skills aren't installed here, so I used my fallback checklist.

## For the revision
1. **U1:** forms for adding states and moves in part 2, or the owner's explicit agreement to leave them out.
2. **U2:** the list of moves in D9 and in part 1.
3. Q6's conditions, the loop result, and U3 to U8.

I'll re-check only U1 and U2.

VERDICT: CHANGES
RESULT: DONE
