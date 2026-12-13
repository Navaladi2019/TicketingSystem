# Format-2 access document

ADR-010 (D2, D3, D11, D12), PLAN-011 contract C2, TICK-936 P11-04.

`acl_versions.rules` holds either S10's format-1 array of rules or a format-2
document. `authz.Decode` reads both kinds and always returns a format-2
`authz.Document`:

```json
{"format": 2,
 "conditions": [{"name": "is_requester", "expr": {"cmp": {"column": "requester_id", "op": "eq", "caller": "self"}}}],
 "policies":   [{"name": "requesters", "ops": ["read"], "when": {"any": [{"ref": "is_requester"}, {"shared": true}]}}]}
```

A policy may grant `transition` instead (ADR-010-A6, TICK-1404). It lets its
subject move a matching record into one of the states of its `to` list, and
grants nothing else:

```json
{"name": "reopen", "ops": ["transition"], "to": ["in_progress"],
 "when": {"all": [{"ref": "is_requester"}, {"cmp": {"column": "state", "op": "in", "values": ["resolved"]}}]}}
```

- `transition` is the policy's only op and needs a non-empty `to`; no other
  policy has one. The publish check, `acl_versions_rules_check` and the planner
  (which voids the policy) all refuse a malformed pair. The route and onboarding
  also refuse a `to` state the entity type does not have (`unknown_state`).
- `to` entries count as leaves in the 128-leaf caps.
- `authz.AllowsTo(pol, p, row, to)` decides it, on the row before the change.
  There is no SQL form: `CompileOp(transition)` is `false`, and `Allows` denies
  the op because it has no target.

A policy that grants `write` may list the fields it lets its subject write
(ADR-010-A7, TICK-1550). With no `fields` it grants every field:

```json
{"name": "own_new", "ops": ["read", "write"], "fields": ["short_description", "description"],
 "when": {"all": [{"ref": "is_requester"}, {"cmp": {"column": "state", "op": "eq", "values": ["new"]}}]}}
```

- Only a policy with `write` has it; it is not empty and repeats no name. The
  publish check, `acl_versions_rules_check` and the planner (which voids the
  policy) all refuse a malformed list. The route and onboarding also refuse a
  name that is not a top-level schema property (`field`).
- `fields` is never part of the row check, of a read or of SQL: `Allows` and
  `CompileOp` answer the same with and without it. What it does to a write is in
  [record-acl.md](record-acl.md#write-fields-adr-010-a7).
- A binary from before TICK-1550 cannot read a stored document that has
  `fields` and fails closed on it, so upgrade every `nava-core` before running
  `reconcile-default-acl`.

Masks are not part of the document. They stay in their own column, unchanged.

```mermaid
flowchart LR
  raw["acl_versions.rules<br/>or a PUT body"] --> D{first byte}
  D -- "[" --> F1["format-1 checks<br/>(today's publish checks)"] --> C["ConvertFormat1"]
  D -- "{" --> F2["format-2 grammar checks"]
  C --> Doc["authz.Document"]
  F2 --> Doc
  F1 -. problems .-> E["*DecodeError<br/>{pointer, code} list"]
  F2 -. problems .-> E
  Doc --> P["planner (TICK-937)"]
  Doc --> R["publish route checks (TICK-939)"]
```

## What Decode checks

`Decode` checks only the grammar:

- the document's shape;
- whether each node has exactly one D3 key;
- names match `^[a-z][a-z0-9_]{0,62}$`, unique within conditions and unique within policies;
- `all` and `any` have 1 to 16 children;
- a `cmp` node follows today's `Cond` rules;
- no JSON object repeats a key (`encoding/json` and `jsonb` would both keep only the last copy).

Each problem is a JSON pointer into the document plus a code from C1. The
codes are declared in `internal/authz/document.go`. The publish route prefixes
each pointer with `/rules`.

These checks belong to the publish route (TICK-939) and the database CHECK
(TICK-940), not to `Decode`:

- every `ref` resolves, and no `ref` forms a cycle;
- depth and leaf caps;
- foreign ids, the org units of `under {"of": [ids]}` included (TICK-950);
- the byte limit.

Both extend the shared fixture `internal/authz/testdata/format2_invalid.json`.
Cases marked `go_only` (duplicate keys) cannot reach the CHECK.

## Format-1 conversion (D12)

Each rule becomes a policy with the same `ops` and this `when`:

```
all[ any[member_of(groups, users)?, cmp(requester_id eq self)?, cmp(assignee_id eq self)?, shared?], cmp(where[0]), ... ]
```

The planner folds the tree, so `Decode` does not simplify it. If a rule id is
not a valid name, the policy gets a derived name and keeps the original id in
`legacy_id` for the explainer. For example, `default-admins` becomes
`default_admins`. Stored rows are immutable, so the same row always gets the
same names. A rule with no subject converts to an empty `any`, which grants
nothing, as it does today. The golden files are in
`internal/authz/testdata/format1/`.

The converter stays for as long as any stored format-1 row exists
(`docs/delivery/plan-adr-010.md` §Migration).

## Node registry (D11)

`authz.Kinds()` lists every node kind with `SQLSafe` and `Available`. Since
S31 (TICK-950) every kind is both; `under` renders through set S
([access-under-leaf.md](access-under-leaf.md)). `TestRegistryKindsAreRendered`
fails when a kind that is SQLSafe and Available is missing a SQL rendering, a
Go rendering or agreement-generator coverage. Since TICK-942 there is no
allowed gap (`pendingRenderings` is empty, TODO-S30-01 fixed): the format-2
I5 generator builds every available kind, and
`TestI5Format2GeneratorCoversTheRiskyShapes` fails if it stops.
