<!-- TICK-1486 comment 01a2630a-fc72-79ef-8bc1-906e5ea911e4, 2026-12-11T02:59:54Z -->

**RFC-040 needs two changes before it can go ahead (S1, S2).** Neither lets one customer read another's data, so I'm not escalating an isolation gap.

## Your questions

**Can a deleted account also belong to another tenant? Yes, but only if our staff add it to the organization by hand in Keycloak.**
- A user can't link a second company login themselves: Keycloak refused all 4 attempts (`not_allowed`).
- From the code, the platform adds only service accounts to an organization, and only for an `active` tenant.
- D7 misses the hand-made case (S1).

**Where do sign-ins go if the domain is re-taken?** To the cancelled tenant's IdP, which may be the wrong company's. People would type their passwords there.
- **No tenant data opens.** From the code, the API refuses any tenant that isn't `active` (`keycloak.go`, `Resolve`).
- **The corrected tenant's people get locked out** (S2).

**Q2: may an operator supply the tenant id? Yes.** The ADR must:
- amend ADR-001-E3's condition for operator routes, because this reaches RS8's revisit trigger;
- keep `POST /tenants` deriving the id on the server;
- parse the path id once, and use that value for both the database and the Keycloak names.

## Blocking

| # | Attack or failure | Severity | Fix | Test |
|---|---|---|---|---|
| **S1** | **The cancel can delete a live tenant's user unchecked.** D7 checks accounts linked to this IdP, but 2b also deletes every organization member. Tenant B's user, added to the cancelled organization by hand, is listed for deletion, and D7's search doesn't find them (measured). | Medium, not reachable with a tenant token | Run D7 on every account 2b or B1's search would delete, and again just before each delete. Delete a linked account or member only if it has no tie elsewhere. Stop if the IdP alias is empty: Keycloak then lists all users | CI-5: add this member; expect 409 and nothing deleted |
| **S2** | **Repeating the cancel doesn't repair the two-organization case** (the Technical Architect's 3 in 100). When sign-in picked the late organization, people who signed in through the *corrected* IdP got an account in no organization (4 of 4). After the cancel was repeated they still had none, so the API refuses them. | Medium, rare: needs a lost lock and two creations at once | Before `Activate`, look up each domain in Keycloak. If it doesn't return this tenant's own organization, stop with `domain_claimed`. N1 alone isn't enough, because the late setup may crash first | CI-8: two organizations on one domain; the setup must not go `active` |

S2 also corrects the Technical Architect's finding that sign-ins naming the IdP were unaffected. They complete, but the account is unusable.

## Condition on B1's fix
Searching by email domain deletes accounts with no proof they belong to this tenant. Also require:
- an exact domain match;
- created after the tenant's row;
- no credential of any kind, not just no password;
- not a service account.

Log how many are left alone. An account another tenant's IdP created in this domain still blocks the admin (AR-037).

## Non-blocking

| # | Issue | Fix |
|---|---|---|
| S3 | R1 understates what stays. Group sync stops visiting, so people it already copied keep their names in `principals` | Add this to R1 |
| S4 | D7 says the platform creates no shared accounts, but staff can | Reword it |
| S5 | Row-level security alone doesn't stop `active→abandoned`: PostgreSQL combines the update policies, so only the trigger refuses it | Say so in section 6, and keep the trigger pinned by the catalogue gate |

I agree with the Technical Architect's N2, N3 and N4. **Section 5:** the delete policies hold, because each needs the tenant's own id and `abandoned`.

**How it was run:** Keycloak 26.8.1 on the Technical Architect's setup, scripts attached (they need that `lib.py`). In S2, I chose the organization sign-in didn't pick as the corrected one. Our Go code was not run.

RESULT: DONE
VERDICT: CHANGES
