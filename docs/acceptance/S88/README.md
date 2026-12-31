# S88 acceptance kit: retry a failed workflow run, and the run as a diagram

Story TICK-1680 · task TICK-1971 (P24-24) · [ADR-024](../../adr/ADR-024-workflow-builder-and-run-view.md) D8, D9 and [E4](../../adr/ADR-024-E4-a-failed-run-hides-the-choice.md).

**Result so far: PASS for checks 3 to 7**, 2026-12-31, in [GitHub Actions](https://github.com/Navaladi2019/TicketingSystem/actions/runs/52962470480) on `9e361335`. On one fresh stack: checks 3 to 7 twice (48 of 48 requests each time, and on screen), then the kits of S36, S87, S89 and S90. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). **Checks 1 and 2 (the board) are not in the kit yet;** they are added when the board's screens are on the story branch.

## What you can now do

An administrator opens a workflow run that failed, corrects the ticket and presses **Retry**. A new run starts at the step that failed, not from the beginning, and the ticket shows both. A run can be retried once, and a change that was already saved isn't made again. Any run can also be read as a diagram, with a mark on each step it reached.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make console-browsers CONSOLE_BROWSERS=chromium
make acceptance-s88
```

This **deletes the stack's volumes**, brings up a fresh stack, and on it runs `scripts/acceptance/s88.sh` twice, then the kits of S36, S87, S89 and S90. You should see `s88-kit: PASS (all six)` at the end. With a stack already up, `sh scripts/acceptance/s88.sh` runs this story's kit once, in about 12 minutes.

| Who | Signs in as | Password | Is |
|---|---|---|---|
| Administrator | `admin@tenant-a.test` | `dev-only-admin-a` | sees the salary |
| Second administrator | `admin2@tenant-a.test` | `dev-only-admin2` | may not see the salary |
| Tenant B's administrator | `admin@tenant-b.test` | `dev-only-admin-b` | another customer (check 6) |

These are dev-only users of a local stack. The kit makes its own ticket type, `s88k_ticket_<run>`. Every workflow is published through the API, and the engine starts, fails and retries every run.

The stack stays up, so you can then do checks 3 to 5 and 7 by hand at `http://localhost:18080/workspace`. Raise the tickets with the type `S88 ticket <run>`:

| # | By hand | You should see |
|---|---|---|
| 3 | As the administrator, raise a ticket with `flow` = `order` and no `cost_center`. Open its run with **View run**. Fill in `cost_center` on the ticket, then **Retry** on the run's page | "Failed at: place_order"; the dialog says it starts again at "place_order"; the new run finishes; the ticket shows the new run and the "Earlier attempt" |
| 4 | Before you retry, open the same run as the second administrator in another browser. Retry as the first, then as the second | "The retry didn't start. This run had already been retried." and a link **View the retry** |
| 5 | Needs a worker killed at the right moment, so the kit prepares it. Open the ticket "S88 … saved, then failed" | Two runs, and `outcome` was written once |
| 7 | Open the run of "S88 … hidden progress" as each administrator and choose **Diagram** | The first sees a mark on every step it took; the second only on `look`, and "Further progress hidden. It depends on information you can't see." |

Check 6 has no button to press: a program's account can't sign in to the console, and a run that can't be retried shows none. Send its requests from the Bruno folder `S88-kit`.

## The checks

Requests are the Bruno folder `S88-kit`; the screens are `console/e2e/s88-kit.spec.ts`, in Chromium.

| # | Check | How the kit tests it |
|---|---|---|
| 3 | A run fails because a field is missing. Fill it in, retry: a new run starts at the failed step and finishes; the ticket shows both | As requests and on screen. The ticket's type allows `ordered` only with a `cost_center`. The new run's steps are `place_order` and `done`, without `pause`; the ticket is at version 3 (created, corrected, ordered) |
| 4 | A second retry is refused; two administrators at once start one run | One after the other: 409 `already_retried`, also on a colleague's page from before the retry. The first request sent again with its key gets the first answer. At once: two requests sent in parallel, one 200 and one 409, one new run, one audit entry |
| 5 | The run failed after its change was saved: the retry doesn't make it again. Where the page doesn't say which step failed, neither does the dialog | See below. Before and after the retry the ticket is at version 2 with one change by a workflow. The second administrator's page, dialog and API answers name no step; the test fails if `set_budget` or `cool_off` is anywhere in them |
| 6 | A program's account with administrator rights can't retry or stop; a run ended by the loop limit can't be retried | 403 `forbidden` on both, and nothing was started, stopped or audited. The loop stop: 409 `not_retryable`, and no **Retry** on its page |
| 6, tenants | Tenant B's administrator uses the id of tenant A's failed run | Status, headers and body equal those for an id that doesn't exist. Left out are only the time, the request id and the rate limit's count. Tenant A's run has no retry afterwards |
| 7 | **List** / **Diagram**: read-only, each reached step marked | Four runs: waiting, failed, stopped, finished. The accessible name of every step is compared, so a mark on a step that wasn't reached fails. The finished run is read by both administrators |

On every screen of the first signed-in user, a violation of the console's security policy, or a request to anything but the console and the sign-in service, fails the test.

### How check 5 makes the run fail

1. The kit locks the ticket while the run stands at its timer. The step finds no earlier change of its own and waits for the ticket.
2. It kills Temporal's gateway, so the worker can't report the step as done.
3. It queues a lock on the table of saved changes (`record_write_keys`) and lets go of the ticket. The step saves its change, and the kit then has its lock.
4. It kills the worker and starts both again. Each of the engine's ten attempts waits for that table and times out. After about six minutes the run fails.

Locking only the ticket would not do: an attempt that finds its saved change never asks for the ticket, so the step would succeed.

## Screenshots

From the second round of the run above.

| # | Shows |
|---|---|
| 3 | [The failed run](evidence/3-failed.png), [the question before the retry](evidence/3-dialog.png), [the new run](evidence/3-retried.png), [the ticket with both](evidence/3-ticket.png) |
| 4 | [A colleague's retry comes too late](evidence/4-already-retried.png) |
| 5, may see the salary | [The failed run](evidence/5-failed.png), [its retry](evidence/5-retried.png) |
| 5, may not | [The failed run, without a step](evidence/5-hidden-failed.png), [the question, without a step](evidence/5-hidden-dialog.png), [the retry](evidence/5-hidden-retried.png) |
| 6 | [The run the loop limit ended: no **Retry**](evidence/6-loop-stop.png) |
| 7 | [Waiting](evidence/7-waiting.png), [failed](evidence/7-failed.png), [stopped](evidence/7-stopped.png), [every step](evidence/7-every-step.png), [further progress hidden](evidence/7-hidden.png) |

## Where it runs

- **GitHub workflow `acceptance-s88`:** the whole of `make acceptance-s88`, on pull requests into the story branch or `main` that touch the kit.
- **Stack case `s88_workflow_retry`** (`deploy/compose/test/cases`): `s88.sh` alone, in the full tier of the `ci` workflow.

## Known limits

- **The loop is a chain of nine workflows,** not two that start each other. A workflow starts at most once per ticket for one save and all that follows from it, so two that *start* each other stop after one round (ADR-001-A5). Two that are both running already and wake each other can reach the limit (A5-7), but the chain is simpler and reaches the same one: the ninth change in a row is over the limit of eight.
- **The program's account is made with SQL.** Nobody can register one since ADR-007-A3. The kit adds a user to the administrators, marks it as a program's in the database and uses it at once, before the next group sync refuses it. It is removed from Keycloak at the end.
- The cost center is filled in with a request, also in the test on screen.
- The kit's steps and workflows have no names, so the screens show their keys.
- During check 5 nothing else on the stack can save a record for about six minutes.
- Firefox and WebKit: the console's own tests of these screens cover them.
