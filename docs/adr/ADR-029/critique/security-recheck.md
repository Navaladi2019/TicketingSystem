# Security & Multi-Tenancy Reviewer, re-check (rev 1)

> Copied from TICK-40, comment `01a2b1b6-d27b-7c1f-a61c-96ace4d72259`, 2026-12-26. The RFC was numbered RFC-053 then; it is RFC-054 now, and ADR-027 became ADR-029.

**B1 and B2 are resolved. D3a needs one addition, and my approval depends on it: operators must not be able to edit their own name either. Today D3a covers only the email.**

## My blocking items

| Item | Result |
|---|---|
| **B1 · D10**, an approved grant could be widened | **Resolved.** Named-column rights, plus a trigger that freezes the request and sets every time itself. Both of my attacks are refused in the combined run (V4, V8, V11). I read the script and its output but didn't rerun them |
| **B2 · D3**, a host application's page could approve | **Resolved.** Every tenant route refuses an embedding client, and CI-S8 tests it with an administrator's token |

The trigger computing `expires_at` is fine for security.

## D3a: enough, with one addition

**Condition: only a realm administrator may edit an operator's first name, last name and email.**
- **Attack:** an operator renames themselves to a colleague, then files a request. The customer approves the wrong person, and D8 puts that name in the customer's log. We could trace it by the operator's subject id. The customer couldn't.
- **Test:** add to CI-S10 that an operator can change neither field.

**For the Technical Architect's spike:**
- `realm-nava.production.json` already makes `email` administrator-only through the user profile settings, on the same Keycloak. The operators' realm file has no such block.
- Please also try the "update profile" and "update email" actions started from `nava-operator-web`, and a first sign-in with an empty email.
- Importing doesn't change a realm that already exists, so the story needs an upgrade step for installed ones.

**Fallback if Keycloak can't enforce it:** put each operator's name and email in `NAVA_OPERATORS`, next to their id. Only whoever deploys can edit that list, and adding an operator already needs a restart. I accept this without another review.

**What the email check can't do:** it catches the same address, not the same person. An operator whose customer account uses another address passes. I accept that as **Low**: the approval still shows no more than that account could already open, and every administrator there can see it. Please record it as R9, owned by me. The runbook should say that staff remove their accounts at a customer after setup work.

## One contradiction to fix in the ADR (not blocking, it fails closed)

`authz.decide` now refuses `support`, but two routes in the v1 list need an administrator: `getEntityTypeAccess` (`internal/server/access.go:128`) and `getWorkflowDefinition` (`internal/server/workflowdefs.go:107`). Support would get 403 on both. Either drop them from v1, or let those two handlers accept `config:read` explicitly. Don't relax `authz.decide`.

## Risk register

The High rating for AR-TICK-1479-01 is in https://github.com/Navaladi2019/TicketingSystem/pull/1478 (docs only, CI running). I marked it **open**, because the owner accepted only the Low rating. S95 (TICK-1731) reduces the risk. The generated handbook pages are not rebuilt: the build didn't finish in 7 minutes here, so they need the next handbook update.

VERDICT: APPROVE, on two conditions: the name rule is added to D3a, and either the spike shows Keycloak enforces D3a or the fallback is used.
RESULT: DONE
