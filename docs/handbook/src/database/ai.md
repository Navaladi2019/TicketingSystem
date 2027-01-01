---
title: "AI tables"
section: database
status: delivered
tables: [tenant_ai_settings, ai_model_config, agent_version, agent_run, agent_turn, agent_action, ai_suggestion, agent_run_key, agent_payload]
adrs: [ADR-012, ADR-012-E2, ADR-012-E6, ADR-012-A3, ADR-024-E1, ADR-012-E9]
stories: [S37, S39]
sources: [docs/data/ai-tables.md, db/migrations/20261231010000_ai_audit_checks.sql, db/migrations/20261231010100_ai_settings_agent_version.sql, db/migrations/20261231010200_ai_model_config.sql, db/migrations/20261231010300_agent_run.sql, db/migrations/20261231010400_ai_suggestion.sql, db/migrations/20261231010500_workflow_ref_ai_applied.sql, db/migrations/20270101064529_agent_run_is_retry.sql, db/grants.yaml, internal/db/catalog/policy.go, internal/purge/agent.go, docs/data/ai-run-view.md, db/migrations/20270101105600_ai_run_view.sql, db/migrations/20270101105700_agent_run_workflow_index.sql, db/migrations/20270101105800_agent_run_record_index.sql]
invariants: [I1, I3, I7]
tests: [TestTICK1348TenantIsolation, TestTICK1348Rights, TestTICK1348RunIsInsertedOnce, TestTICK1348EndIsFinal, TestTICK1348RunEndsNow, TestTICK1348AppOnlyStopsOpenRuns, TestTICK1348Suggestions, TestTICK1348SuggestionStartsOpen, TestTICK1348KeyOnlyForAnOpenRun, TestTICK1348PurgeLateWrites, TestTICK1348AgentVersionIsImmutable, TestTICK1348AuditAtCommit, TestTICK1348OneAppUpdatePolicy, TestTICK1348Indexes, TestTICK1348UpDownUp, TestTICK1357IsRetryIsWrittenOnce, TestTICK1357IsRetryUpDownUp, TestTICK1357AIRunsAreFoundByIndex]
---

Nine tables from [S37](../stories/s37.md) (TICK-1348, PR #1634). The full reference, with every right, index and lock, is [`docs/data/ai-tables.md`](../../../data/ai-tables.md).

| Table | One row is | Written today by |
|---|---|---|
| `tenant_ai_settings` | a customer's AI settings: on or off, allowed region, days that texts are kept. No row means off | [the settings API](../system/ai-models.md) |
| `ai_model_config` | one version of a customer's model for one job | the same |
| `agent_version` | one published version of an agent | nothing yet |
| `agent_run` | one run of an AI agent, started by a workflow step | nothing yet: S38 |
| `agent_turn` | one turn of the conversation, chained by hashes | nothing yet: S38 |
| `agent_action` | one tool call the agent made | nothing yet: S38 |
| `ai_suggestion` | a proposal that waits for a person | nothing yet: S38, S40 |
| `agent_run_key` | the run's own secret key, for the hashes of its texts | nothing yet: S38 |
| `agent_payload` | a text of the run, found by its hash | nothing yet: S38 |

`workflow_ref` also gets [`ai_applied`](workflow-state.md#what-the-ai-already-did-s37).

## Rules the database keeps

- **An agent runs once per step:** `run_key` is unique in its tenant (`TestTICK1348RunIsInsertedOnce`).
- **A run starts open and ends once, now.** Nobody can choose another end time or change the end afterwards (`TestTICK1348RunEndsNow`, `TestTICK1348EndIsFinal`). The API can only stop an open run (`TestTICK1348AppOnlyStopsOpenRuns`).
- **Whether a run is a retry is written once,** when its row is created (`is_retry`, `TestTICK1357IsRetryIsWrittenOnce`). Empty means "not recorded", and [the AI run view](../system/ai-run-view.md) then hides the run from everyone. Nothing writes it yet: TICK-1354.
- **A person decides a suggestion once, before it expires.** The worker can only add open ones, so it can't write a decision in someone's name. A run has at most one open suggestion.
- **No key for an ended run, and no row in `agent_payload` without a key** (`TestTICK1348KeyOnlyForAnOpenRun`). Once the purge has deleted the key, a late text is refused there. A late turn is still stored, and the next pass empties its text (`TestTICK1348PurgeLateWrites`).
- **A published version never changes,** of a model or of an agent. Of a model, only `state` can.
- **Unknown is empty, never 0,** for prices and costs.
- **Settings, models and agent versions commit only with their audit entry** (`TestTICK1348AuditAtCommit`). The other six are exempt; `db/audited-tables.yaml` gives each reason.

## What the API reads (S39)

[S39](../stories/s39.md) (TICK-1357, PR #1689) lets the API show [what an AI run did](../system/ai-run-view.md). Full reference: [`docs/data/ai-run-view.md`](../../../data/ai-run-view.md).

| Table | New for `nava_app` |
|---|---|
| `agent_turn` | Read every column |
| `agent_action` | Read all but `target` and `idempotency_key` |

Both are limited to the caller's tenant by the usual policy, and there is no new right to write. Which person sees a run is decided in the code, not by the database.

Two indexes on `agent_run`, both tested (`TestTICK1357AIRunsAreFoundByIndex`): `agent_run_workflow` finds the AI runs of a workflow run, and `agent_run_record` those of a ticket, on each read of its `decisions`. The older index covers only open runs.

## What stays and what goes

A run's row is never deleted: without it, a retry would think that no agent had started. After the customer's retention, [the purge](../system/nava-purge.md#the-ais-texts-and-keys-s37) removes the texts, then the key.

## Rules for the next change

- **Never add a second `UPDATE` policy for `nava_app`** on `agent_run` or `ai_suggestion`. PostgreSQL joins policies with OR, so it would undo the first (`TestTICK1348OneAppUpdatePolicy`).
- **`nava_app` can't read keys, `agent_payload`, a suggestion's content, or an action's `target` and `idempotency_key`.** TICK-1360 adds what it needs, with a security review.
- **Nothing was timed at volume.** The purge can read all of `agent_run` for each batch ([known limits](../../../data/ai-tables.md#indexes)).

## Diagram

<!-- gen:er area=ai -->

## Tables

<!-- gen:tables area=ai -->
