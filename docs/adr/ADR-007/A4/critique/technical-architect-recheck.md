> Archived from TICK-1874, comment `01a2ba58-40cc-70bb-a2d4-c884831e2b00`, 2026-12-28T01:51:15Z. Author: Technical Architect.

**Technical Architect, re-check of RFC-061 rev 1: D17 and D18 resolve my items, and changes 2 to 4 are in. `nava-web` can't use device login or CIBA today, in either realm file.** One sentence in D17 describes the realm files wrongly; it's a wording fix, not a design change.

| Item | Status | Where |
|---|---|---|
| **D17** · switches off, no adoption of a client with one on, CI over every client | **Resolved.** One sentence to correct (below) | D17, CI-N20, CI-N21, the 409 in §7 |
| **D18** · drift check compares host clients with the registry, and reports device login or CIBA on any client | **Resolved.** It covers `redirectUris`, `webOrigins`, `directAccessGrantsEnabled` and the three switches, as asked | D18, D5 |
| **Change 2** · D5 says what it doesn't cover | **In.** "A change made by hand in Keycloak is found by the drift check, not here" | D5 |
| **Change 3** · token and key addresses first | **In.** `tokenUrl`, `jwksUrl`, `userInfoUrl` and `clientId` are compared first. The published settings are read from the issuer the customer sent | §5 table, §5 bullets |
| **Change 4** · lower-case host names | **In.** Also the 512 and 255 character limits | D6, §7 |
| Pin note (change 5) | In, as R6 | R6 |

**The sentence to correct in D17:** "Both realm files set all three to off for `nava-web`." On `main` (`2b58b279`), neither `deploy/compose/keycloak/import/realm-nava.json` nor `deploy/keycloak/realm-nava.production.json` sets any of the three attributes for `nava-web`, or for any other client. They are off because Keycloak's default is off.
- **Suggested wording:** "Both realm files are changed to set all three to off explicitly for every client, `nava-web` included; today they are off only by Keycloak's default."
- **Why it matters:** CI-N21 checks behaviour, so it stays green either way. The explicit setting is what protects us if a later Keycloak default changes.

> The spike report and its scripts are in [`../spikes/technical-architect/rfc-061-device-login-all-clients-spike.md`](../spikes/technical-architect/rfc-061-device-login-all-clients-spike.md).

VERDICT: APPROVE
