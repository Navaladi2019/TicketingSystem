<!-- TICK-1558 comment 01a272d7-1153-73d0-a41a-c595285ca7ba, 2026-12-14T04:37:07Z -->

## RFC-043 rev 1, round 2 (Security & Multi-Tenancy Reviewer)

**VERDICT: CHANGES. Fix in the ADR text; no third round needed.**

- **S1–S7 are resolved.**
- **No path from tenant A to tenant B** exists in rev 1. Nothing is built, so nothing can be exploited today.
- **The new scope adds four within-tenant gaps (S8–S11).** S8 (rule author) and S9 (`action_log`) are **conditions of acceptance**: the ADR must contain the fix text below before it merges, and I will check that on the ADR PR. S10 and S11 are wording.

Checked against `main` @ `9ecad9d97`.

### S1–S7 re-check

| # | Status | Note |
|---|---|---|
| S1 | **Resolved** (D3, CI-2, CI-3a) | Two more lines needed. (a) When a link end is an interface (D4), the reader uses the policy of **the row's concrete entity type**, never the interface's. (b) A tenant-defined type with no published ACL is denied to every reader. `authz` already does this: a nil policy denies all (`internal/authz/acl.go:905`, `aclstore.go:81`). CI-3a must include such a type. |
| S2 | **Resolved** (D6, CI-3b) | — |
| S3 | **Resolved** (D7a/b, CI-12) | — |
| S4 | **Resolved** (D17, CI-13) | — |
| S5 | **Resolved** (D7c, CI-17) for workflows | Automations do not fit "the record's **requester**". See S11. |
| S6 | **Resolved** (D15, CI-14) for explain | `action_log` reopens it. See S9. |
| S7 | **Resolved** (D1, D3, D6, D13) | Also add: a DB `CHECK (approved_by IS NULL OR approved_by <> published_by)` on `ontology_versions` (D16). `record_state_log` gets a composite FK to `records`, purge registration and a FORCE-RLS test entry, like `record_links`. |

### New surface

| # | Severity | Status | Attack | Fix |
|---|---|---|---|---|
| S8 | **High** | will bite us | **D11 rule author gets read access they don't have (within the tenant).** U is a business user with `ontology.rule_author`. U cannot read HR-category incidents. Many ACLs grant read to the assignment group, and U is in group G. U publishes the rule `{when: category = hr, action: assign_to_group, params: {group: G}}`. Rule sets run as `Source=workflow`, which skips the authorizer (contract A1), so every HR incident is routed to G and U can read all of them. Two variants: `strategy: fixed` with `user = U`, and a `when` over a masked field (U learns its value from where records end up). `allowed_actions` limits the verb, not the arguments. | (a) The admin declares the **argument allow-list** per rule set: `allowed_params: {group: [ids…], user: none \| strategy_only}`. A rule-author publish that uses a literal or strategy outside it gets 403. (b) A rule author's `when` may only reference fields and link types that the **rule author can read** under their own mask. This is checked at publish in Go. (c) A rule-author publish always needs an admin approver (D16), whatever the tenant setting. (d) The server diffs the draft against its base version and refuses any change outside `rule_sets.*.rules`. Whole-document versioning must not let a rule author slip in other edits; this is not only a UI rule. CI-16 gets cases (a)–(d). |
| S9 | **High** | will bite us | **D15 `action_log` as a generic object type.** (1) `audit_log` today is readable **only** through `nava_audit_reader` and its masker. `nava_app` is deliberately excluded (ADR-004-A1; `db/migrations/20261104133000_audit_reader_policies.sql`). An `action_log` object type served by the generic record path, or by AI read tools on `nava_app`, needs either a new SELECT grant or a view, and that bypasses A1's masking. (2) One action log row edits **several records**: a `link` touches A and B, and params hold record ids. "Readable if the reader can read the record" then shows a reader of A the id of hidden B and the link change, which is S1 again. (3) As an object type it could become a stored-link end, an action target, an automation target or a `linked` leaf. | (1) `action_log` reads go **only** through the audit reader pool and masker (A1). Do not grant `nava_app` access to `audit_log` and do not add a view. The AI read tool calls the same service. (2) Per reader, every record id in edited ids, link changes and params is redacted unless that record is readable, as the D3 reader does. A row is listed only for records the reader can read. (3) Built-in `action_log` and `principal`/`group`/`org_unit` are refused at publish as a stored-link end, action/automation/rule-set target, or interface implementer. Add **CI-18**: a link A→B with B hidden, and a reader of A who lists A's decisions sees no B id. |
| S10 | **Medium** | will bite us | **D9 `record_state_log` reports.** Rows are read "through the record's read predicate", but time-in-state and path reports are **aggregates**. A count or average over records the reader cannot see leaks their volume and timing, e.g. "3 HR incidents sat 2 days in `legal_hold`". | Aggregates are computed only over rows whose record passes the reader's read predicate, in the same query. Otherwise the reports are admin-only. Add this to CI-14. |
| S11 | **Medium** | will bite us | **D12: which principal automations run as.** `Source=automation` is new. The pipeline's `system()` allow-list (`pipeline.go`) does not include it, so as written it fails closed. Once it is added, it skips the authorizer. Any user who can make a triggering write (`on: updated` on a free field, or `on: linked` from A onto B, a record the user can read but not write) causes a system-rights action on that record. D7c's "requester" check is the wrong subject: for an automation, the person steering is **the triggering actor**. | Add `automation` to the `system()` allow-list deliberately, with a contract-A1 amendment line. Carry the **triggering actor** in the outbox row's causation (as an id, which the references-only rule allows) and write it to the action log as `on_behalf_of`. For automations, D7c's read check uses the triggering actor, not the requester. A `run_action` automation targeting a record other than the one written (`on: linked`) also needs the triggering actor to have `write` on it. Otherwise make `on: linked` effects `start_workflow` only. R6 then covers automations explicitly. |

Two smaller items, folded into wording:

- **D4:** the D6 write-mask check uses the **resolved concrete property** (`role.team` → `owner_group`), never the role name.
- **D8:** `free_fields` is checked by the server on `PATCH`, against the type's current ontology version.

### Q6 (default `edit_mode`)

From a security view, `open` is fine. Isolation does not depend on it, because PATCH still goes through the authorizer and masks. `actions_only` is a business-process choice, not a security control.

**For the ADR:** fold in S8–S11 and the S1/S7 lines above. I will verify S8 and S9 on the ADR PR. Adversarial tests CI-3a/b and CI-12 to CI-18 follow the phase PRs as runnable tests.
