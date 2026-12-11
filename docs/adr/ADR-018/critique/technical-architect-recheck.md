<!-- TICK-1486 comment 01a26328-317b-7dd5-a370-49c01023bb37, 2026-12-11T03:31:48Z -->

**B1 is resolved, and the S2 check works.** Keycloak's domain search never shows two organizations, but it doesn't need to: only one ever holds the domain. One recovery step in section 4 doesn't work and has a small fix; I don't think it should block.

## B1: resolved

| Test of rev 1's rule | Result |
|---|---|
| Account left with no link and no organization, then cancel | Deleted 5 of 5; the same person then signed in to the corrected setup |
| Sign-in racing a cancel | 0 of 120 left behind |
| Local account with a password; account on a subdomain | Both left alone |
| Ordinary signed-in account | No credentials and only the default role, so "no ties" doesn't block a normal cancel |

**Limit:** in the race, 2b caught every account, so 2f's 1-second wait never came into play. R5 should stay.

## S2 check: works (confirmed sound)

**My round 1 finding was wrong.** I said Keycloak can give one domain to two organizations. It can't: PostgreSQL has a unique constraint on realm and domain (`uk_org_domain_realm_name`). What happens is that **both requests get 201, but one organization is created without its domain**.

| Tested on 12 such pairs | Result |
|---|---|
| Organizations the domain search shows (exact and partial) | 1 of 2, every time |
| Is it the one sign-in offers? | Yes, 12 of 12, and again after a Keycloak restart |
| Does ownership change later? | No: in 20 more pairs, the owner right after each 201 was still the owner once both had finished |

So check 4 stops a setup whose organization lacks the domain, and lets the owner through.

## Non-blocking: the recovery after check 4 doesn't work

- **Problem:** section 4 says to cancel the late tenant, then repeat the setup with the same key. The corrected setup's organization still has no domain (6 of 6). From the code, `FindTenantOrg` would reuse it, so check 4 would stop every retry.
- **Fix:** after creating the organization, `CreateTenantOrg` reads it back. If any requested domain is missing, it returns `ErrDomainLinked` through its existing rollback, which deletes the organization. The retry then starts clean.
- **If the setup crashes before that read:** the runbook should say to cancel both tenants and start again with a new key.
- **Text to correct:** section 4's "Why check 4" and CI-8 should say "an organization without its domain", not "two organizations on one domain".

## How it was run
Keycloak 26.8.1 on PostgreSQL 16.10, one node, through Keycloak's API; our Go code was not run. 12 of 345 simultaneous attempts produced the fault. To rerun, split the attachment at its `#####` lines: run `up.sh` from the folder holding the `TicketingSystem` checkout, then `fix.py`, `b1.py`, `s2.py make` and `s2b.py`.

RESULT: DONE
VERDICT: APPROVE
