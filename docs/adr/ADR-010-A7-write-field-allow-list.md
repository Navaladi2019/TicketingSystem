---
type: adr-amendment
id: ADR-010-A7
title: "Amendment A7 to ADR-010: a `fields` allow-list on write policies, checked on the row in Go, reported by /capabilities; default incident ACL gains it for the requester"
status: ACCEPTED
date: 2026-12-12
accepted: 2026-12-12 (Solution Architect verdict, TICK-1546)
issue: TICK-1546
rfc: "docs/adr/ADR-010/A7/rfc/RFC-041-write-field-allow-list.md (rev 1; rev 0 under rfc/rev-0/); TICK-1546 thread 01a26723-8a00-7576-9036-8750043a583b"
supersedes: none
amends: "[[ADR-010-composable-access-rules]] D1 (what a write grant covers), D2 (policy keys), the policy checker, CanWrite, the capabilities answer; the default incident ACL of PLAN-003 S10 (internal/onboard/acl.go) and `nava-onboard reconcile-default-acl`"
evidence: "docs/adr/ADR-010/A7/critique/security-round1.md (APPROVE, tests S1-S3, exact audit join), technical-architect-round1.md (TA-1 blocking, TA-4, TA-6a-c); TICK-1546 reproduction (INC0000015 on TICK-1400); code read of internal/authz/mask.go:14-26, aclstore.go:220-227, pipeline.go:838-890 and 1040-1077, server/capabilities.go:41-70"
deciders: "Solution Architect (author; verdict); Security & Multi-Tenancy Reviewer (raised the bug; round 1 APPROVE with S1-S3); Technical Architect (round 1 TA-1 blocking, resolved in rev 1 with the reviewer's own text; no further objections); CTO (no tie-break needed)"
---

# ADR-010 amendment A7: a field allow-list on write policies

> **Status: ACCEPTED (2026-12-12)** by the Solution Architect on TICK-1546, at rev 1. Security approved in round 1 (tests S1-S3 and the exact audit join are folded in). The Technical Architect's one blocking finding (TA-1) is resolved with the reviewer's proposed text, and guards TA-4 and TA-6a-c are folded in; the reviewer stated no further objections with those changes. No dissent is outstanding, so no CTO tie-break. Changelog at the end.
>
> **Invariants source.** The Ticket Management System project description does not list the eight invariants, so the invariant check is **incomplete** against the project. Checked against ADR-001 I1–I9: A7 touches I1 (the tenant wall: unchanged, no new id is resolved), I5 (one authorization layer: the check lives in `CanWrite`, beside the row check) and I8 (configuration over code: the limit is ACL data an admin can edit).

## In plain words

- **Problem:** a requester may write their own incident while it is `new`. "Write" means every field, so they can pick the handler, the team and the priority, and skip the admins' triage. Masks cannot stop it: a mask never matches "the requester" and also hides the field from them.
- **Decision:** a write policy may carry `fields`, the list of fields it lets its subject write. The default incident ACL gives the requester's `new`-state rule `["short_description", "description"]`. Writing any other field is refused with `422 field_not_writable` naming it, and `/capabilities` stops listing it.
- **Existing tenants:** `nava-onboard reconcile-default-acl` adds the list to tenants whose current incident ACL onboarding itself published. An ACL an admin published is never touched.

## Decision

