# S49 acceptance kit: the admin console

Story TICK-1372 · tasks TICK-1387 (screens), TICK-1388 (audit log, export, this kit), TICK-1389 (full canary walk) · ADR-013 D5, D6, D8 (admin), CR-AUDIT-1, CI-C1, CI-C5, CI-C7.

**Result: NOT RUN YET.** The kit is written and its pieces pass on the stub (see "What ran"). It has not been run on a fresh stack: that run, the screenshots in `evidence/` and `fresh-stack-run.txt` come with the story's verdict.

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

| # | Check | How the kit tests it | Real stack |
| --- | --- | --- | --- |
| AC1 | The types list and the Incident page open | Browser as the admin: the list, then Incident's fields. Backfill progress is in TICK-1387's stub e2e (a real backfill needs a field publish on a large type). | to run |
| AC2 rules | A rule saved after someone else saved first shows the conflict | Browser opens the rules, the spec publishes the same policy again through the API with the admin's token, the browser saves: `conflict` shows. | to run |
| AC2 explainer | A yes and a no for a person's id copied from a ticket's history | Two seeded requesters each raise a ticket through the API. As the admin, the browser presses **Copy id** in each ticket's history (real clipboard), then asks **Explain access** about the first ticket: `allow` by `default_requester` for its requester, `deny` for the other. Screenshots `ac2-explain-yes` and `ac2-explain-no`. | to run |
| AC3 | The log shows ticket and configuration entries; 31 days download; 32 days are refused; a second export says "already running" | API: the first page holds `record` and `config` entries. Browser: the log, an expanded entry, a 31-day download (file non-empty), a 32-day range refused with no request sent, and no URL of the run carries a token. **"Already running" is not tried on the real stack** (holding an export open needs a slow reader); it is in the component test and the stub e2e. | to run |
| AC4 | The canary walk covers every console screen and the downloaded export; both negative fixtures fail it | The `canary` project on the stub stack, now with the audit log and export screen (it expands an entry and downloads the export, and the walk reads the file). `mask removed` and `record not loaded` turn it red. The full real-stack walk is TICK-1389. | stub only |
| AC5 | A non-administrator opening an admin address sees the permission-denied page | Browser as the seeded requester: `/admin` and `/admin/audit`. | to run |

## What ran

On the stub, in this task: the SDK tests (`audit.export`), the component tests (`admin-audit.test.tsx`), the audit e2e in Chromium, Firefox and WebKit (`admin-audit-stub.spec.ts`: 31 days, a 32-day range refused, "already running", axe at every state, and a check that no request URL contains a bearer token or a `token=` parameter), and the canary project.
