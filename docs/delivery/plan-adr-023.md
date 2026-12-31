---
type: plan
id: PLAN-023
title: Implementing ADR-023 (connectors and stored secrets)
adr: "[[ADR-023-adapters-and-secrets]] (ACCEPTED 2026-12-25, TICK-1325; PR #1449, `main` at `d3ccc7193`)"
issue: TICK-1658 (plan), TICK-20 (Epic 17)
status: APPROVED (Solution Architect, 2026-12-25, on TICK-1658); D-23-3 and D-23-4 updated for cloud models first (PLAN-013 D-13-17), APPROVED (Solution Architect, 2026-12-26, on TICK-1342)
date: 2026-12-25
owner: Technical Lead
---

# PLAN-023: connectors and stored secrets

> **Order, 2026-12-27** (vknavaladi, [decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md)): S85 stays open beside S36 and S80; S72 is paused. S86 follows S38, before S40.

## Summary

**What ships, in order.** One library lands on `main` now. Then story **S85**: the encrypted store, the key command `nava-secrets`, and the connector registry. S85 is what S34 (webhooks) has been waiting for. Then story **S86**: customers use their own AI model with its key.

| Order | Issue | Role | What | ADR-023 | Depends on |
|---|---|---|---|---|---|
| 1 | TICK-1663 P23-01 | `core-dev` | Encryption, values that can't be printed, key files, the check on who may unlock. **Starts on approval**, into `main` | D2, D3, D6, D9 (1); CI-K2, CI-K3 (part) | — |
| 2 | **TICK-1661 S85** | Technical Lead | Story: the store and the registry | | P23-01, S71 |
| | TICK-1664 P23-02 | `postgres-dev` | Three tables, `nava_rekey`, grants, policies | D1, D3, D8, D14, D16 | story start |
| | TICK-1665 P23-03 | `core-dev` | `Put`, `Replace`, `Delete`, `Load`; `nava-secrets`; CI-K1, K5, K6, K7, K10 | D5, D8, D10 to D13 | P23-01, P23-02 |
| | TICK-1666 P23-04 | `backend-dev` | Public key files and pepper in `nava-core`; secret-bearing routes; CI-K4 (part), CI-K8. **Standalone PR into `main`** (2026-12-26) | D3, D7 | P23-01, S71 |
| | TICK-1667 P23-05 | `backend-dev` | Catalogue, webhook port, `webhook.generic`, `/api/v1/adapters`, upgrade check; CI-A1 to A4 | D15 to D17, D19 | P23-02 |
| | TICK-1668 P23-06 | `qa` | Stack, key-mount check, runbook, kit | D9 (2) | P23-03 to P23-05 |
| | TICK-1669 P23-07 | Technical Lead | Handbook update | | all above |
| 3 | **TICK-1662 S86** | Technical Lead | Story: customers' own model keys | | S85, S38 |
| | TICK-1670 P23-08 | `postgres-dev` | Link from the model to its key; the worker's read rights | D3, D4 | story start |
| | TICK-1671 P23-09 | `backend-dev` | Model API with a key, `ai.model` in the catalogue; CI-K9, CI-K7 | D4, D5, D16, D19 | P23-08 |
| | TICK-1672 P23-10 | `core-dev` | The worker opens the key and calls through `adapter.Invoke`; CI-K4, CI-A2, CI-A3 | D3, D6, D18 | P23-08 |
| | TICK-1673 P23-11 | `qa` | Kit | | P23-09, P23-10 |
| | TICK-1674 P23-12 | Technical Lead | Handbook update | | all above |
| gate | TICK-1675 | Technical Lead | **Go-live gate Q1:** the owner names the two key holders | TICK-41, Q1 | — |

**The one risk that matters most: a key rotation that loses a secret or makes a customer's request fail.** A lost wrap can't be repaired; the customer has to enter the secret again. The spikes found three ways to lose one (T13, T25, T28c). Each is a named regression case in P23-03, which the Postgres specialist reviews for locking.

**Second risk: waiting.** S85 needs the database, API and server files that S71 is changing now, so it starts after S71 is merged. That moves S34 too. P23-01 doesn't wait.

## Task graph

