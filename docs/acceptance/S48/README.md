# S48 acceptance kit: the fulfiller workspace

Story TICK-1371 · task TICK-1385 (PLAN-014 P14-13) · ADR-013 D5, D6, D8 (workspace ticket), I4 (`If-Match`), CI-C5, CI-C7, CI-C8.

**Result: PASS.** Run by the Quality, Testing & CI Advisor on a fresh stack (13 `nava/*` containers on tag `99fc99e02586`), 2026-12-11. The tested commit, `99fc99e02`, has the same files as the story branch at `7ab2bd0b6`, which includes TICK-1520's fixes (PR #1260) and S50 from `main`. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). Screenshots: [`evidence/`](evidence/).

## What you can now do

Sign in as the seeded fulfiller. The queue lists the open tickets of your groups, a page at a time. Open one: "Assign to me" and "Move to one of my groups" save at once and show in History with names. A work note is shown with a lock and "team only"; a public reply is separate. "Resolve" asks for a message to the requester, sends it, then sets the state. If someone else saved the ticket in the meantime you get a dialog that asks which value to keep, never a silent overwrite. Without the `write` right the page is read-only. A field the API masked for you is not on the page. "New" raises a ticket; a user who may not create tickets does not see it.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
npm ci
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s48.sh | tee docs/acceptance/S48/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s48: PASS`.

## The checks

| # | Check | Result | How the kit tests it | Evidence |
| --- | --- | --- | --- | --- |
| AC1 queue | The queue pages with a cursor and shows the count | Pass | The script puts 30 requester-raised incidents in the fulfiller's group. The browser pages forward to the last page (no ticket twice, every ticket once) and back to the first, and the count equals the API's `total`. The capped and unknown counts are component tests (`workspace.test.tsx`): they were not run on a real stack. | `ac1-queue-page-1.png`, `ac1-queue-last-page.png` |
| AC1 routing | A portal ticket is in the fulfiller's queue; so is a New ticket with no group; a New ticket with a chosen group keeps it | Pass | The script publishes a workflow on `incident`, `record.created`, that sets `assignment_group` to the service desk (see "Routing"). The browser raises an incident in the portal and finds its number in the queue, with the service desk as its group. It raises one New ticket in the `admins` group and one with no group: both are in the queue, the second in the service desk, and the first is still in `admins` with no change in its history. This check runs last, so the workflow's edits do not move the versions other checks use. | `ac1-portal-ticket.png`, `ac1-new-tickets.png` |
| AC2 | Assign to me, Move group, work note and Resolve each save once and show in history with names | Pass | The script adds the fulfiller to a second group, so the move is never skipped. The browser counts `PATCH` and comment requests (double clicks on the note and on Resolve), then finds each change in History exactly once, by name. | `ac2-*.png` |
| AC3 | Two sessions edit one ticket: the second save gets the dialog | Pass | API: a second `PATCH` with the old `If-Match` is 412 and the first value stays. Browser: the first session gets the dialog, makes no second request, and "Use theirs" sends nothing. | `ac3-conflict.png` |
| AC4 | A masked field is absent from the queue and the ticket; the canary walk covers both | Pass | The script publishes an incident policy that masks `description` and `assignee` from the service desk. As `alice@tenant-a.test`, both are absent from the record, list and history responses, from every record response the browser receives, and from the queue and ticket pages. Controls: the admin reads both, and alice's pages show the ticket. The policy is put back at the end. Then the `canary` project (stub stack; the real-stack walk is TICK-1389). | `ac4-queue-masked.png`, `ac4-ticket-masked.png` |
| AC5 | The requester (S47) never sees the work note | Pass | Browser as the requester, plus the requester's comment list through the API. | `ac5-requester-view.png` |
| AC6 | New opens a form; one ticket, the fulfiller as requester, then it opens. No New button without `create` | Pass | Double click on Submit, one `POST`. Under the AC4 policy alice is a fulfiller without `create`: no **New** button, `/workspace/new` is the forbidden page, and the API answers 403. | `ac6-new-ticket.png`, `ac6-no-new-button.png` |
| Isolation | Tenant B cannot list, open, edit or comment on tenant A's ticket | Pass | `bob@tenant-b.test` first edits and comments on a ticket of bob's own. On tenant A's ticket, opening it, its comments, its history, an edit (current and stale version), resolving, a public comment and a work note each answer the 404 of an unknown id, byte for byte. The ticket's version, comments and history do not change. Bob's lists hold nothing of A's. Browser: bob's queue has only bob's ticket, and A's ticket is the not-found page. | `iso-b-queue.png`, `iso-b-not-found.png` |

## Routing

**A new tenant has no routing until its admin publishes a workflow.** The queue lists tickets whose `assignment_group` is one of the caller's groups. The portal sends no group, so without a workflow a portal ticket is in nobody's queue, and only a tenant admin can open it, by its URL. Whether new tenants should get a default is TICK-1529.

The kit's workflow keeps a group that is in a list and routes everything else:

```json
{"key": "has_group", "type": "condition", "field": "/assignment_group", "op": "in", "value": ["<group id>", "…"], "then": "done", "else": "route"}
```

It needs the list because a workflow condition cannot test for an empty group: a missing field equals nothing, not even `null`. So a group missing from the list (a new one, for example) is overwritten with the service desk until the admin publishes the workflow again.

## With S50 (requester actions)

Checked by hand through the API on the same stack, after the kit; the kit script does not repeat it.

- A ticket the fulfiller resolved leaves the queue's list. When the requester reopens it, it is back; when the requester cancels it, it leaves again.
- A fulfiller's save with the version from before the reopen is 412.
- The requester still cannot change a field (403).
- The S50 kit passes: 43 requests, 100 of 100 checks. It ran after the S48 kit put the incident policy back, so the requester's rules survive that.

## Known limits

- **The conflict dialog can appear on a ticket nobody else edited.** Open a New ticket with no group: the workflow sets its group a moment later, and the page still shows "No group" until it refreshes (every 30 s). An edit in that time gets "Someone else changed this ticket". Nothing is lost: **Save** keeps the edit.
- A new incident has no **Resolve** button until its state is `in_progress`: the incident's published states are `new` → `in_progress` → `resolved`. The kit sets the state first. The stub allows `new` → `resolved`, so the stub journey does not show it.
- **Resolve** is still offered on a resolved incident, where it closes it.
- Undo for an `immutable` field is hidden by marker `x-nava-immutable` or `readOnly` in the schema; no shipped type has either yet.
- If an admin masks `assignee` or `assignment_group` while a ticket is open, "Assign to me" or a group move can overwrite the hidden value (TICK-1528).
