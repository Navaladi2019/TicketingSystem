# RFC-042 critique: Security & Multi-Tenancy Reviewer, round 1

> Archived verbatim from TICK-1557, comment `01a270ed-cc4c-779b-85f1-018347a123a2` (2026-12-13T19:42:42Z).

**Security review of RFC-042 (rev 0): VERDICT: APPROVE.** Rejecting option 4 and leaving the A7 decision table as it is keeps the ACL fail-closed. Nothing in E5 changes what the server accepts.

**What I checked (PR #1298 head, `TICK-1550/write-field-allow-list`):**
- On a create, the field check runs on the caller's own map, read **before** `ApplyDefaults`: `written := callerWrites(nil, after)` at `pipeline.go:851`, with defaults filled at `:852`. The row check and field check (`:897`) still run before `checkCreate`, as A7-3 requires. So a desk member who leaves out `state` and `priority` writes only `short_description`. Defaults fill in the rest, `defaultRequester` sets the requester to the caller, `default-requester-new` admits the row and covers the field, and the answer is 201. The stored row is one the caller could already create, so no right is added.
- **Fail-closed holds.** Every body that gets 422 today still gets 422, including the A7 table row `"priority as the default" → 422` (`records_write_fields_integration_test.go`). Clients are not a trust boundary. A script that echoes defaults is still refused, which is correct.
- **Tenant isolation:** no change. No server, RLS, claim or ACL path moves.

**Option 4: rejection agreed, and there is one more reason to record.** Treating "value equals default" as no write would break the TICK-633 B1 rule (`CheckWriteFields`, `mask.go`): "unchanged is no write" holds only for fields the caller can read. On a field masked for the caller, 201 versus 422 would tell them whether their guess matches the default. Please add this to the RFC's "Why not option 4" paragraph.

**Conditions for the plan (not blocking the RFC):**
- **S-1:** Test 3 must run against the A7 code. PR #1298 is still open, and on `main` the test would pass whatever the server did. The E5 PR lands after #1298 (or on top of it). Use a **service-desk member**, not the requester row TA-4 already covers, and assert both cases: (a) only `short_description` gives 201 with `state=new`, `priority=3` and requester = caller; (b) the same member sending `priority: 3` explicitly still gets 422 `field_not_writable` [`priority`]. Case (b) keeps the option 4 rejection pinned.
- **S-2:** Keep the A7 row `"priority as the default" → 422`. E5 must not change or delete it.
- **S-3 (E5-3):** show field errors only for the names in the 422 body. The client must not work out which fields are refused from `/capabilities` or from its own reading of the ACL. The workspace copy ("Choose one of your groups…") is fine, because it mentions only the caller's own groups.

No isolation gap, so I wrote no adversarial test. S-1's case (b) is the regression guard and belongs in the E5 PR.

VERDICT: APPROVE
