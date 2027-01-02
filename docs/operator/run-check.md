# Hourly run check: alerts and repair

A workflow run closes its own row (`workflow_ref`) when it ends. A run that dies in Temporal cannot do that, so its row would look open for ever. The hourly run check (ADR-024 D7) finds such runs: one `run.check` workflow per tenant and hour asks Temporal about every open `nava.interpreter` run that stands still, and closes or flags it.

A run stands still when its wait ended, or its last step or its start was, more than one interval ago. A run that is waiting for a time still to come is not asked about.

| Temporal says | The check writes |
|---|---|
| Running, and the workflow task is on attempt 6 or more | `needs_attention_at` = now, if not set |
| Running otherwise, also continued as new | clears `needs_attention_at` |
| Failed or timed out | closed, `failed`; `completed` if the run stood at an end step |
| Terminated or cancelled | closed, `stopped` |
| Completed | closed, no outcome |
| Does not know the run | closed, no outcome; nothing while its start is still in the outbox to be sent |
| Refused, timed out, anything else | nothing; logged and counted |

### Runs of AI agents

The check also asks about every open agent run (`nava.agent`, ADR-024-E1) by the same rules. Such a run has two rows, one in `workflow_ref` and one in `agent_run`, and the check closes both in one transaction. "Parent" is the workflow run that started the agent.

| Temporal says | `workflow_ref.outcome` | `agent_run` |
|---|---|---|
| Running, or no answer | as above | nothing |
| Failed or timed out | `failed` | `failed`, exit `on_error`, alert |
| Terminated or cancelled, parent closed | `stopped` | `cancelled` |
| Terminated or cancelled, parent open | `failed` | `failed`, exit `on_error`, alert |
| Completed | none | `failed`, exit `on_error`, alert |
| Does not know it, parent open | nothing | nothing |
| Does not know it, parent closed | none | `cancelled` if the parent was stopped, otherwise `failed`, exit `on_error`, alert |

If the `agent_run` row has already ended or is missing, the check closes only the `workflow_ref` row, with the alert. "Alert" is an `ERROR` log line and one more in `run_check_agent_failed_total`. With exit `on_error`, `applied_count` is the number of actions that the agent had applied.

## Alerts

Rules: `deploy/compose/prometheus/rules/runcheck.yml`; tests: `deploy/compose/prometheus/tests/runcheck_test.yml`. No series has a tenant label; the tenant is on a log line.

| Alert | Fires when | Severity |
|---|---|---|
| `WorkflowRunNeedsAttention` | `max(run_check_need_attention) > 0` | critical |
| `RunCheckNoAnswer` | `sum(increase(run_check_no_answer_total[2h])) > 0` | warning |
| `AgentRunEndedWithoutClosing` | `sum(increase(run_check_agent_failed_total[2h])) > 0` | warning |
| `RunCheckFailing` | `sum(increase(run_check_failures_total[2h])) > 2` | warning |

`run_check_closed_total{outcome}` counts the runs the check closed. It has no alert: a run that someone terminated by hand is counted too.

`run_check_agent_failed_total` counts the agent runs closed with an alert.

### `WorkflowRunNeedsAttention`

Temporal has tried at least five times to continue a run and failed each time. The usual cause is a worker release that cannot replay the run's history.

1. Find the run: the `nava-worker` log line `run check: Temporal keeps failing to continue this workflow run` has `tenant_id` and `outbox_id`. The workflow id is `t:<tenant_id>:nava.interpreter:<outbox_id>`, or `t:<tenant_id>:nava.agent:<outbox_id>` for an AI agent.
2. Look at the failure of its workflow task in Temporal, and at the worker's log for the same workflow id.
3. Fix or roll back the worker. The run goes on by itself, and the next check clears the flag. If it cannot be saved, stop the run: its record then has no open run.

With several workers, the one that made the last check of the tenant reports the new number. An older number on another worker goes away after 2 hours at most.

### `RunCheckNoAnswer`

The log line `run check: no answer from Temporal` has the kind of error in `reason`.

- `PermissionDenied`: the Temporal server image is older than the workers and does not let them ask about a run. Deploy the Temporal image first.
- `DeadlineExceeded`, `Unavailable`: Temporal is down or slow. After three such answers in a row a check stops, and the next one tries again.

### `AgentRunEndedWithoutClosing`

An AI agent's run always closes its own rows, also when the model, a tool or the agent's loop fails. So one that ended without doing so was ended from outside, or couldn't write to the database. The check has closed both rows. If the workflow was still open, it goes on by `on_error`; nothing has to be repaired for it.

1. Find the run: the `nava-worker` log line `run check: closed the run of an AI agent that had ended without closing itself` has `tenant_id` and `outbox_id`. The workflow id is `t:<tenant_id>:nava.agent:<outbox_id>`.
2. Look at how it ended in Temporal:
   - **Terminated or cancelled:** somebody ended it by hand. To stop an agent, stop its workflow's run instead: that closes everything at once.
   - **Failed:** the activity `nava.agent.Finish` failed ten times. Its error is in the worker's log. The usual cause is the database: a lost connection, a missing right, or a migration that isn't there yet.
   - **Completed:** the run ended and its rows stayed open. That is a defect: keep the history (`temporal workflow show --output json`) and report it.
   - **Not found:** Temporal has lost the run, or its retention time is over.
3. Look at `applied_count` in `agent_run`: that many changes of the agent were made before it ended, and they stay.

The alert goes away two hours after the last such run.

### `RunCheckFailing`

The log line `run check failed` has the reason, such as an `SQLSTATE`. The next check is booked before a check starts, so it comes anyway.

## The chain

Each check books the next one first. The first one is booked when a tenant publishes a workflow or switches one on, and by the migration `20261230020300_run_check_rollout.sql` for tenants that already had workflows. A tenant has at most one check per interval: the outbox row's dedupe key is `run.check:<start of the interval>`.

If a tenant's chain breaks (a `run.check` start that is dead in the outbox raises `OutboxRowsDead`), the tenant's next publish or switch-on starts it again, from the next full hour on. Nothing is lost meanwhile: a later check finds every run that died before it.

## Settings

`NAVA_RUN_CHECK_INTERVAL` (worker): the time between two checks and how long a run must have stood still, `1m` to `1h`, default `1h`. A value outside the range stops the worker at start.

## Release order

1. The Temporal server image that allows `run.check` and the describe call (TICK-1946, PR 1579).
2. The migrations.
3. The workers.
