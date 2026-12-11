# S48 acceptance kit: the fulfiller workspace

Story TICK-1371 · task TICK-1385 (PLAN-014 P14-13) · ADR-013 D5, D6, D8 (workspace ticket), I4 (`If-Match`), CI-C5, CI-C7, CI-C8.

**Result: NOT READY.** Preview run on a fresh stack at `61f8d5f8a` (13 `nava/*` containers), 2026-12-11, by the Quality, Testing & CI Advisor. One check fails: **a ticket raised in the portal never reaches the fulfiller's queue** (AC1, below). Every other check passes. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt). Screenshots: [`evidence/`](evidence/). The run that counts for acceptance comes after TICK-1520 and the fix for AC1 are merged.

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

You should see `PASS` on every line and a closing `s48: PASS`. Today one line is `FAIL` (AC1 portal).

## The checks

| # | Check | Result | How the kit tests it | Evidence |
| --- | --- | --- | --- | --- |
| AC1 queue | The queue pages with a cursor and shows the count | Pass | The script puts 30 requester-raised incidents in the fulfiller's group. The browser pages forward to the last page (no ticket twice, every ticket once) and back to the first, and the count equals the API's `total`. The capped and unknown counts are component tests (`workspace.test.tsx`): they were not run on a real stack. | `ac1-queue-page-1.png`, `ac1-queue-last-page.png` |
| AC1 portal | A ticket raised in the portal is in the fulfiller's queue | **Fail** | The browser raises an incident as the requester, then looks for its number in the fulfiller's queue. | `ac1-portal-ticket.png` |
| AC2 | Assign to me, Move group, work note and Resolve each save once and show in history with names | Pass | The script adds the fulfiller to a second group, so the move is never skipped. The browser counts `PATCH` and comment requests (double clicks on the note and on Resolve), then finds each change in History exactly once, by name. | `ac2-*.png` |
| AC3 | Two sessions edit one ticket: the second save gets the dialog | Pass | API: a second `PATCH` with the old `If-Match` is 412 and the first value stays. Browser: the first session gets the dialog, makes no second request, and "Use theirs" sends nothing. | `ac3-conflict.png` |
| AC4 | A masked field is absent from the queue and the ticket; the canary walk covers both | Pass | The script publishes an incident policy that masks `description` and `assignee` from the service desk. As `alice@tenant-a.test`, both are absent from the record, list and history responses, from every record response the browser receives, and from the queue and ticket pages. Controls: the admin reads both, and alice's pages show the ticket. The policy is put back at the end. Then the `canary` project (stub stack; the real-stack walk is TICK-1389). | `ac4-queue-masked.png`, `ac4-ticket-masked.png` |
| AC5 | The requester (S47) never sees the work note | Pass | Browser as the requester, plus the requester's comment list through the API. | `ac5-requester-view.png` |
| AC6 | New opens a form; one ticket, the fulfiller as requester, then it opens. No New button without `create` | Pass | Double click on Submit, one `POST`. Under the AC4 policy alice is a fulfiller without `create`: no **New** button, `/workspace/new` is the forbidden page, and the API answers 403. | `ac6-new-ticket.png`, `ac6-no-new-button.png` |
| Isolation | Tenant B cannot list, open, edit or comment on tenant A's ticket | Pass | `bob@tenant-b.test` first edits and comments on a ticket of bob's own. On tenant A's ticket, opening it, its comments, its history, an edit (current and stale version), resolving, a public comment and a work note each answer the 404 of an unknown id, byte for byte. The ticket's version, comments and history do not change. Bob's lists hold nothing of A's. Browser: bob's queue has only bob's ticket, and A's ticket is the not-found page. | `iso-b-queue.png`, `iso-b-not-found.png` |

## Why AC1 portal fails

The queue asks for tickets whose `assignment_group` is one of the caller's groups (`console/src/workspace/queue/data.ts`). The portal does not send a group and nothing sets one, so a portal ticket has no group and is in nobody's queue. A ticket raised with **New** and no group is missing in the same way. The fulfiller can open it only by its URL.

The stub stack does not show this, because every stub incident already has a group.

## Known limits

- A new incident has no **Resolve** button until its state is `in_progress`: the incident's published states are `new` → `in_progress` → `resolved`. The kit sets the state first. The stub allows `new` → `resolved`, so the stub journey does not show it.
- **Resolve** is still offered on a resolved incident, where it closes it.
- Undo for an `immutable` field is hidden by marker `x-nava-immutable` or `readOnly` in the schema; no shipped type has either yet.
- If an admin masks `assignee` or `assignment_group` while a ticket is open, "Assign to me" or a group move can overwrite the hidden value (TICK-1528).
