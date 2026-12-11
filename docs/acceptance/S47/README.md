# S47 acceptance kit: the requester portal

Story TICK-1370 · task TICK-1382 (PLAN-014 P14-10) · ADR-013 D1, D5, D8 (portal), I7 (`Idempotency-Key`), CI-C5, CI-C7, CI-C8.

**Result: PASS** on a fresh stack at `a9ceb8e23` (images on tag `a9ceb8e238fb`, 13 `nava/*` containers), 2026-12-10, by the Quality, Testing & CI Advisor. Every check below passed in one run. Transcript: [`fresh-stack-run.txt`](fresh-stack-run.txt) (color codes and npm warnings removed). Screenshots: [`evidence/`](evidence/). AC4 runs against the stub API; its real-stack run is TICK-1389.

## What you can now do

Sign in as the seeded requester (`requester-emea@tenant-a.test`). The portal lists your requests. "Raise a request" offers only the types you may create, and draws the tenant's published form. Required fields show their error. Submitting twice quickly creates one record. The request page shows its fields, the public comments (never work notes), a box to add a comment, and the history with people's names. A field the API masked for you is never on any portal screen.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s47.sh | tee docs/acceptance/S47/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s47: PASS`.

## The checks

| # | Check | How the kit tests it | Evidence |
| --- | --- | --- | --- |
| AC1 | The portal offers only the types the requester may create, and the form is the published Incident schema and rules | The script reads `GET /entity-types` and each `capabilities`; the browser's picker must list exactly the types with `create`. | `evidence/ac1-picker.png`, `ac1-form.png` |
| AC2 | A missing required field shows its error; a correct submit creates one record, even on a double click | The browser submits empty, then double-clicks Submit once, and counts the `POST /records/incident` requests: one. | `evidence/ac2-validation.png`, `ac2-created.png` |
| AC3 | My requests lists the new incident; the page shows public comments only and the history with names | The script adds a public comment and a work note as `admin@tenant-a.test` (alice reads only incidents assigned to her groups, and this one is unassigned). The requester's API list has the public one only; the page shows it and the work note text is nowhere in the page. | `evidence/ac3-my-requests.png`, `ac3-request-public-only.png` |
| AC4 | A masked field is on no portal screen; the canary walk includes every portal screen | The `canary` project (CI-C5): my requests, raise, request view are registered in `console/e2e/canary/screens.ts`. | the `canary` output. The walk also runs on the real stack (project `canary-stack`, `console_e2e` stack case, Chromium; TICK-1470): the three portal screens as `requester-emea@tenant-a.test`, a green walk and a red path with the mask removed through the access API. Workspace and admin screens, the export body and the audit diff stay with TICK-1389 |
| AC5 | The widget builds as one chunk and its tests pass with `forms-core` | `npm test -w widget` (typecheck, tests, build, `check:chunks`). | the script line |
| AC6 | After the requester picks `Europe/Berlin`, portal times read in it and name it | The browser saves the zone in the account menu, opens My requests and checks the time ends with `Europe/Berlin`; then restores the tenant default. | `evidence/ac6-my-requests-berlin.png` |
| Isolation | Tenant B cannot open, comment on, read the history of or list tenant A's incident | `bob@tenant-b.test` holds read, create, write and internal on tenant B's incidents, and the script first checks that these work on an incident of bob's own. On tenant A's incident, opening it, its comments, its history, a public comment and a work note each answer the 404 of an unknown id, byte for byte; the incident's version, comment count and history count do not change; bob's list, and that list filtered by A's requester, hold nothing of A's. In the browser: the not-found page, no reply box, and only bob's own incident in My requests. | `evidence/iso-b-not-found.png`, `iso-b-my-requests.png` |

## Also in this task

- The CI-C8 journey runs on three engines on the stub (`console/e2e/portal-stub.spec.ts`, the console job) and on the real stack (`console/e2e/portal-stack.spec.ts`, the `stack-*` projects).
- The nav role label (S46 carry-over) now comes from the capabilities read: a caller who holds `internal` on some type is a Fulfiller and gets the Workspace; anyone else is a Requester.

## Known limits

- The request page shows the requester as an id, not a name (the history shows names).
- The requester's side menu is empty when the tenant has no display name, as in this kit.
