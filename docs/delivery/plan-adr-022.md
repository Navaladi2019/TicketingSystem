---
type: plan
id: PLAN-022
title: Implementing ADR-022 (removing a tenant and its data)
adr: "[[ADR-022-tenant-offboarding]] (ACCEPTED 2026-12-18, TICK-38; PR #1361)"
issue: TICK-1600
status: PROPOSED (2026-12-18), waiting for the Solution Architect's PLAN VERDICT on TICK-1600
date: 2026-12-18
owner: Technical Lead
---

# PLAN-022: removing a tenant and its data

## Summary

**What ships:** one story under TICK-1475, **S64** (TICK-1481): an operator closes a suspended customer, a second operator approves its final export (or waives it) and later its deletion, and `nava-offboard` exports, deletes everything and prints a proof-of-deletion report. Only tombstones stay (the blank `tenants` row, retired addresses, the offboarding row).

Before the story: one **`Design spike`**, the fence overhead (S-TA-1). It needs a CPU slot and can run now; S64 cannot start before S67 and S75 are merged anyway.

| Task | Role | What | ADR-022 | Depends on |
|---|---|---|---|---|
| **P22-00** TICK-1604 | Technical Architect, `Design spike` | Fence overhead: create-ticket p95 with and without `tenant_fence`, pass ≤ 5% | D2 (S-TA-1) | — |
| **P22-01** TICK-1605 | `postgres-dev` | States, fence, relay and purge filters, `legal_hold`, `tenant_offboarding`, `nava_onboard` live-state clause; CI-2, CI-3 | D1, D2, D3 (row), D7, D12 (column), D17 | P22-00 passed |
| **P22-02** TICK-1606 | `postgres-dev` | `db/tenant-tables.yaml` and its CI check, `nava_offboard` role and per-table policies, `audit_log` delete guard, commit-check carve-out; CI-1, CI-4, CI-8 (database part) | D8 (columns), D14, D15, D16 | P22-01 |
| **P22-03** TICK-1607 | `backend-dev` | Operator routes and `nava-operator` commands: close, undo, export approval or waiver, delete approval, legal hold, offboarding report; CI-10 (routes) | D3 to D7, D12 | P22-01 |
| **P22-04** TICK-1608 | `core-dev` | `nava-offboard` command skeleton (fence-holder wait, hold check) and `nava-offboard export`; CI-9 | D2 (wait), D4 | P22-02 |
| **P22-05** TICK-1609 | `core-dev` | Temporal: `nava-offboard` identity, prefix-checked Terminate, archival refusal, the run-ending fixpoint behind the `TenantRuns` port; CI-12 | D10 | — (story start) |
| **P22-06** TICK-1610 | `core-dev` | `nava-offboard delete`: outbox, runs, Keycloak, table-by-table delete, scrub and retire, final transaction and report; CI-5, CI-6, CI-7, CI-8 (job), CI-10 (hold), CI-11 | D8, D9, D11, D13, D15 | P22-02, P22-04, P22-05 |
| **P22-07** TICK-1611 | `qa` | S64 acceptance kit on a fresh stack, operator runbook, restore-runbook rule | Consequences | P22-03, P22-06 |
| **P22-08** TICK-1612 | Technical Lead | Handbook update | Consequences | all above |

**The one risk that matters most:** the delete job deleting the wrong rows. A missed policy, a wrong tenant id or a wrong foreign-key order removes another customer's data, and nothing brings it back but a restore. So: the job never runs as a privileged role (D14); the state clause is inside every `nava_offboard` policy, pinned by the catalogue gate; the final transaction asserts the policies from `pg_policies` before it counts (D13); CI-5 checksums every table of tenant B before and after, counted by an independent role; Security reviews P22-01, P22-02, P22-05 and P22-06.

## Task graph

