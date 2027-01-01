# The AI run view (S39, TICK-1357)

What the API reads of an agent's run, who may see it, and which database rights
that needed. The tables are in [AI tables](ai-tables.md). Decisions: ADR-012-A3
(P11, D-13-20), ADR-012-E9 (retried runs), ADR-012-E6 (E6-3, E6-6), ADR-019-E3 (E3-4).

Code: `internal/ai/runview` (what a reader gets), `internal/server/ai_runs.go`
(the routes), `internal/server/records_decisions.go` and
`internal/audit/read/actionruns.go` (the filter on `decisions`).

## Who sees what

Only a tenant administrator has the permission `ai.runs.read`, and it is checked
first. It opens no ticket and lifts no mask.

| Level | Reader | `GET /ai/runs/{id}` |
|---|---|---|
| `Hidden` | can't open the ticket, or the workflow run or the AI step is hidden from them, or something about it isn't recorded | 404, as for an unknown id |
| `OutcomeHidden` | a mask hides any field of the ticket's type from them | the ids, the agent, the time and `outcome_hidden: true` |
| `Full` | no mask hides anything of the ticket | everything below |

- **One rule.** `runview.LevelOf` asks `internal/workflow/visibility`, which also
  decides about the run's page. `workflowruns.Reader.Judge` reads what it needs.
- **From `agent_run` alone.** The version, the chain of starters and
  `is_retry` are `agent_run`'s own copies. `workflow_ref` isn't read, because its row goes 30
  days after the run ended and the answer must stay the same. NULL in a copy means
  "not recorded", which hides the run from everyone. An empty array is recorded: no
  workflow started the run.
- **Retried runs are hidden** from everyone from whom any choice in the workflow is
  hidden (ADR-012-E9), as on the run's page: both ask
  `visibility.Result.HiddenRetry`. That can be a reader without a mask, if a step
  can't be resolved. A failed run that isn't a retry has no rule of its own.

## What nobody gets

- `provider_data` of a tool call and `model_source` in `agent_turn.content`.
  `runview` reads `content` with structs that name only what is shown, so a part
  added later stays out. A `finish` or `failure` that isn't one of our own words is
  shown as `other`.
- `agent_action.target` and `idempotency_key`, `ai_suggestion.payload`, the
  run's key and its stored texts: `nava_app` has no right to read them.
- `agent_run.usage`, the engine's own counters. `usage` in the answer is the sum
  over the turns.

An unknown cost is `null` and never 0 (D-13-22).

## The hash chain

`chain_verified` is computed on each read with the writer's function,
`agent.TurnRow.Hash`. It is true if the turns are numbered from 0 without a gap,
each has the hash of the one before it and its own, and the last one's is
`agent_run.chain_head`. It covers the hash of a text and not the text, so it stays
true after the purge and doesn't notice a change to a text alone (AR-TICK-1348-02).

## The filter on `decisions`

`GET /records/{entity}/{id}/decisions` needs no `ai.runs.read`. The filter is in
the query, before the page limit, so that no page is short because of it.

1. If a mask hides any field of the ticket's type from the reader, they get no
   entry with the source `workflow` or `ai`, none with an AI run's id and no erased
   one.
2. Otherwise they get an entry of an AI run only if they see that run in full.
   Another type's mask can hide it, through what started the run. If one AI run of
   the ticket isn't shown in full, no erased entry is shown either, because an
   erased entry has lost its AI run's id.

The id is `ai_run_id` in the entry's first op, `/action_run`. An entry with the
source `ai` and no id is shown to nobody. The levels are read by `nava_app` and the
entries by the audit reader, in two transactions: an AI run created between them is
left out.

## Database rights and indexes

Migrations `20270101105600` to `20270101105800`.

| Table | New for `nava_app` |
|---|---|
| `agent_turn` | SELECT on every column |
| `agent_action` | SELECT without `target` and `idempotency_key` |

Both policies are the usual tenant predicate. There is no new right to write.

| Index on `agent_run` | For |
|---|---|
| `agent_run_workflow (tenant_id, workflow_id, created_at)` | the AI runs of a workflow run |
| `agent_run_record (tenant_id, subject_record_id)` | the AI runs of a ticket, on each read of `decisions` |

`agent_run` is never purged, and its older index on `workflow_id` covers open runs
only. **Not measured:** nothing here has been timed at volume.
