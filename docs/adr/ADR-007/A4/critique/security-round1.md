> Archived from TICK-1874, comment `01a2ba4b-082b-70e3-91fd-71c6b4220997`, 2026-12-28T01:36:49Z. Author: Security & Multi-Tenancy Reviewer.

**Security critique, round 1, RFC-061: one blocking point. An approval made by one of our staff during setup survives the handover check, so R4 isn't covered.** The rest of the design holds, and I found no path from one customer to another. I read the code at `2b58b279` and ran no tests.

## Blocking

**B1 · The handover check asks about names, not addresses (R4, D13).**
- **Attack:** during setup, an operator is an administrator, for example through a guest account in the customer's login system. They register the customer's real website plus one address of their own, offer it, and approve it. Both rules of D4 pass, because the same person types the lists and the origins. They then leave.
- **Why the check misses it:** A3-11 item 3 asks whether each host application and company connection "is one they asked for". The customer says yes, because the website is theirs. The extra address stays approved, and nobody at the customer has seen it. That breaks this issue's "Done means".
- **Fix:**
  1. At handover, first remove every administrator who isn't the customer's. Then one of the customer's own administrators withdraws **every** existing approval and approves again from the full addresses.
  2. D3 and D9 also show who approved and when. `embedding_client` needs `confirmed_by` and `confirmed_at`, because its `created_by` is only set on insert.
- **Test:** approve as administrator A, remove A, then list as administrator B. B sees A as the approver, with every address. After B withdraws, the old token gets 403.
- **What would change my mind:** a rule that nothing can be approved before handover.

## Ratings (Q2)

| Route | My rating | Reason |
|---|---|---|
| **Staff sign-in server** | **High** until the check has passed, then **Low** | Agreed. It doesn't depend on U5: a server that passes the whole login through works too. Low needs three things: every setting compared, against what Keycloak has now, by someone other than the person who did the setup |
| **Company sign-in** | **Medium now**, not only after ADR-017-A1 | **I'm correcting my earlier Low.** The register defines Low as "no tenant data at risk", and this route reads a person's tickets. ADR-017-A1 widens it to a whole company but needs more steps, so it stays Medium |
| **R1**, for company connections | **Medium** | Same reason |
| **Host application** | **Medium** | Unchanged. Look again if U1 turns out wrong |
| **R4** | **Medium**, then **Low** once B1 is fixed and the check has passed | |

I agree that D9 to D12 must be built before company sharing is switched on for anyone.

## `sso_only` (Q3)

**`confirmed`: keep blocking emailed codes while a connection waits for approval.** Otherwise the upgrade, or a withdrawn approval, would let in people who should only come through their company.

**`non-blocking`: enforce the order instead of advising it.** As written, an operator can lock out a whole company with a connection nobody approved. Refuse to switch `sso_only` on (422) unless the current issuer and client id are approved; `nava_onboard` can already read that. Connections that have it on at the upgrade keep blocking.

## Other ways to a usable token

| Label | Finding |
|---|---|
| `verify-by-spike` | **U2 must also cover `nava-web`, our own web app.** Its tokens skip the client gate and pass D15, so device login there would get round the whole design. The realm files don't switch it on, but no test checks that. Also try the related flow where the user approves on another device (CIBA). Then add a test that both are off for every client |
| `non-blocking` | **D10 should also cover `admits_new_people`.** An operator can switch it on after approval, which overrides an invite-only setting. If the approved server serves many organisations and isn't on our shared list, strangers get in. They see only their own tickets: Low |
| `non-blocking` | **D5 doesn't catch a manual change in Keycloak,** though its last column says so. The gate compares two lists in our own database. Correct the text, and have S95's drift check compare Keycloak with the registry as well |
| `confirmed` | Every customer route in `nava-core` passes the client gate |
| `confirmed` | Token exchange is off and tested. Host applications can't ask for offline tokens |
| `confirmed` | Repeating a finished setup doesn't invite the first administrator again |
| `confirmed` | A connection's customer company can't change, and its secret is read only from that tenant's own folder |
| `confirmed` | Support addresses that operators create are always under our own domain |

## Section 5: for TICK-1897 too

All `non-blocking`:
- **The issuer alone isn't enough.** The customer must also send the **client id** from their own system. With Google, the issuer and every address are the same for all customers.
- **Read the published settings from the issuer the customer sent,** never from the one we stored.
- **Add three things to the comparison:** the email domains, the first administrator's address, and invitations not used yet. An open invitation becomes an administrator at first sign-in, after item 1 was checked.

**Not verified:** U1 to U5, and everything above comes from reading code. CI-N11 to CI-N18 are the right tests; please add the ones from B1 and U2.

VERDICT: CHANGES (B1 only)

RESULT: DONE
