## TICK-906: S12 isolation and visibility attacks (comments, work notes, links)

PLAN-003 P3-53. Attacker model: a valid token for tenant B, or for tenant A
as a requester or a desk agent without read on some record. Goal of every
row: get a comment, a work note, a link or the existence of a record the
caller may not see.

Rows: `internal/tenancy/isolation/s12_attack_paths.go` (registered in
`Paths()`), row 4's body in `s12_attack_isolation_test.go`. Run them alone
with `sh scripts/ci/isolation.sh -run 'TestRegisteredPaths/S12_attack'`.

### Rows and mutations

Each mutation removes the matching P3-51 / P3-52 check, applied alone and
run against the row alone on a fresh cluster (2026-12-02, story branch at
`676e7dad` plus this PR). Each row PASSes without its mutation.

| Row | Case | Attack | Mutation (file: check removed) | Result with the mutation |
|---|---|---|---|---|
| S12 1 | CI-2 | Tenant B posts comments, work notes and links on tenant A's records, links tenant B's record to them, and lists their comments, links and history. Tenant A links to tenant B's record. | `internal/server/records_comments.go` `ListRecordComments`: the `recordForRead` gate (and `CanInternal`) skipped | FAIL: with the gate removed, the comment list answers `200 {"items":[]}` for any id, so the random id's control is no longer 404 |
| S12 2 | CI-8 | The requester through every read path: the list, cursor pages (limits 1, 2 and 3), the agent's cursor, the history and its pages, links, audit entries and the S16 export. Page sizes and totals. | `ListRecordComments`: `ListComments(..., includeInternal)` forced true | FAIL: the requester's comment list holds 7 entries, the work notes included |
| S12 3 | CI-8 | `link_target_not_found` for a missing target versus an unreadable one, before and after the target is linked (`link_exists` oracle). An unreadable source. GET links and history naming an unreadable record. | `internal/records/pipeline/comments.go` `AddLink`: the read check on the target removed | FAIL: the desk linking t to hidden = 201 (`other` names hidden's id and number), want the random id's 422 (existence oracle) |
| S12 4 | CI-2 | `AddComment` / `AddLink` with tenant B as the actor's tenant, or with tenant B's record ids, in tenant A's transaction | `comments.go` `readableRecord`: the `actor.TenantID != tenant` check removed | FAIL: `AddComment` with tenant B's actor = `authz: record not visible`, want `authz: forbidden` (the isolation error) |
| S12 5 | CI-8 | The ACL is republished without `internal`: the desk's work notes must vanish at once | `comments.go` `CanInternal`: `write` on the record treated as `internal` | FAIL: after the republish, the desk's comments of t still hold the work note |
| S12 6 | CI-8 | History must leave out a `record_link` entry whose other end the caller cannot read (the entry's diff carries `target_record_id`) | `records_comments.go` `historyRelated`: every link id listed, without the `readableLinks` filter | FAIL: the requester's history of t has 3 `record_link` entries, want 1; the unreadable ones carry `target_record_id` |
| S12 7 | CI-8 | Replaying POST `/links` with one `Idempotency-Key` writes once. The same key from another principal or tenant is its own request. | `internal/platform/idempotency/idempotency.go` `Handler`: the links route bypasses the idempotency middleware | FAIL: the agent's replay = 409 `link_exists`, want the first 201 byte for byte |

### Incoming links (Technical Architect, PR #1018 `VERDICT: CHANGES`)

`store.ListLinks` returns links with the record at either end, and
`readableLinks` picks the other end with a swap. Every link in rows 3 and 6
used to have the record under test as its source, so dropping the swap left
all seven rows green. Changes:

- **Row 3:** the agent also stores `hidden -> t2`, a link into `t2` that
  the desk cannot follow. The desk's links of `t2` must be the `t` link
  alone, its history of `t2` must hold one `record_link` entry, and neither
  may name hidden's id or number.
- **Row 6:** the hidden link is stored as `hidden -> t` (incoming), in place
  of `t -> hidden`.

| Mutation | Row | Result with the mutation |
|---|---|---|
| `internal/server/records_comments.go` `readableLinks`: the `if otherID == rec.ID { otherID = l.SourceID }` swap removed | S12 3 | FAIL: the desk's links of t2 hold 2 items. The incoming hidden link is kept with `other` = t2 itself, a count oracle. |
| same | S12 6 | FAIL: the requester's history of t has 2 `record_link` entries, want 1. The extra entry's diff carries hidden's id as `source_record_id`. |

Without the mutation, all seven rows pass (2026-12-02).

### Findings while running the rows against TICK-905

None exploitable. The rows found two test-side assumptions that the code
does not share, and both were fixed in the rows:

- A comment's history entry shows the object it created (`record_id`,
  `visibility`, `body`), not the comment id. The history controls now key
  on bodies.
- A 422 problem carries a per-request `instance` URN, so it differs between
  any two requests and reveals nothing. Only the 404 must carry no
  `instance` (D-3-10). The 422 comparisons leave the URN out.

Dropping `CompleteInTx` from `AddRecordLink` leaves row 7 green. The
middleware stores the response after the handler when the handler has not,
so the in-transaction completion is TICK-482's atomicity, not the replay
guard. The mutation that matters is the route leaving the middleware.

Watch item: on the first live run, row 1's fixture got a 503 `retry_later`
creating a record. It did not reproduce in the 15 fixture builds since: the
second full run and the eight mutation runs. If it recurs in CI, look at the
create's allocator path under the suite's single PgBouncer connection. I
have not diagnosed it.
