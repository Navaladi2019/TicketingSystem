---
title: "Workflows"
section: workflows
status: delivered
sources: [internal/outbox/outbox.go, cmd/nava-worker/main.go, internal/datesweep/workflow.go]
---

Durable work runs on Temporal, and it is entered only through the transactional outbox (ADR-001 I6). The workflow kinds the relay starts:

| Kind | Build | Runs in the stack | Page |
|---|---|---|---|
| `audit.seal` | production | yes | [Audit sealer](audit-seal.md) |
| `nava.interpreter` | production (fakes in `interptest`) | yes, since S11b | [Workflow interpreter](nava-interpreter.md) |
| `field_index.coordinator` (and its child runs) | production | yes, since S21 | [Field-index backfill and removal](field-index-backfill.md) |
| `schema.backfill` | production | yes, since S29 | [Schema backfill](schema-backfill.md) |
| `date.sweep` | production | yes, since S77; used once a tenant publishes a date trigger (S78) | [Date sweep](date-sweep.md) |
| `run.check` | production | yes, since S89 | [Hourly run check](run-check.md) |

Start with [the durable path](outbox-relay-worker.md): how a row becomes a workflow start or signal, the relay's outcomes, the idempotency keys and the `workerguard` interceptor every workflow runs behind.

[Named actions](named-actions.md) (S80) aren't a workflow kind. A person runs one through the API, in one save, and it can start `nava.interpreter` workflows.

Onboarding, group sync and purge are batch jobs, not workflows: they import no Temporal package. Onboarding appears on the durable path page only as the producer of a tenant's first `audit.seal` row.

## How the names are checked

The build parses the names from the Go source (`GoRegistry` in `docs/handbook/build/build.py`):

- `workflows:` must be a kind in the closed list in `internal/outbox/outbox.go`, and every kind must be registered by a `RegisterWorkflow` function.
- `activities:` must be a name registered by `(*seal.Activities).Register`, `(*datesweep.Activities).Register`, `(*interp.Activities).Register` or `(*workerguard.Activities).Register`, or by the field-index backfill's or the schema backfill's `Register` (the list is `GO_REGISTER_FUNCS` in the build).
- Every `.Register(w)` and `RegisterWorkflow(w)` call in `cmd/nava-worker` must go through one of those registration functions, so a registration added in the worker cannot bypass the parsed names.
- A page in this section that names workflows also says which build registers them (`build: production` or `build: interptest`). The build cannot see that, because `package main` decides it; a reviewer checks it against `cmd/nava-worker`.

The build fails if the parser finds no kind or no registration, so it cannot pass silently. Timeouts and retry policies are quoted by hand, with the `file:line` of each in the page's `sources:`; the build checks that each file has those lines, and the reviewer checks what they say against the footer sha.
