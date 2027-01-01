---
title: "Hourly run check (run.check)"
section: workflows
status: delivered
build: production
workflows: [run.check]
activities: [run.check.Book, run.check.Check]
adrs: [ADR-024, ADR-001, ADR-024-E1, ADR-024-E2]
stories: [S89]
invariants: [I1, I2, I6]
tables: [workflow_ref, outbox, workflow_definition_versions]
packages: [internal/runcheck, internal/runcheck/temporalstatus, internal/outbox, internal/workflowdefs, cmd/nava-worker]
sources:
  - docs/operator/run-check.md
  - internal/runcheck/check.go
  - internal/runcheck/chain.go
  - internal/runcheck/status.go
  - internal/runcheck/workflow.go
  - internal/runcheck/activities.go
  - internal/runcheck/metrics.go
  - internal/runcheck/temporalstatus/temporalstatus.go
  - internal/outbox/runcheck.go
  - deploy/compose/prometheus/rules/runcheck.yml
tests:
  - TestWhatEachAnswerDoes
  - TestWhichRunsAreAskedAbout
  - TestACheckStaysInItsTenant
  - TestTheFlagComesAndGoes
  - TestPagesAndSilence
  - TestStopFinishAndCheckAtOnce
  - TestARunThatClosesMeanwhileKeepsItsOutcome
  - TestThePortAsksOnlyAboutTheVerifiedTenantsRuns
  - TestEnqueueRunCheck
  - TestRunCheckRolloutBooksOneCheckPerTenantWithWorkflows
  - TestIntervalFromEnv
  - TestWorkflowBooksThenChecksAndStartsNothing
---

## In plain words

A workflow run closes its own row when it ends. A run that dies in Temporal, for example because someone terminated it, cannot do that, and would look open for ever. Once an hour, one background job per tenant asks Temporal about every open run that stands still. It closes the dead ones and marks the ones that cannot go on, so that an operator is alerted.

## How it works

```mermaid
flowchart LR
  O[outbox row run.check] --> R[relay] --> B[Book: the next check]
  B --> C[Check]
  C -->|open runs that stand still| P[(workflow_ref)]
  C -->|status of one run| T[Temporal]
  C -->|close, flag or clear| P
```

- **One tenant at a time.** The tenant comes only from the worker guard. The adapter `internal/runcheck/temporalstatus` builds the workflow id from a row it reads as that tenant, so a check cannot ask about another tenant's run.
- **Only a status comes back.** Neither Temporal's raw answer nor an error's text is returned, logged or stored.
- **No answer is not an answer.** Only Temporal's own "no such workflow" counts as unknown. A refused or timed-out question leaves the run alone, and is logged and counted.
- **The first close wins.** Every write names an open run, so a stop, the run's own close and the check can happen at the same moment.

## What each answer does

| Temporal says | The check |
|---|---|
| still running | leaves the run open. After 5 failed tries of the same workflow task it is marked "needs attention"; the mark goes when the run moves again |
| completed | closes it as "result not recorded" |
| failed or timed out | closes it as `failed`, or as `completed` if it stood at an end step: then only its close had failed |
| cancelled or terminated | closes it as `stopped` |
| no such workflow | closes it as "result not recorded", unless its start is still in the outbox, waiting to be sent |
| nothing | leaves it alone |

Proof: `TestWhatEachAnswerDoes`, `TestTheFlagComesAndGoes`. The check writes no audit entry.

**Each check books the next one first,** so a failed check doesn't end the chain (`TestWorkflowBooksThenChecksAndStartsNothing`). The interval is `NAVA_RUN_CHECK_INTERVAL` on `nava-worker`: `1m` to `1h`, default `1h`; any other value stops the worker at start (`TestIntervalFromEnv`). If a chain breaks, the tenant's next publish or switch-on starts it again (AR-TICK-1946-01).

**Release order:** the Temporal server image, then the migrations, then the workers. An older image refuses the check and its question.

The alerts and the repair steps are in `docs/operator/run-check.md`. It also checks the runs of AI agents; the same page says what it does with them.
