<!-- TICK-1558 comment 01a27304-1bb9-721c-8cdd-12d793bb7ef7, 2026-12-14T05:26:18Z -->

**VERDICT: CHANGES. Text edits only; they fit in the Solution Architect's one planned edit.** I found no path from tenant A to tenant B, and nothing is built, so nothing can be exploited today. But D12 does not yet meet my S9 condition, D3 treats an existing table as new, and D11 has one way around the loop limit (I9). Checked on PR #1303 @ `c81241262`.

## What you asked me to check

| Item | Result |
|---|---|
| S8 (rule author) | **Gone.** Only tenant admins edit rule sets, and publishing a workflow already requires a tenant admin (`internal/server/workflowdefs.go:42`). |
| S10 (report counts) | **Gone.** The impact report still shows a count, but only to admins, who can already change the access rules. |
| S11 (automations) | **Gone.** There is no `Source=automation`, and D6 never takes a record id from record data. |
| S9 (1) audit reader only | **Not met.** See F1. |
| S9 (2) hidden ids removed | **Met** in D12 and CI-9. |
| S9 (3) not an object type | **Met.** It is a route, and links can only join records. |
| D11 tenant scope | **Sound in shape** (one chain per tenant, starts through the outbox), but the table rules are missing. See F4. |

## Findings (all "will bite us", none exploitable today)

### F1 · High · D12: the existing masking does not cover this data
- **Attack:** a user can read a ticket but not its masked `salary_band`. An action copied an input into that field. The user calls `GET …/{id}/decisions` and reads the value from the inputs.
- **Why:** `audit_log` has no column for the action, inputs or matched rule.
  - **In a record entry's `diff`:** history replays it as a record change, and the masks match only `/<field>` paths, not inputs.
  - **In an entry with a new subject type:** field masks are skipped entirely (`internal/audit/read/mask.go:260`, `isRecordEntry`), so the audit list and export would leak it too.
  - **In a new column:** the masker never looks at it, and erasure clears only `diff` and `diff_salt` (`db/grants.yaml:494`).
- **Fix:** say where the data lives. I recommend its own audit entry (for example subject type `action_run`) with the data in `diff`, so the grants, salt, hash and erasure columns already apply. D12 must also state:
  1. An input is masked for each reader, admins included, if it sets or is compared with a field that reader can't see. An input the masker can't map is hidden.
  2. The audit list, history and export apply the same rule, or leave these entries out.
  3. Erasing a record also erases its `action_run` entries.
  4. Record ids are checked on `nava_app` before the response, because the audit reader can't read `records`.
  5. This needs an ADR-004 amendment line.
- **Test:** extend CI-9 to all four routes: `decisions`, history, audit list and export.

### F2 · Medium · D3: `record_links` already exists
S12 shipped it (`db/migrations/20261201120200_comments_record_links.sql`), along with `GET` and `POST …/links`. **My round 1 missed this too.** The live table conflicts with D3:
- It has different columns and key, and allows only `relates_to`, which has no direction.
- It is insert-only by decision (D-3-33: no unlink).
- Every link needs its own audit entry at commit.
- `nava_worker` has no access to it, but `ApplyStep` runs there.

**Risk:** a second table or reader beside the live one is how S1 (a hidden link shown) comes back.

**Fix:** D3 extends the live table by migration. It must:
- name the new `nava_worker` grants and policies, and the new DELETE ones;
- replace `readableLinks` (`internal/server/records_comments.go:267`) with the one shared reader;
- say what happens to existing `relates_to` rows and to today's "already linked" error;
- amend D-3-33.

**For the Postgres re-check:** SP-1 tested a simplified new table, so its indexes need confirming against this one.

### F3 · Medium · D11: a save can restart the loop counter
- **Attack:** a workflow or AI step sets a date that is already due. The save queues a start as a **new** origin at depth 0. That run sets another due date, and so on. Each date is new, so the once-only key doesn't stop it, and the I9 limit never counts up. One tenant could then load the relay and workers that all tenants share.
- **Fix:** only the sweep uses `ClaimRootStart`. A start queued by a save uses today's `ClaimStart`, so it keeps its cause and depth. If that start is refused, still write the `date_trigger_fired` row, so the sweep doesn't start it later.
- **Test:** extend CI-11 with a run that sets a **different** due date each time. It must stop at the limit.

### F4 · Medium · D11: table and tenant rules to write down
- **`date_trigger_fired`, and the chain-head row C1 needs:** `tenant_id` first in every key, forced RLS with a policy per command, and foreign keys that include `tenant_id` to the record and the definition. Foreign-key checks ignore RLS, so a plain key would accept another tenant's id.
- **`swept_through`:** put it in its own tenant table. `nava_worker` can only read `workflow_definitions` today (`db/grants.yaml:348`) and should stay that way.
- **Tenant source:** the sweep takes the tenant only from the worker guard, and its queries also name `tenant_id`. Its outbox payload is `{}` and is listed in `kindPayloadKeys`, because unlisted kinds get a weaker check.
- **Authorizer:** `date.sweep` is also start-only, like `audit.seal`, so no run can start another outside the C1 fence.
- **C2 alert:** it may see only `tenant_id` and the next-run time of dead chains, as the sealer's does.
- **`due_value` is record data** and could be a birth date. Erase it with the record, and keep it out of the outbox key and payload.
- **Test:** CI-10 gets tenant B records due on the same day, plus a direct insert naming B's record or definition. Both must be refused or unseen.

## Accepted-risk rows
I accept R1 (`AR-TICK-1558-01`) as owner: 🟠 Medium, within one tenant. Add "or a workflow can take a link target from record data" to its revisit trigger.

I'll write the runnable attack tests with each phase's PR, since there is no code to test yet. After the edit I only need to check F1 to F4; no new round is needed.
