# S39 acceptance kit: what an AI run read, said, did and cost

Story TICK-1332 · task TICK-1358 (P13-20) · [ADR-012](../../adr/ADR-012-ai-in-workflows.md) D10 and [A3](../../adr/ADR-012-A3-one-exit-from-an-ai-step.md), "Who sees what".

**Result on 2027-01-01, on a fresh stack from empty volumes: all five checks pass**, twice in a row on the same stack (34 requests, 109 tests each time). Nobody saw more than they should. The output is in [`fresh-stack-run.txt`](fresh-stack-run.txt), with the local folder removed from the report paths. That run called `docs/acceptance/S39/tools/run-kit.sh` directly: `make acceptance-s39` also starts the `operator` profile, whose Alertmanager image could not be pulled that day (quay.io timed out).

## What you can now do

An administrator can ask what happened in an AI run: each exchange with the AI, each tool it used, each change it suggested, who decided, and what it cost. An administrator from whom a field of the ticket is hidden only learns that the AI step was reached, by which AI and when. One who can't open the ticket, and another customer, get "not found". There is no screen yet.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s39
```

This **deletes the stack's volumes**, brings up a fresh stack, and on it runs the Bruno folder `S39`, `scripts/acceptance/s39.sh` twice and S80's kit. You should see `s39-kit: PASS (all four)` at the end. With a stack already up, `sh scripts/acceptance/s39.sh` runs this story's kit once, in about a minute, and prints the answers of each check.

| The story says | Here | Signs in as | Password |
|---|---|---|---|
| Admin of `acme` | nothing is hidden | `admin@tenant-a.test` | `dev-only-admin-a` |
| Second administrator | can't read `salary` | `admin2@tenant-a.test` | `dev-only-admin2` |
| An administrator who can't open the ticket | is in no rule of the tickets' type | `other-<run>@tenant-a.test` | `dev-only-other` |
| `globex` admin | another customer | `admin@tenant-b.test` | `dev-only-admin-b` |

These are dev-only users of a local stack, all added or kept by the kit.

**By hand:** the kit's first line names its run, for example `run 2a9c1c7f`. Every id starts with it: `<run>-0039-4000-8000-0000000000` and two digits. The first is `1` for an AI run and `2` for its workflow run. The second is the number below. So `GET /api/v1/ai/runs/2a9c1c7f-0039-4000-8000-000000000012` is the rejected run. To change a stored turn yourself: `sh scripts/acceptance/s39.sh tamper <AI run>`.

| Number | The AI run |
|---|---|
| 1 | accepted by a person; the action ran |
| 2 | rejected by a person |
| 3 | its text expired |
| 4 | on a model without a price |
| 5 | one number in its second turn was changed afterwards |

## The checks

The Bruno folder `S39-kit` has the expected bodies. Every answer about an AI run is compared member by member, so one that is missing or added fails.

| # | Check | Expected | How the kit tests it |
|---|---|---|---|
| 1 | The administrator reads the accepted run | 200 with two turns, the tool call, the action, the suggestion and who decided, 201 and 20 tokens, cost 442 with `EUR`, `exit: next`, `applied: true`, `chain_verified: true` | The whole body. `chain_head` is also compared with the database. The workflow run has the AI run's id at the step `think` and at no other. The rejected run has `exit: on_rejected` and `applied: false` |
| 2 | The second administrator reads the same | 200 with the seven fields of the story and nothing else | The whole body, for the accepted and the rejected run. For both, the run, the list, the workflow run and the ticket's decisions are equal once ids, times and the ticket's number and title are replaced. Of the three decisions only the person's own is left |
| 3 | A run whose text expired | `chain_verified: true`, `text_expired: true`, `messages`, `reply`, `finish` and `failure` are `null` | The whole body. Then the row of the workflow run is deleted, as 30 days after its end: both administrators get the same answers as before |
| 4 | A model without a price | `cost_micros: null` for the run and each turn | The whole body, and the list |
| 5 | Tenant B's administrator, and the one who can't open the ticket | 404 | Status, headers and body equal those for a run that doesn't exist. Left out are the time, the request id and the rate limit's count. Their list is empty; the workflow run and the decisions are 404 |
| 5 | A changed turn | `chain_verified: false` | The same run has `true` before the change |

In every answer the kit also looks for marks it put into what nobody gets: the model server's own data, `model_source`, the action's target and key, the suggestion's payload and the engine's counters.

## Isolation check

Tenant B's administrator has the permission `ai.runs.read` in their own tenant and uses the real ids of tenant A's run, workflow run and ticket: 404, an empty list, 404 and 404.

## How the AI runs get there

`docs/acceptance/S39/seed/main.go` prints SQL, and the kit pipes it to psql. Each transaction has the database role and the tenant that the platform's own write has (`nava_app`, `nava_worker`), so the rows pass the same policies, grants, triggers and audit checks. The hashes come from `agent.TurnRow.Hash`. Two things are done as the superuser: emptying the expired run's text, because its 30 days aren't over, and the change to a turn.

## Where it runs

- **GitHub workflow `acceptance-s39`:** the whole of `make acceptance-s39`, on pull requests into the story branch or `main` that touch the kit.
- **Stack case `s39_ai_run_view`** (`deploy/compose/test/cases`): `s39.sh` alone, in the full tier of the `ci` workflow.

## Not included

- The screen (TICK-1872), and starting an AI step: S40.
- **Only tested in CI** (`internal/server/ai_runs_integration_test.go`): retried runs, an AI step behind a hidden choice, a run with an empty copy, erased decisions, and a model of the installation.

## Known limits

- No AI ran. The rows are the kit's, in the form the engine will write (S38). If S38 changes that form, this kit has to follow.
- A change to a stored text alone isn't noticed: accepted risk AR-TICK-1348-02. The kit changes a number.
- The kit's administrators stay in tenant A, one more with each run.
