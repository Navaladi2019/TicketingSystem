# S49 acceptance kit: the admin console

Story TICK-1372 · tasks TICK-1387 (screens), TICK-1388 (audit log, export, this kit), TICK-1389 (full canary walk) · ADR-013 D5, D6, D8 (admin), CR-AUDIT-1, CI-C1, CI-C5, CI-C7.

**Result: PASS on a fresh stack, 2026-12-15** (the first full run ended in `s49: FAIL` on one canary timeout; the canary rerun passed 24 of 24) (Quality, Testing & CI Advisor; story branch at `acddee1a`, kit fixes on top). Log: `fresh-stack-run.txt`. Screenshots: `evidence/`. Full CI on PR #1312 (`ci:full`): run 49521916410, green on attempt 2 (attempt 1: one WebKit stub timeout, see "Known limits").

## What you can now do

Sign in as the sample administrator of `acme`. Under **Admin → Audit log** you see the tenant's changes to tickets and to configuration, newest first, a page at a time. Filter by domain, subject or "after seq". Open an entry to see its diff and who did it, by name. A value hidden from your role reads "hidden"; the screen never shows more than the API sent. **Export** downloads up to 31 days as JSON Lines or CSV: pick the dates, press Download, watch the progress, and the file arrives. A range over 31 days is refused on the screen. If another export is running for the tenant, you are told so.

## Try it

From the repository root, on the story branch:

```sh
make dev-ca
npm ci
export NAVA_IMAGE_TAG=$(sh scripts/acceptance/image-tag.sh)
sh scripts/acceptance/fresh-stack.sh
sh scripts/acceptance/s49.sh | tee docs/acceptance/S49/fresh-stack-run.txt
```

You should see `PASS` on every line and a closing `s49: PASS`.

## The checks

| # | Check | How the kit tests it | Fresh stack |
| --- | --- | --- | --- |
| AC1 | The types list and the Incident page open; a field change publishes | Browser as the admin: the list, then Incident's fields (`ac1-types`, `ac1-incident`). A field added and published: version +1 and no banner (`ac1-published`, `ac1-backfill-done`). An optional field is a safe change, so no backfill starts on the real stack; the running and failed banners and the failure list are in `admin-stub.spec.ts`, the status and failures API in `internal/server/entitytypes_backfill_status_integration_test.go`. | PASS |
| AC2 rules | A rule saved after someone else saved first shows the conflict | Browser opens the rules, the spec publishes the same policy again through the API with the admin's token, the browser saves: `conflict` shows (`ac2-conflict`). | PASS |
| AC2 explainer | A yes and a no for a person's id copied from a ticket's history | Two seeded requesters each raise a ticket through the API (short description only: a requester may not write `state`). As the admin, the browser presses **Copy id** in each ticket's history (real clipboard), then asks **Explain access** about the first ticket: `allow` by `default_requester` for its requester, `deny` for the other. Screenshots `ac2-explain-yes` and `ac2-explain-no`. | PASS |
| AC3 | The log shows ticket and configuration entries; 31 days download; 32 days are refused; a second export says "already running" | API: the first page holds `record` and `config` entries. Browser: the log, an expanded entry, a 31-day download (file non-empty), a 32-day range refused with no request sent, and no URL of the run carries a token (`ac3-audit`, `ac3-entry`, `ac3-export-done`, `ac3-export-refused`). "Already running": the script holds acme's export lease as a running export holds it (`audit_chain_head.export_lease_until`), then the API answers 409 `export_in_progress` and the screen shows the message (`ac3-export-already-running`). | PASS |
| AC4 | The canary walk covers every console screen and the downloaded export; both negative fixtures fail it | The `canary` project (24 tests): the masked role's walk is green; `mask removed` and `record not loaded` turn it red; an unregistered route turns it red. The real-stack walk in Chromium, Firefox and WebKit runs in CI (`stack` job, run 49521916410). | PASS |
| AC5 | A non-administrator opening an admin address sees the permission-denied page | Browser as the seeded requester: `/admin` and `/admin/audit` (`ac5-denied`). | PASS |

## Isolation check

`admin@tenant-b.test` (tenant B, seeded by `docs/acceptance/S18/tools/kit.mjs admin-b` plus one group sync) against acme: the explainer on acme's record and requester answers 404, acme's record answers 404, a save with acme's policy version as `If-Match` answers 412 and acme's policy version does not move, and tenant B's audit log and 31-day export contain no acme record id, tenant id or text. All PASS.

## Known limits

- Running on other host ports than 18080/18081 needs `http://localhost:<port>` in the `nava-web` client's `webOrigins` (the realm lists only 18080), or the console's sign-in fails with "Sign-in could not be completed". The recorded run used 28080/28081 and added that origin on its own Keycloak only.
- The canary walk's 5-second steps time out on a loaded host: one run with two stacks on the host failed N2 with a queue screen still mid sign-in (no CANARY-M found); the rerun passed. CI attempt 1 had a similar WebKit timeout in `portal-stub.spec.ts` (keyboard raise); attempt 2 passed.
- A real backfill with progress and failures is not produced on the seeded stack (see AC1).

## What ran

On the stub, in this task: the SDK tests (`audit.export`), the component tests (`admin-audit.test.tsx`), the audit e2e in Chromium, Firefox and WebKit (`admin-audit-stub.spec.ts`: 31 days, a 32-day range refused, "already running", axe at every state, and a check that no request URL contains a bearer token or a `token=` parameter), and the canary project.