```mermaid
flowchart LR
  X["S71 merged"]:::ext
  P1["P23-01 encryption<br/>into main, now"]
  subgraph SA["S85 store and registry"]
    P2["P23-02 schema"] --> P3["P23-03 store functions,<br/>nava-secrets"]
    P2 --> P5["P23-05 connector<br/>registry"]
    P4["P23-04 nava-core keys,<br/>secret-bearing routes"]
    P3 --> P6["P23-06 stack, kit"]
    P4 --> P6
    P5 --> P6
    P6 --> P7["P23-07 handbook"]
  end
  subgraph SB["S86 customers' model keys"]
    P8["P23-08 schema"] --> P9["P23-09 API"]
    P8 --> P10["P23-10 worker"]
    P9 --> P11["P23-11 kit"]
    P10 --> P11
    P11 --> P12["P23-12 handbook"]
  end
  X --> P2
  X --> P4
  P1 --> P3
  P1 --> P4
  P7 --> S34["S34 webhooks<br/>PLAN-012"]:::ext
  P7 --> P8
  S38["S37, S38 merged<br/>PLAN-013"]:::ext --> P8
  classDef ext fill:#eee,stroke:#999,color:#222,stroke-dasharray: 4 3
```

```mermaid
gantt
  dateFormat YYYY-MM-DD
  axisFormat run %j
  title Order in agent runs, from the start of each story (guesses)
  section Before S85
  P23-01 :a, 2026-01-01, 2d
  section S85
  P23-02 :b, after a, 2d
  P23-04 :d, after a, 2d
  P23-03 :c, after b, 3d
  P23-05 :e, after b, 2d
  P23-06 :f, after c e d, 2d
  P23-07 and acceptance :g, after f, 1d
  section S86
  P23-08 :h, after g, 1d
  P23-09 :i, after h, 2d
  P23-10 :j, after h, 2d
  P23-11 :k, after i j, 1d
  P23-12 and acceptance :l, after k, 1d
```

**Critical path:** S71, P23-02, P23-03, P23-06, P23-07, then S34. **Estimate:** 1 to 3 runs per task, 13 to 21 in all, plus reviews. These are guesses based on tasks of similar shape. P23-03 is the widest. No step needs a CPU slot: the time to open a secret (budget 1 ms at p99) is measured in S34's latency run (TICK-1322).

## Interface contracts

The exact text is in the task that produces it; this table says who relies on it.

| # | Contract | Written in | Used by |
|---|---|---|---|
| **C1** | `internal/secret` (`Value`, `Kind`, `Sealed`, `Seal`, key files) and `internal/secret/open` (`Opener`, `Rewrap`) | TICK-1663 | P23-03, P23-04, P23-10, S34, S41, S43 |
| **C2** | Tables, columns, role, grants | TICK-1664 | P23-03, P23-05, P23-08, S34, S64 |
| **C3** | `Put`, `Replace`, `Delete`, `Load` and their errors; the commands and exit codes of `nava-secrets` | TICK-1665 | P23-06, P23-09, P23-10, S34, S41, S43 |
| **C4** | Key and pepper settings; `idempotency.SecretRoutes`; `x-nava-secret` | TICK-1666 | P23-09, S34, S41 |
| **C5** | `catalog.Enabled`, `catalog.EnsurePinned`, `adapter.Descriptor`, the webhook port and its suite, the two routes | TICK-1667 | P23-09, P23-10, S34, S43 |
| **C6** | `ai_model_config` link, `deleted` state, worker rights | TICK-1670 | P23-09, P23-10 |
| **C7** | `adapter.Invoke`; `ChatRequest.Credential` | TICK-1672 | S41, S44, TICK-704 |

## What changes in other plans

| Issue | Change |
|---|---|
| **PLAN-012** C1, C3, D-12-3, D-12-15 | New signatures; hash columns for `a2a-bearer`; the gate is S85 instead of "Epic 17". Edited in this PR |
| TICK-1317 (S34 schema) | `secret_current_sha256`, `secret_previous_sha256`, `credential_ref` and Security's `CHECK`; foreign keys to the store; `nava_inbound`'s read rights on the three tables |
| TICK-1318 (S34 API) | Uses `Put`, two slots, `Delete`, `EnsurePinned`; pepper from a file; the create and rotate routes are secret-bearing |
| TICK-1319 (`nava-inbound`) | `Load` in tx1, `Open` after it; `webhook.generic` and the start-up rule now come from P23-05; the inbound key file |
| TICK-1322 (S34 stack) | Mounts the inbound private file into `nava-inbound` only; measures the time to open a secret |
| **PLAN-013** C5, D-13-4 | New signatures, D4's destination rule; credentialed models are S86. Edited in this PR |
| TICK-1330, TICK-1350 (S37) | Stay without credentials and refuse them until S86, whichever of S37 and S85 is first |
| TICK-1348 (S37 tables) | `ai_model_config.adapter` holds the catalogue key `ai.openai_compatible`, not `openai_compat` |
| TICK-1334 (S41) | Adds the kind `agent_credential`; follows D4; calls through `adapter.Invoke` |
| TICK-1336 (S43) | Adds the kind `a2a_callback`; compares hashes; owns the five callback tests of ADR-023 |
| TICK-1606, TICK-1610 (S64) | The three tables in the manifest; delete owners, then wraps, then secrets; "revoke at the provider" counts in the report (D-23-8) |

