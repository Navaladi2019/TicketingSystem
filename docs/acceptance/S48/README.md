# S48 acceptance kit: the fulfiller workspace

Story TICK-1371 · task TICK-1385 (PLAN-014 P14-13) · ADR-013 D5, D6, D8 (workspace ticket), I4 (`If-Match`), CI-C5, CI-C7, CI-C8.

**Result: not run yet.** The Quality, Testing & CI Advisor runs it on a fresh stack and records the transcript here as `fresh-stack-run.txt` with screenshots in `evidence/`. The queue checks (story checks 1 and the New button's visibility rule) belong to TICK-1384.

## What you can now do

Sign in as the seeded fulfiller. Open a ticket from the queue. "Assign to me" and "Move to one of my groups" save at once and show in History with names. A work note is shown with a lock and "team only"; a public reply is separate. "Resolve" asks for a message to the requester, sends it, then sets the state. If someone else saved the ticket in the meantime you get a dialog that asks which value to keep, never a silent overwrite. Without the `write` right the page is read-only. A field the API masked for you is not on the page.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s48.sh | tee docs/acceptance/S48/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s48: PASS`.

## The checks

| # | Check | How the kit tests it |
| --- | --- | --- |
| AC1 | The queue shows the fulfiller's group tickets | Browser: `/workspace` lists or reports empty, with axe. The paging and count rules are TICK-1384's tests. |
| AC2 | Assign to me, Move group, work note and Resolve each save once and show in history with names | Browser: counts the `PATCH` requests after each step (1, 2, then 1 for Resolve, on a double click); History has no bare ids. |
| AC3 | Two sessions edit one ticket: the second save gets the dialog | API: a second PATCH with the old `If-Match` is 412 and the first value stays. Browser: a second browser context saves first; the first gets the dialog, makes no second request, and "Use theirs" sends nothing. |
| AC4 | A masked field is absent from the queue and the ticket; the canary walk covers both | The `canary` project (CI-C5) with `workspace: queue`, `workspace: new ticket` and `workspace: ticket` (stub stack; the real-stack run is TICK-1389). |
| AC5 | The requester (S47) never sees the work note | Browser as the requester, plus the requester's comment API list. |
| AC6 | New opens a form; one ticket, the fulfiller as requester, then it opens | Browser: double click on Submit, one `POST`, the People panel names the fulfiller. |

## Known limits

- "Move to one of my groups" is checked only when the seeded fulfiller has a second group.
- Undo for an `immutable` field is hidden by marker `x-nava-immutable` or `readOnly` in the schema; no shipped type has either yet.
