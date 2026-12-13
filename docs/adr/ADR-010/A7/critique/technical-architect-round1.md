<!-- TICK-1546 comment 01a26728-8776-7d5c-a5fd-9fcbf026644b, 2026-12-11T22:10:39Z -->

**Technical Architect critique of ADR-010-A7 / RFC-041 rev 0 (PR #1290).** One **blocking** finding (A7-2 coverage does not match how the row check pairs rules), three **non-blocking** implementation guards, and the rest **confirmed sound**. Everything below comes from reading the code on the PR branch; no spike was needed.

## Findings

| # | Mechanism | Verdict | Evidence | Known / Inferred |
|---|---|---|---|---|
| 1 | A7-2 (b): a field is covered only by a policy that "matches **both** rows" | **blocking** | `CanWrite` (`internal/authz/aclstore.go:220-227`) calls `Allows(pol, p, OpWrite, *before)` and `Allows(..., *after)` separately. The policy that admits the before row may differ from the one that admits the after row. | Known (code). Inferred: no current test uses such an ACL. |
| 2 | Union coverage (RFC Q1) | **confirmed sound**, once #1 is fixed | See below. | Known |
| 3 | Placement: mask check, then row check, then field check (RFC Q2) | **confirmed sound** | Masks run first at `pipeline.go:845` (create) and `:1046` (update). `CheckWriteFields` counts every patch key on a field the caller cannot read as a write (`mask.go`, TICK-633 B1). An update must pass `CanRead` before anything else (`pipeline.go:1010`), so "an unchanged value is not a write" reveals nothing the caller can't already read. | Known |
| 4 | The create field check must see the caller's data, not data with defaults applied | **non-blocking** (implementation guard) | In `create()`, `after` is replaced by `ApplyDefaults` and the initial `state` is injected (`pipeline.go:847-852`) before `canWrite` at `:892`. Running `WrittenFields(nil, after)` there would count the defaulted `state` (and any defaulted field) as a requester write, so **every** requester POST would get 422. | Known (code); the failure is Inferred |
| 5 | Reconcile ownership test (RFC Q3) | **confirmed sound** | Only two code paths publish an ACL in production: `server/access.go:311` (always a `Principal`, `SourceUser`; an approved AI draft is published here under its approver) and `onboard/acl.go:152` (`System: "onboarding"`, `SourceOnboarding`). The only other publisher with no principal is the `acltest` test seam (`System: "acltest"`, `SourceSystem`); the audit-source condition already excludes it. The join is exact: `auditPublish` writes `SubjectType = acl_policy`, `SubjectID = definition id`, `VersionAfter = version` and `Source` (`authz/publish.go:320-330`). | Known |
| 6 | The reconcile upgrade publish itself | **non-blocking** (three guards) | See below. | Known (a, b); Inferred (c) |
| 7 | A7-6 `/capabilities` | **non-blocking** | `authz.Ops` already evaluates each write policy against the new-record shape (`onNewRecord(...) != never`, `capabilities.go:54`). Under the default ACL, A7-6 gives the right lists, because the requester matches only `default-requester-new`. | Known |
| 8 | A7-4 Go only; `CompileRead` unchanged | **confirmed sound** | `fields` is not a predicate, so the P3-32 Go/SQL agreement is unaffected. The "byte-identical `CompileRead`" test in Tests §3 pins this. | Known |
| 9 | Writes by rules, workflows and functions | **confirmed sound** | `Source.system()` (`pipeline.go:134-140`) skips the authorizer for `rule`, `workflow`, `function` and `system`. Tenant auto-routing rules that set `assignment_group` on a requester's incident still work. `ai` stays authorized as its principal, so it gets the same limit as the user. | Known |

### 1. Coverage must pair with the row check the same way (blocking)

As written, A7-2 needs one policy that matches both rows. The row check is looser: it accepts any policy for the before row and any policy for the after row. When no single policy matches both, rule (a) passes and rule (b) refuses every written field, **even in an ACL that has no `fields` anywhere**.

Failure case, an ACL in use today: group X has `P1 write when state = new` and `P2 write when state = in_progress`. `PATCH {state: in_progress}` on a `new` record passes today, because P1 admits the before row and P2 admits the after row. Under A7-2 as written it returns `422 field_not_writable [state]`. That contradicts A7-1 ("every stored ACL keeps its behaviour").

**Proposed text for A7-2 (b):**

> (b) every written field is covered **on each side**: for each `f` in `WrittenFields(before, caller data)`, some write policy that admits the **after** row has no `fields` or lists `f`, and, on an update, some write policy that admits the **before** row has no `fields` or lists `f`. Coverage on each side is the union over the policies that admit that row.

Why this is right:
- When no policy has `fields`, it reduces exactly to today's row check.
- It is never wider than today: it only narrows writes that the row check already allows.
- It is monotone: adding a policy only adds coverage.
- The requester answers table doesn't change. For a requester, both rows match only `default-requester-new`.

Implementation note: `Allows` returns only the first policy that grants. The check needs every planned write policy that admits each row (one pass over `plan(pol, p, OpWrite)` per row). Add to Tests §3: "different policies admit the before and after rows, and none has `fields` → allowed (regression guard)".

### 2. Union (answer to Q1)

Union does not widen beyond what each policy intends. A field is covered only by a policy whose condition holds on that row (and, with #1, on both sides). Every policy condition is evaluated on the final after row. So a combined write passes no row that today's row check would refuse. A per-policy rule would also refuse writing two fields that two different rules each allow, which is the surprising outcome the "Options rejected" table already names. **Keep union.**

### 4. Test to add to Tests §1

A requester POST with only `short_description` (and `description`) returns **201**, and the stored record has `state = new` and `requester = caller`. This test catches a field check that is accidentally given the data with defaults applied. Capture the caller's map before `pipeline.go:847`.

### 6. Reconcile upgrade guards

- **(a)** The upgrade must publish with the same `Publisher{System: "onboarding", Source: audit.SourceOnboarding}`. v2 then passes the ownership test, and a re-run skips it only through the "the policy has no `fields`" condition. That is what makes the re-run idempotent; please state it in A7-8.
- **(b)** `ReconcileDefaultACLs` (`onboard/acl.go:173-188`) counts every error as `Failed`. The A7-8 conflict path ("the concurrent admin publish wins") must map `*authz.ConflictError` to `Unchanged`, or the command exits non-zero on a benign race. In practice the definition lock taken in the same transaction (`FOR UPDATE`, `publish.go:99`) serializes the two, so the admin publish either runs first (the current version then has a principal → skip) or waits.
- **(c)** The A7-5 publish check refuses any `fields` name that is not in the tenant's **current** schema. `PublishDefaultIncident` already drops transitions whose states an older model lacks (`WithoutUnreachableTransitions`, `acl.go:147-153`). The upgrade should filter `fields` the same way, against the current schema's top-level properties, and **skip** the tenant when the filtered list would be empty (an empty list is refused). Otherwise a tenant on an older incident model makes the whole reconcile fail. Inferred: I did not check whether any stored older schema lacks `description`.

### 7. `/capabilities`

Optional tightening that removes most of the "one list" residual: for `writable`, count only the write policies where `onNewRecord(tree, shape) != never` **or** that could admit some existing row. No new key is needed. Not required for the default ACL.

## Spikes

None. Every point above was settled by reading the code on the PR branch.

## Summary

Revise A7-2 (b) as proposed in #1 and add the two tests from #1 and #4. Also fold A7-8 guards (a) to (c) into the amendment text. With those changes I have no further objections. Placement, the reconcile ownership test, union coverage, Go-only and `priority` held up under review.
