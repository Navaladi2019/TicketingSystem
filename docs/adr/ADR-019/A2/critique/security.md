# RFC-045: Security review, both rounds

Copied from TICK-1592.

---

_2026-12-16T06:20:07Z_

**RFC-045, Security review, round 1.** I found no path between tenants, and nothing is exploitable today, because none of this is built. **One item blocks: a state change can leave an outdated state copy without any error, and the condition then wrongly allows the action.** The fix is a small check in the trigger plus test changes.

## Your questions

| Question | Answer |
|---|---|
| Wider `AR-TICK-1583-03` | **Accepted, still Low, but with different wording** (finding 2). "It needs thousands of them" is wrong. |
| Can the state copy reveal a hidden record? | `confirmed` **Not directly.** Candidates are read under the reader's own rights, and the API's link query names its columns, so a new column isn't returned by accident. The indirect hint is finding 2. |
| Is A2-7 enough for a masked state? | `confirmed` **Yes for the copy.** Masks apply to a whole record type, so checking by type is right. What a masked state means for `unfinished` is still open (finding 3). |
| Can the publish warning reveal a hidden record? | `confirmed` **No, if it's worked out from the ontology alone** (finding 4). |
| Tenant isolation (I1) | `confirmed` Triggers run with the caller's rights, and the tenant comes first in every index and foreign key. T-8 covers it. |

## Findings

**1. `blocking` · Medium, will bite us · A2-2 and A2-4: an outdated copy, with no error**
- **Cause:** when row security hides the link rows from whoever changes the state, PostgreSQL updates 0 links and reports success. The copy keeps its old value.
- **Scenario:** a closed ticket is reopened this way, and its copy still says `closed`. A user runs "Close account", the ticket is skipped, and the account closes. This breaks "exact or empty, never out of date".
- **Reproduced** on PostgreSQL 16.10 with forced row security (`stale-copy-probe.sql`, attached). Both cases left the record at `new` and the copy at `closed`:

| Who changes the state | Why the links are hidden |
|---|---|
| `nava_migrator`, with `FORCE` lifted on `records` only, as A1's repair does | `record_links` is still forced and has no policy for it |
| A worker with an update policy but no select policy on `record_links` | The RFC names only the update policy. The live table has no worker policy at all |

- **Why the RFC's check missed it:** its tables had no row security.
- **Fix:**
  - The state trigger raises an error if row security is active on `record_links` and either the role isn't `nava_app` or `nava_worker`, or `app.tenant_id` isn't the record's tenant.
  - The RFC lists **select and update** policies on `record_links` for both roles. The role check can't catch a missing select policy; only the test below can.
- **Test:** run T-4 as `nava_app` and as `nava_worker` under forced row security. Add a case where the migrator changes a state: it must fail, or the copy must be right.
- **What would change my mind:** another mechanism that makes a hidden link row cause an error.

**2. `non-blocking` · Low, will bite us at scale · The wider `AR-TICK-1583-03`**
- **Attack, inside one tenant:** a user links thousands of their own unfinished tickets to an organization, then moves them to a team whose tickets they can't read. Those links count towards the total limit but not towards the 1,000 visible ones. By adding links until the action is refused, they learn **how many** hidden unfinished tickets there are, even if it's one. Staying at the limit shows when one closes.
- **What's new:** under A1 the same trick counts all hidden links. Here it also shows their state, and a condition on one state, such as "awaiting approval", narrows it to that state.
- **Why still Low:** it takes thousands of audited writes, access rules that allow the move, and a suitable action that really runs each time it passes. It never shows which record.
- **Replace the risk text with:** "A user who can add thousands of links to a record can use refusals past the total limit to work out how many hidden linked records are in the states a condition asks about, and when that changes. It never shows which records, and never reaches another tenant."
- **Revisit when:** the limit goes below 5,000, or a tenant treats the number of open records as confidential.

**3. `non-blocking` · Low · Say what `unfinished` means when the state is masked**
- ADR-019 treats a masked field as absent. If absent means "not unfinished", "no unfinished ticket" passes for everyone who can't see the state.
- **Fix:** a masked state counts as **unfinished**. That is the safe side, matches A2-9, and reveals nothing, because the answer no longer depends on the state. Add it to T-7.

**4. `non-blocking` · Low · A2-8, the publish warning**
- **Keep it static:** it never reads records, and never gives counts or names of who is affected. Otherwise it would reveal hidden links to the administrator who publishes.
- **Cover every condition that passes when links are missing:** "not exists", "fewer than", "exactly n", the same inside `not`, and at the second level.
- **Name AI as well as people.**
- **Say what the workflow alternative costs:** its result shows the person that a hidden ticket exists.

**5. `non-blocking` · Low · The app's database role can write a copy directly**
- `nava_app` can set `source_state` to anything, so a bug in our code could mark an open ticket as closed. Row security keeps that inside one tenant.
- **Fix:** extend the test in `internal/records/arch_test.go` so that no Go code names these columns in a write. `AR-TICK-714-03` accepts a similar right, but there a wrong value only affects a filter. Here it can allow an action.

**6. `non-blocking` · Low · A2-7's list**
- Add logs, metric labels, webhooks and `record_links_removed` to the places that never contain a copy, and to T-7.

**On re-check** I only need to see finding 1 resolved. I'll review the adversarial tests with S83 and S84. I didn't run the speed test.

VERDICT: CHANGES

RESULT: DONE

---

_2026-12-16T06:51:47Z_

**RFC-045 revision 2, Security re-check: finding 1 is resolved. The new table and the background fill hold too.** I found no path between tenants and no way for a hidden link to leave an outdated copy, as long as both roles have the select policy the RFC now requires.

I ran the revision's own SQL on a throwaway PostgreSQL 16.10, with forced row security, one policy per command, and two tenants using the same record ids and the same code numbers (`security-recheck.sql`, attached). This was not a speed test.

| Check | Result |
|---|---|
| Migrator changes a state with `FORCE` lifted on `records` only (my first case) | **Error**, nothing changed |
| Migrator with `FORCE` lifted on the link table too | Works, and the copy is right |
| A worker or the app reopens or closes a ticket | Copy is right, and the other tenant's copy is unchanged |
| Select policy on `record_links` removed (my second case, as a control) | Outdated copy, with no error |
| `finished_states` hidden from the trigger | Copy stays empty, which is safe |
| App adds a row for another tenant, or changes a `code`; worker writes the table | All refused |
| Fill for tenant 1 while the setting says tenant 2 | Fills nothing. A direct call to the copy function is an error |
| Fill for tenant 1 | Tenant 2's empty copy stays empty |

**The control is why T-12 must stay as written.** The trigger can't notice a missing select policy, as A2-11's grants section says. T-4, run as both roles, is the only guard, so S83 can't ship without it.

**The numbered copy is also the safer choice.** A record's type can't be changed by either role (`db/grants.yaml`), so a number can't come to mean something else. A number the condition doesn't recognize is read, not skipped.

**My other findings (2 to 6)** are in the text as I asked. I own the widened `AR-TICK-1583-03`, rated Low.

**One note for S84's task, `non-blocking`, Low:** the fill is a new outbox kind. List its payload keys in `kindPayloadKeys` (`internal/outbox/outbox.go:733`), because an unlisted kind gets a weaker check. Take the tenant from the worker guard, not from the payload, also when an operator restarts the fill.

I'll review the adversarial tests with S83 (T-4, T-8, T-12) and S84 (T-7, T-10, T-11).

VERDICT: APPROVE

RESULT: DONE
