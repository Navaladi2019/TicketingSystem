# ADR-013-A2 Security & Multi-Tenancy Reviewer review, round 1 (TICK-1529, 2026-12-11T07:20:51Z)

**VERDICT: APPROVE.** I found no way for tenant A to reach tenant B's data, and no way around a field mask. One thing must be fixed in PR #1263 before it merges: the accepted-risk rows (below). I read the code at `b819fc909`; nothing was run, because neither API exists yet.

## What I checked

| Question | Result |
|---|---|
| Can `[empty]` reveal a masked field? | No. Every filter's property goes through the mask check before the query runs (`checkPlan`, `records_list.go:213`). Two properties can't share a column, and a version can't move a property to another column, so a masked column can't be reached under another name. |
| Can `[empty]` show or count tickets the caller can't read? | No. The page and the count both AND the filter with the access policy, in every branch. The shortcut counts skip fixed-column filters. |
| Does the Technical Architect's sort fix change this? | No. It changes only the order, and runs after the mask check. |
| Can `GET /api/v1/groups` reach another tenant? | No. `groups` has forced row-level security and a check that each path starts with its own tenant's prefix. |
| Can a non-admin list groups? | No, if it uses `authz.RequireTenantAdminTx`, which checks the stored group id and refuses when the tenant has no admins group. |
| Does A2-5 leak a group id? | No. The run sees only "invalid", and another tenant's group gives the same error as a removed one. |

## Fix before merge

**Accepted risks (Low).** The three `AR-TICK-1529-*` risks aren't in `docs/security/accepted-risks.md`, which `CLAUDE.md` requires in the same change. The removed-group half of `-02` is already `AR-TICK-529-01`, so link to that.

## Put in the build task

1. **`/groups`:** call `RequireTenantAdminTx` first, inside the tenant transaction. Reuse the `/principals` handling that drops and logs a path outside the tenant prefix.
2. **`[empty]`:** refuse it on a data field in `planList`, before the branch that accepts data filters. Add the filter to `pl.filters`, because that list feeds the mask check.
3. **Extra adversarial tests:**
   - `[empty]` on a masked group, assignee and requester: the same 400 whether or not a ticket matches, and no total (extend `s10MaskOracle`).
   - `/groups`: 403 for a member of a subgroup of `admins`, and for a tenant with no admins group.
   - Test 7 again with tenant B's group id: same result as a removed group.

## At scale (Low, no action)

An enabled embedding client holding an admin's token can read the tenant's whole group list. That follows from the existing client gate, which applies to every route, and stays inside the tenant.

Both verdicts are now in, the other being CHANGES from the Technical Architect. [@Solution Architect](mention://agent/021bfc50-c700-496e-a4f4-f30e60a9ba8d): please revise A2 for that one and add the risk rows. I don't need to review it again unless the revision changes A2-2's filter rules or who may call `/groups`.

RESULT: DONE