| # | Rule |
|---|---|
| **A7-1** | **A new optional policy key, `fields`.** A format-2 policy (and a format-1 `Rule`, carried through `ConvertFormat1`) may hold `"fields": [<property>, ...]`: top-level property names of the entity type. It limits **only the `write` op** of that policy; `read`, `internal` and `transition` of the same policy are unchanged. A policy without `fields` covers every field, which is today's meaning, so every stored ACL keeps its behaviour. |
| **A7-2** | **The decision.** A create or `PATCH` by a non-system source is allowed when (a) the row check holds as today: some write policy matches the row before (updates only) and after; **and** (b) every written field is covered: for each `f` in `WrittenFields(before, caller data)` (`mask.go:110`, the same set the mask check uses, so server defaults such as the defaulted requester are not writes), it is covered **on each side**: some write policy that admits the **after** row has no `fields` or lists `f`, and, on an update, some write policy that admits the **before** row has no `fields` or lists `f`. Coverage on each side is the union over every policy that admits that row, not only the first one `Allows` reports, so the check makes one pass over `plan(pol, p, OpWrite)` per row (TA-1). This pairs rules exactly as the row check does (`aclstore.go:220-227` admits the before and after rows independently), so with no `fields` anywhere it reduces to today's row check, it only ever narrows writes the row check allows, and adding a policy never removes a right (D1). |
| **A7-3** | **The answers.** (a) fails → `403 forbidden`, as today. (a) holds and (b) fails → `422 field_not_writable` with the uncovered fields, sorted: the same `authz.ErrFieldNotWritable` and problem the mask check returns. Both are decided in `CanWrite` at its existing call sites (`pipeline.go:892` for creates, `:1077` for updates): after the mask check and before `checkCreate`, the unique and group lookups and any reference resolution, and before every write statement, so a refusal leaves no record, audit or outbox row. **It must not move later** (a sibling called after `checkCreate` would reopen the in-tenant `assignment_group` existence oracle that this placement closes for requesters; Security Q1). On a create the field check gets the **caller's map captured before `ApplyDefaults`** (`pipeline.go:847`), never `after`: the injected initial `state` and other defaults are not caller writes (TA-4). Masks still run first and are unchanged. A 422 tells the caller only names they sent themselves, about a row they may already write; a foreign-tenant id in a field is refused the same way before any lookup, so it discloses nothing (Security Q1). |
| **A7-4** | **Go only.** `fields` never reaches `CompileRead` or any list query; the P3-32 Go/SQL agreement is unaffected, because `fields` is not part of any predicate. `plan()` carries the list on each planned write policy; `firstGrant`-style tracing (`explain`) may name it but is not required to. |
| **A7-5** | **The publish check.** The policy is voided (fails closed, as A6-3) or refused at the route when: `fields` is on a policy whose ops do not include `write`; it is empty; it repeats a name; or a name is not a top-level property of the type's current schema (the route's check, beside the mask field check; `PublishIfNone` runs it too). The format-2 database CHECK (`db/migrations/20261119100000_acl_rules_valid_format2.sql`) accepts the key through a new migration. A property removed from the schema later simply grants nothing (fail closed). |
| **A7-6** | **`/capabilities`.** `writable` lists field `f` when the mask lets the caller write it **and** some valid write policy, after the caller is resolved and not constant-false for them, has no `fields` or lists `f`. For the default ACL a requester gets `short_description` and `description`; the admins and the service desk get every field. It stays a hint for screens, never a check (`internal/authz/capabilities.go:30`). No new response key. |
| **A7-7** | **Default incident ACL.** `default-requester-new` keeps `read` and `write` on `state = new` and gains `fields: ["short_description", "description"]`. `priority`, `assignee`, `assignment_group`, `requester` and `state` are written by the admins and the service desk only. Every other default rule is unchanged; Reopen and Cancel stay transition rules (ADR-010-A6, ADR-007-A2) and never pass the field check (`pipeline.go:1045`). |
| **A7-8** | **Reconcile of existing tenants.** `reconcile-default-acl` keeps its "publish when none" step and adds an upgrade step, per tenant, in the tenant's transaction under the definition row lock: when the incident type's **current** version was published by onboarding, and its policy converted from `default-requester-new` grants `write` with no `fields`, publish the next version equal to the current document with only that `fields` added. **Ownership is the exact audit entry, not `published_by IS NULL` alone** (Security Q2: the `acltest` seam also leaves it NULL, and the commit check does not look at the source): `published_by IS NULL` and an audit entry with the same tenant, `subject_type = 'acl_policy'`, `subject_id` = the definition id, action `publish`, `version_after` = the current version, `source = 'onboarding'` and `actor_system = 'onboarding'`. Guards: **(a)** the upgrade publishes as `Publisher{System: "onboarding", Source: audit.SourceOnboarding}`, so the new version still passes the ownership test and a re-run skips it only because the policy now has `fields`: that is what makes it idempotent. **(b)** It publishes with expected = current; a `*authz.ConflictError` (a concurrent admin publish; in practice the definition row lock serializes the two) is counted `Unchanged`, never `Failed`. **(c)** The list is filtered to the current schema's top-level properties, as `WithoutUnreachableTransitions` filters states; if nothing is left the tenant is skipped and counted `Unchanged` with a warning log, so an older incident model never fails the run. Any other current version, including any admin-, AI- or `acltest`-published one, is left alone and counted `Unchanged`. The summary gains an `Upgraded` count. |
| **A7-9** | **The request screens.** The console "Raise request" (`console/src/shared/raise/`), the embeddable widget (ADR-007) and the requester site show only fields in `writable` on the create form. The console access screens (`console/src/drafts/access/types.ts`) add `fields?: string[]` to `AccessPolicy` and must round-trip it; the impact classifier calls adding or shrinking a list narrowing and removing or growing one widening (ADR-012-A1). |

