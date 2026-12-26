---
type: adr-erratum
id: ADR-023-E1
title: "Erratum E1 to ADR-023-A1: changing what a connection does with its key needs the key again"
status: ACCEPTED
date: 2026-12-26
accepted: 2026-12-26 (Solution Architect verdict, TICK-1708, PR #1483)
issue: TICK-1708
rfc: "none (findings 1 to 3 of the security review of PR #1475)"
supersedes: none
amends: "[[ADR-023-A1-connections]] A1-2, A1-3, A1-4, A1-8, the PUT row of its API scenarios, and C8; RFC-051 D2, D3, D4, \"Refused header names\", §4 (Size), CI-C3 and CI-C11"
evidence: "docs/adr/ADR-023/E1/spikes/README.md; docs/adr/ADR-023/E1/critique/"
deciders: "Solution Architect (author); Security & Multi-Tenancy Reviewer (found the gaps); round 1 APPROVE, one addition, included); Technical Architect (round 1 APPROVE, three small points, included)"
---

# ADR-023 erratum E1: the key again for changed operations

**Status: ACCEPTED, 2026-12-26** by the Solution Architect, after the Technical Architect and the Security & Multi-Tenancy Reviewer approved, their points went in, and the comprehension check.

**What changes:** when an admin changes what an app's connection to an outside system does, and not only where it points, they must enter that system's key (its password or token) again.
**Why:** today's design asks for the key when an action is added, but not when an existing one is changed. So an admin who was never given the key could turn "read an issue" into "delete an issue", and our service would do it with the stored key.
**What you'll see when it's done:** an admin who changes "read" to "delete" without entering the key gets an error, and nothing is saved. Changing only a time limit still works without the key.
**Codes used below:**
- **[ADR-023-A1](ADR-023-A1-connections.md)** = the design of connections; **A1-*n*** and **C8** are its decisions and one of its risks. **[RFC-051](ADR-023/A1/rfc/RFC-051-connections.md)** = its proposal; **D*n*** are the matching decisions there, **CI-C*n*** its acceptance tests.
- **Connection** = one address, one key and a list of operations that an admin sets up for one app. **Operation** = one call that a connection allows, identified by its own short name, the **operation key**. That isn't the secret; "the key" alone always means the secret.
- **Path template** = the operation's path, such as `/issues/{id}`; `{id}` is a **placeholder** that the app fills. **Fixed header** = a header that the admin sets and that goes with every call. **Request type** = whether the call has a JSON body. **Repeat mode** = whether a call may be sent again (A1-6); in mode `keyed`, the **idempotency header** carries a value by which the outside system recognises a repeat.
- **Query name** = the name of a URL query parameter that the app may fill. **Base URL** = the connection's address; its path is the **base path**. **Deadline** = the time limit of one call. **Approver** = the second admin who must agree to a change under A1-9.
- **App** = a small program that a customer installs to extend our ticket product. **`Idempotency-Key`** = the header with which a client of our own API marks a repeated request; it isn't the operation's idempotency header.
- **`auth_scheme`**, **`auth_config`** = how the key is sent: `none`, `header` (with a header name and prefix) or `basic` (with a user name).
- **`Validate`**, **`NeedsCredential`**, **`BuildURL`** = functions of the Go package `internal/connection/spec` ([PR #1475](https://github.com/Navaladi2019/TicketingSystem/pull/1475), TICK-1708): they check a definition, decide whether the key is needed again, and build a call's address. **TICK-1709** = the task that builds the API on them. **TICK-706** = the design of the apps platform, app updates included. **Security review** = the review of PR #1475 in the comments of TICK-1708.

> **Invariants source.** The issue has no project, so no project description defines invariants and that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1 to I9: all hold, and no tenant can reach another's data through these gaps. E1-2 also protects I7 (nothing happens twice).

## Decision

### E1-1 · Which changes need the key again

This replaces the last sentence of A1-3 and extends A1-2. The key must come **in the same request**; otherwise `422 credential_required`, and nothing is written.

| Needs the key again | Stays free |
|---|---|
| A new base URL (A1-2, unchanged) | Removing an operation |
| An added operation; a new operation key counts as one | |
| A changed method, path template or request type | A changed repeat mode, idempotency header or deadline |
| An added query name | Removing a query name, or another order |
| Any change to fixed headers: added, removed, or another name or value | The order of operations |
| Any change to `auth_scheme` or `auth_config`, unless the new scheme is `none` | |

- **The idea:** the key is needed when a change could give the stored key a new use, a new form or a new place. A deadline or a repeat mode does none of these. The value of the idempotency header is a hash that we compute.
- **Compared as text.** Any difference counts, also one in upper and lower case. Leaving out a repeat mode or deadline stays free too.
- **Scheme `none` after the change,** whether newly chosen or already set: nothing needs the key, because there is none. Switching to `none` deletes the stored key in the same transaction. Going back to `header` or `basic` needs it. A request that sets `none` **and** sends a key is refused with 422, and nothing is written.
- **After an admin has cleared the key** (the API's `DELETE …/credential`), the scheme is still `header` or `basic`, and calls fail with `credential_needed`. The same table applies: a free change is saved, and the connection goes on waiting for a key.
- **An admin who doesn't know the key** can still enter another value. That replaces the stored key, so it is never put to the new use.
- **A1-9, the second admin's approval, is unchanged** and comes on top. It applies when the customer has switched on the two-person setting and the app may read or write tickets.

### E1-2 · Two more refused header names

`X-HTTP-Method` and `X-Method-Override` join `X-HTTP-Method-Override` on RFC-051's list "Refused header names". Some systems let these headers replace the method. An operation shown to the approver as `GET` could then delete. And because `GET` may be retried, a call that creates something could run twice.

**How names are compared:** in any case, and with `_` read as `-`, because many servers do the same.

### E1-3 · The text before the first `;`

**In every path segment, the text before the first `;` must be allowed as a segment itself:** not empty, not `.` and not `..`. This holds for values (else `invalid_parameter`, nothing sent) and for the fixed segments of a template. `BuildURL` checks it once more on the finished address. **A base path may not contain `;` at all:** we would send it as `%3B`, which can mean something else to the outside system.

| Value for `{id}` in `/issues/{id}/x` | Some servers read | Result |
|---|---|---|
| `..;` or `..;a=b` | `/x` | Refused |
| `.;`, `;` or `;a=b` | `/issues/x` | Refused |
| `a;b` | `/issues/a/x` | Allowed: the value stays in its place |

Tomcat, a common Java web server, drops everything from `;` to the next `/`, then merges `//` and resolves `..`. We send `;` as `%3B`, so it takes a proxy in between that decodes it. The security review found `..;`; a bare `;` also moves the call to another path.

### E1-4 · Two more limits (RFC-051 §4)

| Limit | Value | Why |
|---|---|---|
| Query names per operation | **50** | The check for duplicates compared each name with all earlier ones: 10,000 names took 1.3 s, 40,000 took 14.7 s (security review) |
| Length of a path template | **1,024 bytes** | Placeholders are compared in the same way: 9,909 of them in one template of 65 kB took about 1 s. **`BuildURL` repeats that on every call** |

- **A list or template over its limit is refused before anything in it is compared.** Duplicate query names are found with a map. `BuildURL` checks the template's length too, so a definition that never passed `Validate` can't slow it down.
- Like the other limits in §4, both are **proposals, not measured** against real systems. Raising one later breaks nothing.
- The API also checks the size of all operations (at most 65,536 bytes) before it calls `Validate` (TICK-1709).

## Tests

| # | Test | Where |
|---|---|---|
| 1 | `NeedsCredential`: one case per entry in E1-1, both columns. Also: `none` to `header` needs the key, `header` to `none` doesn't, also with a new base URL | TICK-1708, second PR |
| 2 | Each of the three method headers is refused, in any case and with `_`: as a fixed header, as the name in scheme `header`, and as the idempotency header | same |
| 3 | `..;`, `..;a=b`, `.;`, `;` and `;a=b` are refused as a value and as a fixed segment. `a;b` is accepted there. A base path with any `;` is refused. The fuzz test checks the rule on every built path | same |
| 4 | 51 query names, or a template of 1,025 bytes: refused, the template by `BuildURL` too. 50 names and 1,024 bytes: accepted. A list of 40,000 names gives one problem for the list and none for single names | same |

**API scenarios for `PUT /{connection_id}`** (TICK-1709; the first replaces "for a new address, operation or template"):

| Scenario | Result |
|---|---|
| One change from the left column of E1-1, without the key | 422 `credential_required`; nothing written, no version change |
| The same with the key | 200; the same `Idempotency-Key` again writes nothing more |
| One change from the right column, without the key | 200 |
| `header` to `none` | 200; the secret's row is gone |
| Scheme `none` together with a key, also for `POST /` | 422; nothing written, no secret stored |
| Another tenant's connection | 404, as for an unknown one; nothing written |

**CI-C11** tested only a new base URL, an added operation and a changed path template. It now covers the whole left column.

## Consequences

- **Nothing to migrate:** no connection exists, and nothing calls the package yet.
- **PR #1475 is merged** and follows the older rules. The second PR of TICK-1708 brings the code in line; TICK-1709 waits for it.
- **The error should say what needs the key.** The API's text for `credential_required` names the kinds of change in E1-1's left column.

## Risks

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **C8**, wider | An app update that changes an operation in one of these ways needs the key again, not only one that adds an operation. So does correcting a typing error in a fixed header | Technical Lead (as before) | TICK-706 designs app updates |
| **E1-R1** | A server may read yet another spelling as `..` or as nothing, such as two dots and a space, or full-width dots. The call would stay on the same host, but could reach another path there with the customer's key | Security & Multi-Tenancy Reviewer | A report of such a server. The fix is then to refuse that spelling, too |

## Rejected options

| Option | Why |
|---|---|
| Need the key for every change | An admin without the key couldn't even shorten a deadline or remove an operation, and removing makes things safer |
| Leave it to the second admin (A1-9) | That rule works only with the two-person setting on, and only for apps that can reach tickets |
| Allow "harmless" method changes, such as `DELETE` to `GET` | A second list to keep right, for a rare change |
| Refuse every `;` in a value | Some systems use it inside identifiers, and `a;b` stays in its place |
| Limit the number of placeholders instead of the length | It has to split a template of any length first. The length is checked in one step |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** N/A. It corrects a design that no user can reach yet.
