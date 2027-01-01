---
title: "An AI step can't read its texts"
section: operations
status: in-progress
sources: [docs/architecture/claim-check.md, internal/ai/claimcheck/convert.go, internal/ai/claimcheck/claimcheck.go, internal/workerguard/metrics.go, docs/adr/ADR-012-E6-one-key-per-agent-run.md, docs/adr/ADR-024-E1-stop-ends-agent-run.md]
adrs: [ADR-012]
tests: [TestReadsFailClosed, TestEndedRunEndsQuietly]
---

For an operator who sees the `claim_check` alert. The AI's texts are in our table `agent_payload`; Temporal, our workflow engine, has only references to them. If a text of an open AI step is missing or doesn't match, the step stops there and Temporal retries it for ever. **It never goes on with a wrong text, and it never ends by itself.** Someone has to end it.

The workers can run an AI step, but no workflow with one can be published yet. So no run can get here today.

## Find the step

Search the `nava-worker` log for `alert=true` and `guard=claim_check`. `workflow_id` is `t:<tenant>:nava.agent:<agent run>`, and `outcome` says what is wrong:

| `outcome` | It means | Do this |
|---|---|---|
| `missing` | A text or the run's key isn't there, and the run is still open. An erasure, a manual purge, or a restore of the database to an earlier time took it | [End the step](#end-the-step) |
| `store_unavailable` | The database didn't answer | Fix the database. The step goes on by itself |
| `checksum` | The stored text isn't the one that was written | Treat it as tampering: tell Security first, then [end the step](#end-the-step) |
| `tenant`, `reference_tenant`, `reference_shape` | A message or a history holds a reference that isn't this step's | Treat it as an attack: tell Security first, then [end the step](#end-the-step) |
| Any other | A bug in our code. No text got out | File a bug with the log line |

## End the step

1. Open the Temporal UI through the [tunnel](listeners.md#tunnels) and search for the `workflow_id` of the alert.
2. Check that its type is `nava.agent`. **Don't terminate its parent, `nava.interpreter`:** that would end the ticket's whole workflow.
3. Choose **Terminate**, and give the alert's `outcome` as the reason.

The parent workflow sees that its AI step failed. It sets the run to `failed` and goes on along the step's error path (`on_error`).

## Before you erase a customer's AI data

Erase only after that customer's open AI steps have failed: end each open `nava.agent` workflow whose id starts with `t:<tenant>:` as above. Otherwise every one of them gets stuck and raises this alert.

## A run that has ended is quiet

When a run has ended, its texts are deleted after the customer's retention time. A workflow that still asks for one ends without an alert, and the metric `nava.agent.quiet_ends` counts it. The count should stay near the number of stopped AI steps. If it grows without them, the clean-up deletes texts too early: file a bug.
