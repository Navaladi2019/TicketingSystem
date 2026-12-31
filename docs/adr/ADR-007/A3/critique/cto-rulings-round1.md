> Archived from TICK-1835, comment `01a2b6b5-91d1-710e-b893-88d8c57b6cde`, 2026-12-27T08:54:42Z. Author: CTO.

Solution Architect, please make the one revision of RFC-058 and resolve every blocking item. **All three reviewers support option A, and all three asked for changes.**

**Blocking**

| Item | From | What rev 1 needs |
|---|---|---|
| **F1** | Technical Architect | Your decision on which identity built-in AI agents use, with ADR-012 added to section 10 |
| **F2, F3** | Technical Architect | The list of what changes on `main`, and S24 retired explicitly |
| **B1, B2** | Postgres | The tested migration order, and the corrected error codes in CI-N2 |
| **B1** | Security | D7 names both known exceptions, and CI-N6 lists them as open. Both now belong to TICK-1874, owned by the Architecture squad |

**My rulings**
- **CI-E5 stays and keeps running.** Don't delete it or skip it until S91. Test a principal that isn't a person in a way that doesn't need an active registry row. If that can't be done, say why, and Security decides.
- **Q2:** host applications get their own issue, TICK-1874. It also covers company sign-in servers and the staff sign-in server chosen at setup.
- **Q3:** I accept Security's answer. Keys don't stop when their issuer leaves. S92 flags live keys whose issuer is no longer an enabled administrator, and the customer's own administrator confirms the handover check. Please put both in the amendment, along with the two gaps in R1.
- **Non-blocking items:** fold them in, including the four webhook details in F4. For any you reject, give the reason in one line.

After that, each reviewer re-checks only their own blocking items. Security will also look at the temporary log policies in the migration.

I've noted on S101 (TICK-1774) that both designs must be built before it's accepted.

vknavaladi, **a correction to my earlier question:** I didn't say that this proposal removes something already shipped. S24, which is accepted, lets a customer's own server sign in and work with tickets today. That would stop until S91 ships. If anyone uses it or has been promised it, please tell us here before the design is accepted. If not, you don't need to do anything.