## Decisions this plan makes

| # | Decision |
|---|---|
| **D-23-1** | **Two stories, split by who can try them:** S85 by an operator and an admin, S86 by an admin with a model. The store and the registry share one story, because both change the same database and API files and S34 needs both. Two stories would run one after the other, with a second kit and handbook round. |
| **D-23-2** | **P23-01 starts now, outside any story,** as TICK-1316 did (branching exception "task with no parent story"). It is pure code in a new package, and an error there is the hardest to repair later. |
| **D-23-3** | **Replaced 2026-12-26** (vknavaladi, up to three open stories, `branching-strategy.md`): S85 starts after S71 is merged, beside S72 and S36, under the conditions in "S85 beside S72 and S36" below. It no longer waits for S80. Before: **S85 starts when S71 and S80 are merged, and is never open together with S36, S37 or S64.** They share migrations, grants, `api/` and `internal/server`. Whichever is ready first goes first; if S85 and S37 are ready together, S37 goes first, because the owner released it (D-13-14). If S37 then stops to wait for its CPU slot (SP-1), the Technical Lead raises the clash with the CTO. **2026-12-26:** SP-1 no longer needs a slot (PLAN-013 D-13-17). **2026-12-27:** S80 takes S72's place beside S85 ([decision of 2026-12-27](decisions/2026-12-27-workflows-ai-connectors-first.md)). |
| **D-23-4** | **S86 waits for S38,** although ADR-023 says that customer keys need only the store. Before S38 no workflow step calls a model, so nobody could see the key work. S86 is a new story, not part of S37, so milestone 1 doesn't wait for S85. **Changed 2026-12-26** (vknavaladi, cloud models first; PLAN-013 D-13-17): S86 now comes before S40, so milestone 1 does wait for S85 and S86. |
| **D-23-5** | **`tenant_adapter` gets an `id` column** that RFC-049 §5 doesn't list. The audit check at commit needs a uuid that names the row. The key stays `(tenant_id, adapter_key)`. |
| **D-23-6** | **`webhook.generic` is built in S85, not in TICK-1319.** The suite needs a real adapter, and the kit something to switch on. The start-up rule of D15a sits in the registry, with its unit test there; CI-D9 stays S34's, run against `nava-inbound` in TICK-1319. |
| **D-23-7** | **S86 adds `DELETE /api/v1/ai/models/{id}`.** D4 says that deleting an owner deletes its secrets, and S37 has no way to delete one. The rows stay, marked `deleted`, because runs refer to them; the secrets go. Setting `credential: null` makes a version without a key, and older versions keep theirs for runs pinned to them (D5). |
| **D-23-8** | **S64 and S85 can be built in either order. Whichever comes second** adds the three tables to `db/tenant-tables.yaml` (`delete: rows`; the secret tables `export: none`), gives `nava_offboard` its rights and policies, and orders the delete: owners, wraps, secrets. The same holds for `nava_rekey`, which doesn't take S64's fence. |
| **D-23-9** | **Q1 can't be missed: three stops.** Outside development, `nava-secrets keygen` refuses to run without two different holder names. It is the first entry of the new `docs/operator/go-live.md`. And TICK-1675 stays open under Epic 17 until the names are there. Building doesn't wait. |
| **D-23-10** | **Cut: screens** for connectors and AI model keys. ADR-023 defines only the API. Trigger: the first admin story for integrations or AI models. It starts with the UX Design Lead's Stitch design. Owner: Technical Lead. **2026-12-27:** the screens are now TICK-1872, in `backlog` and not planned yet. |
| **D-23-11** | **`Invoke` ships in S86,** with its first caller. In S85 it would have none. A model call has no idempotency key, so `Invoke` never retries it. The activity's attempts stay as ADR-012 set them. |
| **D-23-12** | **Rights are granted with the role or caller that needs them:** `nava_inbound`'s in S34, where the role is created; `nava_worker`'s in S86, so S85 leaves no running service able to unlock anything. |
| **D-23-13** | **The pepper is a file** (`NAVA_INBOUND_FINGERPRINT_PEPPER_FILE`), as RFC-049 §4 says. TICK-1318 had an environment variable. It arrives in S85, because D7 needs it first. |
| **D-23-14** | **No grooming meeting** (as D-12-9, D-22-8): three reviewers checked the design and its tests twice. The comprehension check ran on both stories (no blockers; unclear terms are now explained). The readiness check ran on P23-01 and found three blockers, all answered in its body. The other tasks get theirs before their story is released. |

