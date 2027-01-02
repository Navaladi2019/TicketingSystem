---
type: adr-amendment
id: ADR-010-A6
title: "Amendment A6 to ADR-010: rule op `transition` (a `to` list, `where` on state, `who` = Subject), allow-only, Go-only, decided with the target state as an input"
status: ACCEPTED
date: 2026-12-09
accepted: 2026-12-09 (Solution Architect verdict, TICK-1397)
issue: TICK-1397
rfc: "docs/adr/ADR-007/A2/rfc/RFC-033-adr-007-a2-requester-widget-v2.md §1.4 (rev 1, final); TICK-1397 thread 01a2599d-6057-7556-9d8b-300f169a7f70"
supersedes: none
amends: "[[ADR-010-composable-access-rules]] D1 (ops), the policy checker, the plan compiler and the P3-32 Go/SQL agreement scope"
evidence: "docs/adr/ADR-007/A2/critique/security-round1.md (B1, B2), security-round2.md, technical-architect-round1.md (TA-1 to TA-3), technical-architect-round2.md (C2)"
deciders: "Solution Architect (author; verdict); Security & Multi-Tenancy Reviewer (proposed the op in round 1 B2; round 2 APPROVE); Technical Architect (round 2 APPROVE with C2); CTO (routing; no tie-break needed)"
---

# ADR-010 amendment A6: the `transition` rule op

> **Amended by [ADR-034](ADR-034-one-main-workflow-per-record-type.md)** (ACCEPTED, 2027-01-01; not built yet). A6-4, A6-5: an administrator can limit a move to certain teams or workflows, or close it. The limit comes on top of these rules and never gives a right. It also holds for workflows, which these rules skip.

> **Status: ACCEPTED (2026-12-09)** by the Solution Architect on TICK-1397, with ADR-007-A2, which depends on it. Security proposed the shape (round 1 B2) and approved it in round 2. The Technical Architect approved it with condition C2, which is folded in below. No dissent is outstanding.
>
> **Amended by [ADR-032](ADR-032-approvals-on-tickets.md)** (ACCEPTED, 2027-01-01; not built yet). A6-5: a move into a state that needs approval also requires an approved request.

> **Invariants source.** The project description defines no invariants, so the invariant check is **incomplete** against the project. Checked against ADR-001 I1–I9. A6 touches I1 (the tenant wall, through `policycheck`), I5 (one evaluator) and I8 (configuration over code).

## In plain words

- **Problem:** to let a requester reopen or cancel their own ticket today, you have to give them `write`. `write` lets them take *any* status change and edit every field that has no mask.
- **Decision:** access rules gain one more kind, `transition`. It says "these people may move a record into these states, from these states". It is written in the same access document, checked by the same checker and evaluated by the same code as every other rule. It only *adds* a permission and never takes one away.
- **Where it is used:** only by the state-only route `POST …/transitions` from [[ADR-007-A2-requester-widget-v2]]. It never authorises a field edit or a `PATCH`.

## Decision

| # | Rule |
|---|---|
| **A6-1** | **A new op, `transition`.** An ACL rule may have `op: transition` together with a non-empty `to` list of target state keys. Its `where` (usually `state in [...]`) is the "from" side, evaluated on the row **before** the change. Its `who` is the existing `authz.Subject`, including `requester`, which matches the stored `records.requester_id`. |
| **A6-2** | **The target state is an input to the decision, never part of the op string (TA-C2).** The decision runs through the same `Allows` / `planRow` path (`internal/authz/acl.go:159`), extended to take the requested target state, written here as `Allows(pol, p, OpTransition, row, to)`; the exact signature is the implementer's. It must not be confused with the state model's `AllowsTransition` edge check, which stays as it is. `plan(pol, p, op)` selects `transition` rules by the op as it does today, and the `to` filter is applied when deciding, against the requested target. `ValidOp` (`acl.go:49`) accepts `transition`. Callers that pass `read`, `write` or `internal` never see `transition` rules. |
| **A6-3** | **`policycheck` (the same checker, the same fail-closed voiding).** A rule is voided, and the policy fails closed as today, when: it has `to` but its op is not `transition`; it is `transition` with a missing or empty `to`; a `to` entry is not a state of the entity's published state model; or its `who` names a group or user outside the tenant. The ADR-010-A1 size caps count `to` entries. |
| **A6-4** | **Allow-only.** A matching `transition` rule adds one way to change `state` along the requested edge. It never removes a right a `write` holder has. ADR-010 still has no deny rules. |
| **A6-5** | **What it grants.** It grants only `state` changing along an edge, through `POST …/transitions` (ADR-007-A2), which is authorised when `read(before) ∧ edge published ∧ (write(before) ∧ write(after) ∨ transition-match(before, to))`. A `transition` match never satisfies `write`. `patchRecord`, list, read and mask checks ignore `transition` rules. |
| **A6-6** | **Go only, no SQL form (TA-3, TA-C2).** `CompileRead` never renders `transition` rules, and no list query filters by them. The P3-32 Go/SQL agreement fuzz excludes `OpTransition` **on purpose**, and the rule in `internal/authz/acl.go` that "every case is handled in both renderings" is amended to say "every case of `read`, `write` and `internal`". A list of "records I may move to X" is out of scope. |
| **A6-7** | **Who the requester is.** `requester` is matched against the before-row's stored `requester_id`, never against a value in the request. The route changes `state` only, so a caller cannot set `requester_id` and claim an edge in the same write. |

## Example

```json
{ "op": "transition", "to": ["in_progress"],
  "where": { "state": { "in": ["resolved"] } },
  "who": { "requester": true } }
```

A requester may reopen their own resolved ticket. They may not resolve it, cancel it from another state, or edit any field.

## Tests (required in the plan; with ADR-007-A2's list)

1. `policycheck` voids each of these: `to` without `transition`, `transition` without `to`, a `to` state that does not exist, and a group id from another tenant. Each policy fails closed.
2. `Allows(…, OpTransition, row, to)` is true only when the `where` matches the before row, `to` is in the list, and the `who` matches. A `to` outside the list → false.
3. `plan` for `read`, `write` and `internal` returns the same compiled policy with or without `transition` rules present (no leak into other ops).
4. `CompileRead` output is byte-identical with or without `transition` rules. The P3-32 fuzz passes with `OpTransition` excluded.
5. Allow-only: adding a `transition` rule never turns an allowed `write` decision into a denial.

## Competitive Gate (ADR-008)

**Result:** N/A. An access-rule kind that lets ADR-007-A2 express "the requester may reopen" without granting `write`. It moves no product axis by itself: ADR-007-A2 carries the gate for the feature. Parity: I1 and I5 are strengthened, because there is one checker and one evaluator and malformed rules fail closed.

## Options rejected

| Option | Why not |
|---|---|
| `who` on the state model (RFC-033 rev 0) | A second authorisation document with its own publish flow. It skips `policycheck` and `plan`. |
| The target state in the op string (`transition:in_progress`) | It multiplies ops, and `ValidOp` and the size caps would have to parse strings. The target belongs to the decision input. |
| A SQL form for `transition` | No list needs it, and it would widen the Go/SQL agreement surface for no use. |
| Restricting `write` holders by `transition` rules | That is a deny rule, which ADR-010 does not have. |

## Residuals

None new. A wrong `transition` rule is a tenant admin's own misconfiguration inside one tenant. It is bounded by A6-5: only `state` changes, along a published edge.
