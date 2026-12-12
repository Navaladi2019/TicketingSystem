---
type: rfc
id: RFC-041
title: "A field allow-list on write policies (ADR-010-A7)"
status: rev 0 (framing)
date: 2026-12-12
issue: TICK-1546
author: Solution Architect
---

# RFC-041: a field allow-list on write policies

Rev 0. The normative decision table is the amendment itself,
`docs/adr/ADR-010-A7-write-field-allow-list.md`; this RFC records the framing
and the questions put to the critique, so the amendment stays short.

## Problem

Default incident ACL v1 (`internal/onboard/acl.go:75`) gives the requester
`write` on their own incident while it is `new`. A write grant covers every
field, so the requester can set `assignee`, `assignment_group` and `priority`
and skip triage (TICK-1546; INC0000015 on TICK-1400). `requester` and `state`
are already pinned by the before-and-after row check in `CanWrite`
(`internal/authz/aclstore.go:220-227`), but `/capabilities` still lists them.

The ACL format cannot say "this subject may write only these fields":

- masks match groups and users only, never the row-relative `requester`
  (`internal/authz/mask.go:14-26`), and a mask also hides the field on read;
- there are no deny rules (ADR-010 D1).

## Options

| Option | Summary | Verdict |
|---|---|---|
| A | `fields` allow-list on write policies, checked on the row | **Proposed** |
| B | Mask with a tenant-wide reader group, admins + service desk as writers | Rejected: no such group exists; keeping one complete is a sync burden, and a gap silently loses read |
| C | Deny rule | Rejected: breaks D1 |
| D | Hard-code requester fields in the pipeline | Rejected: I8 |

## Questions for the critique

1. **Union vs per-policy coverage** (A7-2). I chose union. Is there a case
   where union widens beyond what each policy alone intends?
2. **Placement** (A7-3). The field check runs with the row check, after the
   mask check and the create's illegal-transition check. Any answer that now
   depends on a stored value the caller cannot read?
3. **Reconcile ownership test** (A7-8): `published_by IS NULL` plus an audit
   entry with source `onboarding`. Is there another system publisher that
   leaves `published_by` NULL (AI drafting, ADR-012-A1, records an approver)?
4. **`priority`**: requester may not write it (service desk only), as the
   Security reviewer recommended.