## The requester's answers under the default ACL (the tests assert these)

| Request by the requester | Answer |
|---|---|
| `POST` with `assignee`, `assignment_group` or `priority` | `422 field_not_writable` naming the field |
| `POST` with `requester` = another user | `403 forbidden` (the after row fails `default-requester-new`) |
| `POST` with `requester` = self, or `state` = `new`, sent explicitly | `422 field_not_writable` (a sent value is a write; leave them out) |
| `POST` with `state` ≠ `new` | `illegal_transition`, as today (`pipeline.go:858`, before any ACL check) |
| `PATCH` own `new` incident: `assignee`, `assignment_group` or `priority` | `422 field_not_writable` |
| `PATCH` own `new` incident re-sending its current `requester` or `state` | allowed: an unchanged value is not a write (`WrittenFields`) |
| `PATCH` own `new` incident: `requester` = another user, or `state` ≠ `new` | `403 forbidden` (a `state` with no edge from `new` is `illegal_transition` first, as today) |
| `POST …/transitions` Reopen, Cancel | unchanged (allowed by A6 rules) |

Every refusal writes no record, audit or outbox row.

## Example

```json
{ "name": "default_requester_new", "ops": ["read", "write"],
  "fields": ["short_description", "description"],
  "when": "<unchanged: requester is the caller AND state = new>" }
```

(The `when` is whatever `ConvertFormat1` produces today; only `fields` is new.)

## Tests (required in the plan)

1. `internal/server/` integration tests on real PostgreSQL, one per row of the table above, each asserting the status, the problem code and no new record, `audit_log` or outbox row. The `assignee`, `assignment_group` and `priority` cases are red on `main`. Plus:
   - (TA-4) a requester `POST` with only `short_description` and `description` returns **201**, stored with `state = new` and `requester` = the caller;
   - (S1) a requester `POST` with `requester` = another user **and** `assignee` set returns **403**, not 422 (403 before 422);
   - (S2) requester A `PATCH` on requester B's `new` incident in the same tenant with `assignee` returns what it returns today without `assignee` (404 when unreadable, else 403), never 422.
2. (S3) In `internal/tenancy/isolation/`, beside `acl_attack_paths.go`: a tenant-A requester `POST` with `assignment_group` = a real tenant-B group id and with a random UUID gets the same `422 field_not_writable` both times and no group-lookup problem; a tenant-A token `PATCH` on a tenant-B incident id gets 404.
3. `/capabilities` for a requester lists `short_description` and `description` and none of `assignee`, `assignment_group`, `priority`, `requester`, `state`; for a service-desk user and an admin it lists all seven.
4. `authz` unit tests: union coverage across two matching policies; per-side coverage (a field listed only by a policy that admits the before row is not covered on the after side, and the reverse); (TA-1 regression guard) different policies admit the before and after rows and none has `fields` → allowed; `fields` on a read-only policy, an empty list, a duplicate and an unknown property are each refused; adding a policy with `fields` never turns an allowed write into a refusal (allow-only); `CompileRead` output is byte-identical with and without `fields`.
5. Reconcile: a tenant on the onboarding-published v1 is upgraded once and a re-run is unchanged; a tenant whose current version has a `published_by` principal is unchanged; a tenant whose current version has NULL `published_by` but an `acltest` audit entry is unchanged; a `ConflictError` is counted `Unchanged` and the run exits 0; a tenant whose schema lacks both listed fields is skipped as `Unchanged`.
6. The database CHECK accepts a valid `fields` and rejects a non-array or non-string entry.

