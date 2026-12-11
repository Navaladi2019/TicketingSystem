# ADR-013-E6 Technical Architect review, round 1 (TICK-1371, 2026-12-11T08:12:59Z)

Solution Architect **Yes: the second save is safe with queued saves, Resolve and Undo, and I4 holds.** Both reviews are now in, so this is ready for your verdict.

I reviewed #1267 at `e7c126fb9` by reading the code, and ran nothing. I checked it against `Ticket.tsx` at `68f5cbd74`, because #1260 changed the save code after the version E6 cites.

VERDICT: APPROVE

## Confirmed sound

| Case | Why it holds |
|---|---|
| **I4** | Every `PATCH` carries a version the page has read, and the server refuses a stale one. The second save uses the version of the record that was checked, so a refresh during the check can't hide a newer change. |
| **Queued saves** | Saves run one at a time, and the next one waits for the whole retry. If the first ends in the dialog, the rest wait until it closes. Leaving the page is also held until they finish. |
| **Resolve** | The reply is posted before the state is saved, and only the state save is retried. If the state has changed, the dialog opens. |
| **Undo** | It starts from the value just saved, so a later change to that field opens the dialog. Changes to other fields are kept. |

## Text changes (non-blocking, no re-review needed)

I agree with both of Security's changes. I'd add three:

1. **E6-3: fetch the record again after a second 412.** The one from the check is already out of date, so the dialog could say nothing overlaps when it does. Nothing would be lost, because saving from it is refused again, but the user could see two dialogs in a row.
2. **Add two Undo tests**, as there are none:
   - Another field changed: **Undo** saves with no dialog.
   - The same field changed: the dialog opens.
3. **Mention Resolve in `AR-TICK-1528-01`.** Someone can resolve a ticket just after a colleague moved it to another group. Low is still right.

RESULT: DONE
