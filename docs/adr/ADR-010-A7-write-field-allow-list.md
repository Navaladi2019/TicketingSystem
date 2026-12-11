---
type: adr-amendment
id: ADR-010-A7
title: "Amendment A7 to ADR-010: a `fields` allow-list on write policies, checked on the row in Go, reported by /capabilities; default incident ACL gains it for the requester"
status: PROPOSED
date: 2026-12-12
issue: TICK-1546
rfc: "docs/adr/ADR-010/A7/rfc/RFC-041-write-field-allow-list.md (rev 0)"
supersedes: none
amends: "[[ADR-010-composable-access-rules]] D1 (what a write grant covers), D2 (policy keys), the policy checker, CanWrite, the capabilities answer; the default incident ACL of PLAN-003 S10 (internal/onboard/acl.go) and `nava-onboard reconcile-default-acl`"
evidence: "TICK-1546 reproduction (INC0000015 on TICK-1400); code read of internal/authz/mask.go:14-26, aclstore.go:220-227, pipeline.go:838-890 and 1040-1077, server/capabilities.go:41-70"
deciders: "Solution Architect (author); Technical Architect (critique); Security & Multi-Tenancy Reviewer (critique; raised the bug); CTO (tie-break if needed)"
---

# ADR-010 amendment A7: a field allow-list on write policies

> **Status: PROPOSED (2026-12-12)** on TICK-1546. Awaiting the Technical Architect and Security critique.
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
| **A7-2** | **The decision.** A create or `PATCH` by a non-system source is allowed when (a) the row check holds as today: some write policy matches the row before (updates only) and after; **and** (b) every written field is covered: for each `f` in `WrittenFields(before, caller data)` (`mask.go:110`, the same set the mask check uses, so server defaults such as the defaulted requester are not writes), some write policy that matches both rows either has no `fields` or lists `f`. Coverage is the union over matching policies (allow-only, D1: adding a policy never removes a right). |
| **A7-3** | **The answers.** (a) fails → `403 forbidden`, as today. (a) holds and (b) fails → `422 field_not_writable` with the uncovered fields, sorted: the same `authz.ErrFieldNotWritable` and problem the mask check returns. Both are decided in `CanWrite` (or a sibling the pipeline calls at the same point, `pipeline.go:892` for creates, `:1077` for updates), which runs before every write statement, so a refusal leaves no record, audit or outbox row. Masks still run first and are unchanged. A 422 tells the caller only names they sent themselves, about a row they may already write, so it discloses nothing. |
| **A7-4** | **Go only.** `fields` never reaches `CompileRead` or any list query; the P3-32 Go/SQL agreement is unaffected, because `fields` is not part of any predicate. `plan()` carries the list on each planned write policy; `firstGrant`-style tracing (`explain`) may name it but is not required to. |
| **A7-5** | **The publish check.** The policy is voided (fails closed, as A6-3) or refused at the route when: `fields` is on a policy whose ops do not include `write`; it is empty; it repeats a name; or a name is not a top-level property of the type's current schema (the route's check, beside the mask field check; `PublishIfNone` runs it too). The format-2 database CHECK (`db/migrations/20261119100000_acl_rules_valid_format2.sql`) accepts the key through a new migration. A property removed from the schema later simply grants nothing (fail closed). |
| **A7-6** | **`/capabilities`.** `writable` lists field `f` when the mask lets the caller write it **and** some valid write policy, after the caller is resolved and not constant-false for them, has no `fields` or lists `f`. For the default ACL a requester gets `short_description` and `description`; the admins and the service desk get every field. It stays a hint for screens, never a check (`internal/authz/capabilities.go:30`). No new response key. |
| **A7-7** | **Default incident ACL.** `default-requester-new` keeps `read` and `write` on `state = new` and gains `fields: ["short_description", "description"]`. `priority`, `assignee`, `assignment_group`, `requester` and `state` are written by the admins and the service desk only. Every other default rule is unchanged; Reopen and Cancel stay transition rules (ADR-010-A6, ADR-007-A2) and never pass the field check (`pipeline.go:1045`). |
| **A7-8** | **Reconcile of existing tenants.** `reconcile-default-acl` keeps its "publish when none" step and adds an upgrade step, per tenant, in the tenant's transaction under the definition row lock: when the incident type's **current** version was published by onboarding (`acl_versions.published_by IS NULL` and the version's audit entry has source `onboarding`), and its policy converted from `default-requester-new` grants `write` with no `fields`, publish the next version (expected = current, so a concurrent admin publish wins with `ConflictError` and the tenant is counted unchanged) equal to the current document with only that `fields` added. Any other current version, including any admin- or AI-published one, is left alone and counted `unchanged`. A re-run publishes nothing. The summary gains an `Upgraded` count. |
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

1. `internal/server/` integration tests on real PostgreSQL, one per row of the table above, each asserting the status, the problem code and no new record, `audit_log` or outbox row. The `assignee`, `assignment_group` and `priority` cases are red on `main`.
2. `/capabilities` for a requester lists `short_description` and `description` and none of `assignee`, `assignment_group`, `priority`, `requester`, `state`; for a service-desk user and an admin it lists all seven.
3. `authz` unit tests: union coverage across two matching policies; a policy that matches only the before row does not cover; `fields` on a read-only policy, an empty list, a duplicate and an unknown property are each refused; adding a policy with `fields` never turns an allowed write into a refusal (allow-only); `CompileRead` output is byte-identical with and without `fields`.
4. Reconcile: a tenant on the onboarding-published v1 is upgraded once and a re-run is unchanged; a tenant whose current version has a `published_by` principal is unchanged; a concurrent admin publish wins.
5. The database CHECK accepts a valid `fields` and rejects a non-array or non-string entry.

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
- **`writable` is one list for create and update.** For an ACL where one subject has a narrow create rule and a wider update rule, the create form may offer a field the server then refuses with 422. Safe (the server decides) and absent from the default ACL.
- **Tenants with an admin-published incident ACL** keep the old behaviour until their admin adds `fields`. That is their configuration (I8); the release note for this change says so.
