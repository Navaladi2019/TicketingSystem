---
type: adr
id: ADR-020
title: "512 Temporal history shards in production, and a server that refuses a wrong number"
status: ACCEPTED
date: 2026-12-16
issue: TICK-1585
rfc: RFC-044 decision D4 (docs/adr/ADR-020/rfc/RFC-044-d4-history-shards.md)
supersedes: none
---

# ADR-020: 512 Temporal history shards

**Status: ACCEPTED, 2026-12-16** by the Solution Architect. The decision was uncontested and needed no tie-break. Round 1: the Technical Architect approved and gave four points, all included here. The Security & Multi-Tenancy Reviewer has no objection, and the Postgres & Data Modeling Specialist raised none.

> **Amended by [ADR-027](ADR-027-encrypted-connections-and-outage-alert.md)** (ACCEPTED, 2026-12-26). The production configuration also encrypts and checks both database connections, and `temporal-server` refuses a store without that.

> **Amendment by [ADR-028](ADR-028-environments-and-where-customer-data-lives.md) (PROPOSED 2026-12-26, TICK-39).** Beside the shard check, `temporal-server` also checks that both its databases carry the label of its own environment and pod. Not in force until accepted.

> **Invariants source.** The project description defines no invariants, so that check is **incomplete**. Checked against ADR-001 I1–I9 instead: none changes.

**What changes:** before the first customer goes live, we settle one setting of our workflow engine (the software that runs automatic steps), and the engine refuses to start if that setting is wrong.
**Why:** after the engine's first start, the setting can't be changed without building its database again from empty. Today we only have small values for development, and a later correction would be ignored without an error.
**What you'll see when it's done:** a new production system starts with the number 512. If someone sets a smaller number, or a different number from the one it was created with, it stops with a message that names the number it found and the number it expects.

**Codes used below:**
- **Temporal** = the engine that runs our workflows. **History shard** (shard) = one of the fixed slices Temporal splits its workflows into; work in one shard takes turns. **History process** = the part of Temporal that looks after the shards.
- **Pod** = one full copy of the platform for a group of customers (RFC-044, the proposal for grouping customers on TICK-1585; not decided yet).
- **Compose** = the development setup, `compose.yaml`. **The two stores** = Temporal's two databases: `temporal` (running workflows) and `temporal_visibility` (the searchable list of them). **Sealing** = the workflow that chains audit entries so that tampering shows (ADR-004).
- **The load test** = the test proposed in RFC-044 that measures how many customers one copy can carry. It hasn't run. **T1, T2, T4** = the Temporal pages listed at the end. **I1–I9** = the platform's ground rules in ADR-001.

## Decision

