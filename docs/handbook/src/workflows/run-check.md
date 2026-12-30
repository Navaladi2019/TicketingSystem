---
title: "Hourly run check (run.check)"
section: workflows
status: in-progress
build: production
workflows: [run.check]
activities: [run.check.Book, run.check.Check]
adrs: [ADR-024, ADR-001]
stories: []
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

The answers and what each one does, the alerts and the repair steps are in `docs/operator/run-check.md`. Runs of AI agents are not checked yet: TICK-1354 adds them.
