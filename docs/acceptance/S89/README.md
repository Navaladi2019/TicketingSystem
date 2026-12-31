# S89 acceptance kit: the workflow runs of a ticket, one run, and stopping it

Story TICK-1677 · task TICK-1959 (P24-08) · [ADR-024](../../adr/ADR-024-workflow-builder-and-run-view.md) D7, D8, D11.

**Result: PASS**, 2026-12-31, in [GitHub Actions](https://github.com/Navaladi2019/TicketingSystem/actions/runs/52866301559) on `21083a066ff` merged into the story branch. On one fresh stack: the API suite's folder S89 (22 of 22 requests), all six checks twice (58 of 58 requests, and checks 1 to 4 also on screen), S36's kit, and S90's (79 of 79 requests). Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

## What you can now do

Staff who can open a ticket see which automatic workflows ran on it and how each ended. An administrator opens a run, sees its steps, their times and why it failed, and can stop it. A stopped workflow changes nothing more on the ticket.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make console-browsers CONSOLE_BROWSERS=chromium
make acceptance-s89
```

This **deletes the stack's volumes**, brings up a fresh stack, and on it runs the Bruno folder `S89` (22 requests), `scripts/acceptance/s89.sh` twice, and the kits of S36 and S90. You should see `s89-kit: PASS (all five)` at the end. With a stack already up, `sh scripts/acceptance/s89.sh` runs this story's kit once.

| Who | Signs in as | Is |
|---|---|---|
| Administrator | `admin@tenant-a.test` | sends everything not listed below; sees the salary |
| Second administrator | `admin2@tenant-a.test` | may not see the salary (check 4) |
| Alice | `alice@tenant-a.test` | on the service desk (check 1) |
| Hanna | `hr@tenant-a.test` | raises a ticket and has no staff role on it (check 5) |
| Tenant B's administrator | `admin@tenant-b.test` | another customer (check 5) |

These are dev-only users of a local stack. The kit makes its own ticket type, `s89k_ticket_<run>`, in both tenants. Every workflow is published through the API, none inserted with SQL.

To end a run in Temporal by hand: `docker compose --profile operator up -d`, then `make operator-tunnel`, open <http://127.0.0.1:18233>, find the workflow `t:<tenant>:nava.interpreter:<run id>` and choose **Terminate**.

The stack stays up, so you can then do the checks by hand at `http://localhost:18080/workspace`. The kit's tickets are of the type `S89 ticket <run>`:

| # | By hand | You should see |
|---|---|---|
| 1 | As Alice, open the ticket "S89 … three runs" | A **Workflows** card with three rows, "Finished: Approved" last, and no link |
| 2 | As the administrator, open the same ticket, then **View run** at the failed one | "Failed at: close", why, and each step with its time |
| 3 | Raise a ticket with `flow` = `wait`. On its run, **Stop run**, then confirm. Change the ticket's state to `pending` | "Run stopped."; the ticket's `outcome` stays empty |
| 4 | As the second administrator, open the ticket "S89 … pay", then **View run** | One row only, "Finished" without a result; after the first step, "Further steps hidden" |

| Password | Of |
|---|---|
| `dev-only-admin-a`, `dev-only-admin2` | the two administrators |
| `dev-only-alice`, `dev-only-hr` | Alice, Hanna |
| `dev-only-admin-b` | tenant B's administrator |

## The checks

Checks 1 to 4 are done twice: as requests, where the answers are compared member by member (Bruno folder `S89-kit`), and on screen in Chromium (`console/e2e/s89-kit.spec.ts`). Checks 5 and 6 have no screen of their own.

On screen:

- **Check 1:** the whole text of each row is compared, for Alice and for the administrator.
- **Check 2:** the message, both steps, a time at each, and the reason at the failed step.
- **Check 3:** a second administrator has the run's page open from before the stop. Their **Stop run** says "This run had already ended. Nothing was changed." The ticket is changed after the stop, beside a second ticket whose run nobody stopped and which the workflow does write to.
- **Check 4:** the name of the hidden workflow and the hidden result are on no page and in no API answer or request of the second administrator's browser. The hidden run's address gives the same page as a run that doesn't exist.
- **On every screen:** a violation of the console's security policy, or a request to anything but the console and the sign-in service, fails the test. axe finds nothing on the failed, the stopped and the partly hidden run, with every rule on.


| # | Check | How the kit tests it |
|---|---|---|
| 1 | A ticket with one running, one failed and one finished workflow: three rows, newest first, "Finished: Approved" last. No step, time or reason | One ticket is created and saved twice; each of the three starts one workflow. Alice's list is compared member by member, so anything more in the answer fails. The API says `waiting` for the running one, because it stands at a timer |
| 2 | The administrator opens the failed run | Its steps, rising times, the failed step `close` and the reason `illegal_transition`: the ticket's type knows no way from open to closed |
| 3 | Stop a run that waits two days, then change the ticket: nothing is written. Stop it again: it had already ended | Two tickets with the same workflow get the same change; only the first one's run was stopped. The second workflow writes. The first ticket's version is compared ten seconds later and again at the end of the kit. The second stop is 409 `run_closed`, and there is one audit entry |
| 4 | An administrator who may not see the salary: the steps after the branch and the result are hidden, and a workflow that starts only on a high salary isn't there | The same ticket read by both administrators. The second one's list has one run and no next page, and the other run is 404 |
| 5 | The person who raised the ticket is refused. Tenant B's administrator gets the answer of an id that doesn't exist | Hanna: 403 for the list, 404 for the run, 403 for the stop. Tenant B, on all three routes: status, headers and body of the two answers are equal. Left out are only the time, the request id and the rate limit's count |
| 6 | A run ended by hand in Temporal shows as stopped after the check | A run with a wait of 45 seconds is ended with the request behind the UI's **Terminate** button. Once its wait has been over for a minute, the check closes it: `stopped`, nothing written, no audit entry. A run that still waits two days is not asked about and stays `waiting`; an administrator can stop it |

## Screenshots

From the second round of the run above.

| # | Shows |
|---|---|
| 1 | [Alice's card](evidence/1-service-desk.png), [the administrator's, with **View run**](evidence/1-administrator.png) |
| 2 | [The failed run](evidence/2-failed-run.png) |
| 3 | [The run waits two days](evidence/3-waiting.png), [the question before the stop](evidence/3-stop-dialog.png), [stopped](evidence/3-stopped.png), [the second administrator's stop comes too late](evidence/3-already-ended.png), [the ticket after the change: `outcome` is empty](evidence/3-ticket-after-change.png) |
| 4, may see the salary | [Two workflows](evidence/4-sees-salary-card.png), [every step](evidence/4-sees-salary-run.png) |
| 4, may not | [One workflow, no result](evidence/4-card.png), [further steps hidden](evidence/4-further-steps-hidden.png), [the other workflow's run](evidence/4-other-workflow.png) |

## Where it runs

- **GitHub workflow `acceptance-s89`:** the whole of `make acceptance-s89`, on pull requests into the story branch or `main` that touch the kit.
- **Stack case `s89_workflow_runs`** (`deploy/compose/test/cases`): `s89.sh` alone, in the full tier of the `ci` workflow.

## Known limits

- The kit's steps have no names, so the screens show their keys (`close`, `hold`). Only the approval has a name.
- Firefox and WebKit: the console's own tests of these screens cover them.

- The check for dead runs comes every minute here (`NAVA_RUN_CHECK_INTERVAL=1m`), every hour in production. If a check is booked further ahead, the kit moves that booking forward with SQL.
- The stack has no Temporal command line, so the kit asks the Temporal UI from inside its container, with the operator's certificate.
- The kit leaves `nava-worker` on the 1-minute interval, `temporal-ui` running, and its extra users in the tenants. After it, the stack cases `s10_access` and `console_e2e` can fail on the same stack, as after S90's kit.
