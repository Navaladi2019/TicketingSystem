# S87 acceptance kit: draw, check and publish a workflow on the screen

Story TICK-1679 · task TICK-1961 (P24-19) · [ADR-024](../../adr/ADR-024-workflow-builder-and-run-view.md) D1 to D5.

**Result: PASS**, 2026-12-30, in [GitHub Actions](https://github.com/Navaladi2019/TicketingSystem/actions/runs/52721289852) at `c408d946e`. On one fresh stack, all six checks and the isolation check passed twice, then S90's kit and the offline check passed once. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt).

## What you can now do

As an administrator, open **Workflows** and build a workflow yourself: draw it, or make it as a list of steps with the keyboard alone. The builder saves as you go. Press **Check and publish** to see each problem at its step, and publish when there is none; the next matching ticket starts it. You can also switch a workflow off and on, and throw a draft away.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
make console-browsers CONSOLE_BROWSERS=chromium
make acceptance-s87
```

This **deletes the stack's volumes**, brings up a fresh stack, runs `scripts/acceptance/s87.sh` twice on it and S90's kit once, and then the offline check. You should see `s87-kit: PASS (all four)` at the end. With a fresh stack already up, `sh scripts/acceptance/s87.sh` runs only this kit.

The stack stays up, so you can then do the checks by hand at `http://localhost:18080/admin/workflows`, in a window at least 1024 pixels wide:

| Who | Signs in as | Password | Is |
|---|---|---|---|
| Administrator | `admin@tenant-a.test` | `dev-only-admin-a` | does everything not listed below |
| Colleague | `admin2@tenant-a.test` | `dev-only-admin2` | the second administrator of check 4 |
| Tenant B's administrator | `admin@tenant-b.test` | `dev-only-admin-b` | another customer |

These are dev-only users of a local stack.

| # | By hand | You should see |
|---|---|---|
| 1 | **New workflow**, a name, a record type `S87 phone …`, **Create draft**. Add with the **+** buttons: **Update record** (Assignment group: Network), **Timer** (2 days), **Update record** (Priority: 1), **End**. Then **Check and publish**, **Publish version 1** | "No problems found", then the workflow in the list with "Version 1" |
| 2 | The same with Tab, Enter and the arrow keys, after choosing **Outline**. Then a **Branch** whose two ways out go to one step | The step is listed once; the other way out says "Continues at: …". "Next, go to" doesn't list the steps before it |
| 3 | An **Update record** step with no field, then with **Assignment group** chosen and no value. **Check and publish** each time | The problem names the step, **Go to step** opens it, and **Publish** can't be pressed |
| 4 | Change a published workflow, wait for "Saved", and open the same address in a private window. Change it again and reload at once. Then open the check page in both windows, the second as the colleague, and publish there first | The draft is in both windows; the browser asks before it reloads; the second publish is refused and says who published, and your draft stays |
| 5 | In the list, the row's menu: **Switch off**. Then **Edit draft**, change something, go back, **Discard draft** | "Switched off"; after the discard, still "Version 1" |
| 6 | Make the window as narrow as a phone | The list, without **New workflow** and **Edit draft** |

In check 4 by hand, the colleague publishes the draft you share, so your page may say instead that the draft no longer exists. The kit's colleague publishes through the API, which leaves the draft alone.

## The checks

The browser part is `console/e2e/s87-kit.spec.ts`; `scripts/acceptance/s87.sh` runs it test by test, creates the tickets and reads the database. Every workflow is built and published on the screen. Only the colleague in check 4 publishes through the API, and check 3 also asks the API to publish, to see it refuse.

| # | Check | How the kit tests it |
|---|---|---|
| 1 | Drawn on the canvas, checked, published; a matching ticket moves to the network team | A new ticket is in the team Network, still at priority 3, and its run is open at the timer with two days to go. The kit doesn't wait two days. There is no step type "escalate": the step sets priority 1, the highest |
| 2 | The same by keyboard alone. A shared step appears once, with a link; no loop is offered | The page counts presses of a mouse, finger or pen from the open list to the end: none. The published steps equal check 1's, apart from keys, names, order and ticket type. The link moves to the shared step |
| 3 | A team left out is shown at its step | Both cases: exactly one problem, at that step; choosing it opens the step, which is marked; **Publish** is disabled, and the API refuses the same draft with 422. Nothing is published |
| 4 | Another computer, a reload, a colleague | A second browser shows the saved change. A save is held back while the page reloads: the browser asks first, and the change is still there. The colleague publishes version 2; the publish is 409, and the draft and its `ETag` are unchanged |
| 5 | Off, discard, on | A ticket created while it is off has no booked start and no run, also after it is on again. The discard leaves version 1. A ticket after switching on starts it |
| 6 | A phone | At 390 × 844 the list opens without the two entries; the same row has both on a wide screen |

## Screenshots

From the second round of the run above.

| # | Shows |
|---|---|
| 1 | [The canvas](evidence/1-canvas.png), [no problems found](evidence/1-check.png), [published](evidence/1-published.png) |
| 2 | [The outline](evidence/2-outline.png), [a step that two ways lead to](evidence/2-shared-step.png) |
| 3 | [No field chosen](evidence/3-no-field.png), [Assignment group without a value](evidence/3-blank-team.png) |
| 4 | [The draft on another computer](evidence/4-other-computer.png), [a colleague published first](evidence/4-published-meanwhile.png) |
| 5 | [Switched off](evidence/5-switched-off.png), [the draft discarded](evidence/5-discarded.png) |
| 6 | [The list on a phone](evidence/6-phone-list.png), [a row's menu](evidence/6-phone-menu.png) |
| Isolation | [Tenant B's list](evidence/7-tenant-b-list.png), [tenant A's workflow opened by tenant B](evidence/7-tenant-b-builder.png) |

## Isolation check

Tenant B's administrator doesn't see tenant A's workflow in the list. Its builder address gives the same page as a workflow that doesn't exist. The workflow's name and the name of a step are in no API answer, page or request of tenant B's browser. In the database, tenant B has nothing under its key.

## Security policy, offline, accessibility

- **CI-10:** every browser test fails on a violation of the console's security policy, and on a request to anything but the console and the sign-in service (`console/e2e/guards`). The offline check runs on the console's normal build and first makes sure that the builder is in it.
- **axe** finds nothing on the list, canvas, outline and check page, with every rule on. In the console's own frame around them, only serious and critical findings fail the kit, as on every console page.

## Where it runs

- **GitHub workflow `acceptance-s87`:** the whole of `make acceptance-s87`, on pull requests into the story branch or `main` that touch the kit.
- **Stack case `s87_workflow_builder`** (`deploy/compose/test/cases`): `s87.sh` alone, in the full tier of the `ci` workflow, so later changes to the console can't break the checks unseen.

## Not included

- The run view (S89), the board and retry (S88), and the step types **Action** and **Rules** (S82).
- Firefox and WebKit: the builder's own tests cover them.
- What happens after the two days: the timer and the step after it are covered by the engine's tests.

## Known limits

- `admin2@tenant-a.test` and the team Network stay in tenant A after a run, and the kit's workflows stay published. They start only for tickets of the kit's own types.
- The frame of every console page puts one `main` area inside another (`console/src/shell/Shell.tsx`), a moderate axe finding that is older than this story.
