# S38 acceptance kit: a workflow step where an AI agent proposes and a person decides

Story TICK-1331 · task TICK-1355 (P13-17) · [ADR-012](../../adr/ADR-012-ai-in-workflows.md).

**Result: PASS**, 2027-01-02, on a fresh stack on a laptop, on this task's branch before its merge into the story branch: every check, in about 6 minutes. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

## What you can now do

Nothing new on a screen yet. Inside the platform, a workflow can now have a step where an AI agent reads a ticket and proposes a change. The change is made only after a person accepts it, and only once, even if the server that runs the agent dies. Customers can't publish such a workflow before story S40.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s38
```

The second command **deletes the stack's volumes**, builds a fresh stack and runs every check. You should see `s38-kit: PASS`. With that stack up, run the checks alone, as often as you like:

```sh
sh scripts/acceptance/s38.sh
```

It needs Docker, Node.js and Go.

## What the kit puts in place of missing parts

| Not there yet | The kit's stand-in |
|---|---|
| A screen or API to accept and reject | `docs/acceptance/S38/decide`: a small program that calls the same function the API will call (`agent.Decide`), with the API's database role |
| Publishing a workflow with an AI step | The kit publishes an ordinary workflow, then writes the AI step into its row in the database. The agent's row is written there too |
| A real AI model | `cmd/fake-model`, which plays a script. It refuses and notes each request the script doesn't expect, so a repeated model call shows |
| Tools and actions for agents | `kit_read`, which reads the ticket's title, and `kit_change`, which adds a row to the table `s38_effect`. They exist only in a `nava-worker` built with the tag `agentkit` ([`compose.kit.yaml`](compose.kit.yaml)). In the shipped worker, every agent is refused |

`s38_effect` has no unique key, so a change made twice shows as two rows.

## The checks

| # | Check | Expected |
|---|---|---|
| 1 | A ticket starts the workflow | The agent asks the model, reads the title, asks again with it, proposes the change and waits. Nothing is changed |
| 2 | Accept | One change; the workflow goes on at `next`. Accepting again: `suggestion_closed` |
| 2 | Reject, one proposal allowed | No change, the model isn't asked again, `on_rejected` |
| 2 | Reject, two proposals allowed | The model is asked once more and gets the result "rejected". No change, `on_rejected` |
| 3 | Kill the worker (`SIGKILL`) during a model call, during a read, while the agent waits, and right after the approval | Each time one change and `next`. A saved answer is never asked for again |
| 4 | Search Temporal's histories of every run, those of failed steps included | No text from the ticket, the prompt or the model. The same search finds these texts where they are |
| 5 | Publish a workflow with an AI step through the API, directly and from a draft | 422 `workflow_definition_invalid`, rule `not_available`. The draft stays as it was |
| 6 | Stop a run while its agent waits | Both end as stopped. Accepting afterwards: `suggestion_closed`, no change |

The answer that is on its way when the worker dies is lost, so that one call is made again. No other is.

## Isolation check

Tenant B's administrator gets 404 for tenant A's run, to read and to stop. Accepting tenant A's proposal as tenant B gives `suggestion_closed` and changes nothing. Tenant B's own agent, with the same names, works.

These are dev-only users of a local stack: `admin@tenant-a.test`, and `admin@tenant-b.test`, which the kit adds.

## Where it runs

The GitHub workflow `acceptance-s38` runs `make acceptance-s38` on pull requests into the story branch. There is no stack case in the `ci` workflow, because the kit needs its own worker image. There, `agent-temporal` runs the same crashes as Go tests against a real Temporal server.

## Known limits

- After a crash the run can stand still for up to about two minutes, until Temporal notices the dead worker ([agent host](../../architecture/agent-host.md)).
- The moment "right after the approval" can't be hit exactly from outside. The kit prints how far the run was at the kill: in the transcript, the change was made and the workflow hadn't gone on yet. The Go tests force each moment.
- The replay of a long agent run from a cold start is measured in TICK-1354.