```mermaid
flowchart LR
  SP["P22-00<br/>fence spike<br/>(CPU slot)"]
  S67["S67 merged"]:::ext --> ST
  S75["S75 merged"]:::ext --> ST
  ST["S64 story branch<br/>from main"]:::ext --> A
  SP --> A["P22-01<br/>states, fence,<br/>filters"]
  A --> B["P22-02<br/>manifest, nava_offboard,<br/>audit carve-out"]
  A --> R["P22-03<br/>operator routes<br/>and commands"]
  ST --> T["P22-05<br/>Temporal identity<br/>and fixpoint"]
  B --> E["P22-04<br/>skeleton + export"]
  E --> D["P22-06<br/>delete job + report"]
  T --> D
  R --> K["P22-07<br/>kit + runbooks"]
  D --> K
  K --> H["P22-08<br/>handbook"]
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat day %j
  title Agent-days from the day S64 starts (guesses); the spike runs earlier
  section Database
  P22-01 :a, 2026-01-01, 3d
  P22-02 :b, after a, 3d
  section Routes
  P22-03 :c, after a, 3d
  section Core
  P22-05 Temporal :t, 2026-01-01, 3d
  P22-04 export :e, after b, 2d
  P22-06 delete :d, after e, 4d
  section Close
  P22-07 kit :k, after d, 2d
  P22-08 and acceptance :h, after k, 1d
```

**Critical path:** P22-01, P22-02, P22-04, P22-06, P22-07, P22-08. **Estimate:** 16 to 22 agent-days from the story start, counting one review round per task. A guess; P22-06 is the widest. The Principal Software Engineer owns P22-04 to P22-06, so P22-05 runs first, while P22-01 and P22-02 are built. One CPU slot, for the spike only. Delete throughput is R8, a `Performance pending` budget that is **not** measured in this story.

## Interface contracts (written before either side starts)

**C1 · `TenantRuns` port (P22-05 produces, P22-06 consumes).** In `internal/offboard` (core, no Temporal import):

```go
// TenantRuns ends a tenant's workflow runs. Every id is checked to start with
// "t:<tenant>:"; any other id is an error, not a skip.
type TenantRuns interface {
    // ListOpen returns the workflow ids of open runs whose id starts with "t:<tenant>:".
    ListOpen(ctx context.Context, tenant uuid.UUID) ([]string, error)
    // Terminate ends the current run of workflowID (empty run id). NotFound and
    // already-closed are success: the call is safe to repeat (I7).
    Terminate(ctx context.Context, tenant uuid.UUID, workflowID, reason string) error
}
// EndAllRuns is the D10 fixpoint: list (port + workflow_ref ids), terminate each,
// repeat until two lists >= 5 s apart are both empty. Returns runs ended and the
// time of the last Terminate (for temporal_history_expires_by).
func EndAllRuns(ctx context.Context, runs TenantRuns, refs WorkflowRefs, tenant uuid.UUID, clock Clock) (ended int, lastTerminate time.Time, err error)
```

```go
type WorkflowRefs interface {
    OpenWorkflowIDs(ctx context.Context, tenant uuid.UUID) ([]string, error)
}
type Clock interface {
    Now() time.Time
    Sleep(ctx context.Context, d time.Duration) error
}
```

`WorkflowRefs` is P22-06's read of `workflow_ref` as `nava_offboard`; P22-05 ships the interface and a fake. The List query is exactly `WorkflowId STARTS_WITH 't:<uuid>:' AND ExecutionStatus = 'Running'`; the server allow-list matches that string and nothing else. The Temporal adapter is `internal/offboard/temporalruns`, the only offboard package that imports the Temporal SDK; the server-side allow-list in `temporal-server/authz`.

**C2 · `nava-offboard` command shape (P22-04 produces, P22-06 and P22-07 consume).** `cmd/nava-offboard`, one binary, subcommands `export <tenant> --out <file>` and `delete <tenant>`. Config: `NAVA_OFFBOARD_DATABASE_URL` (role `nava_offboard`), Temporal mTLS client cert for identity `nava-offboard`, Keycloak admin client as ADR-018, `offboard.backup_retention` (required, Go duration; the command refuses to start without it, [A3]). The operator signs in to the operators' realm as `nava-operator` does (S67); the token's subject is the operator id recorded in `export_by` and the report. Exit codes: 0 done; 2 refused (wrong state, no approval, hold); 3 stopped with a named table or step (D13); 1 other error. Shared steps in `internal/offboard`: `WaitFenceHolders(ctx, tenant)` (D2: prints holders from `pg_locks` each minute, no timeout) and `CheckHold(ctx, tx, tenant)` (D9).

