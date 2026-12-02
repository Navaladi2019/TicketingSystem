# S12 acceptance kit: agents comment, write internal work notes, and link records (TICK-338)

Kit task TICK-907 (PLAN-003 P3-54). Contract: the S12 interface contract on TICK-338 (decisions D-3-22 to D-3-25, and the Technical Lead's correction that body errors are 422 `record_invalid`), under ADR-004 (audit). Story branch: `TICK-338/comments-notes-links`.

**Status (2026-12-01): S12 PASSES on a fresh stack: all 4 criteria and the tenant B check.** Fresh stack `nava-s12`, 23:22Z to 23:27Z, from `2a80e913` (the story branch at `676e7dad`, TICK-905 merged in PR #1024, plus this kit). Bruno `S12 comments`: 52 requests, 152 tests, 0 failed. `verify.sql`: every check `ok`. Evidence: `evidence/`.

## What you can now do

- An agent adds a public comment or an internal work note to an incident.
- A requester sees the public comments on their own ticket and can reply. They never see the work notes: not in the list, not when opening the ticket, not in its history.
- An agent links two incidents; each one shows the link, to the other, with its number.
- Each comment, work note and link is one entry in the ticket's history. The ticket's own version does not change.

## Try it (about 10 minutes, most of it the image build)

From the repository root, on the story branch, Docker running, Git Bash or any POSIX shell, Node.js 22:

```sh
sh docs/acceptance/S12/tools/run-kit.sh
```

**In GitHub Actions:** the stack case `deploy/compose/test/cases/s12_comments.sh` (job `stack`, order 63) runs the same steps in the `ci` workflow's stack job on every pull request into the story branch. Its Bruno reports are the `s12-comments-report` artifact.

`run-kit.sh` deletes the stack's volumes (`docker compose down -v`), then:

1. starts a fresh stack and runs `docs/acceptance/guide/tools/seed.sh`: tenants A and B, and the default incident ACL, which grants the `internal` op to `default-service-desk` and `default-admins`, never to a requester rule (D-3-22);
2. runs the Bruno folder **S12 comments** (`docs/acceptance/guide/bruno/S12/`) with a new run id. S12.1 to S12.33 are TICK-905's route checks; S12.34 to S12.52 are the story criteria, asserted exactly on the state the route checks leave (`docs/acceptance/guide/build/kits_s12.py`);
3. runs `tools/verify.sql`: the database behind criteria 1, 3 and 4 and the isolation check, for this run's incidents. Every `check|` line must end `ok`.

You should see `s12: PASS`. Each run uses a new run id and new incidents, so it also runs again on the same stack (`S12_KEEP_STACK=1`).

| Story user | Seeded user | What they do here |
|---|---|---|
| `agent@tenant-a` | `alice@tenant-a.test` (`/service-desk`) | adds the comments, the work note and the link |
| `requester@tenant-a` | `auditor@tenant-a.test` (in neither `/service-desk` nor `admins`, as in S10's kit) | the requester of incident A; replies in public |
| `agent@tenant-b` | `bob@tenant-b.test` | tries tenant A's incident |
| `admin@tenant-a` | `admin@tenant-a.test` | raises incidents A, B and C, all assigned to `/service-desk` (setup only) |

Passwords: dev-only seed users, `docs/acceptance/guide/bruno/environments/local.bru`.

## Acceptance criteria

| # | Criterion | Steps | What is asserted | Result |
|---|---|---|---|---|
| 1 | The agent adds a comment and a work note | S12.7, S12.8, S12.35; verify.sql | S12.7 and S12.8: 201. S12.35: A's comments are exactly four, oldest first: Alice's public comment, her work note, the requester's reply (S12.9) and Alice's "S12 once" (S12.15), with those authors. The refused writes (S12.10, S12.11, S12.16) wrote nothing. | ✅ S12.35: 4 comments, `public, internal, public, public`. `verify.txt`: 3 public, 1 internal. |
| 2 | The requester sees the comment but not the work note, in the list and by id (history included) | S12.10, S12.17, S12.22, S12.36 to S12.39 | S12.36 and S12.37: the requester pages with `limit=2`: page 1 is the 1st and 3rd comment and has a next page, page 2 is the 4th and has none. The note is filtered before paging, and no page names its id or text. S12.38: the requester opens A by id, 200, nothing of the note. S12.39: the requester's history of A has exactly 3 comment entries, all public. S12.10: the requester's work note is 403 `forbidden`. | ✅ S12.36: 2 items plus a cursor. S12.37: 1 item, no cursor. S12.38: 200 with no leak. S12.39: 3 public entries. S12.10: 403. |
| 3 | The agent links two incidents, and each shows the link | S12.24, S12.25, S12.40, S12.41; verify.sql | S12.40: A's links are exactly one, `relates_to`, `other` = B with its number, `created_by` Alice. S12.41: B's links are the same link id, `other` = A. S12.25: the reverse link is 409 `link_exists`. verify.sql: one `record_links` row joins them. | ✅ S12.40: one link, `other` `INC0000002`. S12.41: the same id. S12.25: 409. `verify.txt`: 1 row. |
| 4 | Each action appears once in the record's history | S12.42 to S12.45; verify.sql | S12.42: Alice's history of A has 4 comment entries (3 public, 1 internal), 1 `record_link` entry, 1 create of the record and no update, all `source: user`. S12.43: B's history is its create and the link. S12.44 and S12.45: A and B still at version 1, `ETag W/"1"` (D-3-24). verify.sql: each of the 4 comments and the link has exactly one `audit_log` row (`domain=record`, `action=create`, `source=user`), and neither incident has a record `update` entry. | ✅ S12.42: 6 entries (4 comment, 1 link, 1 create). `verify.txt`: `comment=1` ×4, `record_link=1`. Both incidents at version 1. |
| + | `agent@tenant-b` gets the same 404 for tenant A's comments as for a made-up id | S12.14, S12.19, S12.28, S12.32, S12.46 to S12.51; verify.sql | S12.46 and S12.49: Bob on a made-up id's comments and links gives the reference 404. S12.47 (list comments), S12.48 (add a comment) and S12.50 (list links) on A are byte-identical to it on the same route and name nothing of A. S12.51: A's comments are unchanged. verify.sql: no tenant B comment or link names either incident. | ✅ every 404 is `{"code":"not_found","detail":"The resource does not exist."…}` with no `instance`, byte-identical. `verify.txt`: 0 rows. |

Also checked (D-3-23): S12.27, the requester links C, a ticket it reads but cannot write, to A: 403 `forbidden`. S12.52, the requester links its own `new` ticket A (which it may write) to B (which it cannot read): 422 `link_target_not_found`, with the same `detail` as a target that does not exist (S12.26), so a link attempt tells nothing about B.

## What the fresh-stack runs fixed in the kit (2026-12-01)

Three runs, each on a fresh stack. Kit-side fixes only; no product bug was found.

- **Run 1 (`d404ff78`): S12.5 was 403.** Alice may not raise an incident with another user as requester, so incident A never existed and every later request failed. The admin now raises A and B, assigned to `/service-desk`, as in S10's kit; Alice holds `read`, `write` and `internal` on both.
- **Run 2 (`7ba6f3d3`): S12.27 was 422, not 403.** On A, the requester's own `new` ticket, `default_requester_new` gives the requester `write` (S10 A3). The source check passes and the unreadable target answers 422. S12.27 now links from C (the requester's ticket, moved to `in_progress`, so read-only to it) and gets 403; S12.52 keeps the 422 case.
- **Run 3 (`2a80e913`): PASS.**

## Contracts confirmed on the run

| Where | Shape | Source |
|---|---|---|
| S12.39, S12.42, S12.43 | A history entry of a comment or link has `subject` (`comment`, `record_link`), `action: create`, and `after` = the D-3-24 diff (`{record_id, visibility, body}` / `{source_record_id, target_record_id, link_type}`), with no id. One entry per comment id is therefore proved by verify.sql (`audit_log.subject_id`), not over HTTP. | `api/paths/records.yaml` `RecordChange.subject` (TICK-905) |
| S12.35 | A comment is `{id, record_id, visibility, body, author_id, created_at}`; the list is `{items, next_cursor}`, oldest first | `Comment`, `CommentList` |
| S12.40 | A link is `{id, link_type, other: {entity, id, number}, created_by, created_at}` | `RecordLink` |
| S12.46 to S12.50 | The 404 on the new routes has no `instance`, as getRecord's, so it is byte-identical across records | contract, "same body" |
| S12.11 | An empty body is 422 `record_invalid` | Technical Lead, TICK-907, 2026-12-01 |

## Isolation check

The kit's isolation rows are the story's: tenant B's 404 on the new routes, byte-identical to a made-up id's, and no tenant B row in `comments` or `record_links`. The full attack suite (a work note through every read path, unreadable link targets, cross-tenant link targets, RLS on the new tables) is TICK-906, in CI. The kit does not repeat it.

## Not included

- Editing or deleting a comment, unlinking, workflow-written comments, attachments (D-3-25: cut from S12).
- Screenshots: S12 has no UI. The evidence is the per-request JSON (`evidence/S12-<n>.json`, request and response, no credentials or tokens), `evidence/run-summary.json` (every test), `evidence/verify.txt`, `evidence/build.txt` and `evidence/result.txt`.

## Known limits

- **Tenants onboarded before S12 have no `internal` grant** until an admin republishes the incident ACL (D-3-22). On a fresh stack `seed.sh` publishes the default ACL, which has it.
- **A requester may link from their own `new` ticket** to any incident they can read: `default_requester_new` grants `write`, and D-3-23 asks only for `write` on the source. This is by the contract. If requesters should never link, that is a change to D-3-23 for the Technical Lead.
- **Docker on Windows:** run from Git Bash. The scripts set `MSYS_NO_PATHCONV` (TICK-623).
- The raw Bruno reports carry dev-only tokens; `run-kit.sh` deletes them (`evidence/.bruno-*.json` is git-ignored, TICK-627).
