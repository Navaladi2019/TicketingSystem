# S12 acceptance kit: agents comment, write internal work notes, and link records (TICK-338)

Kit task TICK-907 (PLAN-003 P3-54). Contract: the S12 interface contract on TICK-338 (decisions D-3-22 to D-3-25), under ADR-004 (audit). Story branch: `TICK-338/comments-notes-links`.

**Status (2026-12-01): written, not yet run.** The kit was written from the story criteria and the contract before the feature tasks merged (TICK-905: tables, pipeline and routes; TICK-906: the attack suite). The fresh-stack run happens once both are on the story branch. Until then the stack case prints `SKIP` with what is missing.

## What you can now do

- An agent adds a public comment or an internal work note to an incident.
- A requester sees the public comments on their own ticket, never the work notes: not in the list, not when opening the ticket, not in its history.
- An agent links two incidents; each one shows the link, to the other.
- Each comment, work note and link is one entry in the ticket's history. The ticket's own version does not change.

## Try it (about 10 minutes, most of it the image build)

From the repository root, on the story branch, Docker running, Git Bash or any POSIX shell, Node.js 22:

```sh
sh docs/acceptance/S12/tools/run-kit.sh
```

**In GitHub Actions:** the stack case `deploy/compose/test/cases/s12_comments.sh` (job `stack`, order 63) runs the same steps in the `ci` workflow's stack job, on every pull request into the story branch. Its Bruno reports are the `s12-comments-report` artifact.

`run-kit.sh` deletes the stack's volumes (`docker compose down -v`), then:

1. starts a fresh stack and runs `docs/acceptance/guide/tools/seed.sh`: tenants A and B and the default incident ACL, which grants the `internal` op to `default-service-desk` and `default-admins`, never to a requester rule (D-3-22);
2. runs the Bruno folder **S12 comments** (`docs/acceptance/guide/bruno/S12/`, S12.1 to S12.29) with a new run id;
3. runs `tools/verify.sql`: the database behind criteria 1, 3 and 4 and the isolation check, for this run's incidents. Every `check|` line must end `ok`.

You should see `s12: PASS`. Each run uses a new run id and new incidents, so it also runs again on the same stack (`S12_KEEP_STACK=1`).

| Story user | Seeded user | What they do here |
|---|---|---|
| `agent@tenant-a` | `alice@tenant-a.test` (`/service-desk`) | adds the comment, the work note and the link |
| `requester@tenant-a` | `auditor@tenant-a.test` (in neither `/service-desk` nor `admins`, as in S10's kit) | the requester of incident 1 |
| `agent@tenant-b` | `bob@tenant-b.test` | tries tenant A's incident |
| `admin@tenant-a` | `admin@tenant-a.test` | creates the two incidents (setup only) |

Passwords: dev-only seed users, `docs/acceptance/guide/bruno/environments/local.bru`.

## Acceptance criteria

| # | Criterion | Steps | What is asserted | Result |
|---|---|---|---|---|
| 1 | The agent adds a comment and a work note | S12.9, S12.10; verify.sql | S12.9: 201, `visibility: public`, the body sent, `author_id` Alice. S12.10: the same with `internal`. verify.sql: incident 1 has exactly one public and one internal comment. | not run yet |
| 2 | The requester sees the comment but not the work note, in the list and by id (history included) | S12.11 to S12.16 | S12.11: Alice's list is the comment then the note, oldest first. S12.12: the requester's list is the comment only, and the response holds nothing of the note (id or text). S12.13: with `limit=1`, one item and no next page (the note is filtered before paging). S12.14: the requester opens incident 1: 200, nothing of the note. S12.15: the requester's history has the comment's entry, not the note's. S12.16: the requester adds a work note: 403 `forbidden` (readable, no `internal`). | not run yet |
| 3 | The agent links two incidents, and each shows the link | S12.17 to S12.20; verify.sql | S12.17: 201, `relates_to`. S12.18: incident 1's links are that link, `other` = incident 2 with its number. S12.19: incident 2's links are the same link, `other` = incident 1. S12.20: the reverse link, 409 `link_exists`. verify.sql: one `record_links` row joins them. | not run yet |
| 4 | Each action appears once in the record's history | S12.21 to S12.24; verify.sql | S12.21: incident 1's history (Alice, who has `internal`) has one entry each for the comment, the note and the link, one record create, no update, every entry `source: user`; nothing of the refused note. S12.22: incident 2's history is its create and the link, two entries. S12.23, S12.24: both incidents still version 1, `ETag W/"1"` (D-3-24). verify.sql: each comment and the link has exactly one `audit_log` row, `domain=record`, `action=create`, `source=user`, subject type `comment` / `record_link`; no record `update` entry for either incident. | not run yet |
| + | `agent@tenant-b` gets the same 404 for tenant A's comments as for a made-up id | S12.25 to S12.29; verify.sql | S12.25: Bob lists the comments of a made-up id: 404 `not_found`, the reference body. S12.26 (list comments), S12.27 (add a comment), S12.28 (list links) on tenant A's incident: byte-identical to it, naming nothing of tenant A. S12.29: tenant A's comments are unchanged. verify.sql: no tenant B comment or link names either incident. | not run yet |

## Assumptions to confirm on the fresh-stack run

The contract fixes the routes, codes and decisions, but not these shapes. The fresh-stack run confirms or corrects each, and this table then moves to "Contracts confirmed".

| Where | Assumed shape | Why |
|---|---|---|
| S12.15, S12.21, S12.22 | A comment or link entry in `GET .../history` carries `subject_id` (the comment or link id), or its `after` is the audit diff of D-3-24 (`{record_id, visibility, body}` / `{source_record_id, target_record_id, link_type}`). The checks accept either. | Today's `RecordChange` has no subject field; the contract says only that history "also returns" these entries. |
| S12.9, S12.10 | The 201 comment body has `id`, `visibility`, `body`, `author_id`. | The `comments` table's columns. |
| S12.17 | The 201 link body has `id` and `link_type`, and names the target id. | The `record_links` table's columns. |
| S12.11 to S12.13 | The comment list is `{items, next_cursor}`, as every other list. | API ground rules (S6). |
| S12.25 to S12.28 | The 404 on the new routes has no `instance`, as getRecord's, so two of them can be byte-identical. | Contract: "same body". |

## Isolation check

The kit's isolation rows are the story's: tenant B's 404 on the new routes, byte-identical to a made-up id's, and no tenant B row in `comments` or `record_links`. The full attack suite (a work note through every read path, unreadable link targets, cross-tenant link targets, RLS on the new tables) is TICK-906, in CI. The kit does not repeat it.

## Not included

- Editing or deleting a comment, unlinking, workflow-written comments, attachments (D-3-25: cut from S12).
- Screenshots: S12 has no UI. The evidence is the per-request JSON (`evidence/S12-<n>.json`, no credentials), `evidence/run-summary.json`, `evidence/verify.txt`, `evidence/build.txt` and `evidence/result.txt`.

## Known limits

- **Tenants onboarded before S12 have no `internal` grant** until an admin republishes the incident ACL (D-3-22). On a fresh stack `seed.sh` publishes the default ACL, which has it.
- **Docker on Windows:** run from Git Bash. The scripts set `MSYS_NO_PATHCONV` (TICK-623).
- The raw Bruno reports carry dev-only tokens; `run-kit.sh` deletes them (`evidence/.bruno-*.json` is git-ignored, TICK-627).
