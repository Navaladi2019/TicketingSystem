# Record ACL (S10 P3-31)

Scope: TICK-616. PLAN-003 S10 contract with amendment A1 (D-3-26); ADR-001
I5 (one authorization layer, inside the query). Code: `internal/authz`
(`acl.go`: model, `Allows`, `CompileRead`; `aclstore.go`: `PolicyStore`,
`SharesFor`, `ACL`). Tables: `acl_versions`, `record_shares`
([acl-tables.md](../data/acl-tables.md)).

An entity type's published ACL is a `Policy`. This section describes the S10
format-1 `Rule`s, which are still accepted and converted on read; the
format-2 document (ADR-010) is described in the next section. Rules are
allow-only and OR
together. A rule admits a principal for an op (`read`, `write`) when its
`Who` names the principal (any of: one of its `Groups`, one of its `Users`,
the record's `Requester`, its `Assignee`, a `Shared` row) and every `Where`
condition holds. Conditions use the fixed columns only (`state`,
`requester_id`, `assignee_id`, `assignment_group_id`) with `eq` (one value)
or `in`, against literals or the caller (`self`, `my_groups`). **Fail
closed:** no published version, an empty policy, a rule with any malformed
condition, and an empty value set all match nothing. Since TICK-629 the database
refuses a stored policy outside the contract's shape at insert
(`acl_versions_rules_check`, `acl_versions_masks_check`;
[`docs/data/acl-versions-shape-check.md`](../data/acl-versions-shape-check.md)),
so the fail-closed handling of a malformed rule is defence in depth.

## One decision, two renderings

`Allows` (one record, Go) and `CompileRead` (a SQL predicate) must agree for
every policy, principal and row; P3-32 fuzzes it. Since TICK-937 (ADR-010 D5,
D6) both start from the format-2 planner in `plan.go`, so the agreement is
structural. `Policy.Document` is the decoded `acl_versions.rules`: a format-2
document, or a format-1 rule list converted on read (`convert.go`, D12).

```mermaid
flowchart LR
    P[Policy.Document + Principal + op] --> PL["plan()<br/>per policy granting op:<br/>expand refs, check caps,<br/>fold member_of, self, my_groups,<br/>shared with no caller id"]
    PL -->|err| V["voided: grants nothing,<br/>authz_policy_invalid_total"]
    PL -->|tree| T[folded tree:<br/>all, any, not over cmp, shared<br/>depends only on the row]
    T --> G["eval(Row)<br/>Go: Allows"]
    T --> S["sql(compiler)<br/>SQL: CompileRead, ReadBranches"]
```

- **Two-valued leaves (D5a).** A `cmp` is "column is not NULL and is in the
  set" (`state` is NOT NULL), a share is the pair-matched `EXISTS` below.
  No term is ever NULL, so `NOT` is plain negation on both sides: `not`
  over a NULL column is true. A missing caller id or an empty resolved set
  makes a leaf false; `shared` is false for a caller with no id, even with
  groups. An empty `any` (a format-1 rule with `who: {}`) is false.
- **Invalid voids the policy (D5b).** An unresolved or ambiguous `ref`, a
  cycle, more than 8 levels or 128 leaves after expansion, an unavailable
  kind, an `under` leaf with no set S bound for the caller (`under_unresolved`,
  [access-under-leaf.md](access-under-leaf.md)) or a node that does not decode gives the policy
  an error. Every rendering skips it, so it grants nothing and is never a
  boolean under `not`; each evaluation logs it and adds one to
  `authz_policy_invalid_total{entity_type}` (registered by `nava-core` and
  `nava-worker`).
- **Order does not matter (D1).** Access is the OR of the granting policies;
  `Allows` reports the first one in declared order, and the value of each
  named condition it reaches (`TraceStep`, for the explainer).
- **Branches (D6).** `ReadBranches` splits on the OR across policies, a
  top-level `any`, and a top-level `all` with exactly one `any` child (a
  converted rule's subjects). Above SP-2's total-branch threshold of 16
  (`ReadBranchThreshold`, `docs/data/acl-format2-caps.md` item 3) it returns no
  branch, the list uses `CompileRead`'s OR form, and
  `authz_read_branches_fallback_total{entity_type}` counts it. The threshold
  is checked before any SQL is rendered. `ReadBranchBound(document)` is the
  most branches a document can give any caller (folding included); the D6
  check at planning compares it with the threshold (TICK-938).

```mermaid
flowchart LR
    P["plan (one per call)"] --> Q{"a policy<br/>folds to true?"}
    Q -- yes --> T["[true]"]
    Q -- no --> C{"total disjuncts<br/>&gt; 16?"}
    C -- no --> B["branches, each AND NOT the ones before"]
    C -- yes --> F["no branch: CompileRead OR form<br/>+1 authz_read_branches_fallback_total"]
```

## The outside user's floor (ADR-017 D8, ADR-017-E4 E4-1)

A principal of kind `external` never sees more than the floor, whatever the
tenant's rules say. `floor` in `internal/authz/plan.go` picks it from the
sign-in method:

| `identity.Principal.ExternalMethod` | Floor |
| --- | --- |
| `email`, `oidc` (a customer) | `requester_id = me` |
| `guest`, empty, anything else | `requester_id = me AND created_by = me` |

```mermaid
flowchart LR
    M["ExternalMethod"] -->|"email, oidc"| C["requester_id = me"]
    M -->|"anything else"| G["requester_id = me<br/>AND created_by = me"]
    C --> U["floor: one unit"]
    G --> U
    U --> L["list: floor AND (rule 1 OR rule 2 ...)"]
```

- **One unit.** The floor's tree is marked `isFloor`, so `oneBranch` never
  takes its two conditions apart. Taken apart, `created_by = me` would land
  among the rules, and a guest would list a ticket they did not raise. A rule
  with no condition makes the list the floor alone.
- **A missing method is a guest's.** A place that forgets to set it shows
  less, never more. A ticket with no `created_by` is no guest's.
- **Rules cannot name `created_by`.** `planCond` and the policy check refuse
  it; only the floor reads `Row.CreatedBy`.
- **Without a session** (a workflow step's policy test, the explainer),
  `PrincipalOf` reads the method from `external_identity`, whatever the
  identity's state. No identity, or identities with different methods, leave it
  empty; a failed read is an error.

## Write fields (ADR-010-A7)

A policy with `write` may carry `fields`, the top-level properties it lets its
subject write; with none it grants every property. It only ever grants:
adding a policy never turns an allowed write into a refusal. Code:
`internal/authz/writefields.go`.

```mermaid
flowchart TD
    A["CanWrite(before row, after row, written fields)"] --> B{"each row admitted<br/>by some write policy?"}
    B -- no --> F["ErrForbidden, 403"]
    B -- yes --> C{"each written field: on each row,<br/>some policy admitting that row<br/>lists it or has no fields?"}
    C -- no --> N["*ErrFieldNotWritable, 422<br/>names the uncovered fields"]
    C -- yes --> OK[allowed]
```

- **Written fields are the caller's.** The pipeline takes them from the
  caller's data: every key sent on a create, before the defaults, and on an
  update every key of the patch whose value differs from the stored one. A
  default or any other server-made change is not a written field.
- **Rows first.** The 403 comes before the 422, so a caller with no write on a
  record learns nothing from the field check.
- **Transitions.** Moving a record through `write` (`CanTransition`'s write arm)
  writes the state property, so a policy whose `fields` omits it does not move
  a record. A `transition` rule has no `fields` and is unaffected.
- **Screens.** `GET .../capabilities` `writable` is `authz.WritableFields`: the
  masks' answer, cut to what the caller's `write` policies that can hold list.
- Field masks stay a separate, earlier check, and both must pass.

## Shares are pair-matched (AR-S10-01)

A share matches on `(principal_kind, principal_id)`, never the id alone: a
`user` share for the caller's id, or a `group` share for one of the caller's
groups. `SharesFor` loads `Row.SharedWith` that way and `CompileRead` emits
the same predicate, so a `user` share that carries a group's UUID admits no
member of that group.

## Where it runs

```mermaid
sequenceDiagram
    participant H as records handler
    participant A as authz.ACL
    participant W as pipeline.Write
    H->>H: load record (missing = 404)
    H->>A: CanRead(tx, p, entity, RowOf(rec))
    A-->>H: ErrNotVisible = the same 404, before If-Match (no 428 or 412)
    H->>W: Write(cmd)
    W->>A: update: CanRead again (unreadable = ErrNotFound)
    W->>W: patch, defaults, validate, state model, split
    W->>A: CanWrite(tx, p, entity, before row, after row, written fields)
    A-->>W: ErrForbidden = 403 forbidden, nothing written
```

`ACL` reads the newest `acl_versions` row of the type in the caller's
transaction (`PolicyStore`, tenant from `tenancy.TenantOf`) and refuses a
principal of any other tenant before reading it. The pipeline skips
`CanWrite` and the read check only for the system sources `rule`, `workflow`,
`function` and `system`; `user`, `ai` and any other source are authorized as
their principal.

## Tests

`internal/authz/acl_test.go` (every subject kind, condition op and caller
reference, rule OR, condition AND, malformed rules); `arch_test.go` (the
interim authorizer can never return); `internal/records/pipeline/acl_integration_test.go`
(real PostgreSQL: `CompileRead` returns exactly the rows `Allows` admits,
pair-matched shares, write scope); `internal/server/records_acl_integration_test.go`
(the byte-identical 404 on GET, PATCH and history; 403 on a scope move; no
ACL denies). Fixtures publish an allow-all test ACL with
`internal/authz/acltest` (through the audited publish path, since P3-35).

Field masks (P3-33) are in [record-field-masks.md](record-field-masks.md).

## Admin routes, the explainer and the default ACL (P3-35, TICK-620)

All three routes are tenant-admin only (`RequireTenantAdminTx`, first, in the
route's own transaction) and see their own tenant only. Code:
`internal/server/access.go`, `internal/authz/{policycheck,publish,explain}.go`,
`internal/onboard/acl.go`.

| Route | Answer |
| --- | --- |
| `GET /api/v1/entity-types/{key}/access` | `200 {version, rules, masks, published_by, published_at}` with `ETag: W/"<version>"`; `404` when the key is unknown, another tenant's, or has no published version (one body). |
| `PUT /api/v1/entity-types/{key}/access` | Version N+1 from `{rules, masks?}`. `If-Match` missing or `*` is `428 if_match_required`, stale is `412 version_conflict` with the current `ETag`; the first publish is `W/"0"`. A body that is not a JSON object is `400 validation_failed` (the validator); an object that breaks the policy rules is `422 invalid_access_policy` with pointers. |
| `GET /api/v1/access/explain?entity&record&user` | `200 {decision, rule_id, acl_version, masked_fields}`. |

**Order of the PUT checks:** admin (403), entity type (404), `If-Match` (428,
412), body (422), write. A refused request writes no version and no audit row.

**What the publish validation refuses (422, `errors[].pointer` and `rule`).**
`ParsePolicy` first applies the shape rules of the database CHECK
([acl-versions-shape-check.md](../data/acl-versions-shape-check.md)) on the
decoded JSON tree, so a user never sees a raw constraint error and a stored
row can never fail the strict decoder (a 500-vs-404 existence signal). Then:
rule ids are unique; a mask field is a top-level property of the type's
current schema; a mask's `read` and `write` set none of `requester`,
`assignee`, `shared` (A2); a mask's `write` names no group or user its `read`
does not (R3, so a write-without-read mask is no uniqueness oracle). Last, the
**tenant-scope check** (`authz.NotInTenant`): every group and user id in a
subject, in a mask and in the uuid values of a condition (`requester_id` and
`assignee_id` are users, `assignment_group_id` a group) is looked up with
`WHERE tenant_id = <the transaction's tenant>`. A foreign id and an id that
does not exist give the same `not_in_tenant` error, and the response never
repeats a value of the request.

**Audit.** `acl_versions` has the `audit_commit_check` trigger
(`20261109120000_acl_versions_audit_commit_check.sql`; `attached: true` in
`db/audited-tables.yaml`). `PolicyStore.Publish` is the one writer: it takes the
entity type's row lock (publishes of a type serialize), checks the version,
inserts, and appends one `config` / `publish` entry in the same transaction,
under the subject type `acl_policy` keyed by the entity definition id (A3; the
entity type's own entries stay `entity_definition`). Its versions are ACL
versions, the content hash covers the canonical rules and masks, the diff is
against the previous version. A type and its first ACL can be written in one
transaction (the two subjects never share a key). A bare
insert fails at COMMIT with `audit_missing` (`TestP335ACLPublishWithoutAnAuditEntryIsRefused`).

**The explainer** decides with the same `Allows` a read uses, for the target
user's live groups (read in the transaction), so it cannot disagree with the
enforcement. `masked_fields` is the target's masked fields **that the asking
admin can read**: a field the admin cannot read is never listed. A record or
user of another tenant, an unknown one, a malformed id and a wrong entity are
the same 404. `acl_version` is 0 and `decision` is `deny` when no version is
published. The admin's own read access to the record is not checked: a tenant
admin can publish an ACL granting itself read, so the check would protect
nothing (the explainer returns only the decision, rule id and field names).
The explainer answers allow or deny for any record in the tenant, including
records the admin's own read rule would hide; only the fields the admin cannot
read are withheld.

**The default incident ACL v1** (`onboard.DefaultIncidentRules`): the tenant's
admins group reads and writes everything; the `service-desk` group reads and
writes the incidents whose `assignment_group_id` is one of the caller's
groups; a requester reads its own incidents in every state and reads and
writes them while `state` is `new` (`default-requester-new`, A3), and then only
`short_description` and `description` (ADR-010-A7): the admins and the service
desk set the assignee, team and priority. An
unassigned incident is triaged by the admins group: M1 has no null condition.
No masks. On a create by a user or an AI that leaves the requester out, the
pipeline sets `requester_id` to the caller before the write check (A4), so a
requester can raise an incident under `default-requester-new`; a system source
gets no default. Onboarding publishes it
for the seeded `incident` type after the admins group is recorded and before
the tenant is activated, through `authz.PolicyStore.PublishIfNone`, so a retry
publishes nothing twice. A tenant with no `service-desk` group gets no
service-desk rule (a rule naming no group matches no one) until an admin
publishes a newer version. `request` and `change` get no ACL and fail closed
until an admin publishes one. The backfill for tenants that already exist is
`nava-onboard reconcile-default-acl <tenant-id>...` (idempotent; the stack seed
runs it). It also adds `fields` to `default-requester-new` in a default that
onboarding itself published and nobody replaced (`PolicyStore.LimitWriteFields`,
proved by the exact `config`/`publish` audit entry, as a NULL `published_by` is
ambiguous); any other version is left alone. See [the operator guide](../operator/onboarding.md).

**Tenant scope of the explainer and the compiler.** The compiler never emits
an id it did not get from the tenant's own policy row, and the publish route
refuses every id outside the tenant (and every tombstoned group or user of it,
with the same 422 as an unknown id), so a stored policy names only its own
tenant's groups and users.

## The dry run (ADR-012-A1 A1-9, TICK-1421)

`POST /api/v1/entity-types/{key}/access:evaluate` says what publishing a draft
would do. It writes nothing and reads no record, share or comment.

```mermaid
flowchart LR
  D[draft document, masks] --> C[the publish route's checks]
  C -- any problem --> P[200 problems, no counts]
  C -- none --> K[ClassifyDraft: the two-person gate's classifier]
  C -- none --> S[membership sets from principals and group_members]
  S --> F[fold the planner once per set, for the published version and the draft]
  K --> R[200 classification and impact]
  F --> R
```

- **Who is counted:** the tenant's users (`kind = 'user'`, not tombstoned),
  disabled users included. Integrations are left out, also when a policy names
  one.
- **Sets (`internal/authz/impact.go`).** Users are grouped by their direct
  memberships projected onto the groups either version names, the predicate
  `principalSQL` uses; a user either version names is folded alone. A user who is
  in some other group is told apart from one in none only when a `my_groups`
  leaf needs it.
- **All, conditional, none.** What the planner folds to true, to a tree, or
  drops. The plan is a probe plan, so `under` is always conditional: the
  user's units are not looked up.
- **Masks** include the computed category masks (ADR-015 D7).
- **Above 256 sets** (`DefaultImpactSets`) each named group is folded as if it
  were the user's only one, and the answer says `approximate`.
- **One at a time (AR-TICK-1421-01).** Each tenant has one dry-run slot per
  replica (`dryRunSlots`, in memory), taken after the admin check and released
  however the call ends. A second call meanwhile is 429 `rate_limited`, with
  `Retry-After: 1`. One tenant can still keep about one core busy per replica:
  see the [accepted risk](../security/accepted-risks.md).
- **The fold runs after the transaction**, so a counting call holds no pool
  connection, and it stops when the request is cancelled.
- **No Idempotency-Key:** the route is registered with
  `idempotency.Middleware.PassReads`.
  `TestEvaluateAccessReadsNoRecordAndWritesNothing` captures its statements.
