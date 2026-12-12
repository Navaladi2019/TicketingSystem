---
type: rfc
id: RFC-041
title: "A field allow-list on write policies (ADR-010-A7)"
status: rev 1 (final, after round-1 critique)
date: 2026-12-12
issue: TICK-1546
author: Solution Architect
---

# RFC-041: a field allow-list on write policies

Rev 1. The normative decision table is the amendment itself,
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

## Round-1 answers (rev 1)

1. **Union vs per-policy:** union kept (TA confirmed). But coverage is now
   checked **per side**, pairing with the row check (TA-1, blocking): the
   after row's admitting policies must cover each written field, and on an
   update so must the before row's.
2. **Placement:** confirmed. Pinned before `checkCreate` and reference
   resolution (Security Q1). The create check uses the caller's map before
   `ApplyDefaults` (TA-4).
3. **Reconcile ownership:** `published_by IS NULL` is not enough (`acltest`
   leaves it NULL). Ownership is the exact `acl_policy` publish audit entry
   with source and actor system `onboarding` (Security Q2). Guards TA-6a-c
   added.
4. **`priority`:** service desk and admins only. No objection.

Rev 0 is kept under `rev-0/`; the critiques under `../critique/`.
