## TICK-906: S12 isolation and visibility attacks (comments, work notes, links)

PLAN-003 P3-53. Attacker model: a valid token for tenant B, or for tenant A
as a requester or a desk agent without read on some record. Goal of every
row: get a comment, a work note, a link or the existence of a record the
caller may not see.

Rows: `internal/tenancy/isolation/s12_attack_paths.go` (registered in
`Paths()`), row 4's body in `s12_attack_isolation_test.go`.

| Row | Case | What it attacks | Mutation that must turn it red (P3-51 / P3-52 check removed) |
|---|---|---|---|
| S12 1 | CI-2 | Tenant B posting comments, work notes, links on tenant A's record; linking tenant B's record to tenant A's; listing tenant A's comments, links, history; tenant A linking to tenant B | Handler skips the record lookup and calls `AddComment` straight (RLS still hides the record, but the 404 body differs: `pipeline` error instead of getRecord's); target lookup outside the caller's transaction |
| S12 2 | CI-8 | Requester through every read path: list, cursor pages (1, 2, 3), the agent's cursor, history and its pages, link list, audit entries, S16 export | `ListComments(..., includeInternal=true)` always; history `RecordEntries` without the comment-visibility filter; filtering notes after `LIMIT` (short page) |
| S12 3 | CI-8 | `link_target_not_found` vs unreadable target; `link_exists` on an unreadable target; GET links and history naming an unreadable record | Target check `exists` without `authz.Allows(read)`; duplicate check before the target read check; `ListLinks` without the read filter on the other end |
| S12 4 | CI-2 | `AddComment` / `AddLink` with a forged actor tenant, or tenant B's record ids, in tenant A's transaction | Remove the `cmd.Actor.TenantID != tenant` check in `AddComment` / `AddLink` |
| S12 5 | CI-8 | ACL republished without `internal`: existing work notes vanish at once | Cache the caller's `internal` decision per record or per session instead of reading the newest policy |

### Status (2026-12-01)

Written before the code (TICK-905 in progress, no tables or routes yet). All
five rows are `Pending: TICK-905` and listed as PENDING in the isolation
report. Row 4 builds only with `-tags integration,tick905` until
`pipeline.AddComment` and `AddLink` exist (`TODO-S12-01`).

When TICK-905 lands on `TICK-338/comments-notes-links`, the follow-up
removes the pending flag and the tag, runs the suite, and records here, per
row, the mutation applied and the red output, then the green run.

### Assumptions on the contract (TICK-338, S12 interface contract)

- Comment page: `items[].id`, `items[].visibility`, `next_cursor`; `total`
  is checked only if present. Link page: `items[]` with `other.id`.
- History lists comment and link entries naming the comment id and the
  link's other record id (`RecordEntries`, contract "Reads").
- A requester's work note is `403` (contract: readable record, no
  `internal`); a desk's after the republish is `403` too.
- Forged actor tenant: `authz.ErrForbidden`, as `Pipeline.Write` returns
  today; foreign record ids: `authz.ErrNotVisible`.

If TICK-905 chooses otherwise inside the contract, the follow-up adapts the
assertion, not the security property.
