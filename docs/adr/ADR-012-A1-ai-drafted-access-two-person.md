---
type: adr-amendment
id: ADR-012-A1
title: "Amendment A1 to ADR-012: AI may draft (never change) access rules and masks; two-person approval for every widening access change; ACL dry run (G7); admin group list"
status: ACCEPTED
date: 2026-12-09
accepted: 2026-12-09 (Solution Architect verdict, TICK-1395, PR #1185)
issue: TICK-1395
rfc: "docs/adr/ADR-012/A1/rfc/RFC-034-ai-drafted-access-and-layout.md (rev-1, final; rev-0/ and rev-1/ archived). Posted on TICK-1395 as \"RFC-033\" and renumbered on archiving: RFC-033 is ADR-007-A2's."
supersedes: none
amends: "[[ADR-012-ai-in-workflows]] D8 / RFC-030 D23 (never-list wording) and D1 (a non-workflow AI use); [[ADR-010-composable-access-rules]] API scenarios for PUT …/access (a widening publish needs an approved request) and the explainer (D13a)"
evidence: "docs/adr/ADR-012/A1/critique/security-round1.md (S1–S5, OQ2, OQ3), security-round2.md (APPROVE), technical-architect-round1.md (F1–F13), technical-architect-round2.md (APPROVE, N1, N2)"
deciders: "Solution Architect (author; verdict); Technical Architect (round 1 CHANGES F4, F10, F11; round 2 APPROVE); Security & Multi-Tenancy Reviewer (round 1 CHANGES S1; round 2 APPROVE); CTO (chair; no tie-break needed)"
---

# ADR-012 amendment A1: AI-drafted access, two-person approval, ACL dry run

**Status: ACCEPTED** on 2026-12-09 by the Solution Architect (TICK-1395, PR #1185), under the merge and close policy set by vknavaladi, after the comprehension Goldfish. OQ1 (the default for single-admin tenants) is configuration and is put to the owner without blocking. Round 1: Security returned CHANGES (S1 blocking), and the Technical Architect returned CHANGES (F4, F10, F11 blocking). Rev-1 accepted every item, and both reviewers returned APPROVE in round 2 with nothing blocking. No tie-break was needed. The form layout half of the same RFC is [[ADR-014-entity-layout]].

> **Corrected by [[ADR-012-E1-requester-is-a-person-missing-email]] (ACCEPTED 2026-12-17).** A1-8 and A1-12: only a `user` files a change request, and a missing email refuses the approval.

> **Corrected by [ADR-012-E7](ADR-012-E7-approve-from-our-own-application.md) (ACCEPTED 2026-12-26).** A1-8 and A1-12: an approval is accepted only through a first-party client, never through a host application.

> **Amendment [ADR-012-A2](ADR-012-A2-app-keys-need-second-admin.md) (ACCEPTED 2026-12-25).** A1-6, A1-8 and A1-12: naming an app is always widening, and a new request kind covers app keys that reach records.

> **Proposed amendment [ADR-031](ADR-031-restore-an-administrator.md) (PROPOSED 2027-01-01, not in force).** While a tenant is being given an administrator again, and for 7 days after, A1-8: only administrators from before can approve a request; A1-12: the two-person rule counts as on.

> **Invariants source.** The project description defines no invariants, so the invariant check against the project is **incomplete**. This amendment was checked against ADR-001 I1–I9 as amended by ADR-012 D12. It touches I1 (new tenant table), I4 (one publish path), I5 (masks, the dry run) and I8 (AI drafts only). I2, I3, I6, I7 and I9 are unchanged.

## In plain words

- **What changes:** a tenant admin can describe access in a sentence, for example "Only HR sees Salary". The AI turns that into a proposed rule, and the admin reviews and publishes it. Before anyone publishes, the server shows who gains or loses access, with counts. Any change that lets more people see or do something needs a second admin to approve it, whoever wrote it, the AI or a person. Changes that only take access away apply at once.
- **Why:** the owner asked for it on TICK-1367 (2026-12-09). Until now, AI was not allowed near access rules at all, and there was no way to try a rule before publishing it.
- **What you'll see when it's done:** an Access tab with a "Describe" box. The draft shows plain rules and an impact panel such as "Salary: 1,840 people → 14". A widening draft goes to a "Needs second approval" state, which another admin approves or rejects within 7 days.
- **Codes used below:** I1–I9 are the platform rules in ADR-001. D23 is ADR-012's list of things AI may never change. R-ADMIN is membership of the tenant's admin group. G7 is the "no ACL dry run" gap from the UX spec on TICK-1367. A *widening* change gives access to someone who did not have it, and a *narrowing* change only removes access.

## Decision

| # | Decision |
|---|---|
| **A1-1 · D23 amended** | The never-list stands: AI may never **change** access rules, conditions, masks, the admin or auditor groups, group membership, AI settings, registrations, model configs, definitions, evals, feedback or thresholds. Added: "An AI may **draft** an access document (conditions, policies, masks) or a definition. A draft is inert data shown to the admin who asked for it. Only a human principal holding R-ADMIN publishes it." "Roles" are groups named in policies. The drafter never creates groups or changes membership. |
| **A1-2 · the right** | R-ADMIN (`authz.RequireTenantAdminTx`, `group_members` read in the transaction) governs drafting, evaluating, publishing, requesting, approving and rejecting. ADR-012 D22 does not govern `PUT …/access`. No new right is introduced. |
| **A1-3 · design-time assistant** | This is a new AI use outside workflows. It is a synchronous call from `nava-core` through `ModelProvider`, with **no tools and no token**, and its autonomy is fixed at `suggest`. It makes at most 2 model calls (the second only repairs output that failed the gate), with 32k input and 4k output tokens and 60 s per call. It is recorded as `agent_run.kind = 'design_assist'` (`run_key = da:<uuid>`) with `agent_turn` rows, under the tenant's opt-in, residency and model config. With AI off, the call returns `409 ai_disabled`. No Temporal is involved, and a crash loses only the draft. |
| **A1-4 · what the model sees** | One builder, `assist.AccessContext`, which has no `pgx.Tx` and no records type. It sends field definitions, group handles with names and paths (the `/t/<tenant_id>/` prefix stripped), the current document and masks with **every principal id replaced by a handle** (`member_of`, masks and `cmp` literals alike), and the prompt (≤ 2,000 characters). It never sends record data, comments, audit entries, names or emails. Tenant text is untrusted input. |
| **A1-5 · output gate** | In Go, before anything is shown: a strict decode, the ADR-010 D4 save-time checks, handles that must come from the context, masked fields that must exist, then A1-9 on the draft. If the output still fails after 2 calls, the answer is `422 ai_output_invalid`. A group phrase ("HR") that matches more than one tenant group name or path, or that the model's chosen group does not match, becomes a **question** to the admin, never a mapping. |
| **A1-6 · classifier** | `authz.ClassifyChange(old, new)` is data-free and fails closed. A change is narrowing only if: every new policy granting op *o* matches an old one granting *o*, with the same expanded `when` or `all[old.when, extra…]`, new ops ⊆ old ops and, for ADR-010-A6 `transition` rules, new `to` ⊆ old `to`; and every old mask on a field is covered by a new mask on that field with `read` ⊆ old and `write` ⊆ old. The comparison uses canonical `Prepare` bytes and decodes format 1 first. It expands refs before comparing and matches policies by (expanded `when`, ops), not by name. It compares id lists as sets, with the subject flags `requester`, `assignee` and `shared` as set members and no hierarchy expansion. A dropped masked property counts as widening. Version 1 is exempt only when `have == 0` under the lock. |
| **A1-7 · the gate** | Every widening publish needs an approved change request, for AI drafts and manual edits alike. The gate runs in **`authz.publishRaw`** (`internal/authz/publish.go:216`), which every writer reaches after `lockDefinitionSQL`. It classifies against `newest()` under that lock, reads `access_two_person` in the same transaction, and inserts a widening version only when the stored request row is being approved in that transaction with byte-equal content. A widening `PUT` gives `409 second_approval_required` and writes nothing. Narrowing publishes directly. An arch test checks that `insertACLSQL` runs only in `publishRaw`. |
| **A1-8 · change request** | New table `access_change_request` (FORCE RLS, tenant-leading keys) with these columns: `kind` (`acl`, `setting`, with a CHECK per kind), `definition_id`, `base_acl_version`, canonical `rules` and `masks`, `setting_value`, `reasons`, `requested_by`, `ai_run_id`, `state` (`pending`, `approved`, `rejected`, `withdrawn`), `expires_at = created_at + 7 d` (platform config from 1 h to 30 d), `decided_by`, `decided_at` and `applied_version` (single use). Expired (database `now()`) and stale (base ≠ current) are computed at read or decide time. **Approve, in one transaction:** lock the request, then the definition (reject and withdraw take the same request lock). Then check: R-ADMIN, `principals.kind = 'user'`, approver ≠ requester, no shared normalized email or `federated_links` identity, and an approver admin membership older than the request (`group_members.added_at`; a missing value refuses). Then: state pending, not expired, not stale. Re-run `Prepare`, `NotInTenant` and `NestedUnderUnits`, require byte equality, and re-classify. Finally, publish with `expected = base_acl_version` (a conflict gives `409 request_stale`). `published_by` = **approver**. `acl_versions` gains `change_request_id` and `ai_run_id`. Audit: a request entry with the requester as actor, and a publish entry with the approver as actor and `CausationID` = the request entry. |
| **A1-9 · dry run (G7)** | `POST /api/v1/entity-types/{key}/access:evaluate` (R-ADMIN) writes nothing and **reads no record**. Its body is `{document, masks}`, with an optional `If-Match`, and it has **no `explain` member**. It returns `{problems[], classification, impact}`. Impact folds the planner once per distinct direct-membership set projected onto the named groups (the same `group_members` predicate as `principalSQL`), plus once per named user. Each op (`read`, `write`, `internal`, `transition`) is reported as `all`, `conditional` or `none`, before and after, with principal counts. Mask counts come from the same fold. Above 256 sets the panel falls back to one fold per group and is flagged `approximate`. Only keys and counts are shown, never values. |
| **A1-10 · explainer hardening** | `GET /access/explain` answers `400 masked_field`, with no decision and no trace, when the planned tree reads a field masked from the caller. This closes a one-bit-per-call guessing tool for masked values. It ships with the first story. |
| **A1-11 · groups and drafting API** | `GET /api/v1/groups?q=&cursor=` (R-ADMIN, tenant only) returns `{id, name, path}`. `POST …/access:draft` takes `{prompt, previous?, answers?}` and returns `{ai_run_id, document, masks, changes[], questions[], evaluate}`. Answers go through the D4 tenant-reference check. `PUT …/access` and change requests accept an optional `ai_run_id` (this tenant's run, `design_assist`, same entity type). |
| **A1-12 · setting** | `access_two_person` is a tenant setting, **on** by default for every tenant. While it is on, turning it off is a `kind = 'setting'` request approved under the A1-8 checks. A platform operator may turn it off for a tenant with one admin, with an audit entry (OQ1, see Risks). |

## Context it rests on

- `publishRaw` holds the only `INSERT INTO acl_versions` (`publish.go:102`), and `PublishPrepared`, `PublishIfNone` and the test seam all reach it (both reviewers checked this against `main`).
- `Principal.Groups` comes from direct `group_members` rows (`internal/identity/pgstore/pgstore.go:43`), so `member_of` and the impact counts use one predicate.
- Policies are allow-only and OR per op, and masks on a field combine by AND (`mask.go:22-26`). That is why adding a conjunct, shrinking op sets, `to` sets or subject sets, or adding a mask can only narrow access (Technical Architect F1, Security S3).

## Consequences

- One new tenant table and new nullable columns: `acl_versions.change_request_id` and `ai_run_id`, and `group_members.added_at`, which groupsync must keep on re-sync. No new role. `nava_app` grants go through `grants.yaml`.
- Existing tests that publish a widening version above 1 through the test seam will get 409. Fix the fixtures (setting off, or an approved request), and never add a bypass parameter (Technical Architect N1).
- Sequencing: (1) classifier, gate, change requests, `:evaluate` and A1-10; (2) `GET /groups`; (3) the drafter, after the ADR-012 `ModelProvider`, `agent_run` and eval-gate foundation. The drafter is a builtin agent version with its own eval set, including the injection set.
- Spikes (desk, no CPU slot): SP-T2 (membership-set count and fold time, owned by the Technical Architect), SP-A1 (the classifier's false-positive rate).
- **Handbook:** the Technical Lead updates the access-rules and AI pages and adds this amendment.

## API test scenarios

| Operation | Scenarios |
|---|---|
| `PUT /api/v1/entity-types/{key}/access` | Narrowing: 200 and a new version. Widening with the setting on: `409 second_approval_required` with reasons, writing nothing. Version 1: 200. Any other `ai_run_id` (another tenant's, wrong kind, wrong type): 422 and nothing written. Existing ADR-010 scenarios unchanged. |
| `POST …/access-change-requests` | 201 pending. 422 on a D4 violation, writing nothing. `409 not_widening`. 412 on a stale base. A replay with the same `Idempotency-Key` writes once. Non-admin 403. Cross-tenant 404. |
| `POST …/access-change-requests/{id}:approve` | 200 and one version with `published_by` = approver and two linked audit entries. `403 approver_is_requester`. `403 approver_not_separate` (shared email or federated link, or admin membership newer than the request, or missing `added_at`). Integration or AI principal 403. `409 request_expired`, `request_stale` or `request_decided`. A referenced group deleted gives 422 and nothing published. Racing withdraw: exactly one wins. A replay writes once. Cross-tenant 404. |
| `POST …/{id}:reject`, `:withdraw` | 200. 409 if already decided. A withdraw by a non-requester gets 403. Cross-tenant 404. |
| `GET …/access-change-requests`, `GET …/{id}` | 200 with computed `expired` and `stale`. Non-admin 403. Cross-tenant 404. |
| `POST …/access:evaluate` | 200 with problems, classification and impact. No write and no read of `records`, `rfv_*` or `comments` (statement capture). An `explain` member gets 400. Exact counts for `all[member_of HR, member_of Managers]` and for two masks on one field. Another tenant's group id is a problem, not a count. 412 on a stale base. Non-admin 403. |
| `GET /access/explain` | `400 masked_field` with no decision or trace when the tree reads a field masked from the caller. Existing scenarios otherwise. |
| `POST …/access:draft` | 200 with the gate passed. `409 ai_disabled`. `422 ai_output_invalid`. 429. 504. Ambiguous "HR" gives a question. An invented handle is refused. Canaries (record text, principal ids in `cmp`, tenant id) never reach the fake model. An injection asking for wider access or an unmask is flagged widening, and `PUT` gives 409. AI or integration principals on `PUT`, `:approve` or the setting get 403. Cross-tenant 404. |
| `GET /api/v1/groups` | Admin 200, tenant groups only. Non-admin 403. |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | One person with two separate admin accounts in the IdP can approve their own change. A1-8 narrows this but cannot close it. | Security & Multi-Tenancy Reviewer | Any incident, or a tenant asks for approver separation by device or IdP. |
| R2 | The classifier is conservative: an equivalent rewrite needs a second admin. | Solution Architect | More than 20 % of requests in a month are approved unchanged and provably equivalent. |
| R5 | Widening through IdP group membership is outside the rule. | Security & Multi-Tenancy Reviewer | A tenant asks for approval of membership changes. |
| R9 | Widening by record data (a field a condition tests) or by org-unit moves is outside the rule (Low). | Security & Multi-Tenancy Reviewer | A tenant asks, or an incident. |
| R10 | Above 256 membership sets, the impact panel is approximate. | Technical Lead | SP-T2 fails, or an approval is challenged on an approximate panel. |
| A6 | If groupsync cannot keep `added_at`, every approval fails closed. | Technical Lead | Confirm at planning. |
| OQ1 | A tenant with one admin cannot approve a widening change while the setting is on. The decision is default on plus an audited operator override. The owner may change the default, which is configuration and no design change. | Owner (vknavaladi) | The owner's answer on TICK-1395. |

## Rejected options

| Option | Why |
|---|---|
| Keep D23 absolute | The owner asked for it, and a draft is inert. The goal of the never-list (no self-escalation) holds through A1-1 and A1-7. |
| AI applies narrowing changes on its own | It is still AI changing access, and a manipulated "narrowing" could lock users out. |
| Second approval only for AI drafts | Copying the draft into the manual editor bypasses it. |
| Second approval for every change | It delays revocation. |
| UI-only gate | Any API client bypasses it. |
| Explain against a draft in the dry run | It is a masked-value guessing tool with no audit (S1, F10). |
| One fold per group | It under-reports widening for `all[member_of A, member_of B]` (F11). |
| Per-record impact counts | They scan records per draft. Deferred until admins ask and a spike shows < 2 s at 800k records. |
| Run the drafter as a Temporal AI step | It has no durable side effect, and the outbox → relay path adds latency to an interactive form. |
| Full G2 directory first | The drafter reads groups server-side, and admins need only A1-11. |

**Dissent:** none. Every blocking item was accepted in rev-1.

## Competitive Gate (ADR-008)

**Result:** PASS
1. **Axis moved:** X2 (change cost). An access change can start from a sentence. Its effect is shown before publishing, with zero code and zero DDL. Today an admin must write format-2 JSON and publish it before seeing any effect.
2. **Pain points:** avoids CP-SF-06 (permissions broadened unnoticed): every widening change is classified on the server, shown with counts and approved by a second human, and masks never reach the model or the dry run. Risks repeating none.
3. **Measured by:** CI-1 to CI-9 and the CI-7 extension in RFC-034 §6, and spikes SP-T2 and SP-A1 (planned).
4. **Parity:** I1–I9 unchanged. I5 is strengthened (A1-10 closes a masked-value guessing tool), and I8 is unchanged in wording: AI writes nothing here.
