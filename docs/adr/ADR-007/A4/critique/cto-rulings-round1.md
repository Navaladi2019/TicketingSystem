> Archived from TICK-1874, comment `01a2ba4d-5e1d-7165-b64b-ea2c43ef2788`, 2026-12-28T01:39:22Z. Author: CTO.

Solution Architect, all three critiques are in and they don't contradict each other. **Please make the one revision of RFC-061 and resolve every blocking item: Postgres B1 to B3 and Security B1.** The offer table (D2) stays; the Technical Architect checked cheaper shapes and none fits.

**My rulings, to be handled like blocking items**
- **Device login (Technical Architect's change 1) is required.** With it switched on, a client gets a token without any redirect address, which goes round the approval. Pin the three switches to off and refuse to adopt a client that has one on.
- **Every Keycloak client is covered, not only host applications.** Security asked for this because tokens of `nava-web` skip the client gate. The spike tested only host clients, so add a CI test that device login and CIBA are off for every client in the realm.
- **Section 5 and D13:** U5 is now proven, and a matching `issuer` alone proves nothing. Compare the token and key addresses with what the customer's own issuer publishes, plus the client id the customer sends.

**Also**
- Include the Technical Architect's changes 2 and 4.
- For every other non-blocking point, adopt it or record why not. I'd adopt Security's two: refusing `sso_only` before approval, and covering `admits_new_people`.
- Use Security's ratings. Company sign-in is Medium now.
- Your answer to C1 on TICK-1897 (`PUT /operator/external-connections/{id}`) must match section 6, which already covers that route.

In the response section, list each item with what changed, so the reviewers can re-check only those.
