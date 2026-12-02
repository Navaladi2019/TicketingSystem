# CI-12 on the merged S29 code (TICK-927)

ADR-009 CI-12 rerun on `main`, not the spike: the real `schema.backfill`
workflow, started by a real publish through the relay and run by the stack's
`nava-worker`, rewrites 100k records of one type while 4 live writers update
the same type through the real pipeline (one transaction per write, 20 ms
cadence, version conflicts retried and counted in the latency).

**Status: run on 2026-12-02 (TICK-927).** Results are in [RESULT.md](RESULT.md),
the raw data in `out/`, and the numbers in `docs/budgets.md` "Schema backfill
(ADR-009)". R1 tripped at pause 0.

## What it measures

| Measure | How |
|---|---|
| Live-write p95 change | p50/p95/p99 of the writers' transactions: 2 min alone before the publish (baseline), during the job, 1 min alone after (control) |
| Wall time | `schema_backfills.finished_at - started_at`, and publish to end |
| WAL bytes | `pg_wal_lsn_diff` from the publish to the job's end, also per rewritten record |
| Storage growth | `pg_total_relation_size` over every partition of `records`, `audit_log`, `schema_backfill_pending`, before and after |
| Sealer lag | every 5 s, now minus the tenant's oldest unsealed `audit_log` entry, the `audit_unsealed_oldest_seconds` query; the maximum against ADR-004 R-A2's 600 s alert |
| History events | `DescribeWorkflowExecution` history length, with the `nava-operator` certificate |

The seed's own create entries are sealed before the baseline starts, so the
lag during the job is the job's.

## Revisit triggers (checked by the harness, `Triggers` in the JSON)

| Trigger | Tripped when | Owner |
|---|---|---|
| R1 | live p95 > +25% at pause 0, or job wall > 30 min for 100k | Postgres & Data Modeling Specialist |
| R5 | max sealer lag > 600 s (ADR-004 R-A2) | Postgres & Data Modeling Specialist |
| R9 | > 25k history events for 100k | Technical Architect |

## How to run

On a fresh stack (`docker compose up -d`), inside the CPU slot:

```sh
sh docs/adr/ADR-009/spikes/ci-12-real/run.sh
# one run only: CI12_ONLY=0 (pause 0) or CI12_ONLY=start; a dry run: CI12_N=2000 CI12_BASELINE=20s
```

The stack needs a tenant with an audit seal lineage: run
`sh docs/acceptance/guide/tools/seed.sh` first and set
`CI12_TENANT=00000000-0000-4000-8000-0000000000a1`. A test failure does not
fail `run.sh` (the `tee` pipe), so read `out/ci12-<label>.log`.

It builds `TestCI12RealBackfill` (`internal/schemabackfill/ci12_perf_test.go`,
build tag `perf`, skipped without `CI12_PG_URL`), restarts `nava-worker` with
`NAVA_SCHEMA_BACKFILL_PAUSE_START` at the start value (500 ms) and runs it, then
again at `0s`, then puts the worker back on its default. The harness runs in a
container on the stack's `internal` network: the superuser over the Unix socket
volume (the only path `pg_hba.conf` opens to it), `nava_app` and `nava_worker`
through PgBouncer, Temporal with the operator certificate. Each run uses a
fresh type in the oldest active tenant (`CI12_TENANT` to pick another).

**Stack caveat.** The dev stack runs PostgreSQL with `fsync=off`,
`synchronous_commit=off` and `full_page_writes=off` (TICK-166). The harness
records these settings in the JSON. The WAL figure is therefore without
full-page images and is a floor; the spike's 4.0–4.1 KB per record had them on.

## The pause knob

`NAVA_SCHEMA_BACKFILL_PAUSE_START` (TICK-927) is the ADR-006 D10 controller's
start value and floor between pages: unset is 500 ms, `0s` turns the pause off.
A job records the value once, as a Temporal side effect behind a
`GetVersion("pause-start")` gate, so a worker restarted with another value
replays a running job unchanged, and jobs started before the change replay
with the old pacer.
