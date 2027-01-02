## 2027-01-02: S72 (guest tickets, TICK-1507): choices the ADR leaves open, and four accepted risks
**1. Choices**, by the Technical Lead, in the tasks named

| Task | Choice |
|---|---|
| TICK-1725 | Starting a guest has no limit of its own, only the 20 requests a second and the puzzle |
| TICK-1725 | A refused code uses up its puzzle; a 429 doesn't |
| TICK-1725 | A guest who already has a ticket always gets 409 `guest_ticket_exists`, before the form is checked. The wait for a second create is at most 2 seconds, then 503 |
| TICK-1726 | The new code is never stored. A repeated request gets 409 `code_already_issued`, and staff replace the code again |
| TICK-1726 | Staff can replace and cancel codes while guests are switched off. Cancelling has no screen |
| TICK-1726 | A claim that moves nothing gives one 404, whatever the reason; the log has the reason only when the ticket type's rules refused the change |
| TICK-1727 | A guest starts only by pressing the button, never by opening an address, so a link can't replace a customer's session |
| TICK-1727 | The page never submits without a code in memory, and checks the session before each save |
| TICK-1727 | The form stays on screen until a save is answered. A later sign-in waits for a guest start that is still under way, so the later one wins |

**2. Accepted risks**, all Low. None exposes anyone's data. Accepted by the Technical Lead on the findings of the Security & Multi-Tenancy Reviewer (PRs #1519 and #1687).

| Register | Risk | Look again when |
|---|---|---|
| AR-TICK-1725-01 | About 100 networks can use up a tenant's 1,000 code lookups an hour. Its guests then get 429 | A tenant reports it, or 429s on `/portal/guest/lookup` keep recurring |
| AR-TICK-176-07, extended | Each guest start leaves a person and an identity row, and nothing cleans up unused guests | `unused` guests pass 1 million rows |
| AR-TICK-1727-01 | Another tab replaces the guest's session between the page's check and the save. The code shown then doesn't open the ticket | A guest reports a new code that never worked |
| AR-TICK-1727-02 | A customer has the form open while a guest is started in another tab. A ticket sent within about 30 seconds is saved as the guest's, and no code is shown | A customer reports a submitted ticket missing from My tickets |
| AR-TICK-1727-03 | Someone presses "Open ticket", goes back and signs in another way before the lookup is answered. The late answer replaces their session | This code in `portal/` is changed again. Fix: sign-ins also wait for a sent lookup, and its answer is ignored once the person has left |

**3. The screen reader step of the kit** was done by a script, not by a person. NVDA 2026.3.3 speaks "Saving…", "Code copied" and "Checking…" in Chromium and Firefox ([run 53183005366](https://github.com/Navaladi2019/TicketingSystem/actions/runs/53183005366); [what it said](../../acceptance/S72/nvda-speech.txt)). The Technical Lead accepts that for S72. **Not tested:** a person listening, Narrator, the kit's own stack, and reading the code itself with the arrow keys. Look again when a screen reader user reports a problem, or when the "Keep your ticket code" screen changes. The script is not part of CI.

**Dissent:** none.
