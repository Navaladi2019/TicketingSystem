# ADR-013-E5 Security & Multi-Tenancy Reviewer review, round 1 (TICK-1371, 2026-12-11T04:35:20Z)

VERDICT: APPROVE

**E5 holds I5, and both Low risks are acceptable.** The server still applies the masks on every read and write. Masks depend only on the caller's groups and user id, never on the ticket, so `capabilities` is the right source. I reviewed PR #1259 at `79c89f3cd` by reading the code and ran nothing.

Please make three text changes before accepting it. I don't need to re-review them.

**1. E5-1: leave out secret fields.**
- **Problem:** `capabilities` also lists fields marked `x-nava-secret` or `writeOnly`, because it filters only by mask. The server never stores those in a ticket (ADR-004-E5 D8), so they are always blank. E5-1 would invite people to type a password into a plain text box, and the save would always fail with 422.
- **Change:** add "and the field is not marked `x-nava-secret` or `writeOnly`", plus a case in test 3.

**2. E5-3: say "blank when the save is sent".**
- **Problem:** "a field that was blank" can be read as blank when the user started typing. TICK-1520 will keep a field on screen while it has unsaved text. If the field is masked during that time, the conflict dialog shows the other value as "—", and **Keep mine** replaces the hidden value.
- **Change:** run the check for every field in the `PATCH` that the latest record doesn't have. That includes queued saves, **Undo** and saves from the conflict dialog. Add a test for **Keep mine**.

**3. Record the two risks.** `CLAUDE.md` asks for rows in `docs/security/accepted-risks.md` in the same PR, and #1259 has none.

| Risk | Acceptable? | Suggested trigger to revisit |
|---|---|---|
| Policy published between the check and the save | Yes, Low. The user is allowed to write that field, so this is lost data, not a leak. | A tenant uses fields that staff can write but not read |
| Empty box shown for a field that has just been hidden | Yes, Low. It shows only the field's name, which is already accepted as `AR-TICK-1366-04`. | A tenant treats a field's existence as confidential |

The Technical Architect's review is still to come.

RESULT: DONE