### Where S85 differs from RFC-049

Noted on 2026-12-29, when S85 was built (TICK-1665, PR #1527). RFC-049 stays as it is.

| RFC-049 | The code | Why |
|---|---|---|
| §5: a secret's id is a random uuid | It is a UUIDv7 | The lint rule `tools/navalint/uuidv7` (TICK-963) refuses random UUIDs outside tests. ADR-001 itself doesn't require UUIDv7 here. An id gives no access. The routes of the owning resource never return it (D4); the tenant's own audit log shows it |
| §3 lists no such error | **Contract C3 gains `ErrNoActor`:** a write without a principal in the context is refused | Its audit entry must name one. `catalog.EnsurePinned` (C5) does the same, with `catalog.ErrNoActor` |
| §3: `ErrNotFound` means unknown, another tenant's or the wrong kind | `Load` also returns it for a secret without a wrap that the role can see, and counts it in `nava.secrets.no_wrap` | There is nothing to open. **S34 and S86:** the alert on `ErrKeyUnavailable` doesn't fire for deleted wraps, so export this metric and alert on it too |
| §4: `status` counts a secret without any wrap under `no_expected_wrap` too | It counts it only under `no_wrap` | `rekey` can't repair such a secret. `status` still exits with 4 |

### No database connection is left after S85

`nava_rekey` takes the last 2 of the 247 connections (`docs/budgets.md`, "Connection sizing"). **S34 (TICK-1317, the role `nava_inbound`) and any other story that adds a pool must make room first:** raise `max_connections` or shrink another pool, in the same PR that adds the pool. `TestConnectionBudgetFits` fails otherwise. ADR-016-A1 already decides 300. Whichever story comes first makes that change; PostgreSQL must restart for it.

**Open point, for the first task that removes a whole connector** (review of TICK-1667): `nava-db precheck` tells the operator to move each tenant to another version. When the connector itself is gone, there is no such version, and no route deletes the `tenant_adapter` row. That task has to answer how the rows go.

## Files

| Story | Files and packages |
|---|---|
| P23-01 | `internal/secret/**` (new) |
| S85 | `db/migrations/*`, `db/grants.yaml`, `db/audited-tables.yaml`, `internal/db/catalog/**`, `internal/audit/subjects/**`, `internal/tenancy/isolation/**`, `internal/secret/**`, `cmd/nava-secrets/**` (new), `internal/adapter/**` (new), `internal/preupgrade/**`, `internal/platform/{config,idempotency}/**`, `internal/server/adapters*.go` and routes, `cmd/nava-core/**`, `api/**`, `sdk/ts/src/generated/**`, `compose.yaml`, `deploy/compose/**`, `.github/workflows/ci.yml`, `docs/operator/**`, `docs/acceptance/S85/**` |
| S86 | `db/migrations/*`, `db/grants.yaml`, `internal/db/catalog/**`, `internal/adapter/**`, `internal/ai/model/**`, `internal/ai/settings/**`, the model-call activity from S38, `internal/server/ai_models*.go`, `cmd/nava-worker/**`, `api/**`, `sdk/ts/**`, `deploy/compose/**`, `docs/acceptance/S86/**` |

### S85 beside S72 and S36

Compared on 2026-12-26 from the task texts, `main` and S71's branch. S72 is guest tickets, S36 is workflow positions. Files that `branching-strategy.md` lets stories share as they are aren't repeated here.

| Files | Changed by | How it is settled |
|---|---|---|
| `internal/platform/config/`, `cmd/nava-core/`, `compose.yaml`, `.env.example` | S72 (P17-17d: `nava-core` reads the guest code key), S85 (P23-04: key files; P23-06: mounts; P23-02: the password of `nava_rekey` in the `db-roles` service of `compose.yaml`) | P17-17d's settings part goes into `main` first, as TICK-1726 PR 1. After that S72 doesn't touch these files |
| `internal/server/api.go`, outside route registration | S72 (P17-17d: the claim limit), S85 (P23-04: the idempotency middleware) | P23-04 goes into `main` as a standalone PR, before P17-17d's second PR starts. After that S85 only registers routes there |
| `internal/records/pipeline/pipeline.go` | S72 (P17-17b: `rowOf`), S36 (P24-01: `AfterLock`) | `AfterLock` goes into `main` first, as TICK-1676 PR 1, before P17-17b starts |
| `internal/db/catalog/policy.go` | S85 adds four entries for `nava_rekey`; S36 (TICK-1589) **changes three existing ones**: `outbox_purge`, `outbox_purge_select`, `workflow_ref_purge_select` | Allowed by the CTO (2026-12-26, TICK-1661), on the conditions below |
| `sdk/ts/src/` | S72 writes the new calls; S85 | S85 only regenerates `sdk/ts/src/generated/` |
| `docs/acceptance/guide/build/collection.py` | S72, S85 | Each story writes its requests in its own `kits_s<NN>.py`. Only S72 changes the existing step S70.13 |
| `.github/workflows/ci.yml` | S85 (image of `nava-secrets`), perhaps S36 (P13-08) | S85 only. S36 puts its job in a new workflow file |

**CTO ruling on `policy.go`:** S36 may change those three entries while S85 is open.
- **Only these three.** `workflow_ref_purge`, which decides what may be deleted, stays exactly as it is. It shares the `refExpired` text with `workflow_ref_purge_select`, so S36 changes only the `_select` entry, not `refExpired`.
- **`workflow_ref_purge_select` becomes `USING (true)`,** so the purge role sees every customer's open runs. It may read only the columns TICK-1589 names, besides those it reads today. TICK-1589's tests show that it can't read any other column or delete an open run.
- **In a merge conflict** S36's new version of the three wins, and S85's four entries stay.
- The CTO still signs off both PRs that change `policy.go`, and the security review stays.

P23-04 is safe on `main` without S85: no `/api/v1` write carries a secret today, so without the pepper file no existing request is refused. The readiness check of each story repeats this comparison before its branch is created.

## Tests: who owns what

| Test | Owner |
|---|---|
| CI-K1, K5, K6, K10 | P23-03 |
| CI-K2 | P23-01 |
| CI-K3 | P23-01 (dependencies), P23-02 (grants), P23-06 (mounts); `nava_inbound`'s grants S34; `nava_worker`'s P23-08 |
| CI-K4 | P23-04 (stored replies), P23-09 (API), P23-10 (worker, provider error); webhook secrets S34 |
| CI-K7 | P23-03 (store), P23-09 (models); webhook slots S34 |
| CI-K8 | P23-03, P23-04; `nava-inbound` S34; `nava-worker` P23-10 |
| CI-K9 | P23-09 (API), P23-10 (runs, redirects) |
| CI-A1, A4 | P23-05 |
| CI-A2, A3 | P23-05 (registry), P23-10 (clients, second worker); webhook endpoints S34 |
| CI-D9 | S34 (TICK-1319) |
| Callback secret, five tests | S43 |

## Invariants (ADR-001)

| # | Where it is enforced |
|---|---|
| I1 tenants apart | P23-02 and P23-08: forced row-level security, pinned policies, cross-tenant tests; P23-10: clients per tenant |
| I2 tenant from a verified source | P23-03: only from the transaction, never an argument |
| I3 least privilege | P23-02, P23-08; P23-01 and P23-06 fix which program holds which key |
| I4 a write commits with its audit entry | P23-02 (commit check), P23-03, P23-05 |
| I6 only references in workflow history | P23-10: CI-K4 on the history |
| I7 safe to repeat | P23-03: stop and repeat anywhere; P23-04: replays |

## The cut, said out loud

- **Screens** (D-23-10).
- **Moves between pods:** `rekey --tenant` and cancelling a move. Trigger: ADR-021 is released. PLAN-021 takes them.
- **As ADR-023 defers:** other ports, customers' own master key, a separate key service, third-party connectors. Each has its trigger there.
- Nothing from I1 to I9 is cut.

## Open items

| Item | Owner | Needed for |
|---|---|---|
| **Q1:** who are the two key holders? | Owner (vknavaladi), TICK-1675 | Go-live, not building |
| S71 merged; TICK-1726 PR 1 in `main` before P23-06, P23-04 in `main` before P23-05's routes | Technical Lead | Starting S85 |
