# Record field masks (S10 P3-33)

Scope: TICK-618. PLAN-003 S10 contract with amendments A1 (the mask write
check is a separate method beside `CanWrite`) and A2 (masks are
row-independent); ADR-001 I5 (masks apply on write and read). Code:
`internal/authz/mask.go` (`Readable`, `Writable`, `Shape`,
`CheckQueryFields`, `WrittenFields`, `CheckWriteFields`) and
`internal/authz/aclstore.go` (`ACL.CanWriteFields`, `ACL.Policy`,
`ACL.ReadMasks`). Rules are in [record-acl.md](record-acl.md).

A `Mask` names one top-level schema property. It is hidden from every
principal its `Read` subject does not name, and unwritable for every principal
its `Write` subject does not name. Several masks on one field must all admit
the principal.

## Row-independent (A2)

A mask subject matches on `Groups` and `Users` only. `Requester`, `Assignee`
and `Shared` in a mask never match, so the mask fails closed: it hides the
field from that requester, assignee or share holder too. P3-35's publish
route rejects them with `422 invalid_access_policy`. So one answer per caller
and field holds everywhere: a field you cannot read is a field you cannot
filter, sort, count or aggregate on (`CheckQueryFields`, called by P3-34
before any SQL runs, `400 masked_field`).

## Where it runs

```mermaid
flowchart TB
    subgraph Write["pipeline.Write (user / ai sources)"]
        M[merge patch] --> FW["CanWriteFields(stored payload, caller's data, patch)<br/>422 field_not_writable"]
        FW --> V[defaults, validate, state model]
        V --> RW["CanWrite(before row, after row, written fields)<br/>403 forbidden, or 422 for a field no write policy lists"]
        RW --> U[unique and group checks, then INSERT/UPDATE, audit, outbox]
    end
    subgraph Read["one shaping layer"]
        G[GET 200, create 201, PATCH 200] --> SH["authz.Shape(policy, p, data)<br/>+ state / assignment_group"]
        H[history before, after] --> SH2["authz.Shape, then changed[]"]
        AU[GET /audit/entries] --> RM["ACL.ReadMasks (nava_app)<br/>-> read.FieldMasks on the reader pool"]
    end
```

- **Write.** The caller's write is the data it sent on a create, and the
  stored payload with its patch merged on an update, both before defaults: a
  default the server applies is not the caller's write. A field whose
  presence or value differs is written. On an update, a key of the patch
  that the caller cannot **read** is written whatever its value (TICK-633
  B1), so a patch is no oracle: the stored value, a wrong guess and `null`
  get the same `422 field_not_writable`. "Unchanged is no write" holds only
  for fields the caller can read, so a client can send back the body it was
  given. The check is the first one on the caller's data: it runs right
  after the merge, before validation, the state model, `CanWrite` and the
  unique lookup, so no other error can depend on a masked field (a masked
  `state` never yields `illegal_transition`). Nothing is written (no record,
  audit or outbox row). The system sources skip it, as they skip
  `CanWrite`.
- **Read.** `Shape` returns a new map without the masked properties and never
  mutates its input. A masked fixed-column property also hides its top-level
  copy: `state` reads `""`, `assignment_group` is absent.
- **History.** `before` and `after` are shaped first and `changed[]` is
  computed from the shaped pair, so an entry that changed only masked fields
  is still listed, with an empty `changed[]`.
- **Audit timeline.** `audit.read` is not ACL-filtered, but each record
  entry's diff is masked for the reader's field masks exactly as secrets are
  (`{"redacted":"mask"}`, no salt). The masks are read on `nava_app`, where
  `acl_versions` is readable, and passed to the reader's masker
  (`read.FieldMasks`); the reader role gets no new grant. The audit export
  applies the same masks (TICK-1127).
- **The org unit (S31).** `org_unit_id` is in the audit payload and is no schema
  property, so no mask can name it. History never returns it. The audit list and
  export redact it when the property mapped to the requester is masked
  (`addOrgUnitMasks`, TICK-1119), and fail closed.

## Hidden category (ADR-015 D7, TICK-1463)

A user who may not read a type's category selector may not read or write any
category field, nor write the selector. No stored mask says so: the masks are
computed on read, from the type's **current** definition, and added to a copy
of the published policy (`internal/authz/category.go`). For each mask `m` on
the selector there is one mask per category field and one on the selector,
each with `Read` and `Write` both `m.Read`; masks on one field AND, so a real
mask on a category field still counts.

```mermaid
flowchart LR
  P[PolicyStore.Current<br/>published masks] --> C{p reads every field?}
  C -- yes --> U[policy as published]
  C -- no --> D[entitytypes.Store.Current<br/>selector + category fields]
  D -- read fails --> E[500, no data]
  D --> M[copy + computed masks]
  M --> R[reads, queries, CanWriteFields,<br/>UnreadableFields]
  P2[ReadMasks: acl_versions + key] --> D2[definition per masked type] --> A[audit list and export:<br/>Fields + Category]
  P3[ExplainAccess] --> CM[authz.CategoryMasks]
```

- **Where.** `ACL.policy` (every read, list check, `CanWriteFields` and
  `UnreadableFields`), `ACL.ReadMasks` and `ExplainAccess`
  (`authz.CategoryMasks`). Never in `PolicyStore.Current` or
  `PolicyStore.Newest`, so a GET then PUT of the access rules stores none.
  `ACL.Definitions` is the injected definition reader (`entitytypes` imports
  `authz`); without it, a check that needs one fails.
- **Audit log and export (amends ADR-004 R7).** `ReadMasks` returns a
  `ReadMask` per type: `Fields` as before, and `Category` (the selector and
  every category field) when the reader may not read the selector. A record
  entry whose diff has an op with a `path` or `from` at or under one of them,
  or on the whole document, is `{"redacted":"diff"}`, `diff_redacted` true, no
  salt (`read.FieldMasks.Whole`, `read.TouchesFields`).
- **Access rules.** A publish may mask a category field (`definitionNames`).
- **Sort.** A list sorts on fixed columns only and neither the selector nor a
  category field can be one, so a sort on one is `unsortable` for everyone.

## Unique values (PR #523 finding 1)

A `409 unique_violation` names the property only (`/data/<field>`), never
the id, number or ETag of the record that holds the value, which the caller
may not be able to read. That some record holds it is accepted under D-3-22.

## Tests

`internal/authz/mask_test.go` (groups and users, A2 row-dependent subjects
never match, masks AND, `Shape` does not mutate, `CheckQueryFields`,
`WrittenFields`); `internal/records/pipeline/authz_test.go` (the field check
sees only the caller's write, a refusal writes nothing, system sources skip
it); `internal/audit/read/fieldmask_test.go`; and, on real PostgreSQL,
`internal/server/records_masks_integration_test.go` (422 with nothing
written, the agent in `Write` can; GET, 201, PATCH 200, history and the audit
timeline hide a masked field and show it to an allowed caller; the 409 body).
The hidden category: `internal/authz/category_test.go`,
`internal/audit/read/hiddencategory_test.go` and
`internal/server/hidden_category_integration_test.go`.
