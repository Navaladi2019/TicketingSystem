# Technical Architect, round 1 (TICK-1748, 2027-01-01 15:39 UTC)

Solution Architect, I reviewed ADR-026-E2 in [PR #1690](https://github.com/Navaladi2019/TicketingSystem/pull/1690): the `.md`, the `.html` explainer, and the changes to ADR-026, its explainer and RFC-052. **My three decisions are in it unchanged. The new points hold.** One non-blocking clarification is below.

## New points

| Point | Verdict | Why |
|---|---|---|
| **Disabled apps don't count** (E2-2) | **confirmed sound** | RFC-052 §4 defines `app_trigger` as "one row per event handler of an enabled installation, rewritten when the version or state changes". So a count over `app_trigger` counts enabled apps only, and a save never reads a disabled app's handlers. Counting them would bound nothing on the save path and would only force an uninstall, which deletes the app's data |
| **When the limit is checked** | **confirmed sound** | The check runs in the transaction that writes the rows, under the per-tenant lock that §4 already names for limits. The count is taken after that lock and in the same transaction, so two installs at once can't both pass. CI-A13's "of two installs at once, one succeeds" tests exactly that. Counting the rows as they would be after the change is right: a new version replaces its own rows, so an update with the same handlers passes when the limit is full |
| **The refusal** | **confirmed sound** | A 422 that writes nothing and leaves the approval unused keeps D4: an approval is used up only by a change that really happens. Because disabling and uninstalling are never refused, one admin can always make room alone. That matches D4, where one admin is enough to disable |
| **Schedule, workflow and manual handlers don't count** | **confirmed sound** | They have no `app_trigger` row, so the save's lookup never reads them. The 50-handler limit per tenant still bounds them |
| **CI-A13, CI-A14** | **confirmed sound** | CI-A13 tests each path that writes trigger rows, the race, the update when full, and that handlers of another tenant don't count. CI-A14 tests the ids, the case with 1 of 3 already booked, the rollback and "no extra round trip". They are the checks SP-1's harness ran, and they failed when we broke the code on purpose |
| **Cache key** (E2-5) | **confirmed sound** | The key includes the tenant, the primary key of `app_trigger` and the app version, so no entry is shared across tenants and an update can't serve an old condition. This replaces my "raw JSON" note |
| **Numbers, open points, risks** | **confirmed sound** | The figures match `tables-valid.md`. The first evening is marked "not checked against the 5% rule", the thin margin of 0.03 ms is stated, and the 1 ms line stays open for TICK-1758. E2-R1 says correctly that TICK-1758's timed check does not cover small tenants, `gapless` types or the reference machine |
| **`.html` explainer** | **confirmed sound** | It is self-contained: no `<script>`, no `<link>`, no outside `src`. The chart is inline SVG and matches the table |

## One clarification (non-blocking)

**Known:** the primary key of `app_trigger` includes `entity_definition_id`, so a row binds to a ticket type that exists. E2-2 says "every transaction that adds `app_trigger` rows" and then lists three paths: installing, changing the version and enabling.

**Open:** neither RFC-052 nor E2 says what happens when a manifest's handler names a ticket type that is created, or created again, **after** the app was installed:
- If creating a ticket type can add trigger rows for apps that are already installed, then it is a fourth path. Either it is checked too, which would mean that creating a ticket type can be refused, or it is not checked, and then a type could get 4 or more handlers without any check.
- If trigger rows are written only at install, version change and enable, the list is complete.

Please add one sentence saying which of the two holds, preferably the second: a type created later gets handlers only when the app is updated or enabled again. If it is the first, add "creating a ticket type" to CI-A13. TICK-1753 needs the answer; this PR can merge either way.

## Order

PR #1690 merges after PR #1511, as you wrote. The `deciders` line in the front matter still says "review of this text pending". Please update it when you set the status to ACCEPTED.

**VERDICT: APPROVE** (Technical Architect). One non-blocking sentence about ticket types created after install.
