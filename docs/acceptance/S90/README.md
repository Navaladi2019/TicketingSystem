# S90 acceptance kit: save, check, publish and switch off a workflow

Story TICK-1678 · task TICK-1885 (P24-14) · [ADR-024](../../adr/ADR-024-workflow-builder-and-run-view.md) D1, D4, D5, D12 to D15.

**Result: every kit passed on a fresh stack in GitHub Actions on 2026-12-29:** [run 52562492082](https://github.com/Navaladi2019/TicketingSystem/actions/runs/52562492082), on commit `74e68de4d`, before `main` was merged into the story branch again. The transcript is [`fresh-stack-run.txt`](fresh-stack-run.txt): `s90.sh` twice in a row, the API folder S90, and the kits S11b, S36 and S78. Later runs are in the checks of pull request #1581.

## What you can now do

As an administrator, send requests to save an unfinished workflow, have it checked, publish it, and switch it off. The check names every problem with its step. If a colleague published a newer version meanwhile, publishing your draft is refused and the draft is kept. There is no screen yet: story S87 brings the builder, S89 the run view.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make acceptance-s90
```

This **deletes the stack's volumes**, brings up a fresh stack, runs `scripts/acceptance/s90.sh` twice on it and then the older workflow kits. You should see `s90-kit: PASS (all six)` at the end. With a stack already up, `sh scripts/acceptance/s90.sh` runs only this kit, in about a minute.

To send the requests by hand, run the script once, open `docs/acceptance/guide/bruno` in Bruno (Developer Mode, environment `local`) and run the folder `S90-kit` from its first request. Each request's name says which check it belongs to.

| Who | Signs in as | Is |
|---|---|---|
| Administrator | `admin@tenant-a.test` | sends everything not listed below |
| Second administrator | `admin2@tenant-a.test` | publishes version 4 in check 3 |
| Alice | `alice@tenant-a.test` | neither administrator nor auditor |
| Tenant B's administrator | `admin@tenant-b.test` | another customer |

These are dev-only users of a local stack. The kit makes its own ticket type, `s90k_ticket_<run>`, in both tenants. Every workflow is published through the API, none inserted with SQL.

## The checks

| # | Check | How the kit tests it |
|---|---|---|
| 1 | Every step type has a form description, and publishing accepts every type in the list | The listed types equal the types of the steps in a workflow that is then published. A new type fails here until the kit has a step of it |
| 2 | A step nothing leads to and a timer of 0 seconds: both problems, each with its step and a code; nothing is published | `draft:check` gives exactly `unreachable` at `lost` and `duration_out_of_range` at `pause`. The workflow is 404 before and after a refused publish. Corrected and published, it runs on a new ticket |
| 3 | A draft based on version 3, after a colleague published version 4: 409, and the draft is kept | The second administrator publishes version 4 through `POST …/versions`. `draft:publish` is 409 `version_changed` and names version 4 and that person. Both administrators then read the same draft, with the same `ETag` |
| 4 | A run that ends with the result `approved` is recorded as completed at that step; a refused change goes on at `on_rejected` | Read from the database: `workflow_ref.outcome` is `completed`, and the saved step is an `end` step whose `result` in the published body is `approved`. The second workflow tries to move a ticket from open to closed, which its type does not allow, and ends at `needs_review` |
| 5 | Switched off: a new ticket doesn't start the workflow, an open run goes on; switched on: a new ticket starts it | One ticket's run waits. After the switch-off, a second ticket has no booked start and no run, also at the end. A save of the first ticket finishes its run. After the switch-on, a third ticket starts one |
| 6 | Neither administrator nor auditor: 403. Another tenant's workflow: 404 | Alice sends all ten new requests, and the two older ones that read and publish a workflow. Tenant B's administrator sends the nine that act on an existing workflow or its draft, at one with four versions and a draft, using the draft's real `ETag`. Afterwards versions, draft and state are unchanged |

## Isolation check

Tenant B has a ticket type with the same key. Its ticket, which would match tenant A's workflow of check 4, starts nothing. Its list shows none of tenant A's workflows, and it has no version, workflow or draft under tenant A's key.

A retried run that names another tenant's run can't use that run's stored answer: `TestRetryApplyCannotBorrowAnotherTenantsKey` and `TestRetryCannotBorrowAnotherTenantsKey` in `internal/records/pipeline`.

## Where it runs

- **GitHub workflow `acceptance-s90`:** the whole of `make acceptance-s90`, on pull requests into the story branch or `main` that touch the kit. The older kits it repeats are the API suite's folders S90 and S11b, and the kits of S36 and S78.
- **Stack case `s90_workflow_drafts`** (`deploy/compose/test/cases`): `s90.sh` alone, in the full tier of the `ci` workflow, so later changes can't break the six checks unseen.

## Not included

- Screens (S87), the run view with "Finished: Approved" (S89), the board and the retry route (S88).
- What an auditor may read, date workflows switched off and on, size limits, and the limit of 500 drafts: tested in `internal/server` (`workflowdrafts_integration_test.go`, `workflowstate_integration_test.go`) and `internal/datesweep`.

## Known limits

- `admin2@tenant-a.test` stays in tenant A after a run, and the kit's workflows stay published. They start only for tickets of the kit's own type.
- After this kit, the stack cases `s10_access` and `console_e2e` can fail on the same stack. If tenant A's two-person rule is on, they turn it off with a command that refuses a tenant with two administrators. A fresh stack avoids this.
