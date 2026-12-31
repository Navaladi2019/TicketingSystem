---
type: adr-amendment
id: ADR-012-A2
title: "Amendment A2 to ADR-012: naming an app always needs a second admin, and so does a key that lets an app reach records"
status: ACCEPTED
date: 2026-12-25
accepted: 2026-12-25 (Solution Architect verdict, TICK-703)
issue: TICK-703
rfc: RFC-048 rev 1 (docs/adr/ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md); D16 is Security's text, added by the CTO after rev 1
supersedes: none
amends: "[[ADR-012-A1-ai-drafted-access-two-person]] A1-6 (classifier), A1-8 (change request) and A1-12 (what the setting covers)"
evidence: "docs/adr/ADR-025/spikes/solution-architect/ and spikes/security/recheck/rfc048_d14_sound_test.go.txt; docs/adr/ADR-025/critique/security-recheck.md and cto-ruling-d16.md"
deciders: "Security & Multi-Tenancy Reviewer (wrote D16; confirmed D14); CTO (put D16 in; approved this text; ruled on A2-4, A2-5 and A2-8); Solution Architect (author)"
---

# ADR-012 amendment A2: two admins for an app that reaches records

**Status: ACCEPTED, 2026-12-25**, by the Solution Architect, after the comprehension check, with [ADR-025](ADR-025-app-principal-and-scoped-tokens.md). The CTO approved the text and ruled on three points that Security's text doesn't spell out: A2-4 (name the action), A2-5 (approve, then use) and A2-8 (list everyone who holds or may take a key).

> **Corrected by [ADR-012-E7](ADR-012-E7-approve-from-our-own-application.md)** (ACCEPTED, 2026-12-26). A2-3 and A2-5: approving, and every call that returns a key, adds a scope or re-enables an installation, is refused through a host application.

> **Amended by [ADR-023-A1](ADR-023-A1-connections.md)** (ACCEPTED, 2026-12-26). A2-3 and A2-4: a third action, `connection`, for an app's connections to outside systems. A2-7 and A2-8: an `add_scope` approval also covers, and shows, the version of every connection of the app.

> **Amended by [ADR-026](ADR-026-apps-platform.md)** (ACCEPTED, 2026-12-26). A2-3 and A2-4: a fourth action, `version`, for new code or changed settings of an app that has, or ever had, a `records:*` scope. A `version` or `connection` request can be filed for such an app even if it has no `records:*` scope now. A2-7 and A2-8: an `add_scope` approval, and one for a rule that names the app, also covers and shows the version and settings.

> **To be amended by [ADR-007-E4](ADR-007-E4-agents-before-app-keys.md)** (PROPOSED, 2026-12-31). A2-8: for a rule that names an AI agent, the approver also sees the AI model. A2-9: while an agent is installed, one admin can't change where the ticket text goes.

**What changes:** today a second admin must approve a change that gives people more access. The same now holds for an access rule that names an installed app, and for a new key with which an app can read or write tickets, except the first key, made when the app is installed. No rule names the app yet, so that key reads nothing.
**Why:** otherwise an admin who may not see HR cases could make a key for the HR app and read them alone.
**What you'll see when it's done:** an admin who asks for such a key is told to request approval. A second admin sees which app, which permissions and who is asking, and approves or rejects. Whoever approves a rule that names an app also sees who holds its keys. Then the first admin makes the key. The second admin never sees it. Switching a key off never needs approval.
**Codes used below:** **A1** = [ADR-012-A1](ADR-012-A1-ai-drafted-access-two-person.md), which created the two-person rule: **A1-6** = the **classifier**, the code that decides whether a rule change widens or narrows access; **A1-8** = the **change request** and the checks on its approver; **A1-12** = the tenant setting `access_two_person` that turns the rule on (the default) or off. **E1** = [the erratum](ADR-012-E1-requester-is-a-person-missing-email.md) that requires both to be people with email addresses. **Requester**, **approver** = who files and who approves. **Tenant** = one customer. **Installation** = one app installed for one tenant. **Scope** = one permission on a key; **`records:*`** = `records:read` and `records:write`. **Naming** an app = a `member_of.users` entry in an access rule with the app's account, outside any `not`, after shared conditions (`ref`s) are expanded. **D-numbers** = decisions of ADR-025: D6 = what a key may do, D13 = an app must be named, D15 = every key change locks the installation, so that two at once can't both pass the limit, D16 = a second admin for keys that reach records. **Security's text** = D16, written by our Security reviewer. **Planner** = the code that turns access rules into a database filter. **Host backend** = a server account that our operators register. **`nava_app`** = the API's database role. **`principals`** = the table of accounts, **`scoped_token`** of app keys, **`access_change_request`** of change requests. **Audit commit check** = a database trigger that refuses a write with no audit entry. [RFC-048](ADR-025/rfc/RFC-048-app-principal-and-scoped-tokens.md) = the archived proposal. **CI-P*n*** = its tests.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against [ADR-001](ADR-001-platform-blueprint.md) I1–I9: none changes. I4 (a write commits with its audit entry) holds through A2-5.

## Decision

