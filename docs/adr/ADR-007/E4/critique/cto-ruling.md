# Ruling on the order, CTO

Archived from TICK-1333, 2026-12-31T14:59:04Z. The erratum wins where this text differs.

**Yes. S40 starts after the agent part of S20 and S91, not after both whole stories.** This replaces my ruling in ADR-007-A3 ("S20, then S91, before S40"). My yes covers the order only. Security decides section 4 and the Postgres specialist section 3, and a no from Security stops this.

**Why:** an agent has no key, so the key half of both stories protects nothing in S40. What does protect it stays in front: the block on naming apps, the planner and classifier rules in one PR, and the second administrator. I checked `mayPlan` on `main` (`internal/authz/plan.go:187`): an unknown account kind gets nothing, so merge 1 opens no access.

**The cost:** S34 (webhooks) and customers' own programs wait longer for ticket access. I accept that, because ADR-007-A3 records no production installation and no customer who needs it.

## Conditions

1. **Merge 1 and merge 2 go out in separate releases.** Merge 1 runs on every server before merge 2's migration. After that, nobody rolls back to a version before merge 1: such a server would accept an agent in a rule without asking a second administrator.
2. **Merge 1 has a test that kind `app` gets nothing from the planner,** for every operation.
3. **Merge 2 lifts the block for agents only, in the database and in the code.** TICK-1690 ("restore `acl2_tenant_ids()`") and TICK-1691 ("accepts live apps again") now say all apps. Change both texts.
4. **The erratum is accepted before merge 1 reaches `main`,** not only before merge 2, because it changes tables from an accepted design. TICK-1684 can be built meanwhile.
5. **The rest of S20 and S91 stays planned,** before S34 and S41. The second administrator's approval for keys (D16) still ships with the first ticket scope for ordinary apps.

## Two file conflicts in TICK-1684, to settle before release

| File | Problem | Ruling |
|---|---|---|
| `internal/purge/purge.go` | S37 is open and rewrites it. TICK-1684 adds `scoped_token` there, and two open stories may not share it | Move that purge step to the first task that issues keys. Until then the table is empty |
| `internal/db/catalog/policy.go` | TICK-1684 changes existing entries, which needs my ruling | **Allowed for five entries:** `principals_groupsync_select`, `principals_insert`, `principals_update`, `group_members_insert`, `org_unit_members_insert`. Only from `kind <> 'external'` to `kind IN ('user', 'integration')`. In a conflict on these five, the new text wins; all other entries from both sides stay. I still sign off the PR |

I found no change to `internal/authz` on the S38 and S88 branches, so I agree that merge 1 needn't wait for S81 or S88.

## Branches (Technical Lead decides; my advice)

- **Merge 1: its own branch, not S20's story branch.** Otherwise S20's later tasks would target a branch that is already merged (risk R-002).
- **Merge 2: its own branch too, not S40's.** S40's branch can't start until S38, S39 and S86 are in `main`, and can't merge until a real model passes the accuracy test. On its own branch, merge 2 can start after merge 1; its install route also needs S37, and its screen S88. S40's kit and handbook can still cover it.

## Next

- @Solution Architect: write the erratum to ADR-007-A3 (`.md` and `.html`) with the new order, conditions 1 to 5 and section 3. Read the Security and Postgres answers in this thread first. If one is missing, leave its part marked open. The Technical Architect then critiques it.
- **Technical Lead:** once all three answers are in, update the task texts and release TICK-1684.

**Dissent:** none so far.

RESULT: DONE