**C3 · routes (P22-03 produces, P22-06 tests and P22-07 consume).** As ADR-022 "API test scenarios", under `/api/v1/operator/tenants/{tenant}`: `PUT state` (`closing`/`suspended`), `POST export-approval`, `POST delete`, `PUT legal-hold`, `GET offboarding`. Error codes added to `api/errors.yaml` by P22-03: `tenant_not_suspended` 409, `suspension_too_recent` 409, `tenant_moving` 409 (reserved, D-22-2), `second_operator_required` 409, `export_missing` 409, `legal_hold` 409, `onboarding_tenant_deleted` 409, `invalid_offboarding_request` 422 (D-22-3). P22-03 also adds the CLI side in `nava-operator`: `tenant close|reopen|approve-export [--waive]|approve-delete|legal-hold on|off|offboarding`. `If-Match` on every route carries the tenant's `state_version`. P22-01 adds `tenant_closed` 403, the answer to any request of a tenant in `closing`, `deleting` or `deleted` (D-22-11).

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-22-1** | **The spike runs now, outside the story.** It is a child of TICK-1475, not of S64, and S64's `Depends on:` names it. It builds a throwaway `tenant_fence` in `bench/` and changes no production file, so it overlaps no story. A fail sends D2 and ADR-021 D7 back to the Solution Architect before any S64 code exists. |
| **D-22-2** | **No `tenant_moving` check is built.** ADR-021's `move_phase` column doesn't exist (Moves is parked, PLAN-021). P22-03 reserves the code in `api/errors.yaml`; Moves adds the check with the column. The fence is keyed on `state` only, as D2 says. |
| **D-22-3** | **Codes the ADR left unnamed:** 422 is `invalid_offboarding_request` (wrong `confirm_domain`, unknown `reason_code`, waiver without reason), one code because `api/errors.yaml` allows one status per code. The undo command is `tenant reopen`. |
| **D-22-4** | **Two database tasks, one owner, run in order.** P22-01 (states and fence, touching the running services) and P22-02 (the offboard role over every tenant table) are each a full context; together they would not fit one. P22-03 needs only P22-01 and P22-05 nothing inside the story, so both run in parallel with the database tasks. |
| **D-22-5** | **Temporal is its own task (P22-05),** because it is a policy change in a separate Go module (`temporal-server`) with its own Security review, as ADR-001-A1, and because it lets two engineers work in parallel across contract C1. |
| **D-22-6** | **S64 waits for S67 and S75 merged into `main`** (S75 brings `abandoned` and ADR-018's Keycloak removal, which D11 reuses; S67 brings the suspend routes and operator realm). Among the other stories sharing its files (below), the order is board priority; S64 is `medium`. |
| **D-22-7** | **Built as the pending human answers assume:** [A1] no wait before deletion; [A2] a hold stops the job at the next batch; [A3] `offboard.backup_retention` is required, and the kit uses `720h`. A different answer changes P22-03 (A1) or P22-06 (A2) inside that task, not in a new issue. Production use needs the real [A3] value. |
| **D-22-8** | **No grooming meeting** (precedent D-16-7, D-18-6): the ADR had a critique round, a re-check and CTO rulings, and fixes the tests (CI-1 to CI-12). The comprehension Goldfish runs on the story before release. The readiness Goldfish ran on the eight code and spike bodies on 2026-12-18 and found 14 blockers; each is answered in the task bodies and D-22-11 to D-22-14. |
| **D-22-9** | **No UI.** Everything is API and command line; the operator web screens are S65. No Stitch design step is needed. |
| **D-22-10** | **The 1-hour suspension minimum (D3) is the setting `offboard.min_suspended`, default `1h`,** measured from a new `tenants.state_changed_at` the state trigger sets (nothing records when a tenant was suspended today). Production keeps `1h`; the acceptance stack sets `2m` so the kit doesn't wait an hour. The ADR's rule is unchanged where it matters. |
| **D-22-11** | **A fenced tenant's requests get `403 tenant_closed`.** The ADR says the fence refuses, not what the caller sees. The fence raises `42501` with message `tenant_closed`, mapped where S67 maps `tenant_suspended`; webhooks and mail answer as for a suspended tenant (ADR-011-E2). |
| **D-22-12** | **Only `nava_offboard` may move `deleting→deleted`** (state trigger checks `current_user`), so no other role, superuser included, can skip the delete job and its proof. Read with D1, which allows the move without naming the role. |
| **D-22-13** | **`nava_offboard` keeps SELECT on A's `tenants` and `tenant_offboarding` rows in `deleted`,** so a re-run of a finished delete prints the stored report and writes nothing (CI-7). Nothing else is readable in `deleted`. This widens D14 by two rows of tombstone data; the Solution Architect confirms it in the verdict. |
| **D-22-14** | **Pinned for the implementers:** the fence's lock key `hashtextextended('tenant_fence:' \|\| tenant::text, 0)`, `SECURITY DEFINER` owned by `nava_migrator`; the new 409 codes `tenant_not_suspended`, `suspension_too_recent`; Keycloak "non-default role" = any role but `default-roles-<realm>`, "service account" = `serviceAccountClientId` set; the Keycloak and Temporal steps of the delete each write one platform entry with their counts. |

## Files shared with other stories

| Files | Also changed by |
|---|---|
| `db/migrations/*`, `db/grants.yaml`, `db/audited-tables.yaml`, `internal/db/**`, `internal/tenancy/**` | S63, S67, S75, S69 to S73, S36 |
| `internal/outbox/**`, `internal/relay/**`, `internal/purge/**` (policy tests only) | S36, S77, S78 |
| `internal/onboard/**`, `internal/audit/**`, `internal/operatorcli/**`, `cmd/nava-operator/**` | S63, S67, S75 |
| `internal/identity/keycloak/**` | S67, S69, S70, S75 |
| `internal/server/**`, `api/**`, `sdk/ts/**` | S63, S67, S69 to S73, S75 |
| `temporal-server/**` | any Temporal allow-list change |

New and owned by S64 only: `db/tenant-tables.yaml`, `cmd/nava-offboard/**`, `internal/offboard/**`, `docs/operator/offboarding.md`, `docs/acceptance/S64/**`, `scripts/acceptance/s64.sh`.

## Upgrade, for an installation that already has tenants

1. Deploy the S64 release to every service before any tenant is closed: an older binary doesn't call the fence.
2. Issue `nava_offboard`'s credential on the operator host only.
3. Nothing is migrated in existing tenants' data; the new states are only reached by an operator.

## The cut

Nothing from ADR-022 is cut. Out of this plan, as the ADR defers: subject-erasure request workflow, export encryption, partition management, general retention (D23 part 2), Temporal-history erasure in a live tenant, `move` columns. Delete throughput (R8) is not measured: trigger, the first tenant over 1M rows.

## Invariants check (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P22-01 CI-3 (fence, filters); P22-02 CI-1, CI-4 (policies with the state clause, pinned); P22-06 CI-5 (B's checksums), CI-11 (shared accounts kept); P22-05 CI-12 (prefix check) |
| I2 tenant from a verified source | P22-03: tenant id parsed after the operator token is verified, tenant token 403; P22-04/06: id from the operator, as ADR-018 D11 |
| I3 least privilege | P22-02: `nava_offboard` no `BYPASSRLS`, member of nothing, column-limited UPDATE; P22-05: Terminate and List only |
| I4 write with its audit entry | P22-02: D15 carve-out, CI-8; P22-01: platform commit check on `legal_hold`; P22-06: one platform entry per job transaction |
| I6 only the relay starts workflows | P22-01: relay filter; P22-06 deletes the outbox first; `nava-offboard` only terminates |
| I7 safe to repeat | P22-03 repeat cases; P22-06 CI-7 (kill after each step and re-run) |