| # | Decision |
|---|---|
| **A2-1 · naming an app is widening** | `ClassifyChange` treats a new policy that names an app as covered only by an old policy that already named **that** app. A policy that no old one covers makes the change widening. "Names" is D13's meaning exactly, and the planner and the classifier share one function for it. |
| **A2-2 · the classifier gets the app ids** | A1-6 called the classifier data-free. It still reads nothing itself: publish and the dry run pass it the tenant's app principal ids. If they are missing, every user id is treated as an app, so it fails closed. |
| **A2-3 · new request kind** | `app_access`. While `access_two_person` is on, it is needed (1) to issue or rotate a key that carries any `records:*` scope, except the key made at install, and (2) to add a `records:*` scope to an installation. Without it: `409 second_approval_required`, and nothing is written. All approver checks of A1-8 and E1 apply unchanged. |
| **A2-4 · what an approval names** | The installation, the exact scopes and the requester, as Security wrote. **Stricter than Security's text, kept by the CTO:** it also names the **action**, `key` (issue or rotate) or `add_scope`. Otherwise an approval to add `records:read` to the app could be spent on a key for the requester. |
| **A2-5 · approve, then use** | Approving creates nothing and shows no key. The requester repeats the original call with `change_request_id`. In one transaction, that call locks the request, checks it, takes D15's lock on the installation, does the work and sets **`used_at`** on the request. **A detail of our code, not in Security's text:** existing kinds take effect inside the approval, and a database trigger forbids any later change to a decided request. The trigger must allow one change for this kind: `used_at`, from empty to `now()`, on an approved, unexpired request. |
| **A2-6 · expiry** | One deadline, A1-8's `expires_at` (7 days from filing by default), covers approval **and** use. An unused approval dies then. |
| **A2-7 · checked again at use** | The caller is the requester and still an admin. The installation is enabled. The key's scopes are exactly those approved and within the installation's. If the call fails for another reason, such as two live keys, it rolls back and the approval stays usable. |
| **A2-8 · approval screen** | For an access rule that names an app, the request shows, for each app: its name; **`installed_by`**; **who issued each live key with a `records:*` scope** (`scoped_token.issued_by`); and **each approved, unused and unexpired `key` request, with its requester**. The last one matters because that approval could become a key right after the rule is approved. All of it is read when the screen loads. For `app_access`, it shows the app, the action, the scopes and the requester. |
| **A2-9 · one person is enough** | To revoke, disable, uninstall, remove scopes, or issue a key without a `records:*` scope. |

### How each clause of D16 is met

| Security's clause | Met by |
|---|---|
| Issue or rotate with any `records:*` scope, except at install | A2-3 (1) |
| Add a `records:*` scope to an installation | A2-3 (2) |
| ADR-012-A1's change requests and approver checks, new kind | A2-3 |
| Names installation, scopes and requester | A2-4, checked in A2-7 |
| Expires | A2-6 |
| Works once | A2-5, `used_at` |
| Scopes fixed at issue, never above the installation's | No route changes a key's scopes, and `nava_app` gets no UPDATE on that column. Issue checks them against the installation. On every call the right is the overlap of both (D6) |
| Approval screen shows `installed_by` | A2-8, which also lists the other people who hold or may take a key (CTO ruling) |

### Data model

`access_change_request` gains `installation_id` (foreign key with `tenant_id`), `app_action`, `scopes` and `used_at`. `kind` accepts `app_access`, and the CHECK that ties columns to a kind gains a branch for it. `nava_app` gets INSERT on the first three and UPDATE on `used_at` only. `scoped_token` gains **`issued_by`**: required, set by the server from the caller (the installer, for the install key), a foreign key to `principals` with `tenant_id`, and no UPDATE grant. The audit commit check also fires on `used_at`. Using an approval writes the request's audit entry besides the installation's; the second names the first as its cause. The Postgres specialist reviews the migration in the story.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `POST /api/v1/access-change-requests`, kind `app_access` | 201 pending. 422 for an unknown scope, no `records:*` scope, or for `key` a scope the installation lacks. 409 if the installation isn't enabled, or the rule is off (nothing to approve). Host backend: `403 requester_not_user`. Another tenant's installation: 404. Invalid input writes nothing. A replay writes once |
| `POST …/{id}:approve` | 200: no key exists, and none is in the response. All refusals of A1-8 and E1. `409 request_expired`, `409 request_decided` |
| `POST …/{id}:reject`, `:withdraw` | As in A1. 409 once decided |
| `GET …`, `GET …/{id}` | Shows the fields of A2-8 and `used_at`. Never a key. For a rule that names an app: a key issued by a second admin and an approved, unused key request are both listed; a revoked key and a used request are not |
| Issue, rotate or add a scope with `change_request_id` | Success once. A second use: `409 request_used`. Expired: `409 request_expired`. Pending or rejected: `409 second_approval_required`. Another requester, installation, action or scope set: `409 request_mismatch`. Each refusal writes nothing. Two uses at once: one succeeds |
| `PUT /api/v1/entity-types/{key}/access` | Each way of naming an app from RFC-048 §3 gives `409 second_approval_required`. A change that drops an app's name, or leaves the names alone and narrows, publishes directly |

**CI-P15** (ADR-025) is the end-to-end test: an admin hidden from the records tries all three actions alone and gets nothing; an approval used twice is refused; revoke works alone; and both lists of A2-8 are complete. **CI-P12** covers A2-1.

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| **A2-R1** | The approval screen shows who received each key from us. It can't show whom they passed it on to | Security & Multi-Tenancy Reviewer | A key turns up with someone who isn't on the list |
| **A2-R2** | A records key that expires with no second admin available stops the app | Technical Lead | First such outage |

A1's R1 is unchanged: one person who owns two admin accounts still passes.

## Rejected options

| Option | Why |
|---|---|
| Create the key when the request is approved | The approver would receive it, or we would have to store it |
| Require approval only once a rule names the app | An admin could take a key while the naming request is pending |
| Require approval to revoke too | A leak must stop at once |
| Record "one admin can take a records key" as an accepted risk | Security rated it Medium and advised against; the CTO agreed |

**Dissent:** none.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** none. It keeps ADR-025's gain safe.
2. **Pain points:** avoids CP-SF-06 (permissions broadened unnoticed). Risks repeating none.
3. **Measured by:** CI-P12 and CI-P15 (planned).
4. **Parity:** I1–I9 unchanged.
