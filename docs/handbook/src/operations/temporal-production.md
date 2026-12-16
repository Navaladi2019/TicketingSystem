---
title: "Temporal server in production"
section: operations
status: delivered
sources: [temporal-server/config/production.yaml, temporal-server/cmd/server/shards.go, temporal-server/cmd/server/environment.go, docs/temporal-server.md, docs/budgets.md]
adrs: [ADR-020]
tests: [TestProductionStartsWith512Shards, TestProductionWithFourShardsWritesNothing, TestStoredShardNumberCannotChange, TestProductionNeedsBothConnectionLimits, TestServeNeedsAKnownEnv]
---

How to configure the `nava/temporal-server` image outside the development stack. The settings are in `temporal-server/config/production.yaml`, which the image contains. The decision behind them is [ADR-020](../adr/adr-020.md).

**Always start it with `--env production`, never `compose`.** `compose` is the development stack's environment. It allows 4 history shards, and the first start stores that number for good (ADR-020 R2).

```sh
temporal-server --config /etc/temporal/config --env production --bootstrap
```

The image already passes `--config`, so a container needs only `--env production --bootstrap`. `--bootstrap` registers the `nava` namespace and is safe to repeat.

**Run exactly one server process.** This configuration doesn't support two on the same databases: they can't find each other, so each takes all 512 history shards and they keep taking them from one another. For an upgrade or a restart, stop the old process before you start the new one.

**Let clients reach only port 7233.** Keep 6933 (membership, no TLS or login) and 9090 (metrics, no login) on a private network.

## Before the first start: the schema

Create the role `temporal` and the databases `temporal` and `temporal_visibility`, both owned by that role. Then run the image's `setup-schema.sh` once. It replaces the image's entrypoint:

```sh
docker run --rm --entrypoint /bin/sh \
  -e PG_HOST=db.example -e PG_PORT=5432 -e PG_USER=temporal -e TEMPORAL_DB_PASSWORD \
  nava/temporal-server:<tag> /usr/local/bin/setup-schema.sh
```

The script reads `PG_HOST` (default `postgres`), `PG_PORT` (default `5432`) and `PG_USER` (default `temporal`), not `NAVA_TEMPORAL_DB_ADDR`. `TEMPORAL_DB_PASSWORD` is required; `-e` without a value passes it on from your shell. Running the script again is safe.

## Variables

| Variable | Needed | Meaning |
|---|---|---|
| `NAVA_TEMPORAL_DB_ADDR` | yes | PostgreSQL as `host:port`, for both databases |
| `TEMPORAL_DB_PASSWORD` | yes | Password of the database role `temporal` |
| `NAVA_TEMPORAL_DB_MAX_CONNS` | yes | Connection limit for the database `temporal`, 1 or more |
| `NAVA_TEMPORAL_VISIBILITY_DB_MAX_CONNS` | yes | Connection limit for the database `temporal_visibility`, 1 or more |
| `NAVA_TEMPORAL_CERT_DIR` | no | Certificates; default `/etc/temporal/certs` |
| `NAVA_TEMPORAL_FRONTEND_BIND_IP` | no | Address the frontend listens on; default `0.0.0.0` |
| `NAVA_TEMPORAL_METRICS_ADDR` | no | Metrics listener; default `0.0.0.0:9090` |

**The connection to PostgreSQL is not encrypted** by this configuration, and that includes the password exchange. Keep it on a private network. Encryption will be decided for all services together.

## 512 history shards are permanent

Temporal splits its workflows into a fixed number of history shards. The first start writes the number into the database, and it can't be changed afterwards. `production.yaml` sets 512, with no variable to override it.

- **Before the first customer is live,** the number can still change: create both databases again with another number. Every workflow in them is lost.
- **After that, 512 is permanent.** Another number means a second Temporal and moving the customers to it.

## Choosing the connection limits

The one server process runs four services, and each opens its own connections to both databases:

```
Temporal's connections = 4 × (NAVA_TEMPORAL_DB_MAX_CONNS + NAVA_TEMPORAL_VISIBILITY_DB_MAX_CONNS)
```

Add every other line of [Connection sizing](../../../budgets.md#connection-sizing). The sum must fit in PostgreSQL's `max_connections` minus its reserved connections (`superuser_reserved_connections`, and `reserved_connections` if set).

**The server doesn't check this total.** It only checks that each limit is 1 or more. If the total is too high, PostgreSQL refuses connections under load, to any service.

For example, limits of 20 and 10 allow 4 × 30 = 120 connections. Those are the development stack's values, chosen for 4 shards. They are not a recommendation for 512.

## When it refuses to start

The process exits with an error and prints the reason.

| Message contains | Cause | What to do |
|---|---|---|
| `--env is required` or `unknown --env` | No environment, or one with no file in the config directory. The message lists the choices | Start with `--env production` |
| `numHistoryShards is 4: environment "production" needs at least 512` | The configuration was changed to a smaller number. Nothing was written to the database | Restore 512 |
| `numHistoryShards is 512, but this database was created with 4` | The database holds another number, for example after a first start with `--env compose` | If the database holds nothing to keep, create both databases again. Otherwise stop and ask the platform team |
| `maxConns of the … store` | A connection limit is missing or below 1. The message names the store | Set the variable |
| `ConnectAddr: zero value` | `NAVA_TEMPORAL_DB_ADDR` is missing | Set it to `host:port` |

The security refusals (certificates, dynamic configuration) are in [docs/temporal-server.md](../../../temporal-server.md).