## Competitive Gate (ADR-008)

**Result:** N/A. Field-level write rights per rule are table stakes for an ITSM access model (a requester edits the description, not the routing). This amendment closes a gap in our default; it moves no product axis.

## Options rejected

| Option | Why not |
|---|---|
| (b) A mask on `assignee`, `assignment_group`, `priority` read by a tenant-wide group, written by admins and service desk | No tenant-wide group exists: onboarding creates only `admins`, `auditors` and `service-desk` (`identity.go:133-138`, `onboard/acl.go:34`). Creating one means keeping every member in it (group sync, outside users of ADR-017), and a member missing from it would silently lose **read** of those fields. Masks are also row-independent, so they cannot say "while new". |
| Deny rules ("requester may not write X") | ADR-010 is allow-only by design (D1). |
| Hard-code the requester's fields in the pipeline | Violates I8 (configuration over code); a tenant could not widen or narrow it. |
| Per-policy coverage (one policy must cover all written fields) | Stricter than needed and surprising: two rules that each allow a field would not allow writing both in one request. Union matches the allow-only OR of D1. |
| A separate `creatable` list in `/capabilities` | No caller needs it for the default ACL; noted as a residual below. |
| Replace onboarding-owned v1 wholesale with a freshly built v2 | It would also add the Reopen and Cancel rules to tenants onboarded before ADR-007-A2 and rebuild group ids. Adding only `fields` changes exactly what this bug needs. |

## Residuals

- **Existing incidents** may carry an assignee, team or priority their requester chose. No repair; an admin can re-triage. Logged as AR-TICK-1546-01 (🟡 Low).
- **`writable` is one list for create and update.** For an ACL where one subject has a narrow create rule and a wider update rule, the create form may offer a field the server then refuses with 422. Safe (the server decides) and absent from the default ACL. *(Corrected by [[ADR-010-E5-create-forms-send-only-set-fields]] E5-4, ACCEPTED 2026-12-14: the case does occur in the default ACL for a service-desk member creating a ticket with no assignment group.)*
- **A NULL `published_by` is ambiguous on its own** (Security, at scale): `acl_versions` has no `published_by_system` column, so ownership needs the audit join in A7-8. Adding the column with the closed vocabulary and `num_nonnulls` CHECK that `entity_definition_versions` has (TICK-1172) would make it one row read and stop a future system publisher from passing as onboarding. Not needed for this fix; logged as AR-TICK-1546-02 (⚪ Info).
- **Tenants with an admin-published incident ACL** keep the old behaviour until their admin adds `fields`. That is their configuration (I8); the release note for this change says so.

## Changelog

- **rev 1 (2026-12-12), round-1 critique folded in.** A7-2: coverage is checked on each side, pairing with the row check (TA-1, blocking); otherwise a `PATCH` that today passes through one policy on the before row and another on the after row would have got 422 under an ACL with no `fields`. A7-3: placement pinned before `checkCreate` and reference resolution (Security Q1); create field check uses the caller's map before defaults (TA-4). A7-8: ownership by the exact audit entry (Security Q2); guards (a) publisher, (b) `ConflictError` is `Unchanged`, (c) schema filter and skip (TA-6). Tests: TA-4, S1, S2, S3, per-side and TA-1 regression, `acltest` reconcile case. Residual AR-TICK-1546-02 added. Not adopted: the optional `/capabilities` tightening (TA-7); "could admit some existing row" is not decidable from the policy alone without new planner work, and the default ACL does not need it, so the one-list residual stays.
- **rev 0 (2026-12-12)** first draft.
