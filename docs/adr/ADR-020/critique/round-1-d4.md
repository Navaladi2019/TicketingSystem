# RFC-044 round 1: what the reviewers said about D4

Extracts from TICK-1585, 2026-12-16. Only the parts about the shard count are kept here.

## Technical Architect: APPROVE

The text below is copied from the review. `[T2]` is listed in the RFC extract.

### D4: `confirmed`

- **A mismatch only logs a warning,** and the stored number wins (`temporal/fx.go:802-809`).
- **512 is Temporal's recommendation** for small production clusters; above 4,096 is rare [T2].
- **512 doesn't depend on the load test.** By default each shard does one database write at a time (`history.shardIOConcurrency` = 1). At an assumed 5 ms per write, 4 shards give about 800 a second, below the RFC's own estimate of 1,000. With 512, even 10,000 busy tenants would need only about 20 a second per shard. PostgreSQL would be the limit first (inferred).

**Non-blocking, for the task:**
1. **Order matters.** Check "below 512" before `temporal.NewServer`, which already writes the number into a new database.
2. **Where to compare.** `checkSecurityConfig` has no database access. Keep the configured number, call `NewServer`, then compare it with `cfg.Persistence.NumHistoryShards`: the server overwrites that field with the stored number. The planned 4-then-512 test proves this.
3. **The environment name is a weak guard.** The image starts with `--env development`, which is an **in-memory** database with 1 shard (not 4). Production started without `--env production` would lose every workflow at a restart. Remove that default, so the environment must be named.
4. Set `maxConns` in `production.yaml` deliberately; the compose value of 20 was chosen for 4 shards.

## Security & Multi-Tenancy Reviewer

> **D4** · 512 shards: No security objection

## Postgres & Data Modeling Specialist

The review covered sections 5.1 and 5.4 of the RFC (the data layer of a move) and raised nothing about D4.

## CTO ruling

> No reviewer objects to D4, so write it now as `PROPOSED`, on its own docs PR with the `.md` and `.html`. Include the Technical Architect's four D4 points. It shouldn't wait for the move design.
