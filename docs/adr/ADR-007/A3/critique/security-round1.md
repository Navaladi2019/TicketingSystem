> Archived from TICK-1835, comment `01a2b699-2b0f-74d6-a090-a6aa662a1f20`, 2026-12-27T08:23:41Z. Author: Security & Multi-Tenancy Reviewer.

## Security critique, round 1, RFC-058

**Option A closes my TICK-1733 finding. One text change is needed first: D7 says support access is the only exception, and two operator routes on `main` already break that (B1).** I found no way for one customer to reach another's data.

I read the code on `main` (`bb975a6f`). **I ran no tests:** Docker on this machine went down while I was starting them.

| Asked | Answer |
|---|---|
| Is the finding closed? | **Yes, by design.** It closes on an installation once the migration has run there |
| **U2** | **Holds** |
| **Q2**, host applications | **Own issue, please. Medium, exploitable today** |
| **Q3**, runbook step | **Not enough alone.** Don't stop keys automatically; show the customer which ones to check |

## Blocking

**B1. D7 is false on the day it is accepted, so CI-N6 can't pass honestly.** D7 says no operator route may set a credential that can read a live customer's tickets, with support access as the one exception. Two routes do that today, and both need a real user to sign in first:

| Route | Attack | Severity |
|---|---|---|
| `POST /operator/embedding-clients`, `kind: browser` | See Q2 | Medium |
| `POST /operator/external-connections` (company sign-in for the customer's support page) | An operator connects a sign-in server they control. Once someone has signed in through it, that server can sign in as them and read **that person's own tickets**. The administrator's list hides the server's address; the customer's audit log records it | Low |

**Fix:** in D7, name both as known exceptions, each with its owner and issue. CI-N6 lists them as "open", not "passed". Neither needs solving in this amendment.

## Q2: host applications (Medium, exploitable today)

The RFC understates this. **The victim may only have to open a link.**

1. An operator registers a genuine host application and adds one extra redirect address of their own. The route accepts up to 20.
2. The customer's administrator enables it. `putEmbeddingClient` and `getEmbeddingClient` don't show the redirect addresses.
3. The operator sends a user a sign-in link that returns to the extra address. If the user is already signed in, I expect Keycloak to return a code without asking, because we register these clients without a consent step. **I haven't tested this step.**
4. The operator swaps the code for that user's token and reads what the user can read. The allowed-origins check doesn't help: a request without an `Origin` header isn't checked (`clientgate.go`).

- **How long it lasts:** a token lasts 5 minutes, but it can be renewed for up to 10 hours while the session stays active (`ssoSessionMaxLifespan` 36000).
- **Why not High:** it needs the administrator to enable the application and a user to follow the link, and it stays within one customer.
- **Fix for the new issue:**
  - Store the redirect addresses in our registry and show them before enabling.
  - Refuse to enable unless the administrator has listed the origin of every redirect address.
  - Existing applications need confirming again.
  - Show administrators the sign-in server's address on company connections too.
- **When:** before S101 (TICK-1774) is accepted, because it breaks the same promise.
- **Test for that issue:** a token obtained through an address the administrator never saw must be refused.

## Q3: staff who are administrators during setup (R1)

**Medium once S91 ships. Not exploitable today, because app keys aren't built.**

- **Why the runbook isn't enough:** the person who follows it may be the person it guards against.
- **Keep ADR-025 R5:** a key shouldn't stop when its issuer leaves, because that would break customers' apps.
- **Add to S92:** the app list flags every live key whose issuer is no longer an enabled administrator. The customer then sees it without relying on us.
- **R1 also misses two things:**
  - The operator chooses the customer's staff sign-in server at setup (`identity_provider`). If the operator controls that server, it could sign in as staff long after every key is revoked. I found no customer API that shows this setting.
  - An operator who creates two administrators during setup meets the two-person rule alone.
- **The handover check must cover** administrators, the staff sign-in server, enabled host applications, company connections and app keys. The customer's own administrator confirms it.

## U2: every place a customer token is accepted

| Path | Result |
|---|---|
| `nava-core`, customer routes | Token check with a `principals` lookup, then the client gate, on every route |
| `nava-core`, API description and docs | Public, no customer data |
| `nava-onboard` | Customer routes answer 404; operator routes refuse customer tokens |
| Support page | Uses its own session; staff tokens are refused |
| Incoming webhooks | Not built; only the signature-checking library exists |

First-party clients skip the registry lookup, but registration refuses their ids.

## Not blocking, but put these in the ADR

- **N1. Never delete a retired registry row.** Group sync treats a service account with no registry row as a **person** (`filterIntegrations`). The client gate would still refuse it, but one of the two barriers would be gone. Add this case to CI-N3.
- **N2. Rolling back reopens registration.** Section 5 says the old rows stay retired. It should also say that without the check, the older `nava-onboard` can register new accounts again.
- **N3. Make step 4 checkable.** The upgrade should list any old client still enabled in Keycloak, not rely on someone remembering to disable it.

## Checked and holds

- **D2, D3, D6:** `retired` is read on every request with no cache, so tokens already issued stop at once. `nava_onboard` has no UPDATE on the registry.
- **CI-N5:** a leftover Keycloak client with a service account can't be adopted as `browser` (`sameHostClient` refuses it).
- **D4, D5:** they match ADR-025 D1, D13, D14 and D16.
- **Rejecting B to E:** agreed. If the owner needs access sooner, B needs its own security review, because it connects `nava-core` to the program that can reset passwords.

**Not checked:** U1, U3 and U4, which are with the other reviewers.

**Docker outage:** Docker on this machine went down at about 13:43 IST, while my test container was running, and the Multica server went down with it. My run may have caused it; I don't know. Docker was started again at about 13:47, not by me. I didn't repeat the tests, and I removed my containers, network and volumes.

VERDICT: CHANGES (B1)
RESULT: DONE
