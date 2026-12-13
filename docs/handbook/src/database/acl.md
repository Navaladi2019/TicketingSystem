---
title: "Access control and masks"
section: database
status: delivered
tables: [acl_versions, record_shares]
adrs: [ADR-001, ADR-010, ADR-010-A1, ADR-010-A2, ADR-010-A6, ADR-010-A7]
stories: [S10, S30, S31, S12, S50]
sources: [docs/data/acl-tables.md, docs/data/acl-versions-shape-check.md, db/migrations/20261119100000_acl_rules_valid_format2.sql, db/migrations/20261119100100_acl_versions_bytes_validate.sql, db/migrations/20261121000100_acl_tenant_ids_org_units.sql, db/migrations/20261121161036_acl2_under_sets_cap.sql, db/migrations/20261201120300_acl_op_internal.sql, db/migrations/20261210130200_acl_op_transition.sql, internal/onboard/acl.go, db/grants.yaml, db/migrations/20261213080000_acl_policy_fields.sql, docs/data/acl-format2-checks.md]
tests: [TestTICK940Format2Fixtures, TestTICK940Caps, TestTICK940ForeignIDs, TestTICK940ByteCeilings, TestTICK940WorkerCannotPublish, TestTICK940MigrationOverFormat1Rows, TestTICK1059UnderSetsCap, TestTick902ACLOpInternal, TestInternalOpValidation, TestTick1404ACLOpTransition, TestTick1550ACLPolicyFields, TestTick1550ACLPolicyFieldsDownAndUp]
---

Authorization runs inside the query (ADR-001 I5), from two insert-only
tables:

- **`acl_versions`**: one immutable row per published ACL version of an
  entity type. `rules` and `masks` are JSON documents, each checked by a
  `CHECK` that calls the `acl_*_valid` functions. **There is no mask table.**
  Field masks are the `masks` document of the ACL version, read together with
  its rules.
- **`record_shares`**: per-record shares to a principal or a group. Each of
  the two typed columns has its own foreign key, so a share cannot name a
  principal or group that does not exist.

Neither table is updated or deleted; a new ACL is a new version. Publishing
an ACL is audited under its own subject type, `acl_policy`.

## What the database checks on an `acl_versions` insert (S30, S31)

Since S30 (TICK-940, ADR-010 D4 and ADR-010-A1) `rules` holds either an S10
format-1 array or a format-2 document (`{"format": 2, "conditions": [...],
"policies": [...]}`). Every new version is stored as format 2; format-1 rows
already stored stay as they are and are converted when read. The database
repeats the route's checks, so a row that bypasses the route still cannot
store a broken or oversized document:

| Check | Object | Refuses |
|---|---|---|
| Byte ceiling on `rules` | `acl_versions_bytes_rules_check`: `NOT (rules ? 'format') OR octet_length(rules::text) <= 131072` | a format-2 `rules` over 128 KiB |
| Byte ceiling on `masks` | `acl_versions_bytes_masks_check`: `octet_length(masks::text) <= 131072` | `masks` over 128 KiB |
| Format-2 grammar and caps | `acl_versions_rules_check`, through the `acl2_*` functions | unknown node kinds, bad names, unresolved refs, cycles, depth over 8, more than 16 children, 64 policies or 128 leaves; since S31, more than 4 distinct `under` start sets in one policy, refs expanded (`under_sets_exceeded`, TICK-1059) |
| Ids belong to the tenant | trigger `acl_versions_tenant_ids` (`AFTER INSERT`, `SECURITY INVOKER`) | a group or user id that is not the row's tenant's, or (since S31, TICK-947) an `under` id that is not a **live** org unit of the row's tenant |

The two `bytes_` constraints are named so that PostgreSQL, which runs
`CHECK`s in name order, refuses an oversized row before any walk of it.
They were added `NOT VALID` and validated in a separate migration. The
128 KiB ceiling is the top of the operator setting
[`NAVA_ACL_MAX_DOCUMENT_BYTES`](../operations/acl-document-limit.md); the
route enforces the configured (lower or equal) limit first. A refusal
carries a JSON `DETAIL` with the column, code and pointer, which the route
maps to the same 422 it would have given itself.

**Only `nava_app` inserts into `acl_versions`** (ADR-010-A1 A1-3). It is the
only role in the `acl_versions_insert` policy and with `INSERT` on the table
and `EXECUTE` on the check functions. `nava_worker` reads versions but cannot
publish one. See [Roles and grants](roles-and-grants.md).

## The op `internal` (S12)

On the S12 story branch (`TICK-338/comments-notes-links`, not yet on `main`)
a rule may grant a third op beside `read` and `write`: **`internal`**. It lets
the rule's subject read and add **work notes** (internal comments, see
[Comments, work notes and links](comments-links.md)) on the records the rule
matches (S12 D-3-22, PLAN-003 D-3-30). No rule grants it unless it names it,
so by default nobody sees work notes: fail closed. Masks never involve it.

Migration `20261201120300` widens the ops list in the two check functions,
`acl_rules_valid` (format 1) and `acl2_problem` (format 2), exactly as
`authz.ValidOp` does in Go. Any other op is still refused at the same pointer
with the same code. Only the function bodies change; the `CHECK` keeps its
name and its validated state, because accepting one more value cannot fail a
stored row.

**The default incident ACL** (`onboard.DefaultIncidentRules`) grants
`internal` to the `default-admins` rule and the `default-service-desk` rule
(the incidents assigned to one of the agent's groups), never to a requester
rule. A requester therefore sees public comments on their own ticket and can
reply, but never sees a work note.

**Tenants onboarded before S12 have no `internal` grant.** Their stored ACL
was published without it, and S12 does not migrate stored ACLs. Until a
tenant admin republishes the incident ACL with `internal` on the agents'
rules (`PUT /api/v1/entity-types/incident/access`), their agents get `403
forbidden` when adding a work note and see none. Nothing leaks in the
meantime: the gap fails closed. A fresh stack and every tenant onboarded
after S12 get the grant from the default ACL.

## The op `transition` (S50)

Delivered by [S50](../stories/s50.md). Migration
`20261210130200` changes the same two check functions to accept the op
[`transition`](../system/core-acl.md#the-op-transition-s50) with its `to` list
of target states. For a format-2 document they refuse a malformed pair with the
code and pointer the route uses, and count `to` entries as leaves. Only the function bodies change,
so the `CHECK` stays validated.

Whether a `to` state exists is checked by the route and by onboarding, not here:
a `CHECK` cannot read the type's definition.

## Write fields (ADR-010-A7)

Migration `20261213080000_acl_policy_fields` (TICK-1550) changes the same two
check functions, `acl_rules_valid` (format 1) and `acl2_problem` (format 2), to
accept a [`fields`](../system/core-acl.md#write-fields-adr-010-a7) list beside
`write`. They refuse, with the code and pointer the route uses:

| Problem | Code | Pointer |
|---|---|---|
| `fields` on a policy without `write` | `value` | `.../fields` |
| An empty list | `empty` | `.../fields` |
| A repeated name | `duplicate` | the second entry, `.../fields/<i>` |
| Not an array of strings | `type` | `.../fields` or the entry |

Only the function bodies change. No stored row could hold the key before, so
the `CHECK` stays validated. Whether a name is a top-level schema property is
checked by the route and by onboarding (`field`), not here: a `CHECK` cannot
read the type's definition. Run the down migration only while no stored ACL
has `fields`.

## Diagram

<!-- gen:er area=acl -->

## Tables

<!-- gen:tables area=acl -->