| # | Decision |
|---|---|
| **D1 · number** | `numHistoryShards: 512` for every production Temporal. Compose stays at 4, and the in-memory development configuration at 1. |
| **D2 · production configuration** | A new file, `temporal-server/config/production.yaml`, holds 512 and is chosen with `--env production`. The repo has no production configuration today. |
| **D3 · name the environment** | `--env` has no default any more, in the program or in the image. Starting without it is an error. Today the image falls back to `development`, which keeps everything in memory: a production server started that way would lose every workflow at its next restart. |
| **D4 · too small is refused** | In any environment except `development` and `compose`, a number below 512 stops the start. This runs **before** `temporal.NewServer`, because that call already writes the number into a new database. It sits beside the existing start-up check, `checkSecurityConfig` (`temporal-server/cmd/server/check.go`). The message names the configured number and 512. |
| **D5 · a mismatch is refused** | In every environment, a number that differs from the one stored in the database stops the start. The check keeps the configured number, calls `temporal.NewServer`, and compares it with `cfg.Persistence.NumHistoryShards`, which the server overwrites with the stored number. The message names both numbers and says the stored one can't be changed. |
| **D6 · database connections** | `maxConns` limits the database connections to a store. `production.yaml` reads it for each of the two stores from an environment variable and has no default. The server refuses to start if either is missing or below 1. Compose's 20 and 10 were chosen for 4 shards, so they aren't a recommendation. **The server doesn't check the total.** The operator makes sure it fits PostgreSQL's `max_connections`, counted as in [Connection sizing](../budgets.md#connection-sizing), and the operations page says how. |

## Context it rests on

- **The number is permanent.** Temporal's documentation says it can't be changed after setup (T1).
- **A wrong number is hard to notice.** If the configured number differs from the stored one, Temporal v1.29.7 logs a warning and uses the stored one (`temporal/fx.go:802-809`).
- **Why 512.** It is Temporal's published figure for small production clusters, and even large ones rarely pass 4,096 (T2). Its starting ratio is one history process per 500 shards (T1), so 512 needs about one.
- **Why not 4.** By default each shard does one database write at a time (`history.shardIOConcurrency` = 1). If a write takes 5 ms (assumed), 4 shards manage about 800 a second. Sealing the audit log for 1,000 busy customers alone needs about 1,000 a second (our estimate: each busy customer starts one sealing workflow every 10 seconds, so 100 start per second, with about 10 writes each). With 512 shards that is about 2 a second per shard.
- **Why not more.** Each shard makes database calls even when idle (T4). By the same ratio, 4,096 shards need about 8 history processes. If customers are later grouped into pods, every pod would pay that.

## Consequences

- **One task:** D1 to D6 with their tests, plus the handbook pages for the Temporal server and operations. Commands that start the server without `--env`, such as a developer's `docker run` or a make target, must name it.
- **Existing development databases keep working,** because their configured and stored numbers are both 4.
- **Until the first production customer, 512 can still be changed** by creating the database again. So the load test should run before then: the Technical Lead plans it, and vknavaladi allots the machine time. It has no date yet. If it doesn't run in time, 512 stands.
- **After that,** another number means a second Temporal and moving the customers to it.

## Acceptance tests

| # | Test | Expected |
|---|---|---|
| CI-1 | A new PostgreSQL database, production configuration | Starts; the stored number is 512 |
| CI-2 | A new database, environment `production`, number 4 | Refused, and **nothing is written** to the database |
| CI-3 | A database created with 4, then configured with 512 | Refused; the message names 4 and 512 (today it starts with 4) |
| CI-4 | The same database, configured with 4 again in compose | Starts |
| CI-5 | No `--env`, in the program and in the image | Refused, with a message that lists the choices |
| CI-6 | Production configuration without `maxConns`, or with 0, for either store | Refused |

## Risks and residuals

| # | Residual | Owner | Revisit trigger |
|---|---|---|---|
| R1 | 512 is Temporal's general advice, not measured on our load | Solution Architect | With 512, the load test misses Temporal's published targets (95% of workflow starts within 150 ms, 95% of shard locks within 5 ms, T2), and with 2,048 it meets them |
| R2 | Someone could still start production with `--env compose`, which allows 4 | Technical Lead | An installer exists; it should always name `production` |

## Rejected options

| Option | Why |
|---|---|
| Keep 4 and raise it later | It can't be raised later. |
| 2,048 or 4,096 | More idle database work and more history processes in every installation, for a load we haven't seen. |
| Wait for the load test | The test only decides if 512 is wrong, and the safeguards are needed either way. |
| Trust the configuration file, with no check | Temporal ignores a later change, so a wrong first start would go unnoticed. |
| 512 in compose too | More idle work on every developer's machine and in CI, with no benefit there. |

**Dissent:** none.

**Sources, read 2026-12-16:** T1 = [Temporal server: history shards](https://docs.temporal.io/temporal-service/temporal-server). T2 = [Scaling Temporal: the basics](https://temporal.io/blog/scaling-temporal-the-basics) (2023). T4 = [Production checklist](https://docs.temporal.io/self-hosted-guide/production-checklist).

## Competitive Gate (ADR-008)

**Result:** N/A. An internal server setting and its start-up check: no limit, API, configuration or upgrade path that customers use changes. Parity: I1–I9 unchanged.
