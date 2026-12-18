# RFC-044, decision D4: history shards (round 1 text)

This is section 3.1 of RFC-044 as reviewed in round 1 on TICK-1585, 2026-12-16, copied without changes. The rest of RFC-044 (customer pods and moving a customer) is still under review and will be archived with its own ADR. "SP-2" and "candidate C" refer to that text. Where this text and ADR-020 differ, **ADR-020 wins**: it adds the four points from the Technical Architect.

### 3.1 D4: history shards (can be accepted alone)

**Decision: `numHistoryShards: 512` for every production Temporal. Development and CI stay at 4.**

| Number | For | Against |
|---|---|---|
| 4 (today, compose) | Little idle work on a laptop | Nearly all work queues behind 4 slices. Temporal treats very low counts as test setups [T1] |
| **512** | Temporal's published figure for small production clusters [T2]. About one history process is enough: its starting ratio is one per 500 shards [T1] | A ceiling, if one pod must carry everybody |
| 2,048 or 4,096 | More room in one pod. Temporal says even large clusters rarely pass 4,096 [T2] | By the same ratio, about 4 to 8 history processes per pod. Every shard makes database calls even when idle [T4]. Paid in every pod, for load that pods are meant to spread |

**Facts checked in the pinned server source (v1.29.7):**
- **A later change is ignored without an error.** If the configured number differs from the stored one, the server logs a warning and uses the stored one (`temporal/fx.go:802-809`). An installation first started with 4 would stay at 4 after someone "fixed" the file.
- **Replication between two Temporals needs counts that are multiples of each other** (`service/history/replication/poller_manager.go:45-51`). We don't plan to use it; a power of two keeps it possible.

**Rough load check (arithmetic from our own intervals, not a measurement).** With 1,000 tenants all busy, sealing starts 100 workflows a second. At about 10 state changes each (my estimate), that is 1,000 a second: about 2 per shard with 512, and 250 per shard with 4.

**What to build (one task):**
1. `temporal-server/config/production.yaml` with 512, chosen with `--env production`. The repo has no production configuration today.
2. The server's start-up check, beside `checkSecurityConfig` (`temporal-server/cmd/server/check.go`), refuses to start:
   - in any environment except `development` and `compose`, if the number is below 512;
   - in every environment, if the stored number differs from the configured one. The message names both and says that the number can't be changed.
3. Tests: each refusal; a fresh database stores 512; a database created with 4 and configured with 512 is refused (today it starts).
4. Handbook: the Temporal server page and the operations page.

**If the load test later disagrees.** Until the first production customer, the number is free to change, because the database can be created again. So the test should run before then. If it can't, 512 stands. After go-live, a different number means a new pod and moving tenants into it, which candidate C makes possible.

**Sources**
- [T1] [Temporal server: history shards](https://docs.temporal.io/temporal-service/temporal-server): the count can't be changed; one shard suits only testing; start at one history process per 500 shards.
- [T2] [Scaling Temporal: the basics](https://temporal.io/blog/scaling-temporal-the-basics) (2023): 512 for small production clusters, rarely above 4,096; start-latency and shard-lock targets.
- [T4] [Production checklist](https://docs.temporal.io/self-hosted-guide/production-checklist): more shards mean more database calls when idle.
